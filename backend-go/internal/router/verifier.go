package router

import (
	"context"
	"regexp"
	"researchai/internal/service"
	"strconv"
	"strings"

	"gorm.io/gorm"
)

// Citation matches frontend CitationRef (snake_case).
type Citation struct {
	Kind          string `json:"kind"`
	TargetID      string `json:"target_id"`
	Label         string `json:"label"`
	PageNo        int    `json:"page_no,omitempty"`
	VersionTag    string `json:"version_tag,omitempty"`
	Excerpt       string `json:"excerpt"`
	Verified      bool   `json:"verified"`
	SourceRemoved bool   `json:"source_removed,omitempty"`
	IndexVersion  int    `json:"-"`
	PaperCode     string `json:"-"`
}

var anchorPattern = regexp.MustCompile(`\[\[((?:paper|exp|note):[^\]|]+)\|([^\]]+)\]\]`)

// ParseCitations extracts unique citation anchors from text and matches them against the allowed evidence map.
// Out-of-scope or out-of-range anchors are preserved with Verified=false and parsed page/version metadata.
func ParseCitations(text string, allowed map[string]Citation) []Citation {
	out := []Citation{}
	seen := map[string]bool{}
	for _, m := range anchorPattern.FindAllStringSubmatch(text, -1) {
		rawKey := m[1]
		label := m[2]
		if seen[rawKey] {
			continue
		}
		seen[rawKey] = true
		if c, ok := allowed[rawKey]; ok {
			out = append(out, c)
			continue
		}
		out = append(out, parseUnverifiedAnchor(rawKey, label))
	}
	return out
}

func parseUnverifiedAnchor(rawKey, label string) Citation {
	parts := strings.Split(rawKey, ":")
	kind := parts[0]
	target := ""
	if len(parts) > 1 {
		target = parts[1]
	}
	c := Citation{
		Kind:     kind,
		TargetID: target,
		Label:    label,
		Verified: false,
		Excerpt:  "未在本次证据中找到对应页码或版本",
	}
	switch kind {
	case "paper":
		if len(parts) > 2 {
			if p, err := strconv.Atoi(parts[2]); err == nil && p > 0 {
				c.PageNo = p
			}
		}
	case "exp":
		c.Kind = "experiment"
		if len(parts) > 2 {
			c.VersionTag = parts[2]
		}
	}
	return c
}

// VerifyCitations checks parsed citations against EvidenceService (papers) and SQL (experiments, notes, deleted status).
func VerifyCitations(ctx context.Context, db *gorm.DB, evidence service.EvidenceService, projectID string, cites []Citation) ([]Citation, error) {
	out := make([]Citation, len(cites))
	copy(out, cites)

	for i, ref := range out {
		switch ref.Kind {
		case "paper":
			var status struct {
				ParseStatus string
			}
			r := db.Table("papers").
				Select("parse_status").
				Where("project_id=? AND id=?", projectID, ref.TargetID).
				Limit(1).
				Scan(&status)
			if r.Error != nil {
				return nil, r.Error
			}
			if r.RowsAffected == 1 && (status.ParseStatus == "deleted" || status.ParseStatus == "deleting") {
				out[i].Verified = false
				out[i].SourceRemoved = true
				continue
			}
			if !ref.Verified {
				continue
			}
			if evidence != nil {
				ok, err := evidence.VerifyPage(ctx, projectID, service.Hit{
					PaperID:   ref.TargetID,
					PaperCode: ref.PaperCode,
					PageNo:    ref.PageNo,
					Excerpt:   ref.Excerpt,
					Version:   ref.IndexVersion,
				})
				if err != nil {
					return nil, err
				}
				out[i].Verified = ok
				if !ok && out[i].Excerpt == "" {
					out[i].Excerpt = "未在本次证据中找到对应页码或摘录"
				}
			}

		case "experiment":
			if !ref.Verified {
				continue
			}
			var n int64
			q := db.Table("experiments").Where("project_id=? AND id=?", projectID, ref.TargetID)
			if ref.VersionTag != "" {
				q = q.Where("version_tag=?", ref.VersionTag)
			}
			if err := q.Count(&n).Error; err != nil {
				return nil, err
			}
			out[i].Verified = n == 1
			if n != 1 {
				out[i].Excerpt = "未在当前课题中找到对应实验版本"
			}

		case "note":
			if !ref.Verified {
				continue
			}
			var n int64
			if err := db.Table("notes").Where("project_id=? AND id=?", projectID, ref.TargetID).Count(&n).Error; err != nil {
				return nil, err
			}
			out[i].Verified = n == 1
		}
	}
	return out, nil
}
