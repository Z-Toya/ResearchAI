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
)

//go:embed demo.json
var seedJSON []byte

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
				if table == "users" {
					name := row["login_name"].(string)
					if name == "student_lin" || name == "mentor_zhu" || name == "admin" {
						if pwd := os.Getenv("DEMO_PASSWORD_" + strings.ToUpper(name)); pwd != "" {
							hash, err := bcrypt.GenerateFromPassword([]byte(pwd), bcrypt.DefaultCost)
							if err != nil {
								return err
							}
							row["password_hash"] = string(hash)
						}
					}
				}
				if err := tx.Table(table).Clauses(clause.OnConflict{DoNothing: true}).Create(row).Error; err != nil {
					return fmt.Errorf("seed %s: %w", table, err)
				}
			}
		}
		return nil
	})
}
