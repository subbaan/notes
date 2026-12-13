package main

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) listCursor() (*int, int) {
	switch m.mode {
	case navigationView, trashView:
		if m.currentNode != nil {
			return &m.cursor, len(m.currentNode.children)
		}
	case tagBrowserView:
		if len(m.filteredNotes) > 0 {
			return &m.cursor, len(m.filteredNotes)
		}
		return &m.cursor, len(m.allTags)
	case searchView:
		return &m.searchCursor, len(m.searchResults)
	}
	return nil, 0
}

// Reserve space for borders and headings, keeping at least one selectable row.
func (m model) listSize() (header, rows int) {
	h := m.contentHeight()
	if m.mode != navigationView && h >= 3 {
		h -= 2
	}
	switch m.mode {
	case navigationView:
		header = 4
	case tagBrowserView:
		header = 2
	case searchView:
		header = 7
	}
	if h <= header {
		header = 0
		if m.mode == searchView && h > 1 {
			header = 1
		}
	}
	return header, max(1, h-header)
}

func (m *model) syncList() {
	cursor, count := m.listCursor()
	if cursor == nil {
		return
	}
	*cursor = max(0, min(*cursor, count-1))
	_, rows := m.listSize()
	m.listTop = max(0, min(m.listTop, count-rows))
	m.listTop = max(*cursor-rows+1, min(*cursor, m.listTop))
}

func (m model) listLabel(i int) string {
	switch m.mode {
	case searchView:
		res := m.searchResults[i]
		path, err := filepath.Rel(notesPath, res.note.path)
		if err != nil {
			path = res.note.title
		}
		if res.isTitle {
			return fmt.Sprintf("[%s] (Title)", path)
		}
		return fmt.Sprintf("[%s : Ln %d] %s", path, res.lineNum, res.lineContent)
	case tagBrowserView:
		if len(m.filteredNotes) > 0 {
			return m.filteredNotes[i].title
		}
		return "#" + m.allTags[i]
	}
	n := m.currentNode.children[i]
	name := n.title
	if n.isDir {
		name = lipgloss.NewStyle().Bold(true).Render(name) + "/"
	}
	if n.favorite {
		name = favoriteStyle.Render("★") + " " + name
	}
	return name
}

func (m model) listView() string {
	cursor, count := m.listCursor()
	header, rows := m.listSize()
	height, width := m.contentHeight(), m.width
	bordered := m.mode != navigationView && height >= 3
	if bordered {
		height -= 2
		width = max(1, width-4)
	}
	var lines []string
	var empty string
	switch m.mode {
	case navigationView:
		title := m.currentNode.title
		if m.currentNode.parent == nil {
			title = "All Notes"
		}
		lines = []string{"", lipgloss.NewStyle().Bold(true).Render(title), strings.Repeat("─", min(width, lipgloss.Width(title))), ""}
		empty = "  No notes yet. Press 'n' to create one or 'F' for a new folder."
	case trashView:
		empty = "  Trash is empty."
	case tagBrowserView:
		title := "All Tags:"
		if len(m.filteredNotes) > 0 {
			title = "Notes with tag: #" + m.selectedTag
		}
		lines = []string{title, ""}
		empty = "  No tags found. Add tags to your notes using #tagname."
	case searchView:
		query := "Query: / " + m.searchInput + "█"
		lines = []string{query}
		if header == 7 {
			lines = []string{lipgloss.NewStyle().Bold(true).Render("Search Notes"), "", query, strings.Repeat("─", min(width, 60)), "", fmt.Sprintf("  Found %d match(es):", count), ""}
			if count == 0 {
				header = 5
			}
		}
		empty = "  Type to search across note titles and content."
		if m.searchInput != "" {
			empty = fmt.Sprintf("  No results found for %q.", m.searchInput)
		}
	}
	lines = lines[:header]
	if count == 0 {
		lines = append(lines, empty)
	}
	for i := m.listTop; i < min(count, m.listTop+rows); i++ {
		label := m.listLabel(i)
		if i == *cursor {
			lines = append(lines, "> "+selectedStyle.Render(label))
		} else {
			lines = append(lines, "  "+label)
		}
	}
	clean := strings.NewReplacer("\t", "    ", "\n", " ", "\r", " ")
	for i, line := range lines {
		line = clean.Replace(line)
		lines[i] = ansi.Truncate(line, width, "…")
	}
	body := strings.Join(lines, "\n")
	if bordered {
		body = borderStyle.Width(width).Height(height).Render(body)
	}
	return contentStyle.Width(m.width).Height(m.contentHeight()).Render(body)
}
