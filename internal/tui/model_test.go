package tui

import (
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"wireveil/internal/store"
	"wireveil/internal/transaction"
)

func newTestModel(t *testing.T) Model {
	t.Helper()
	st := store.New(10)
	ch := make(chan *transaction.Transaction, 10)
	m := NewModel(nil, st, ch)
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	return mm.(Model)
}

func addTx(m Model, id string, host string) Model {
	tx := &transaction.Transaction{ID: id, Method: "GET", Host: host, Path: "/x", StatusCode: 200}
	mm, _ := m.Update(transactionMsg{tx: tx})
	return mm.(Model)
}

func TestTUISelectionAndTabs(t *testing.T) {
	m := newTestModel(t)
	m = addTx(m, "tx-1", "example.com")
	m = addTx(m, "tx-2", "example.org")

	if m.selected != 1 {
		t.Fatalf("selected = %d, want 1", m.selected)
	}
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'k'}})
	m = mm.(Model)
	if m.selected != 0 {
		t.Fatalf("selected = %d, want 0", m.selected)
	}
	if m.tab != 0 {
		t.Fatalf("tab = %d", m.tab)
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyTab})
	m = mm.(Model)
	if m.tab != 1 {
		t.Fatalf("tab = %d, want 1", m.tab)
	}
}

func TestTUIFiltering(t *testing.T) {
	m := newTestModel(t)
	m = addTx(m, "tx-1", "foo.com")
	m = addTx(m, "tx-2", "bar.com")

	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	m = mm.(Model)
	if !m.filtering {
		t.Fatal("expected filtering")
	}
	for _, r := range "bar" {
		mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
		m = mm.(Model)
	}
	if len(m.visible) != 1 {
		t.Fatalf("visible = %d, want 1", len(m.visible))
	}
	mm, _ = m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	m = mm.(Model)
	if m.filtering || m.filter != "" {
		t.Fatal("filter not cleared")
	}
	if len(m.visible) != 2 {
		t.Fatalf("visible = %d, want 2", len(m.visible))
	}
}

func TestTUIClear(t *testing.T) {
	m := newTestModel(t)
	m = addTx(m, "tx-1", "example.com")
	mm, _ := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'c'}})
	m = mm.(Model)
	if len(m.all) != 0 || len(m.visible) != 0 {
		t.Fatal("not cleared")
	}
	if m.store.Count() != 0 {
		t.Fatalf("store count = %d", m.store.Count())
	}
}
