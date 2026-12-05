package service

import (
	"context"
	"encoding/json"
	"errors"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"researchai/internal/model"
)

// Favorites keep a full snapshot so replacing or dismissing the feed cannot lose saved resources.
func (s RecommendationService) Favorites(ctx context.Context, projectID string) ([]RecommendationView, error) {
	var stored []struct{ SnapshotJSON string }
	if err := s.DB.WithContext(ctx).Table("recommendation_favorites").Where("project_id=?", projectID).Order("created_at DESC, id").Find(&stored).Error; err != nil {
		return nil, err
	}
	out := make([]RecommendationView, 0, len(stored))
	for _, row := range stored {
		var v RecommendationView
		if err := json.Unmarshal([]byte(row.SnapshotJSON), &v); err != nil {
			return nil, err
		}
		v.Favorited = true
		out = append(out, v)
	}
	return out, nil
}

func (s RecommendationService) Favorite(ctx context.Context, projectID, id string) (RecommendationView, error) {
	var rec model.Recommendation
	if err := s.DB.WithContext(ctx).Where("project_id=? AND id=?", projectID, id).Take(&rec).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return RecommendationView{}, ErrNotFound
		}
		return RecommendationView{}, err
	}
	v := s.enrichViews(ctx, projectID, []model.Recommendation{rec})[0]
	v.Favorited = true
	raw, err := json.Marshal(v)
	if err != nil {
		return v, err
	}
	err = s.DB.WithContext(ctx).Table("recommendation_favorites").Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "id"}}, DoNothing: true}).Create(map[string]any{"id": id, "project_id": projectID, "snapshot_json": string(raw), "created_at": model.Now()}).Error
	return v, err
}

func (s RecommendationService) RemoveFavorite(ctx context.Context, projectID, id string) error {
	return s.DB.WithContext(ctx).Exec("DELETE FROM recommendation_favorites WHERE project_id=? AND id=?", projectID, id).Error
}
