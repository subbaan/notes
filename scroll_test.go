package main

import (
	"fmt"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func TestListScroll(t *testing.T) {
	applyColorConfig()
	for _, mode := range []viewMode{navigationView, trashView, tagBrowserView, searchView} {
		m := model{mode: mode, editor: NewEditor(), currentNode: &note{}, searchInput: "item"}
		for i := 0; i < 40; i++ {
			name := fmt.Sprintf("item%02d", i) + strings.Repeat("長", 60)
			n := &note{title: name, path: name}
			m.currentNode.children = append(m.currentNode.children, n)
			m.allTags = append(m.allTags, name)
			m.searchResults = append(m.searchResults, searchResult{note: n, isTitle: true})
		}
		m.Update(tea.WindowSizeMsg{Width: 40, Height: 16})
		check := func(i int) {
			t.Helper()
			view := m.View()
			cursor, _ := m.listCursor()
			if *cursor != i || !strings.Contains(ansi.Strip(view), fmt.Sprintf("item%02d", i)) || lipgloss.Height(view) != m.height || lipgloss.Width(view) > m.width {
				t.Fatalf("mode %d wanted %d at height %d, got cursor %d\n%s", mode, i, m.height, *cursor, view)
			}
		}
		for i := 1; i <= 40; i++ {
			m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelDown})
			check(min(39, i))
		}
		m.Update(tea.WindowSizeMsg{Width: 28, Height: 9})
		check(39)
		for i := 38; i >= 0; i-- {
			m.Update(tea.MouseMsg{Button: tea.MouseButtonWheelUp})
			check(i)
		}
		m.Update(tea.KeyMsg{Type: tea.KeyUp})
		check(39)
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
		check(0)
		if mode == navigationView {
			m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
			check(4)
			m.Update(tea.KeyMsg{Type: tea.KeyEnd})
			check(39)
			m.Update(tea.KeyMsg{Type: tea.KeyHome})
			check(0)
		}
	}
}

func TestEdgeDragAndCancel(t *testing.T) {
	m := model{mode: editingView, editor: NewEditor()}
	m.editor.SetValue("aa\nbb\ncc\ndd\nee\nff\ngg")
	m.editor.Focus()
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 5})
	m.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, X: 1, Y: 2})
	_, cmd := m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 2, Y: 4})
	if cmd == nil {
		t.Fatal("edge did not schedule scrolling")
	}
	id := m.editor.dragID
	for i := 0; i < 2; i++ {
		m.Update(id)
	}
	if got := m.editor.getSelectedText(); got != "b\ncc\ndd\nee" {
		t.Fatalf("down %q", got)
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, Y: 1})
	m.Update(id)
	m.Update(id)
	if got := m.editor.getSelectedText(); got != "aa\nb" {
		t.Fatalf("up %q", got)
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionMotion, Button: tea.MouseButtonLeft, X: 1, Y: 2})
	if m.editor.hasSelection {
		t.Fatal("return to anchor retained selection")
	}
	m.Update(tea.MouseMsg{Action: tea.MouseActionRelease, Button: tea.MouseButtonNone, X: 1, Y: 2})
	m.Update(id)
	if m.editor.selecting || m.editor.viewportRow != 0 {
		t.Fatal("release left drag active")
	}
}

func TestWrappedMouseRows(t *testing.T) {
	e := NewEditor()
	e.Focus()
	e.SetWidth(4)
	e.SetHeight(6)
	e.SetValue("abcd\na界bc\n\tx")
	e.SetCursor(4)
	if view := e.View(); lipgloss.Width(view) > 4 || lipgloss.Height(view) != 5 {
		t.Fatalf("extra wrapped row: %q", view)
	}
	for _, v := range [][4]int{{3, 1, 1, 2}, {0, 2, 1, 3}, {0, 4, 2, 1}, {0, 5, 2, 2}} {
		if row, col := e.mouseToPosition(v[0], v[1]); row != v[2] || col != v[3] {
			t.Fatalf("hit %v got %d,%d", v, row, col)
		}
	}
	e.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, Y: 1})
	e.Update(tea.MouseMsg{Action: tea.MouseActionMotion, X: 1, Y: 2})
	if got := e.getSelectedText(); got != "a界bc" {
		t.Fatal(got)
	}
	e.SetValue("new")
	if e.hasSelection || e.selecting {
		t.Fatal("selection carried into new note")
	}
}

func TestSelectionPasteUndo(t *testing.T) {
	e := NewEditor()
	e.Focus()
	e.SetValue("abcd")
	e.SetCursor(4)
	e.insertRune('!')
	e.Update(tea.MouseMsg{Button: tea.MouseButtonLeft, X: 1})
	e.Update(tea.MouseMsg{Action: tea.MouseActionMotion, X: 3})
	e.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("α\r\nβ"), Paste: true})
	if e.Value() != "aα\nβd!" {
		t.Fatal(e.Value())
	}
	e.Undo()
	if e.Value() != "abcd!" {
		t.Fatal(e.Value())
	}
	e.Undo()
	if e.Value() != "abcd" {
		t.Fatal("lost history")
	}
}
