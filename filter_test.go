package main

import (
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestTargetFilter(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "cat.png")
	_ = os.WriteFile(src, []byte("\x89PNG\r\n\x1a\n0000"), 0o644)

	m := newModel(src, fakeTools(), nil, nil)
	m.width, m.height = 100, 32

	m.filter = "web"
	m.rebuild()
	if len(m.targets) != 1 || m.targets[0].Ext != "webp" {
		t.Fatalf("filter web: got %+v", m.targets)
	}

	m.filter = ""
	m.rebuild()
	full := len(m.targets)

	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'/'}})
	if !m.filtering {
		t.Fatal("/ must enter filter mode")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("web")})
	if len(m.targets) != 1 || m.targets[0].Ext != "webp" {
		t.Fatalf("typed filter: got %+v", m.targets)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.filter != "" || len(m.targets) != full {
		t.Fatalf("first esc must clear the query: filter=%q targets=%d", m.filter, len(m.targets))
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if m.filtering {
		t.Fatal("second esc must leave filter mode")
	}
}
