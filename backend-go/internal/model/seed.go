package model

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"os"
	"strings"
	"sync"
)

//go:embed demo.json
var seedJSON []byte

var demoRecommendationIdentities = sync.OnceValue(func() map[[3]string]bool {
	var demo struct {
		Recommendations []Recommendation `json:"recommendations"`
	}
	_ = json.Unmarshal(seedJSON, &demo)
	identities := make(map[[3]string]bool, len(demo.Recommendations))
	for _, rec := range demo.Recommendations {
		identities[[3]string{rec.ProjectID, rec.ID, rec.Title}] = true
	}
	return identities
})

// IsSeededDemoRecommendation matches an original seed without classifying other
// entries that happen to use the same title or source venue.
func IsSeededDemoRecommendation(rec Recommendation) bool {
	return demoRecommendationIdentities()[[3]string{rec.ProjectID, rec.ID, rec.Title}]
}

func Seed(db *gorm.DB, profile string) error {
	if profile != "demo" {
		return fmt.Errorf("seed requires APP_PROFILE=demo")
	}
	var records map[string][]map[string]any
	if err := json.Unmarshal(seedJSON, &records); err != nil {
		return err
	}

	return db.Transaction(func(tx *gorm.DB) error {
		var existingProjects int64
		if err := tx.Table("projects").Count(&existingProjects).Error; err != nil {
			return err
		}
		alreadySeeded := existingProjects >= int64(len(records["projects"])) && existingProjects > 0

		for _, entity := range BusinessModels() {
			table := entity.TableName()
			if alreadySeeded && table == "candidate_topics" {
				continue
			}
			for _, row := range records[table] {
				var syncedHash string
				var userID, loginName string
				if table == "users" {
					loginName = row["login_name"].(string)
					userID, _ = row["id"].(string)
					if loginName == "student_lin" || loginName == "mentor_zhu" || loginName == "admin" {
						if pwd := os.Getenv("DEMO_PASSWORD_" + strings.ToUpper(loginName)); pwd != "" {
							hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
							if err != nil {
								return err
							}
							syncedHash = string(hash)
							row["password_hash"] = syncedHash
						}
					}
				}
				if err := tx.Table(table).Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
					return fmt.Errorf("seed %s: %w", table, err)
				}
				if table == "users" && syncedHash != "" && userID != "" {
					if err := tx.Table("users").Where("id = ? AND login_name = ?", userID, loginName).Update("password_hash", syncedHash).Error; err != nil {
						return fmt.Errorf("sync demo password %s: %w", loginName, err)
					}
				}
			}
		}
		if !alreadySeeded {
			// Mark seeded demo projects that already have synced experiments as having their baseline schedule synced.
			_ = tx.Exec(`UPDATE projects SET schedule_synced_to_mentor = TRUE, schedule_synced_version = COALESCE((SELECT pv.version_tag FROM plan_versions pv WHERE pv.project_id = projects.id ORDER BY pv.created_at DESC, pv.id DESC LIMIT 1), 'v2.0') WHERE EXISTS (SELECT 1 FROM experiments e WHERE e.project_id = projects.id AND e.synced_to_mentor = TRUE)`).Error
			_ = tx.Exec(`UPDATE stage_reports SET synced_to_mentor = TRUE, synced_at = submitted_at WHERE review_status IN ('submitted', 'reviewed')`).Error
			var seededProjs []Project
			if err := tx.Where("schedule_synced_to_mentor = ?", true).Find(&seededProjs).Error; err == nil {
				for _, p := range seededProjs {
					var pStages []PlanStage
					if err := tx.Where("project_id = ?", p.ID).Order("sort_order ASC, id ASC").Find(&pStages).Error; err == nil && len(pStages) > 0 {
						if raw, merr := json.Marshal(pStages); merr == nil {
							_ = tx.Model(&Project{}).Where("id = ?", p.ID).Update("synced_stages_json", string(raw)).Error
						}
					}
				}
			}
		}
		return nil
	})
}
