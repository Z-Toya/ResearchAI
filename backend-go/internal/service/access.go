package service

import "gorm.io/gorm"

type AccessPolicy struct{ DB *gorm.DB }

func (a AccessPolicy) Member(id string, u User) (bool, error) {
	var count int64
	err := a.DB.Table("projects").Where("id = ? AND (student_id = ? OR mentor_id = ?)", id, u.ID, u.ID).Count(&count).Error
	return count == 1, err
}
