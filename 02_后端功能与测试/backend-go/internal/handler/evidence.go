package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"regexp"
	"researchai/internal/model"
	"researchai/internal/service"
	"strings"
	"time"
)

type scope struct {
	PaperIDs      []string `json:"paper_ids"`
	NoteIDs       []string `json:"note_ids"`
	ExperimentIDs []string `json:"experiment_ids"`
	Conditions    bool     `json:"include_conditions"`
}
type question struct {
	Query     string `json:"query"`
	Scope     scope  `json:"scope"`
	Tier      string `json:"model_tier_override"`
	RequestID string `json:"client_request_id"`
	Session   string `json:"session_id"`
}
type citation struct {
	Kind         string `json:"kind"`
	Target       string `json:"target_id"`
	Label        string `json:"label"`
	Page         int    `json:"page_no,omitempty"`
	Version      string `json:"version_tag,omitempty"`
	Excerpt      string `json:"excerpt"`
	Verified     bool   `json:"verified"`
	indexVersion int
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
func (a *API) collect(c *gin.Context, pid string, b question) (map[string]citation, bool, error) {
	versions := map[string]int{}
	var papers []struct {
		ID           string
		IndexVersion int
	}
	q := a.DB.Table("papers").Where("project_id=? AND parse_status NOT IN ('deleted','deleting') AND index_version>0 AND is_sample=FALSE", pid)
	if b.Scope.PaperIDs != nil {
		q = q.Where("id IN ?", b.Scope.PaperIDs)
	}
	if e := q.Find(&papers).Error; e != nil {
		return nil, false, e
	}
	for _, p := range papers {
		versions[p.ID] = p.IndexVersion
	}
	evidence := map[string]citation{}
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
			ok, hit, e := a.verifiedPage(pid, h)
			if e != nil {
				return nil, false, e
			}
			if !ok {
				continue
			}
			cached = cached || hit
			anchor := fmt.Sprintf("paper:%s:%d", h.PaperID, h.PageNo)
			evidence[anchor] = citation{"paper", h.PaperID, fmt.Sprintf("%s p.%d", h.PaperCode, h.PageNo), h.PageNo, "", h.Excerpt, true, h.Version}
		}
	}
	if len(b.Scope.NoteIDs) > 0 {
		var notes []struct{ ID, Title, Observation string }
		if e := a.DB.Table("notes").Where("project_id=? AND id IN ?", pid, b.Scope.NoteIDs).Find(&notes).Error; e != nil {
			return nil, false, e
		}
		for _, n := range notes {
			evidence["note:"+n.ID] = citation{"note", n.ID, n.Title, 0, "", n.Observation, true, 0}
		}
	}
	if len(b.Scope.ExperimentIDs) > 0 {
		var exps []struct{ ID, ExpCode, VersionTag, Summary string }
		if e := a.DB.Table("experiments").Where("project_id=? AND id IN ?", pid, b.Scope.ExperimentIDs).Find(&exps).Error; e != nil {
			return nil, false, e
		}
		for _, x := range exps {
			evidence["exp:"+x.ID+":"+x.VersionTag] = citation{"experiment", x.ID, x.ExpCode + " " + x.VersionTag, 0, x.VersionTag, x.Summary, true, 0}
		}
	}
	return evidence, cached, nil
}
func (a *API) verifiedPage(pid string, h service.Hit) (bool, bool, error) {
	if h.Excerpt == "" {
		return false, false, nil
	}
	key := hash(fmt.Sprintf("%s/%s/%d/%d/excerpt-v1/%s", pid, h.PaperID, h.Version, h.PageNo, h.Excerpt))
	now := model.Now()
	// Both cache layers require an authorized version that is still ready.
	var active int64
	if e := a.DB.Table("papers").Where("project_id=? AND id=? AND index_version=? AND parse_status NOT IN ('deleted','deleting') AND index_version>0 AND is_sample=FALSE", pid, h.PaperID, h.Version).Count(&active).Error; e != nil || active != 1 {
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
		a.Cache.Put(key, saved.SummaryText, expires)
		e = a.DB.Table("chapter_caches").Where("project_id=? AND cache_key=?", pid, key).UpdateColumn("hit_count", gorm.Expr("hit_count+1")).Error
		return true, true, e
	}
	var page struct{ Content string }
	r = a.DB.Table("paper_pages pg").Joins("JOIN papers p ON p.id=pg.paper_id AND p.project_id=pg.project_id").Select("pg.content").Where("pg.project_id=? AND pg.paper_id=? AND pg.page_no=? AND p.index_version=? AND p.parse_status NOT IN ('deleted','deleting') AND p.index_version>0", pid, h.PaperID, h.PageNo, h.Version).Limit(1).Scan(&page)
	if r.Error != nil || r.RowsAffected == 0 || !strings.Contains(page.Content, h.Excerpt) {
		return false, false, r.Error
	}
	exp := time.Now().UTC().Add(time.Duration(a.Cfg.Router.CacheHours) * time.Hour)
	row := map[string]any{"project_id": pid, "paper_id": h.PaperID, "cache_key": key, "index_version": h.Version, "summary_text": h.Excerpt, "expires_at": exp.Format(time.RFC3339Nano)}
	if e := a.DB.Table("chapter_caches").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "project_id"}, {Name: "cache_key"}}, DoUpdates: clause.AssignmentColumns([]string{"summary_text", "expires_at"})}).Create(row).Error; e != nil {
		return false, false, e
	}
	a.Cache.Put(key, h.Excerpt, exp)
	return true, false, nil
}

var anchorPattern = regexp.MustCompile(`\[\[((?:paper|exp|note):[^\]|]+)\|([^\]]+)\]\]`)

func citationsFor(text string, allowed map[string]citation) []citation {
	out := []citation{}
	seen := map[string]bool{}
	for _, m := range anchorPattern.FindAllStringSubmatch(text, -1) {
		if seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		c, ok := allowed[m[1]]
		if !ok {
			parts := strings.Split(m[1], ":")
			c = citation{Kind: parts[0], Target: parts[1], Label: m[2]}
			if c.Kind == "exp" {
				c.Kind = "experiment"
			}
		}
		out = append(out, c)
	}
	return out
}
