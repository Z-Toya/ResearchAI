package router

import (
	"container/list"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"researchai/internal/model"
	"sync"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type chapter struct {
	key       string
	projectID string
	paperID   string
	version   int
	text      string
	expires   time.Time
}

// ChapterCache is an in-memory LRU cache supporting paper-level invalidation.
type ChapterCache struct {
	mu       sync.Mutex
	capacity int
	entries  map[string]*list.Element
	order    *list.List
}

func NewChapterCache(capacity int) *ChapterCache {
	if capacity <= 0 {
		capacity = 256
	}
	return &ChapterCache{
		capacity: capacity,
		entries:  make(map[string]*list.Element),
		order:    list.New(),
	}
}

// ChapterCacheKey computes the canonical SHA-256 key specified by Doc 03 §2.9:
// sha256(project_id, paper_id, index_version, page_range, extract_type, prompt_version).
func ChapterCacheKey(projectID, paperID string, indexVersion int, pageRange, extractType, promptVersion string) string {
	raw := fmt.Sprintf("%s|%s|%d|%s|%s|%s", projectID, paperID, indexVersion, pageRange, extractType, promptVersion)
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func (c *ChapterCache) Get(key string) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	element := c.entries[key]
	if element == nil {
		return "", false
	}
	v := element.Value.(chapter)
	if time.Now().After(v.expires) {
		delete(c.entries, key)
		c.order.Remove(element)
		return "", false
	}
	c.order.MoveToFront(element)
	return v.text, true
}

func (c *ChapterCache) Put(key, text string, expires time.Time) {
	c.PutScoped(key, "", "", 0, text, expires)
}

// PutScoped stores an entry tagged with its project/paper/version so it can be evicted on paper deletion or reparse.
func (c *ChapterCache) PutScoped(key, projectID, paperID string, version int, text string, expires time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	item := chapter{
		key:       key,
		projectID: projectID,
		paperID:   paperID,
		version:   version,
		text:      text,
		expires:   expires,
	}
	if element := c.entries[key]; element != nil {
		element.Value = item
		c.order.MoveToFront(element)
		return
	}
	c.entries[key] = c.order.PushFront(item)
	if c.order.Len() > c.capacity {
		last := c.order.Back()
		delete(c.entries, last.Value.(chapter).key)
		c.order.Remove(last)
	}
}

// InvalidatePaper removes all cached entries belonging to (projectID, paperID).
func (c *ChapterCache) InvalidatePaper(projectID, paperID string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for k, elem := range c.entries {
		v := elem.Value.(chapter)
		if v.projectID == projectID && v.paperID == paperID {
			delete(c.entries, k)
			c.order.Remove(elem)
		}
	}
}

// ChapterStore combines in-memory LRU with persistent SQL chapter_caches, always re-verifying paper readiness.
type ChapterStore struct {
	DB       *gorm.DB
	Mem      *ChapterCache
	TTLHours int
}

// GetSummary reads a chapter-level summary from LRU or SQL chapter_caches only if the paper is still ready at indexVersion.
func (s *ChapterStore) GetSummary(projectID, paperID string, indexVersion int, pageRange, extractType, promptVersion string) (string, bool, error) {
	var active int64
	if err := s.DB.Table("papers").
		Where("project_id=? AND id=? AND index_version=? AND parse_status='ready'", projectID, paperID, indexVersion).
		Count(&active).Error; err != nil {
		return "", false, err
	}
	if active != 1 {
		if s.Mem != nil {
			s.Mem.InvalidatePaper(projectID, paperID)
		}
		return "", false, nil
	}
	key := ChapterCacheKey(projectID, paperID, indexVersion, pageRange, extractType, promptVersion)
	if s.Mem != nil {
		if text, ok := s.Mem.Get(key); ok {
			return text, true, nil
		}
	}
	now := model.Now()
	var saved struct {
		SummaryText string
		ExpiresAt   string
	}
	res := s.DB.Table("chapter_caches").
		Where("project_id=? AND cache_key=? AND paper_id=? AND index_version=? AND expires_at>?", projectID, key, paperID, indexVersion, now).
		Limit(1).
		Scan(&saved)
	if res.Error != nil {
		return "", false, res.Error
	}
	if res.RowsAffected != 1 {
		return "", false, nil
	}
	expires, err := time.Parse(time.RFC3339Nano, saved.ExpiresAt)
	if err != nil {
		expires = time.Now().UTC().Add(time.Hour)
	}
	if s.Mem != nil {
		s.Mem.PutScoped(key, projectID, paperID, indexVersion, saved.SummaryText, expires)
	}
	_ = s.DB.Table("chapter_caches").
		Where("project_id=? AND cache_key=?", projectID, key).
		UpdateColumn("hit_count", gorm.Expr("hit_count+1")).Error
	return saved.SummaryText, true, nil
}

// PutSummary stores a chapter-level summary in both SQL chapter_caches and memory LRU.
func (s *ChapterStore) PutSummary(projectID, paperID string, indexVersion int, pageRange, extractType, promptVersion, summary string) error {
	ttl := s.TTLHours
	if ttl <= 0 {
		ttl = 72
	}
	key := ChapterCacheKey(projectID, paperID, indexVersion, pageRange, extractType, promptVersion)
	exp := time.Now().UTC().Add(time.Duration(ttl) * time.Hour)
	row := map[string]any{
		"project_id":    projectID,
		"cache_key":     key,
		"paper_id":      paperID,
		"index_version": indexVersion,
		"summary_text":  summary,
		"expires_at":    exp.Format(time.RFC3339Nano),
	}
	if err := s.DB.Table("chapter_caches").
		Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "project_id"}, {Name: "cache_key"}},
			DoUpdates: clause.AssignmentColumns([]string{"summary_text", "expires_at", "index_version"}),
		}).
		Create(row).Error; err != nil {
		return err
	}
	if s.Mem != nil {
		s.Mem.PutScoped(key, projectID, paperID, indexVersion, summary, exp)
	}
	return nil
}

// InvalidatePaper clears both in-memory and persistent chapter caches for (projectID, paperID).
func (s *ChapterStore) InvalidatePaper(projectID, paperID string) error {
	if s.Mem != nil {
		s.Mem.InvalidatePaper(projectID, paperID)
	}
	if s.DB == nil {
		return nil
	}
	return s.DB.Table("chapter_caches").
		Where("project_id=? AND paper_id=?", projectID, paperID).
		Delete(nil).Error
}
