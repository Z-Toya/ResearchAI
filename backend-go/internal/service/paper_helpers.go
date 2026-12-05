package service

import (
	"strings"

	"gorm.io/gorm"
	"researchai/internal/model"
)

func activeProjectPapers(db *gorm.DB, projectID string) *gorm.DB {
	return db.Model(&model.Paper{}).Scopes(model.ScopeByProject(projectID)).
		Where("parse_status NOT IN ('deleted', 'deleting')")
}

func recommendationPaperID(recommendationID string) string {
	return "p-rec-" + recommendationID
}

func createRecommendedPaper(tx *gorm.DB, rec model.Recommendation) error {
	var existing []string
	if err := tx.Model(&model.Paper{}).Scopes(model.ScopeByProject(rec.ProjectID)).Pluck("code", &existing).Error; err != nil {
		return err
	}
	used := make(map[string]bool, len(existing))
	for _, code := range existing {
		used[code] = true
	}
	code := ""
	for index := 1; ; index++ {
		letters := ""
		for n := index; n > 0; n = (n - 1) / 26 {
			letters = string(rune('A'+(n-1)%26)) + letters
		}
		code = "论文" + letters
		if !used[code] {
			break
		}
	}
	year, _, _ := strings.Cut(strVal(rec.PubDate), "-")
	return tx.Create(&model.Paper{
		ID: recommendationPaperID(rec.ID), ProjectID: rec.ProjectID, Code: code,
		Title: rec.Title, Venue: rec.SourceVenue, Year: year, Category: "推荐拓展", ParseStatus: "pending",
	}).Error
}
