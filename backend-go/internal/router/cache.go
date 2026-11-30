package router

import (
	"container/list"
	"sync"
	"time"
)

type chapter struct {
	key     string
	text    string
	expires time.Time
}
type ChapterCache struct {
	mu       sync.Mutex
	capacity int
	entries  map[string]*list.Element
	order    *list.List
}

func NewChapterCache(capacity int) *ChapterCache {
	return &ChapterCache{capacity: capacity, entries: make(map[string]*list.Element), order: list.New()}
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
	c.mu.Lock()
	defer c.mu.Unlock()
	if element := c.entries[key]; element != nil {
		element.Value = chapter{key, text, expires}
		c.order.MoveToFront(element)
		return
	}
	c.entries[key] = c.order.PushFront(chapter{key, text, expires})
	if c.order.Len() > c.capacity {
		last := c.order.Back()
		delete(c.entries, last.Value.(chapter).key)
		c.order.Remove(last)
	}
}
