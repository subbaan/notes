package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func switchFixture(t *testing.T) *model {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	applyColorConfig()
	dir := filepath.Join(home, "fixtures")
	if err := os.MkdirAll(filepath.Join(dir, "Work"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{"Work/Plan.txt", "Plan.txt", "Other.txt"} {
		if err := os.WriteFile(filepath.Join(dir, p), []byte(p), 0600); err != nil {
			t.Fatal(err)
		}
	}
	m := &model{editor: NewEditor(), currentNode: loadNotes(dir)}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	return m
}

func TestSwitchFilterAndSave(t *testing.T) {
	m := switchFixture(t)
	key := func(k tea.KeyType) { m.Update(tea.KeyMsg{Type: k}) }
	typeIn := func(q string) { m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(q)}) }
	key(tea.KeyCtrlP)
	typeIn("q")
	if !strings.Contains(m.View(), "No matching notes") || m.quitting {
		t.Fatal("no-match query escaped popup")
	}
	key(tea.KeyEnter)
	key(tea.KeyBackspace)
	typeIn("plaN wo")
	if len(m.switcher.matches) != 1 || m.switcher.matches[0].folder != "Work/" {
		t.Fatal("folder filter")
	}
	key(tea.KeyEnter)
	if m.editor.Value() != "Work/Plan.txt" || m.currentNode.title != "Work" {
		t.Fatal("wrong target")
	}
	path := m.currentNotePath
	typeIn("new ")
	key(tea.KeyCtrlP)
	if !strings.Contains(m.View(), "save & open") {
		t.Fatal("missing save hint")
	}
	key(tea.KeyEsc)
	if m.switcher != nil || !m.editor.Dirty() || m.editor.GetCursor() != 4 {
		t.Fatal("cancel lost edit")
	}
	key(tea.KeyCtrlP)
	typeIn("other")
	key(tea.KeyEnter)
	if b, err := os.ReadFile(path); err != nil || string(b) != "new Work/Plan.txt" {
		t.Fatalf("save %q %v", b, err)
	}
	history := loadState()
	if len(history.RecentPaths) != 2 || history.RecentPaths[0] != m.currentNotePath || history.LastEditedPath != path {
		t.Fatalf("history %+v", history)
	}
	key(tea.KeyCtrlP)
	key(tea.KeyEnter)
	if m.currentNotePath != path || m.editor.GetCursor() != 4 {
		t.Fatal("recent switch failed")
	}
}

func TestSwitchFailedSave(t *testing.T) {
	m := switchFixture(t)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("n")})
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("Plan\nnew"), Paste: true})
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.switcher == nil || m.switcher.warning == "" || !m.editor.Dirty() || m.editor.Value() != "Plan\nnew" {
		t.Fatal("draft lost")
	}
	if b, err := os.ReadFile(filepath.Join(m.currentNode.path, "Plan.txt")); err != nil || string(b) != "Plan.txt" {
		t.Fatal("overwrote existing note")
	}
}

func TestSwitchLayoutAndMouse(t *testing.T) {
	m := switchFixture(t)
	for i := 0; i < 40; i++ {
		title := fmt.Sprintf("Test%02d", i) + strings.Repeat("界", 50)
		m.currentNode.children = append(m.currentNode.children, &note{title: title, path: title, parent: m.currentNode})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyCtrlP})
	m.Update(tea.KeyMsg{Type: tea.KeyEnd})
	for _, size := range [][2]int{{100, 30}, {80, 24}, {36, 10}, {24, 8}} {
		m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		view := m.View()
		if lipgloss.Height(view) != m.height || lipgloss.Width(view) > m.width || !strings.Contains(ansi.Strip(view), "Test39") {
			t.Fatalf("%dx%d got %dx%d\n%s", m.width, m.height, lipgloss.Width(view), lipgloss.Height(view), view)
		}
	}
	m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
	left, top, _, _, _ := m.switchLayout()
	m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, X: left + 3, Y: top + 4})
	if m.switcher != nil || !strings.HasPrefix(m.currentNotePath, "Test38") {
		t.Fatal("mouse did not open visible item")
	}
}
