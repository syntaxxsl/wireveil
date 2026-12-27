package store

import (
	"strings"
	"sync"

	"wireveil/internal/transaction"
)

// Filter describes a transaction query.
type Filter struct {
	Host   string
	Method string
	Status int
	Text   string
}

// Store is a thread-safe in-memory ring buffer of transactions.
type Store struct {
	mu       sync.RWMutex
	capacity int
	items    []*transaction.Transaction
	head     int
	count    int
}

// New creates a store with the given ring-buffer capacity.
func New(capacity int) *Store {
	if capacity <= 0 {
		capacity = 2000
	}
	return &Store{capacity: capacity, items: make([]*transaction.Transaction, capacity)}
}

// Add appends a transaction to the ring buffer.
func (s *Store) Add(tx *transaction.Transaction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items[s.head] = tx
	s.head = (s.head + 1) % s.capacity
	if s.count < s.capacity {
		s.count++
	}
}

// Get returns a transaction by ID.
func (s *Store) Get(id string) (*transaction.Transaction, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	for i := 0; i < s.count; i++ {
		idx := (s.head - 1 - i + s.capacity) % s.capacity
		if s.items[idx] != nil && s.items[idx].ID == id {
			return s.items[idx], true
		}
	}
	return nil, false
}

// List returns transactions matching the filter, newest first.
func (s *Store) List(f Filter) []*transaction.Transaction {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make([]*transaction.Transaction, 0, s.count)
	for i := 0; i < s.count; i++ {
		idx := (s.head - 1 - i + s.capacity) % s.capacity
		tx := s.items[idx]
		if tx == nil {
			continue
		}
		if !matches(tx, f) {
			continue
		}
		result = append(result, tx)
	}
	return result
}

// Clear removes all stored transactions.
func (s *Store) Clear() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = make([]*transaction.Transaction, s.capacity)
	s.head = 0
	s.count = 0
}

// Update replaces an existing transaction with the same ID, or adds it.
func (s *Store) Update(tx *transaction.Transaction) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := 0; i < s.capacity; i++ {
		if s.items[i] != nil && s.items[i].ID == tx.ID {
			s.items[i] = tx
			return
		}
	}
	// fallback: append
	s.items[s.head] = tx
	s.head = (s.head + 1) % s.capacity
	if s.count < s.capacity {
		s.count++
	}
}

// Count returns the number of stored transactions.
func (s *Store) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.count
}

func matches(tx *transaction.Transaction, f Filter) bool {
	if f.Host != "" && !strings.Contains(strings.ToLower(tx.Host), strings.ToLower(f.Host)) {
		return false
	}
	if f.Method != "" && !strings.EqualFold(tx.Method, f.Method) {
		return false
	}
	if f.Status != 0 && tx.StatusCode != f.Status {
		return false
	}
	if f.Text != "" {
		needle := strings.ToLower(f.Text)
		if !strings.Contains(strings.ToLower(tx.Method), needle) &&
			!strings.Contains(strings.ToLower(tx.URL), needle) &&
			!strings.Contains(strings.ToLower(tx.Host), needle) &&
			!strings.Contains(strings.ToLower(tx.Path), needle) &&
			!strings.Contains(strings.ToLower(string(tx.RequestBody)), needle) &&
			!strings.Contains(strings.ToLower(string(tx.ResponseBody)), needle) &&
			!headerContains(tx.RequestHeaders, needle) &&
			!headerContains(tx.ResponseHeaders, needle) {
			return false
		}
	}
	return true
}

func headerContains(h map[string][]string, needle string) bool {
	for k, vals := range h {
		if strings.Contains(strings.ToLower(k), needle) {
			return true
		}
		for _, v := range vals {
			if strings.Contains(strings.ToLower(v), needle) {
				return true
			}
		}
	}
	return false
}
