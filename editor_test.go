package main

import (
	"testing"
)

func TestEditorInsertAndValue(t *testing.T) {
	ed := NewEditor()
	ed.SetValue("Hello World")
	if ed.Value() != "Hello World" {
		t.Fatalf("expected 'Hello World', got %q", ed.Value())
	}

	ed.SetCursor(5)
	ed.insertRune(',')
	if ed.Value() != "Hello, World" {
		t.Fatalf("expected 'Hello, World', got %q", ed.Value())
	}
}

func TestEditorUndoRedo(t *testing.T) {
	ed := NewEditor()
	ed.SetValue("Initial")

	ed.SetCursor(7)
	ed.insertRune(' ')
	ed.insertRune('1')

	if ed.Value() != "Initial 1" {
		t.Fatalf("expected 'Initial 1', got %q", ed.Value())
	}

	ed.Undo() // undo '1'
	if ed.Value() != "Initial " {
		t.Fatalf("expected 'Initial ', got %q", ed.Value())
	}

	ed.Undo() // undo ' '
	if ed.Value() != "Initial" {
		t.Fatalf("expected 'Initial', got %q", ed.Value())
	}

	ed.Redo() // redo ' '
	if ed.Value() != "Initial " {
		t.Fatalf("expected 'Initial ', got %q", ed.Value())
	}

	ed.Redo() // redo '1'
	if ed.Value() != "Initial 1" {
		t.Fatalf("expected 'Initial 1', got %q", ed.Value())
	}
}

func TestEditorSearch(t *testing.T) {
	ed := NewEditor()
	ed.SetValue("The quick brown fox jumps over the lazy dog.\nFoxes are clever animals.")

	ed.searching = true
	ed.searchQuery = "fox"
	ed.recalculateSearchMatches()

	if ed.SearchMatchesCount() != 2 {
		t.Fatalf("expected 2 matches for 'fox', got %d", ed.SearchMatchesCount())
	}

	// Match 1: row 0, col 16 ("fox")
	if ed.searchMatches[0][0] != 0 || ed.searchMatches[0][1] != 16 {
		t.Fatalf("unexpected match 0: %+v", ed.searchMatches[0])
	}
	// Match 2: row 1, col 0 ("Fox")
	if ed.searchMatches[1][0] != 1 || ed.searchMatches[1][1] != 0 {
		t.Fatalf("unexpected match 1: %+v", ed.searchMatches[1])
	}
}

func TestEditorLineAndCol(t *testing.T) {
	ed := NewEditor()
	ed.SetValue("Line 1\nLine 2\nLine 3")

	ed.SetCursor(0)
	ln, col := ed.CursorPosition()
	if ln != 1 || col != 1 {
		t.Fatalf("expected (1, 1), got (%d, %d)", ln, col)
	}

	// Cursor at 'L' of Line 2 (index 7: "Line 1\n" is 7 chars)
	ed.SetCursor(7)
	ln, col = ed.CursorPosition()
	if ln != 2 || col != 1 {
		t.Fatalf("expected (2, 1), got (%d, %d)", ln, col)
	}
}
