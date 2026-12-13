package main

import (
	"fmt"
	"github.com/charmbracelet/lipgloss"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
)

func TestSanitizeTitle(t *testing.T) {
	cases := []struct {
		input    string
		expected string
	}{
		{"Meeting Notes", "Meeting-Notes"},
		{"  Hello   World  ", "Hello-World"},
		{"Café München 2026", "Café-München-2026"},
		{"日本語のノート", "日本語のノート"},
		{"# Special (Draft) / V2", "Special-Draft-V2"},
		{"", "Untitled"},
		{"   ---   ", "Untitled"},
		{"note_with_underscores", "note_with_underscores"},
	}

	for _, c := range cases {
		got := sanitizeTitle(c.input)
		if got != c.expected {
			t.Errorf("sanitizeTitle(%q) = %q; expected %q", c.input, got, c.expected)
		}
	}
}

func TestPerformGlobalSearch(t *testing.T) {
	root := &note{title: "All Notes", path: "/notes", isDir: true}
	folder := &note{title: "Work", path: "/notes/Work", isDir: true, parent: root}
	root.children = append(root.children, folder)

	note1 := &note{
		title:   "Project Plan",
		content: "# Project Plan\nDeploy Kubernetes cluster on Monday.\nReview logs.",
		path:    "/notes/Work/project-plan.txt",
		isDir:   false,
		parent:  folder,
	}
	note2 := &note{
		title:   "Grocery List",
		content: "Buy apples and milk.",
		path:    "/notes/grocery-list.txt",
		isDir:   false,
		parent:  root,
	}
	folder.children = append(folder.children, note1)
	root.children = append(root.children, note2)

	m := model{
		currentNode: root,
	}

	m.performGlobalSearch("Kubernetes")
	if len(m.searchResults) != 1 {
		t.Fatalf("expected 1 search result, got %d", len(m.searchResults))
	}
	if m.searchResults[0].note.title != "Project Plan" {
		t.Fatalf("expected result in Project Plan, got %q", m.searchResults[0].note.title)
	}
	if m.searchResults[0].lineNum != 2 {
		t.Fatalf("expected match on line 2, got line %d", m.searchResults[0].lineNum)
	}

	// Search for title match
	m.performGlobalSearch("Grocery")
	if len(m.searchResults) == 0 {
		t.Fatalf("expected at least 1 result for 'Grocery', got 0")
	}
}

func TestUpdateDescendantPaths(t *testing.T) {
	root := &note{path: "/notes/OldFolder", isDir: true}
	childFile := &note{path: "/notes/OldFolder/file1.txt", isDir: false}
	childSubdir := &note{path: "/notes/OldFolder/Sub", isDir: true}
	subChildFile := &note{path: "/notes/OldFolder/Sub/file2.txt", isDir: false}

	root.children = []*note{childFile, childSubdir}
	childSubdir.children = []*note{subChildFile}

	updateDescendantPaths(root, "/notes/OldFolder", "/notes/NewFolder")

	if childFile.path != "/notes/NewFolder/file1.txt" {
		t.Errorf("childFile.path = %q; expected /notes/NewFolder/file1.txt", childFile.path)
	}
	if childSubdir.path != "/notes/NewFolder/Sub" {
		t.Errorf("childSubdir.path = %q; expected /notes/NewFolder/Sub", childSubdir.path)
	}
	if subChildFile.path != "/notes/NewFolder/Sub/file2.txt" {
		t.Errorf("subChildFile.path = %q; expected /notes/NewFolder/Sub/file2.txt", subChildFile.path)
	}
}

func TestFindNoteByPath(t *testing.T) {
	root := &note{title: "All Notes", path: "/notes", isDir: true}
	sub := &note{title: "Work", path: "/notes/Work", isDir: true, parent: root}
	leaf := &note{title: "Plan", path: "/notes/Work/plan.txt", isDir: false, parent: sub}
	sub.children = append(sub.children, leaf)
	root.children = append(root.children, sub)

	found := findNoteByPath(root, "/notes/Work/plan.txt")
	if found == nil {
		t.Fatalf("expected to find note at /notes/Work/plan.txt")
	}
	if found.title != "Plan" {
		t.Fatalf("expected note title 'Plan', got %q", found.title)
	}

	notFound := findNoteByPath(root, "/nonexistent")
	if notFound != nil {
		t.Fatalf("expected nil for nonexistent path")
	}
}

func TestLastEditedStatePersists(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	want := filepath.Join("notes", "Work", "plan.txt")

	if err := saveState(appState{LastEditedPath: want}); err != nil {
		t.Fatalf("saveState() error = %v", err)
	}
	if got := loadState().LastEditedPath; got != want {
		t.Fatalf("loadState().LastEditedPath = %q; expected %q", got, want)
	}
}

func TestOpenLastEditedFromNavigation(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := &note{title: "All Notes", path: "/notes", isDir: true}
	folder := &note{title: "Work", path: "/notes/Work", isDir: true, parent: root}
	last := &note{
		title:   "Plan",
		content: "A persistent plan",
		path:    "/notes/Work/plan.txt",
		parent:  folder,
	}
	folder.children = []*note{last}
	root.children = []*note{folder}

	m := model{
		mode:            navigationView,
		currentNode:     root,
		editor:          NewEditor(),
		cursorPositions: map[string]int{last.path: 5},
		lastEditedPath:  last.path,
	}
	updated, cmd := m.updateNavigationView(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'l'}})
	got := updated.(*model)

	if got.mode != editingView {
		t.Fatalf("mode = %v; expected editingView", got.mode)
	}
	if got.currentNotePath != last.path {
		t.Fatalf("currentNotePath = %q; expected %q", got.currentNotePath, last.path)
	}
	if got.currentNode != folder || got.cursor != 0 {
		t.Fatalf("last note was not selected in its parent folder")
	}
	if got.editor.Value() != last.content || got.editor.GetCursor() != 5 {
		t.Fatalf("editor did not restore last note content and cursor")
	}
	if cmd == nil {
		t.Fatal("expected editor pulse command when opening the last note")
	}
}

func TestLayoutFitsTerminalAndMouseRows(t *testing.T) {
	applyColorConfig()
	for _, width := range []int{20, 40, 66, 80, 91, 100, 120} {
		for _, picker := range []bool{false, true} {
			t.Run(fmt.Sprintf("width%d/picker%t", width, picker), func(t *testing.T) {
				m := model{mode: editingView, editor: NewEditor(), showTagPicker: picker,
					tagPickerFiltered: []string{"a-very-long-tag-name", "work"}}
				m.editor.SetValue(strings.Repeat("row text\n", 40))
				m.editor.Focus()
				m.editor.insertRune('x')
				m.Update(tea.WindowSizeMsg{Width: width, Height: 24})
				view := m.View()
				if got := lipgloss.Height(view); got != 24 {
					t.Fatalf("view height = %d, want 24", got)
				}
				if got := lipgloss.Width(view); got > width {
					t.Fatalf("view width = %d, want <= %d", got, width)
				}
				if lipgloss.Height(m.titleView()) != 1 {
					t.Fatal("title wrapped")
				}
				lines := strings.Split(view, "\n")
				for y := 1; y <= m.contentHeight(); y++ {
					row, col := m.editor.mouseToPosition(2, y)
					if row != m.editor.viewportRow+y-1 || col != 2 {
						t.Fatalf("mouse row %d maps to (%d,%d)", y, row, col)
					}
					if !strings.Contains(lines[y], "row text") {
						t.Fatalf("editor row %d not at mouse coordinate", y)
					}
				}
			})
		}
	}
}

func TestLongNavigationViewFitsTerminal(t *testing.T) {
	applyColorConfig()
	root := &note{title: "All Notes"}
	folder := &note{title: strings.Repeat("Long folder ", 20), parent: root}
	for i := 0; i < 100; i++ {
		folder.children = append(folder.children, &note{title: strings.Repeat("Long note ", 20)})
	}
	m := model{mode: navigationView, currentNode: folder, editor: NewEditor()}
	m.Update(tea.WindowSizeMsg{Width: 40, Height: 24})
	if view := m.View(); lipgloss.Height(view) != 24 || lipgloss.Width(view) > 40 {
		t.Fatalf("view size = %dx%d", lipgloss.Width(view), lipgloss.Height(view))
	}
}
