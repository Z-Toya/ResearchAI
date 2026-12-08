package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"researchai/internal/model"
	"researchai/internal/router"
	"researchai/internal/service"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type scope struct {
	PaperIDs      []string `json:"paper_ids"`
	NoteIDs       []string `json:"note_ids"`
	ExperimentIDs []string `json:"experiment_ids"`
	Conditions    bool     `json:"include_conditions"`
}

type question struct {
	Query               string `json:"query"`
	Scope               scope  `json:"scope"`
	Tier                string `json:"model_tier_override"`
	Model               string `json:"model_override"`
	RegenerateMessageID string `json:"regenerate_message_id"`
	RequestID           string `json:"client_request_id"`
	Session             string `json:"session_id"`
}

func hash(s string) string { b := sha256.Sum256([]byte(s)); return hex.EncodeToString(b[:]) }

func (a *API) allowed(pid string, s scope) (bool, error) {
	for _, group := range []struct {
		table string
		ids   []string
	}{{"papers", s.PaperIDs}, {"notes", s.NoteIDs}, {"experiments", s.ExperimentIDs}} {
		if len(group.ids) == 0 {
			continue
		}
		unique := map[string]bool{}
		for _, id := range group.ids {
			unique[id] = true
		}
		var n int64
		q := a.DB.Table(group.table).Where("project_id=? AND id IN ?", pid, group.ids)
		if group.table == "papers" {
			q = q.Where("parse_status NOT IN ('deleted','deleting')")
		}
		if err := q.Count(&n).Error; err != nil {
			return false, err
		}
		if int64(len(unique)) != n {
			return false, nil
		}
	}
	return true, nil
}

func (a *API) collect(c *gin.Context, pid string, b question) (map[string]router.Citation, bool, error) {
	versions := map[string]int{}
	var papers []model.Paper
	q := a.DB.Model(&model.Paper{}).Select("id,index_version,local_index_version").Where("project_id=? AND parse_status='ready' AND is_sample=FALSE", pid)
	if b.Scope.PaperIDs != nil {
		q = q.Where("id IN ?", b.Scope.PaperIDs)
	}
	if e := q.Find(&papers).Error; e != nil {
		return nil, false, e
	}
	for _, p := range papers {
		if p.PageVersion() > 0 {
			versions[p.ID] = p.PageVersion()
		}
	}
	evidence := map[string]router.Citation{}
	cached := false
	if len(versions) > 0 {
		hits, e := a.Retrieval.Search(c.Request.Context(), c.GetString("trace_id"), pid, b.Query, versions)
		if e != nil {
			return nil, false, e
		}
		for _, h := range hits {
			if v, ok := versions[h.PaperID]; !ok || v != h.Version {
				continue
			}
			anchor := fmt.Sprintf("paper:%s:%d", h.PaperID, h.PageNo)
			if _, exists := evidence[anchor]; exists {
				// Hits are ordered by descending relevance; preserve the first verified excerpt on each page.
				continue
			}
			ok, hit, e := a.verifiedPage(pid, h)
			if e != nil {
				return nil, false, e
			}
			if !ok {
				continue
			}
			cached = cached || hit
			evidence[anchor] = router.Citation{
				Kind:         "paper",
				TargetID:     h.PaperID,
				Label:        fmt.Sprintf("%s p.%d", h.PaperCode, h.PageNo),
				PageNo:       h.PageNo,
				Excerpt:      h.Excerpt,
				Verified:     true,
				IndexVersion: h.Version,
				PaperCode:    h.PaperCode,
			}
		}
	}
	if len(b.Scope.NoteIDs) > 0 {
		var notes []struct{ ID, Title, Observation string }
		if e := a.DB.Table("notes").Where("project_id=? AND id IN ?", pid, b.Scope.NoteIDs).Find(&notes).Error; e != nil {
			return nil, false, e
		}
		for _, n := range notes {
			evidence["note:"+n.ID] = router.Citation{
				Kind:     "note",
				TargetID: n.ID,
				Label:    n.Title,
				Excerpt:  n.Observation,
				Verified: true,
			}
		}
	}
	if len(b.Scope.ExperimentIDs) > 0 {
		var exps []struct{ ID, ExpCode, VersionTag, Summary string }
		if e := a.DB.Table("experiments").Where("project_id=? AND id IN ?", pid, b.Scope.ExperimentIDs).Find(&exps).Error; e != nil {
			return nil, false, e
		}
		for _, x := range exps {
			evidence["exp:"+x.ID+":"+x.VersionTag] = router.Citation{
				Kind:       "experiment",
				TargetID:   x.ID,
				Label:      "实验 " + x.ExpCode + " " + x.VersionTag,
				VersionTag: x.VersionTag,
				Excerpt:    x.Summary,
				Verified:   true,
			}
		}
	}
	return evidence, cached, nil
}

// This expression mirrors model.Paper.PageVersion: SQL pages may already
// contain local fallback text while the remote index still has its old version.
const citationPageVersionSQL = "(CASE WHEN p.local_index_version > 0 THEN p.local_index_version ELSE p.index_version END)"

func (a *API) verifiedPage(pid string, h service.Hit) (bool, bool, error) {
	if h.Excerpt == "" {
		return false, false, nil
	}
	key := router.ChapterCacheKey(pid, h.PaperID, h.Version, fmt.Sprintf("p%d", h.PageNo), "excerpt-v1", hash(h.Excerpt))
	now := model.Now()
	// Both cache layers require an authorized version that is still ready.
	var active int64
	if e := a.DB.Table("papers p").Where("p.project_id=? AND p.id=? AND "+citationPageVersionSQL+"=? AND p.parse_status='ready' AND p.is_sample=FALSE", pid, h.PaperID, h.Version).Count(&active).Error; e != nil || active != 1 {
		if a.Cache != nil {
			a.Cache.InvalidatePaper(pid, h.PaperID)
		}
		return false, false, e
	}
	if value, found := a.Cache.Get(key); found && value == h.Excerpt {
		return true, true, nil
	}
	var saved struct{ SummaryText, ExpiresAt string }
	r := a.DB.Table("chapter_caches").Where("project_id=? AND cache_key=? AND paper_id=? AND index_version=? AND expires_at>?", pid, key, h.PaperID, h.Version, now).Limit(1).Scan(&saved)
	if r.Error != nil {
		return false, false, r.Error
	}
	if r.RowsAffected == 1 && saved.SummaryText == h.Excerpt {
		expires, e := time.Parse(time.RFC3339Nano, saved.ExpiresAt)
		if e != nil {
			return false, false, e
		}
		a.Cache.PutScoped(key, pid, h.PaperID, h.Version, saved.SummaryText, expires)
		e = a.DB.Table("chapter_caches").Where("project_id=? AND cache_key=?", pid, key).UpdateColumn("hit_count", gorm.Expr("hit_count+1")).Error
		return true, true, e
	}
	var page struct{ Content string }
	r = a.DB.Table("paper_pages pg").Joins("JOIN papers p ON p.id=pg.paper_id AND p.project_id=pg.project_id").Select("pg.content").Where("pg.project_id=? AND pg.paper_id=? AND pg.page_no=? AND "+citationPageVersionSQL+"=? AND p.parse_status='ready' AND p.is_sample=FALSE", pid, h.PaperID, h.PageNo, h.Version).Limit(1).Scan(&page)
	if r.Error != nil || r.RowsAffected == 0 || !strings.Contains(page.Content, h.Excerpt) {
		return false, false, r.Error
	}
	exp := time.Now().UTC().Add(time.Duration(a.Cfg.Router.CacheHours) * time.Hour)
	row := map[string]any{"project_id": pid, "paper_id": h.PaperID, "cache_key": key, "index_version": h.Version, "summary_text": h.Excerpt, "expires_at": exp.Format(time.RFC3339Nano)}
	if e := a.DB.Table("chapter_caches").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}, {Name: "cache_key"}}, DoUpdates: clause.AssignmentColumns([]string{"summary_text", "expires_at"})}).Create(row).Error; e != nil {
		return false, false, e
	}
	a.Cache.PutScoped(key, pid, h.PaperID, h.Version, h.Excerpt, exp)
	return true, false, nil
}
