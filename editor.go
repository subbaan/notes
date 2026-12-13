package main

import (
	"fmt"
	"iter"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/mattn/go-runewidth"
)

type editorSnapshot struct {
	lines      [][]rune
	cursorRow  int
	cursorCol  int
	desiredCol int
}

func copyLines(src [][]rune) [][]rune {
	dst := make([][]rune, len(src))
	for i, l := range src {
		dst[i] = make([]rune, len(l))
		copy(dst[i], l)
	}
	return dst
}

func runeWidth(r rune) int {
	if r == '\t' {
		return 4
	} // Lip Gloss default tab width
	if r >= ' ' && r < 127 {
		return 1
	}
	return max(0, runewidth.RuneWidth(r))
}

// Use the same rune boundaries for rendering, vertical movement and mouse hits.
func wrappedRows(line []rune, width int) iter.Seq2[int, int] {
	return func(yield func(int, int) bool) {
		start, cells := 0, 0
		for i, r := range line {
			w := runeWidth(r)
			if cells > 0 && cells+w > width {
				if !yield(start, i) {
					return
				}
				start, cells = i, 0
			}
			cells += w
		}
		yield(start, len(line))
	}
}

func visualPosition(line []rune, col, width int) (row, x int) {
	for start, end := range wrappedRows(line, width) {
		if col < end || end == len(line) {
			for _, r := range line[start:col] {
				x += runeWidth(r)
			}
			return row, x
		}
		row++
	}
	return row, 0
}

func columnAt(line []rune, row, x, width int) int {
	for start, end := range wrappedRows(line, width) {
		if row > 0 {
			row--
			continue
		}
		for i := start; i < end; i++ {
			x -= runeWidth(line[i])
			if x < 0 {
				return i
			}
		}
		if end < len(line) {
			return end - 1
		}
		return end
	}
	return len(line)
}

// Editor is a text editor with cursor position tracking, undo/redo, search, and mouse support.
type Editor struct {
	lines       [][]rune // Text buffer as lines of runes
	cursorRow   int      // Current cursor row (0-indexed)
	cursorCol   int      // Current cursor column (0-indexed)
	desiredCol  int      // Desired column for vertical movement (preserves column across lines)
	viewportRow int      // Top visible visual line for scrolling
	width       int      // Editor width
	height      int      // Editor height
	placeholder string   // Placeholder text when empty
	focused     bool     // Whether editor is focused
	killBuffer  string   // Killed text for yank (Ctrl+Y)
	showHelp    bool     // Whether to show help overlay
	dirty       bool     // Whether there are unsaved changes
	// Undo / Redo stacks
	undoStack []editorSnapshot
	redoStack []editorSnapshot
	// In-note search state
	searching      bool
	searchQuery    string
	searchMatches  [][3]int // [row, col, runeLen]
	searchMatchIdx int
	// Mouse selection state
	primary         string // local fallback for terminals without a PRIMARY helper
	dragID          dragTick
	dragPending     bool
	dragX, dragY    int
	selecting       bool // Left mouse button is held (actively dragging)
	hasSelection    bool // A selection exists (persists after mouse release)
	selectionAnchor int  // Character offset where selection started
	yOffset         int  // Editor's Y position in terminal (for mouse coord translation)
}

// NewEditor creates a new editor
func NewEditor() Editor {
	return Editor{
		lines:           [][]rune{{}}, // Start with one empty line
		cursorRow:       0,
		cursorCol:       0,
		desiredCol:      0,
		viewportRow:     0,
		width:           80,
		height:          24,
		focused:         false,
		selectionAnchor: -1,
	}
}

// SetWidth sets the editor width
func (e *Editor) SetWidth(w int) {
	e.width = w
}

// SetHeight sets the editor height
func (e *Editor) SetHeight(h int) {
	e.height = h
}

// SetYOffset sets the Y offset of the editor in the terminal
func (e *Editor) SetYOffset(y int) {
	e.yOffset = y
}

// SetPlaceholder sets the placeholder text
func (e *Editor) SetPlaceholder(p string) {
	e.placeholder = p
}

// Focus focuses the editor
func (e *Editor) Focus() {
	e.focused = true
}

// Blur removes focus from the editor
func (e *Editor) Blur() {
	e.focused = false
	e.clearSelection()
}

// Value returns the current text content
func (e *Editor) Value() string {
	var sb strings.Builder
	for i, line := range e.lines {
		sb.WriteString(string(line))
		if i < len(e.lines)-1 {
			sb.WriteRune('\n')
		}
	}
	return sb.String()
}

// SetValue sets the text content and resets cursor and undo history
func (e *Editor) SetValue(text string) {
	e.clearSelection()
	e.lines = [][]rune{}
	if text == "" {
		e.lines = [][]rune{{}}
		e.cursorRow = 0
		e.cursorCol = 0
		e.desiredCol = 0
		e.viewportRow = 0
		e.dirty = false
		e.undoStack = nil
		e.redoStack = nil
		e.searching = false
		e.searchQuery = ""
		e.searchMatches = nil
		return
	}

	lines := strings.Split(text, "\n")
	for _, line := range lines {
		e.lines = append(e.lines, []rune(line))
	}

	// Reset cursor to beginning
	e.cursorRow = 0
	e.cursorCol = 0
	e.desiredCol = 0
	e.viewportRow = 0
	e.dirty = false
	e.undoStack = nil
	e.redoStack = nil
	e.searching = false
	e.searchQuery = ""
	e.searchMatches = nil
}

// Dirty reports whether the editor has unsaved changes.
func (e *Editor) Dirty() bool {
	return e.dirty
}

// ClearDirty marks the editor as clean.
func (e *Editor) ClearDirty() {
	e.dirty = false
}

// MarkDirty marks the editor as having unsaved changes.
func (e *Editor) MarkDirty() {
	e.dirty = true
}

// Searching reports whether in-note search is active
func (e *Editor) Searching() bool {
	return e.searching
}

// SearchQuery returns the active search query
func (e *Editor) SearchQuery() string {
	return e.searchQuery
}

// SearchMatchesCount returns the count of search matches
func (e *Editor) SearchMatchesCount() int {
	return len(e.searchMatches)
}

// SearchMatchIndex returns the 1-based index of current match
func (e *Editor) SearchMatchIndex() int {
	if len(e.searchMatches) == 0 {
		return 0
	}
	return e.searchMatchIdx + 1
}

// CursorPosition returns the 1-based (line, col)
func (e *Editor) CursorPosition() (int, int) {
	return e.cursorRow + 1, e.cursorCol + 1
}

// SetCursor sets the cursor position by character index
func (e *Editor) SetCursor(pos int) {
	if pos < 0 {
		pos = 0
	}

	charCount := 0
	for row, line := range e.lines {
		lineLen := len(line)
		if charCount+lineLen >= pos {
			// Cursor is on this line
			e.cursorRow = row
			e.cursorCol = pos - charCount
			e.updateDesiredCol()
			e.ensureCursorVisible()
			return
		}
		charCount += lineLen + 1 // +1 for newline
	}

	// Position is beyond end, put cursor at end
	if len(e.lines) > 0 {
		e.cursorRow = len(e.lines) - 1
		e.cursorCol = len(e.lines[e.cursorRow])
		e.updateDesiredCol()
	}
	e.ensureCursorVisible()
}

// GetCursor returns the cursor position as character index
func (e *Editor) GetCursor() int {
	pos := 0
	for i := 0; i < e.cursorRow && i < len(e.lines); i++ {
		pos += len(e.lines[i]) + 1 // +1 for newline
	}
	pos += e.cursorCol
	return pos
}

func (e *Editor) saveSnapshot() {
	if len(e.undoStack) >= 100 {
		e.undoStack = e.undoStack[1:]
	}
	e.undoStack = append(e.undoStack, editorSnapshot{
		lines:      copyLines(e.lines),
		cursorRow:  e.cursorRow,
		cursorCol:  e.cursorCol,
		desiredCol: e.desiredCol,
	})
	e.redoStack = nil
}

// Undo restores the previous editor state
func (e *Editor) Undo() {
	if len(e.undoStack) == 0 {
		return
	}
	e.redoStack = append(e.redoStack, editorSnapshot{
		lines:      copyLines(e.lines),
		cursorRow:  e.cursorRow,
		cursorCol:  e.cursorCol,
		desiredCol: e.desiredCol,
	})
	snap := e.undoStack[len(e.undoStack)-1]
	e.undoStack = e.undoStack[:len(e.undoStack)-1]
	e.lines = snap.lines
	e.cursorRow = snap.cursorRow
	e.cursorCol = snap.cursorCol
	e.desiredCol = snap.desiredCol
	e.clampCursor()
	e.ensureCursorVisible()
	e.dirty = true
}

// Redo reapplies the next undone editor state
func (e *Editor) Redo() {
	if len(e.redoStack) == 0 {
		return
	}
	e.undoStack = append(e.undoStack, editorSnapshot{
		lines:      copyLines(e.lines),
		cursorRow:  e.cursorRow,
		cursorCol:  e.cursorCol,
		desiredCol: e.desiredCol,
	})
	snap := e.redoStack[len(e.redoStack)-1]
	e.redoStack = e.redoStack[:len(e.redoStack)-1]
	e.lines = snap.lines
	e.cursorRow = snap.cursorRow
	e.cursorCol = snap.cursorCol
	e.desiredCol = snap.desiredCol
	e.clampCursor()
	e.ensureCursorVisible()
	e.dirty = true
}

// recalculateSearchMatches finds all occurrences of searchQuery
func (e *Editor) recalculateSearchMatches() {
	e.searchMatches = nil
	if e.searchQuery == "" {
		return
	}
	queryLower := strings.ToLower(e.searchQuery)
	queryRunes := []rune(queryLower)
	queryLen := len(queryRunes)

	for r, line := range e.lines {
		lineStr := strings.ToLower(string(line))
		lineRunes := []rune(lineStr)
		for c := 0; c <= len(lineRunes)-queryLen; c++ {
			if string(lineRunes[c:c+queryLen]) == queryLower {
				e.searchMatches = append(e.searchMatches, [3]int{r, c, queryLen})
			}
		}
	}

	if len(e.searchMatches) > 0 {
		e.searchMatchIdx = 0
		// Pick match closest to or after current cursor
		for i, m := range e.searchMatches {
			if m[0] > e.cursorRow || (m[0] == e.cursorRow && m[1] >= e.cursorCol) {
				e.searchMatchIdx = i
				break
			}
		}
		e.cursorRow = e.searchMatches[e.searchMatchIdx][0]
		e.cursorCol = e.searchMatches[e.searchMatchIdx][1]
		e.updateDesiredCol()
		e.ensureCursorVisible()
	}
}

// countVisualLines calculates how many visual lines a logical line occupies
func (e *Editor) countVisualLines(line []rune, width int) int {
	if len(line) <= width/4 {
		return 1
	}
	n := 0
	for range wrappedRows(line, width) {
		n++
	}
	return n
}

// logicalToVisualRow converts a logical row and column to a global visual row.
func (e *Editor) logicalToVisualRow(logicalRow, col int) int {
	visual := 0
	for i := 0; i < logicalRow && i < len(e.lines); i++ {
		visual += e.countVisualLines(e.lines[i], e.width)
	}
	if col > 0 {
		row, _ := visualPosition(e.lines[logicalRow], col, e.width)
		visual += row
	}
	return visual
}

// visualRowToLogical converts a global visual row to a logical row and the
// visual line offset within that logical row.
func (e *Editor) visualRowToLogical(visualRow int) (logicalRow int, visualOffset int) {
	if visualRow <= 0 {
		return 0, 0
	}
	visual := 0
	for i, line := range e.lines {
		vl := e.countVisualLines(line, e.width)
		if visual+vl > visualRow {
			return i, visualRow - visual
		}
		visual += vl
	}
	// A row beyond the document maps to its end for clicks and page moves.
	return len(e.lines), 0
}

// totalVisualLines returns the total number of visual lines in the document.
func (e *Editor) totalVisualLines() int {
	total := 0
	for _, line := range e.lines {
		total += e.countVisualLines(line, e.width)
	}
	return total
}

// ensureCursorVisible adjusts viewport to keep cursor visible.
func (e *Editor) ensureCursorVisible() {
	cursorVisual := e.logicalToVisualRow(e.cursorRow, e.cursorCol)
	effHeight := e.textHeight()
	if cursorVisual >= e.viewportRow+effHeight {
		e.viewportRow = cursorVisual - effHeight + 1
	}
	if cursorVisual < e.viewportRow {
		e.viewportRow = cursorVisual
	}
}

// clampCursor ensures cursor is within valid bounds
func (e *Editor) clampCursor() {
	if e.cursorRow >= len(e.lines) {
		e.cursorRow = len(e.lines) - 1
	}
	if e.cursorRow < 0 {
		e.cursorRow = 0
	}

	if e.cursorRow < len(e.lines) {
		lineLen := len(e.lines[e.cursorRow])
		if e.cursorCol > lineLen {
			e.cursorCol = lineLen
		}
	}
	if e.cursorCol < 0 {
		e.cursorCol = 0
	}
}

// updateDesiredCol updates the desired column based on current cursor position
func (e *Editor) updateDesiredCol() {
	_, e.desiredCol = visualPosition(e.lines[e.cursorRow], e.cursorCol, e.width)
}

// clearSelection clears any active selection
func (e *Editor) clearSelection() {
	e.hasSelection = false
	e.stopDrag()
	e.selectionAnchor = -1
}

// replaceSelection also handles insertion at a collapsed selection. Save one
// snapshot for the whole edit, including multiline terminal pastes.
func (e *Editor) replaceSelection(text string) {
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	start := e.GetCursor()
	end := start
	if e.hasSelection {
		start = min(e.selectionAnchor, end)
		end = max(e.selectionAnchor, end)
	}
	e.saveSnapshot()
	original := []rune(e.Value())
	parts := strings.Split(string(original[:start])+text+string(original[end:]), "\n")
	e.lines = make([][]rune, len(parts))
	for i, part := range parts {
		e.lines[i] = []rune(part)
	}
	e.clearSelection()
	e.SetCursor(start + len([]rune(text)))
	e.dirty = true
}

// mouseToPosition converts terminal mouse coordinates to editor (row, col)
func (e *Editor) mouseToPosition(mouseX, mouseY int) (int, int) {
	editorY := max(0, min(mouseY-e.yOffset, e.textHeight()-1))
	visual := e.viewportRow + editorY
	row, offset := e.visualRowToLogical(visual)
	if row == len(e.lines) {
		last := row - 1
		return last, len(e.lines[last])
	}
	return row, columnAt(e.lines[row], offset, max(0, mouseX), e.width)
}

// getSelectedText returns the text within the current selection
func (e *Editor) getSelectedText() string {
	if !e.hasSelection || e.selectionAnchor < 0 {
		return ""
	}
	cursorOff := e.GetCursor()
	startOff := e.selectionAnchor
	endOff := cursorOff
	if startOff > endOff {
		startOff, endOff = endOff, startOff
	}

	text := []rune(e.Value())
	if startOff > len(text) {
		startOff = len(text)
	}
	if endOff > len(text) {
		endOff = len(text)
	}
	return string(text[startOff:endOff])
}

// selectionRange returns the ordered selection range as (startRow, startCol, endRow, endCol).
func (e *Editor) selectionRange() (int, int, int, int) {
	if !e.hasSelection || e.selectionAnchor < 0 {
		return -1, -1, -1, -1
	}

	cursorOff := e.GetCursor()
	startOff := e.selectionAnchor
	endOff := cursorOff
	if startOff > endOff {
		startOff, endOff = endOff, startOff
	}

	sRow, sCol := 0, 0
	off := 0
	for i, line := range e.lines {
		if off+len(line) >= startOff {
			sRow = i
			sCol = startOff - off
			break
		}
		off += len(line) + 1
	}

	eRow, eCol := 0, 0
	off = 0
	for i, line := range e.lines {
		if off+len(line) >= endOff {
			eRow = i
			eCol = endOff - off
			break
		}
		off += len(line) + 1
	}

	return sRow, sCol, eRow, eCol
}

// insertRune inserts a rune at the cursor position
func (e *Editor) insertRune(r rune) {
	e.saveSnapshot()
	if e.cursorRow >= len(e.lines) {
		e.lines = append(e.lines, []rune{})
		e.cursorRow = len(e.lines) - 1
	}

	line := e.lines[e.cursorRow]
	line = append(line[:e.cursorCol], append([]rune{r}, line[e.cursorCol:]...)...)
	e.lines[e.cursorRow] = line
	e.cursorCol++
	e.updateDesiredCol()
	e.ensureCursorVisible()
	e.dirty = true
}

// insertNewline inserts a newline at cursor position
func (e *Editor) insertNewline() {
	e.saveSnapshot()
	if e.cursorRow >= len(e.lines) {
		e.lines = append(e.lines, []rune{})
		e.cursorRow = len(e.lines) - 1
	}

	currentLine := e.lines[e.cursorRow]
	beforeCursor := make([]rune, len(currentLine[:e.cursorCol]))
	copy(beforeCursor, currentLine[:e.cursorCol])
	afterCursor := make([]rune, len(currentLine[e.cursorCol:]))
	copy(afterCursor, currentLine[e.cursorCol:])

	e.lines[e.cursorRow] = beforeCursor
	e.lines = append(e.lines[:e.cursorRow+1], append([][]rune{afterCursor}, e.lines[e.cursorRow+1:]...)...)

	e.cursorRow++
	e.cursorCol = 0
	e.desiredCol = 0
	e.ensureCursorVisible()
	e.dirty = true
}

// deleteCharBackward deletes character before cursor (backspace)
func (e *Editor) deleteCharBackward() {
	if e.cursorRow >= len(e.lines) {
		return
	}

	changed := false
	if e.cursorCol > 0 {
		e.saveSnapshot()
		line := e.lines[e.cursorRow]
		line = append(line[:e.cursorCol-1], line[e.cursorCol:]...)
		e.lines[e.cursorRow] = line
		e.cursorCol--
		changed = true
	} else if e.cursorRow > 0 {
		e.saveSnapshot()
		prevLine := e.lines[e.cursorRow-1]
		currentLine := e.lines[e.cursorRow]
		e.cursorCol = len(prevLine)
		e.lines[e.cursorRow-1] = append(prevLine, currentLine...)
		e.lines = append(e.lines[:e.cursorRow], e.lines[e.cursorRow+1:]...)
		e.cursorRow--
		e.ensureCursorVisible()
		changed = true
	}
	e.updateDesiredCol()
	if changed {
		e.dirty = true
	}
}

// deleteCharForward deletes character at cursor (delete key)
func (e *Editor) deleteCharForward() {
	if e.cursorRow >= len(e.lines) {
		return
	}

	line := e.lines[e.cursorRow]
	changed := false

	if e.cursorCol < len(line) {
		e.saveSnapshot()
		line = append(line[:e.cursorCol], line[e.cursorCol+1:]...)
		e.lines[e.cursorRow] = line
		changed = true
	} else if e.cursorRow < len(e.lines)-1 {
		e.saveSnapshot()
		nextLine := e.lines[e.cursorRow+1]
		e.lines[e.cursorRow] = append(line, nextLine...)
		e.lines = append(e.lines[:e.cursorRow+1], e.lines[e.cursorRow+2:]...)
		changed = true
	}
	e.updateDesiredCol()
	if changed {
		e.dirty = true
	}
}

func (e *Editor) moveVertical(delta int) {
	target := e.logicalToVisualRow(e.cursorRow, e.cursorCol) + delta
	row, offset := e.visualRowToLogical(target)
	switch {
	case target < 0:
		e.cursorRow, e.cursorCol = 0, 0
	case row == len(e.lines):
		e.cursorRow = len(e.lines) - 1
		e.cursorCol = len(e.lines[e.cursorRow])
	default:
		e.cursorRow = row
		e.cursorCol = columnAt(e.lines[row], offset, e.desiredCol, e.width)
	}
	e.ensureCursorVisible()
}

func (e *Editor) moveUp()   { e.moveVertical(-1) }
func (e *Editor) moveDown() { e.moveVertical(1) }

// moveLeft moves cursor left one character
func (e *Editor) moveLeft() {
	if e.cursorCol > 0 {
		e.cursorCol--
	} else if e.cursorRow > 0 {
		e.cursorRow--
		e.cursorCol = len(e.lines[e.cursorRow])
	}
	e.updateDesiredCol()
	e.ensureCursorVisible()
}

// moveRight moves cursor right one character
func (e *Editor) moveRight() {
	if e.cursorRow >= len(e.lines) {
		return
	}

	line := e.lines[e.cursorRow]
	if e.cursorCol < len(line) {
		e.cursorCol++
	} else if e.cursorRow < len(e.lines)-1 {
		e.cursorRow++
		e.cursorCol = 0
	}
	e.updateDesiredCol()
	e.ensureCursorVisible()
}

// moveToLineStart moves cursor to start of current line
func (e *Editor) moveToLineStart() {
	e.cursorCol = 0
	e.desiredCol = 0
	e.ensureCursorVisible()
}

// moveToLineEnd moves cursor to end of current line
func (e *Editor) moveToLineEnd() {
	if e.cursorRow < len(e.lines) {
		e.cursorCol = len(e.lines[e.cursorRow])
	}
	e.updateDesiredCol()
	e.ensureCursorVisible()
}

// isWordChar returns true if rune is part of a word
func isWordChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
}

// deleteToLineStart deletes from cursor to start of line (Ctrl+U)
func (e *Editor) deleteToLineStart() {
	if e.cursorRow >= len(e.lines) {
		return
	}
	e.saveSnapshot()
	if e.cursorCol > 0 {
		deleted := string(e.lines[e.cursorRow][:e.cursorCol])
		e.killBuffer = deleted
		e.lines[e.cursorRow] = e.lines[e.cursorRow][e.cursorCol:]
		e.cursorCol = 0
		e.dirty = true
	} else if e.cursorRow > 0 {
		e.killBuffer = "\n"
		prevLine := e.lines[e.cursorRow-1]
		currentLine := e.lines[e.cursorRow]
		e.cursorCol = len(prevLine)
		e.lines[e.cursorRow-1] = append(prevLine, currentLine...)
		e.lines = append(e.lines[:e.cursorRow], e.lines[e.cursorRow+1:]...)
		e.cursorRow--
		e.dirty = true
	}
	e.desiredCol = 0
	e.ensureCursorVisible()
}

// deleteToLineEnd deletes from cursor to end of line (Ctrl+K)
func (e *Editor) deleteToLineEnd() {
	if e.cursorRow >= len(e.lines) {
		return
	}
	line := e.lines[e.cursorRow]
	e.saveSnapshot()
	if e.cursorCol < len(line) {
		deleted := string(line[e.cursorCol:])
		e.killBuffer = deleted
		e.lines[e.cursorRow] = line[:e.cursorCol]
		e.dirty = true
	} else if e.cursorRow < len(e.lines)-1 {
		e.killBuffer = "\n"
		nextLine := e.lines[e.cursorRow+1]
		e.lines[e.cursorRow] = append(line, nextLine...)
		e.lines = append(e.lines[:e.cursorRow+1], e.lines[e.cursorRow+2:]...)
		e.dirty = true
	}
	e.updateDesiredCol()
}

// deleteWordBackward deletes the word before the cursor (Ctrl+W, Alt+Backspace)
func (e *Editor) deleteWordBackward() {
	if e.cursorRow >= len(e.lines) {
		return
	}

	line := e.lines[e.cursorRow]
	if e.cursorCol == 0 {
		e.deleteCharBackward()
		return
	}

	startCol := e.cursorCol
	for e.cursorCol > 0 && !isWordChar(line[e.cursorCol-1]) {
		e.cursorCol--
	}
	for e.cursorCol > 0 && isWordChar(line[e.cursorCol-1]) {
		e.cursorCol--
	}

	e.saveSnapshot()
	deleted := string(line[e.cursorCol:startCol])
	e.killBuffer = deleted
	e.lines[e.cursorRow] = append(line[:e.cursorCol], line[startCol:]...)
	e.updateDesiredCol()
	if deleted != "" {
		e.dirty = true
	}
	e.ensureCursorVisible()
}

// jumpWordForward moves cursor to start of next word (Ctrl+Right)
func (e *Editor) jumpWordForward() {
	if e.cursorRow >= len(e.lines) {
		return
	}

	line := e.lines[e.cursorRow]
	for e.cursorCol < len(line) && isWordChar(line[e.cursorCol]) {
		e.cursorCol++
	}
	for e.cursorCol < len(line) && !isWordChar(line[e.cursorCol]) {
		e.cursorCol++
	}

	if e.cursorCol >= len(line) && e.cursorRow < len(e.lines)-1 {
		e.cursorRow++
		e.cursorCol = 0
	}
	e.updateDesiredCol()
	e.ensureCursorVisible()
}

// jumpWordBackward moves cursor to start of previous word (Ctrl+Left)
func (e *Editor) jumpWordBackward() {
	if e.cursorRow >= len(e.lines) {
		return
	}

	line := e.lines[e.cursorRow]
	if e.cursorCol == 0 {
		if e.cursorRow > 0 {
			e.cursorRow--
			e.cursorCol = len(e.lines[e.cursorRow])
		}
		e.updateDesiredCol()
		e.ensureCursorVisible()
		return
	}

	e.cursorCol--
	for e.cursorCol > 0 && !isWordChar(line[e.cursorCol]) {
		e.cursorCol--
	}
	for e.cursorCol > 0 && isWordChar(line[e.cursorCol-1]) {
		e.cursorCol--
	}
	e.updateDesiredCol()
	e.ensureCursorVisible()
}

// yankText inserts the killed text at cursor (Ctrl+Y)
func (e *Editor) yankText() {
	if e.killBuffer != "" {
		e.replaceSelection(e.killBuffer)
	}
}

func (e *Editor) pageUp() {
	e.scrollUp(e.textHeight())
	e.moveVertical(-e.textHeight())
}

func (e *Editor) pageDown() {
	e.scrollDown(e.textHeight())
	e.moveVertical(e.textHeight())
}

// moveToTop moves cursor to the very beginning of the document
func (e *Editor) moveToTop() {
	e.cursorRow = 0
	e.cursorCol = 0
	e.desiredCol = 0
	e.ensureCursorVisible()
}

// moveToBottom moves cursor to the very end of the document
func (e *Editor) moveToBottom() {
	if len(e.lines) > 0 {
		e.cursorRow = len(e.lines) - 1
		e.cursorCol = len(e.lines[e.cursorRow])
	}
	e.updateDesiredCol()
	e.ensureCursorVisible()
}

// scrollUp scrolls the viewport up by n visual lines
func (e *Editor) scrollUp(n int) {
	e.viewportRow -= n
	if e.viewportRow < 0 {
		e.viewportRow = 0
	}
}

// scrollDown scrolls the viewport down by n visual lines
func (e *Editor) scrollDown(n int) {
	e.viewportRow += n
	maxVisual := e.totalVisualLines() - e.textHeight()
	if maxVisual < 0 {
		maxVisual = 0
	}
	if e.viewportRow > maxVisual {
		e.viewportRow = maxVisual
	}
}

// Update handles keyboard and mouse input
func (e *Editor) Update(msg tea.Msg) tea.Cmd {
	if !e.focused {
		return nil
	}

	switch msg := msg.(type) {
	case dragTick:
		return e.autoScroll(msg)
	case tea.MouseMsg:
		return e.mouse(msg)
	case tea.KeyMsg:
		e.stopDrag()
		// If in-note search is active, handle search keystrokes
		if e.searching {
			switch msg.String() {
			case "esc":
				e.searching = false
				e.searchQuery = ""
				e.searchMatches = nil
				return nil
			case "enter", "down", "ctrl+n":
				if len(e.searchMatches) > 0 {
					e.searchMatchIdx = (e.searchMatchIdx + 1) % len(e.searchMatches)
					e.cursorRow = e.searchMatches[e.searchMatchIdx][0]
					e.cursorCol = e.searchMatches[e.searchMatchIdx][1]
					e.updateDesiredCol()
					e.ensureCursorVisible()
				}
				return nil
			case "up", "ctrl+p":
				if len(e.searchMatches) > 0 {
					e.searchMatchIdx = (e.searchMatchIdx - 1 + len(e.searchMatches)) % len(e.searchMatches)
					e.cursorRow = e.searchMatches[e.searchMatchIdx][0]
					e.cursorCol = e.searchMatches[e.searchMatchIdx][1]
					e.updateDesiredCol()
					e.ensureCursorVisible()
				}
				return nil
			case "backspace":
				if len(e.searchQuery) > 0 {
					runes := []rune(e.searchQuery)
					e.searchQuery = string(runes[:len(runes)-1])
					e.recalculateSearchMatches()
				}
				return nil
			default:
				if len(msg.Runes) > 0 {
					for _, r := range msg.Runes {
						if r != '\n' && r != '\r' {
							e.searchQuery += string(r)
						}
					}
					e.recalculateSearchMatches()
					return nil
				}
			}
		}

		if !e.showHelp && msg.Paste && len(msg.Runes) > 0 {
			e.replaceSelection(string(msg.Runes))
			return nil
		}
		if e.hasSelection {
			switch {
			case msg.Type == tea.KeyDelete || msg.Type == tea.KeyBackspace:
				e.replaceSelection("")
				return nil
			case msg.Type == tea.KeyEnter:
				e.replaceSelection("\n")
				return nil
			case msg.Type == tea.KeySpace:
				e.replaceSelection(" ")
				return nil
			case msg.Type == tea.KeyRunes:
				e.replaceSelection(string(msg.Runes))
				return nil
			default:
				e.clearSelection()
			}
		}

		// Check for help toggle first
		if msg.String() == "ctrl+h" {
			e.showHelp = !e.showHelp
			return nil
		}

		// If help is showing, close on any key
		if e.showHelp {
			e.showHelp = false
			return nil
		}

		switch msg.String() {
		case "ctrl+f":
			e.searching = true
			e.ensureCursorVisible()
			e.searchQuery = ""
			e.searchMatches = nil
			e.searchMatchIdx = 0
			return nil
		case "ctrl+z":
			e.Undo()
			return nil
		case "ctrl+r":
			e.Redo()
			return nil
		case "enter":
			e.insertNewline()
		case "backspace":
			e.deleteCharBackward()
		case "delete":
			e.deleteCharForward()
		case "up":
			e.moveUp()
		case "down":
			e.moveDown()
		case "left":
			e.moveLeft()
		case "right":
			e.moveRight()
		case "home", "ctrl+a":
			e.moveToLineStart()
		case "end", "ctrl+e":
			e.moveToLineEnd()
		case "ctrl+u":
			e.deleteToLineStart()
		case "ctrl+k":
			e.deleteToLineEnd()
		case "ctrl+w", "alt+backspace":
			e.deleteWordBackward()
		case "ctrl+y":
			e.yankText()
		case "ctrl+left":
			e.jumpWordBackward()
		case "ctrl+right":
			e.jumpWordForward()
		case "pgup":
			e.pageUp()
		case "pgdown":
			e.pageDown()
		case "ctrl+home":
			e.moveToTop()
		case "ctrl+end":
			e.moveToBottom()
		default:
			if len(msg.Runes) > 0 {
				for _, r := range msg.Runes {
					if r == '\n' || r == '\r' {
						e.insertNewline()
					} else {
						e.insertRune(r)
					}
				}
			}
		}
	}

	return nil
}

// View renders the editor
func (e *Editor) View() string {
	if e.showHelp {
		return e.renderHelp()
	}

	if len(e.lines) == 0 {
		if e.placeholder != "" {
			return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render(e.placeholder)
		}
		return ""
	}

	var sb strings.Builder
	reverseStyle := lipgloss.NewStyle().Reverse(true)
	selStyle := lipgloss.NewStyle().Background(lipgloss.Color("69")).Foreground(lipgloss.Color("255"))
	searchMatchStyle := lipgloss.NewStyle().Background(lipgloss.Color("220")).Foreground(lipgloss.Color("0"))
	curSearchMatchStyle := lipgloss.NewStyle().Background(lipgloss.Color("208")).Foreground(lipgloss.Color("0")).Bold(true)

	selStartRow, selStartCol, selEndRow, selEndCol := e.selectionRange()

	startLogical, startVisualOffset := e.visualRowToLogical(e.viewportRow)
	visualLinesRendered := 0

	availHeight := e.textHeight()

	for row := startLogical; row < len(e.lines) && visualLinesRendered < availHeight; row++ {
		line := e.lines[row]
		for startCol, endCol := range wrappedRows(line, e.width) {
			if row == startLogical && startVisualOffset > 0 {
				startVisualOffset--
				continue
			}
			if visualLinesRendered >= availHeight {
				break
			}
			if visualLinesRendered > 0 {
				sb.WriteRune('\n')
			}

			segment := line[startCol:endCol]

			segSelStart, segSelEnd := -1, -1
			if row >= selStartRow && row <= selEndRow {
				segSelStart, segSelEnd = 0, len(segment)
				if row == selStartRow {
					segSelStart = max(0, selStartCol-startCol)
				}
				if row == selEndRow {
					segSelEnd = min(len(segment), selEndCol-startCol)
				}
			}

			cursorPos := -1
			if e.focused && row == e.cursorRow {
				localCol := e.cursorCol - startCol
				if localCol >= 0 && localCol < len(segment) {
					cursorPos = localCol
				}
			}

			var localMatches []localMatchInfo
			if e.searching && len(e.searchMatches) > 0 {
				for idx, m := range e.searchMatches {
					if m[0] == row {
						mStart := m[1] - startCol
						mEnd := m[1] + m[2] - startCol
						if mEnd > 0 && mStart < len(segment) {
							if mStart < 0 {
								mStart = 0
							}
							if mEnd > len(segment) {
								mEnd = len(segment)
							}
							localMatches = append(localMatches, localMatchInfo{
								start:     mStart,
								end:       mEnd,
								isCurrent: idx == e.searchMatchIdx,
							})
						}
					}
				}
			}

			atEnd := e.focused && row == e.cursorRow && e.cursorCol == len(line)
			full := false
			if endCol == len(line) && (atEnd || (row >= selStartRow && row < selEndRow)) {
				cells := 0
				for _, r := range segment {
					cells += runeWidth(r)
				}
				full = cells >= e.width
				if atEnd && full {
					cursorPos = len(segment) - 1
				}
			}
			e.renderSegmentWithSearch(&sb, segment, cursorPos, segSelStart, segSelEnd, localMatches, reverseStyle, selStyle, searchMatchStyle, curSearchMatchStyle)
			if endCol == len(line) && !full {
				if atEnd {
					sb.WriteString(reverseStyle.Render(" "))
				} else if row >= selStartRow && row < selEndRow {
					sb.WriteString(selStyle.Render(" "))
				}
			}
			visualLinesRendered++
		}
	}

	if len(e.lines) == 1 && len(e.lines[0]) == 0 && !e.focused && e.placeholder != "" {
		return lipgloss.NewStyle().Foreground(lipgloss.Color("240")).Render(e.placeholder)
	}

	// Render in-note search bar at bottom of editor if searching
	if e.searching && e.height > 1 {
		sb.WriteString(strings.Repeat("\n", availHeight-visualLinesRendered+1))
		searchBarStyle := lipgloss.NewStyle().
			Background(lipgloss.Color("236")).
			Foreground(lipgloss.Color("252")).
			Padding(0, 1)

		matchCountStr := "No matches"
		if len(e.searchMatches) > 0 {
			matchCountStr = fmt.Sprintf("[%d of %d matches]", e.searchMatchIdx+1, len(e.searchMatches))
		}
		searchText := fmt.Sprintf("Search: %s█ %s (Enter/↓: next | ↑: prev | Esc: close)", e.searchQuery, matchCountStr)
		w := e.width
		if w <= 0 {
			w = 80
		}
		sb.WriteString(renderBar(searchBarStyle, searchText, w))
	}

	return sb.String()
}

type localMatchInfo struct {
	start     int
	end       int
	isCurrent bool
}

func (e *Editor) renderSegmentWithSearch(sb *strings.Builder, segment []rune, cursorPos, selStart, selEnd int, matches []localMatchInfo, reverseStyle, selStyle, matchStyle, curMatchStyle lipgloss.Style) {
	if len(segment) == 0 {
		return
	}

	for i := 0; i < len(segment); {
		if i == cursorPos {
			sb.WriteString(reverseStyle.Render(string(segment[i : i+1])))
			i++
			continue
		}

		isSel := selStart >= 0 && i >= selStart && i < selEnd
		isCurMatch := false
		isAnyMatch := false
		for _, m := range matches {
			if i >= m.start && i < m.end {
				if m.isCurrent {
					isCurMatch = true
				} else {
					isAnyMatch = true
				}
				break
			}
		}

		runEnd := i + 1
		for runEnd < len(segment) && runEnd != cursorPos {
			nextSel := selStart >= 0 && runEnd >= selStart && runEnd < selEnd
			nextCurMatch := false
			nextAnyMatch := false
			for _, m := range matches {
				if runEnd >= m.start && runEnd < m.end {
					if m.isCurrent {
						nextCurMatch = true
					} else {
						nextAnyMatch = true
					}
					break
				}
			}
			if nextSel != isSel || nextCurMatch != isCurMatch || nextAnyMatch != isAnyMatch {
				break
			}
			runEnd++
		}

		text := strings.ReplaceAll(string(segment[i:runEnd]), "\t", "    ")
		if isCurMatch {
			sb.WriteString(curMatchStyle.Render(text))
		} else if isAnyMatch {
			sb.WriteString(matchStyle.Render(text))
		} else if isSel {
			sb.WriteString(selStyle.Render(text))
		} else {
			sb.WriteString(text)
		}
		i = runEnd
	}
}

// renderHelp renders the help overlay showing all keybindings
func (e *Editor) renderHelp() string {
	helpText := `
╔══════════════════════════════════════════════════════════════╗
║                    EDITOR KEYBINDINGS                        ║
╠══════════════════════════════════════════════════════════════╣
║                                                              ║
║  NAVIGATION                                                  ║
║    ↑↓←→              Move by character/line                 ║
║    Home / Ctrl+A     Start of current line                  ║
║    End  / Ctrl+E     End of current line                    ║
║    Ctrl+Home         Start of entire document               ║
║    Ctrl+End          End of entire document                 ║
║    Page Up/Down      Scroll by page                         ║
║    Ctrl+Left         Jump word backward                     ║
║    Ctrl+Right        Jump word forward                      ║
║                                                              ║
║  EDITING                                                     ║
║    Enter             New line                               ║
║    Backspace         Delete character backward              ║
║    Delete            Delete character forward               ║
║    Ctrl+Z            Undo last change                       ║
║    Ctrl+R            Redo last undone change                ║
║    Ctrl+U            Delete to line start                   ║
║    Ctrl+K            Delete to line end                     ║
║    Ctrl+W            Delete word backward                   ║
║    Alt+Backspace     Delete word backward                   ║
║    Ctrl+Y            Yank (paste) killed text               ║
║                                                              ║
║  SEARCH & EXTERNAL                                           ║
║    Ctrl+P            Quick switcher                         ║
║    Ctrl+F            Find / Search in current note          ║
║    Ctrl+O / Alt+E    Open in external editor                ║
║    #                 Tag picker (type at start/space)       ║
║    Ctrl+H            Toggle this help                       ║
║    Ctrl+Q            Discard changes & exit note            ║
║    Esc               Save and close note                    ║
║                                                              ║
║  MOUSE                                                       ║
║    Click             Place cursor                           ║
║    Drag              Select text, hold at edge to scroll    ║
║    Wheel+Drag        Scroll and extend selection            ║
║    Middle click      Paste PRIMARY                          ║
║                                                              ║
║  Press any key to close this help                           ║
╚══════════════════════════════════════════════════════════════╝
`

	helpStyle := lipgloss.NewStyle().
		Foreground(lipgloss.Color("15")).
		Background(lipgloss.Color("235")).
		Padding(1, 2)

	return helpStyle.Render(helpText)
}
