package cache

import (
	"container/list"
	"strings"
	"sync"
	"time"
)

// memoryStore keeps the most recently used entries when Redis can't. Changes
// Redis has not seen are marked pending, to be copied there when it is back.
type memoryStore struct {
	mu         sync.Mutex
	maxEntries int
	entries    map[string]*list.Element
	recent     *list.List // of *memoryEntry, most recently used first
	changes    uint64
}

type memoryEntry struct {
	key       string
	value     string
	expiresAt time.Time // zero means never
	deleted   bool      // kept only to repeat the deletion in Redis
	pending   bool
	change    uint64 // identifies this version of the entry
}

func (e *memoryEntry) gone() bool {
	return e.deleted || (!e.expiresAt.IsZero() && !time.Now().Before(e.expiresAt))
}

func newMemoryStore(maxEntries int) *memoryStore {
	return &memoryStore{maxEntries: maxEntries, entries: map[string]*list.Element{}, recent: list.New()}
}

func (m *memoryStore) get(key string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()

	element, ok := m.entries[key]
	if !ok {
		return "", false
	}
	entry := element.Value.(*memoryEntry)
	if entry.gone() {
		// A pending one still has to replace the older copy in Redis.
		if !entry.pending {
			m.remove(element)
		}
		return "", false
	}
	m.recent.MoveToFront(element)
	return entry.value, true
}

// set stores a value. Like in Redis, a ttl of 0 or less means it never expires.
func (m *memoryStore) set(key, value string, ttl time.Duration, pending bool) {
	entry := &memoryEntry{key: key, value: value, pending: pending}
	if ttl > 0 {
		entry.expiresAt = time.Now().Add(ttl)
	}
	m.store(entry)
}

func (m *memoryStore) delete(key string, pending bool) {
	if pending {
		m.store(&memoryEntry{key: key, deleted: true, pending: true})
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if element, ok := m.entries[key]; ok {
		m.remove(element)
	}
}

func (m *memoryStore) deletePrefix(prefix string) int {
	m.mu.Lock()
	defer m.mu.Unlock()
	count := 0
	for key, element := range m.entries {
		if strings.HasPrefix(key, prefix) {
			m.remove(element)
			count++
		}
	}
	return count
}

func (m *memoryStore) store(entry *memoryEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()

	m.changes++
	entry.change = m.changes
	if element, ok := m.entries[entry.key]; ok {
		element.Value = entry
		m.recent.MoveToFront(element)
		return
	}
	m.entries[entry.key] = m.recent.PushFront(entry)
	for len(m.entries) > m.maxEntries {
		m.remove(m.recent.Back())
	}
}

func (m *memoryStore) remove(element *list.Element) {
	m.recent.Remove(element)
	delete(m.entries, element.Value.(*memoryEntry).key)
}

// pendingChanges returns copies of the entries Redis has not seen.
func (m *memoryStore) pendingChanges() []memoryEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	var pending []memoryEntry
	for _, element := range m.entries {
		if entry := element.Value.(*memoryEntry); entry.pending {
			pending = append(pending, *entry)
		}
	}
	return pending
}

// synced marks an entry as stored in Redis, unless it has changed since.
func (m *memoryStore) synced(copied memoryEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	element, ok := m.entries[copied.key]
	if !ok {
		return
	}
	entry := element.Value.(*memoryEntry)
	if entry.change != copied.change {
		return
	}
	entry.pending = false
	if entry.gone() {
		m.remove(element)
	}
}
