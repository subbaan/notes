package main

import (
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

func (m *model) persistHistory() {
	if err := saveState(appState{LastEditedPath: m.lastEditedPath, RecentPaths: m.recentPaths}); err != nil {
		log.Printf("Could not save note history: %v", err)
	}
}

func (m *model) recordRecent(path string) {
	paths := []string{path}
	for _, p := range m.recentPaths {
		if p != path {
			paths = append(paths, p)
		}
		if len(paths) == 20 {
			break
		}
	}
	m.recentPaths = paths
	m.persistHistory()
}

type switchItem struct {
	note        *note
	folder, key string
	rank        int
}

type quickSwitcher struct {
	query, warning string
	items, matches []switchItem
	cursor         int
}

func (m *model) canSwitch() bool {
	return (m.mode == navigationView && !m.showRenamePopup && !m.showFolderPopup) ||
		(m.mode == editingView && !m.showDiscardPopup && !m.showTagPicker && !m.editor.Searching() && !m.editor.showHelp)
}

func (m *model) startSwitcher() {
	root := m.currentNode
	for root.parent != nil {
		root = root.parent
	}
	s := &quickSwitcher{}
	ranks := map[string]int{}
	for i, p := range m.recentPaths {
		ranks[p] = i + 1
	}
	if len(ranks) == 0 && m.lastEditedPath != "" {
		ranks[m.lastEditedPath] = 1
	}
	var visit func(*note, string)
	visit = func(dir *note, folder string) {
		for _, n := range dir.children {
			if n.isDir {
				visit(n, folder+n.title+"/")
				continue
			}
			if m.mode == editingView && n.path == m.currentNotePath {
				continue
			}
			s.items = append(s.items, switchItem{n, folder, strings.ToLower(n.title + " " + folder), ranks[n.path]})
		}
	}
	visit(root, "")
	sort.SliceStable(s.items, func(i, j int) bool {
		a, b := s.items[i], s.items[j]
		if a.rank != b.rank {
			return a.rank != 0 && (b.rank == 0 || a.rank < b.rank)
		}
		return a.key < b.key
	})
	s.filter()
	m.switcher = s
}

func (s *quickSwitcher) filter() {
	s.cursor = 0
	s.matches = s.matches[:0]
	words := strings.Fields(strings.ToLower(s.query))
next:
	for _, item := range s.items {
		for _, word := range words {
			if !strings.Contains(item.key, word) {
				continue next
			}
		}
		s.matches = append(s.matches, item)
	}
}

func (m *model) chooseNote(index int) tea.Cmd {
	s := m.switcher
	if index < 0 || index >= len(s.matches) {
		return nil
	}
	if m.mode == editingView {
		if m.editor.Dirty() {
			if err := m.saveCurrentNote(); err != nil {
				s.warning = "Save failed. Esc to return to your draft."
				if os.IsExist(err) {
					s.warning = "Title taken. Esc to rename your draft."
				}
				return nil
			}
		} else {
			m.storePosition()
		}
	}
	m.switcher = nil
	return m.openNote(s.matches[index].note)
}

func (m *model) switchKey(msg tea.KeyMsg) tea.Cmd {
	s := m.switcher
	_, _, _, rows, _ := m.switchLayout()
	switch msg.String() {
	case "esc":
		m.switcher = nil
	case "enter":
		return m.chooseNote(s.cursor)
	case "up", "ctrl+p":
		s.cursor--
	case "down", "ctrl+n":
		s.cursor++
	case "pgup":
		s.cursor -= rows
	case "pgdown":
		s.cursor += rows
	case "home":
		s.cursor = 0
	case "end":
		s.cursor = len(s.matches) - 1
	case "backspace":
		q := []rune(s.query)
		if len(q) > 0 {
			s.query = string(q[:len(q)-1])
			s.filter()
		}
	case "ctrl+u":
		s.query = ""
		s.filter()
	default:
		if len(msg.Runes) > 0 {
			for _, r := range msg.Runes {
				if r >= ' ' && r != 127 {
					s.query += string(r)
				}
			}
			s.filter()
		}
	}
	s.cursor = max(0, min(s.cursor, len(s.matches)-1))
	return nil
}

// Keep the result window stable as the query changes.
func (m model) switchLayout() (left, top, width, rows, first int) {
	width = min(72, max(1, m.width-4))
	rows = max(1, min(9, m.height-9))
	left = max(0, (m.width-width-2)/2)
	top = max(0, (m.height-rows-6)/2)
	first = max(0, min(m.switcher.cursor-rows/2, len(m.switcher.matches)-rows))
	return
}

func (m *model) switchMouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	left, top, width, rows, first := m.switchLayout()
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		return m.switchKey(tea.KeyMsg{Type: tea.KeyUp})
	case tea.MouseButtonWheelDown:
		return m.switchKey(tea.KeyMsg{Type: tea.KeyDown})
	case tea.MouseButtonLeft:
		row := msg.Y - top - 4
		if msg.X > left && msg.X <= left+width && row >= 0 && row < rows {
			return m.chooseNote(first + row)
		}
	}
	return nil
}

func (m model) switchView(base string) string {
	s := m.switcher
	left, top, w, rows, first := m.switchLayout()
	accent := lipgloss.Color(fmt.Sprint(config.Colors.BorderColor))
	heading := lipgloss.NewStyle().Bold(true).Foreground(accent)
	muted := lipgloss.NewStyle().Foreground(lipgloss.Color("245"))
	active := lipgloss.NewStyle().Background(lipgloss.Color(fmt.Sprint(config.Colors.TitleBg))).Foreground(lipgloss.Color(fmt.Sprint(config.Colors.TitleFg))).Bold(true)
	line := func(style lipgloss.Style, text string) string {
		text = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(text)
		return style.Width(w).Render(ansi.Truncate(text, w, "…"))
	}
	pos := 0
	if len(s.matches) > 0 {
		pos = s.cursor + 1
	}
	count := fmt.Sprintf("%d / %d ", pos, len(s.matches))
	title := " Quick switch"
	query := s.query
	if n := lipgloss.Width(query) - w + 5; n > 0 {
		query = ansi.TruncateLeft(query, n, "")
	}
	lines := []string{
		line(heading, title+strings.Repeat(" ", max(1, w-len(title)-len(count)))+count),
		line(lipgloss.NewStyle(), " › "+query+"▏"),
		line(muted, strings.Repeat("─", w)),
	}
	for i := first; i < first+rows; i++ {
		if i >= len(s.matches) {
			text := ""
			if i == 0 {
				text = "  No matching notes"
				if len(s.items) == 0 {
					text = "  No other notes yet"
				}
			}
			lines = append(lines, line(muted, text))
			continue
		}
		item := s.matches[i]
		marker := "  "
		if item.rank > 0 {
			marker = "• "
		}
		name := item.note.title
		folder := strings.TrimSuffix(item.folder, "/")
		if folder != "" {
			dir := ansi.Truncate(folder, max(1, w/3), "…")
			name = ansi.Truncate(name, max(1, w-lipgloss.Width(dir)-7), "…")
			name += strings.Repeat(" ", max(2, w-lipgloss.Width(name)-lipgloss.Width(dir)-5)) + dir
		}
		if i == s.cursor {
			lines = append(lines, line(active, "› "+marker+name))
		} else {
			lines = append(lines, line(lipgloss.NewStyle(), "  "+marker+name))
		}
	}
	hint := " Enter open   ↑↓ move   Esc cancel   • recent"
	if m.mode == editingView && m.editor.Dirty() {
		hint = " Enter save & open   ↑↓ move   Esc cancel"
	}
	if s.warning != "" {
		hint = " " + s.warning
		muted = lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
	}
	lines = append(lines, line(muted, hint))
	popup := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(accent).Render(strings.Join(lines, "\n"))
	if m.height < 7 || m.width < 6 {
		return lipgloss.NewStyle().MaxWidth(m.width).MaxHeight(m.height).Render(strings.Join(lines, "\n"))
	}
	// Overlay without changing the underlying cursor, selection or scroll position.
	screen := strings.Split(base, "\n")
	for i, row := range strings.Split(popup, "\n") {
		if top+i >= len(screen) {
			break
		}
		bg := screen[top+i]
		before := ansi.Truncate(bg, left, "")
		right := left + w + 2
		after := ansi.Truncate(ansi.Cut(bg, right, m.width), m.width-right, "")
		screen[top+i] = before + strings.Repeat(" ", max(0, left-lipgloss.Width(before))) + row + after
	}
	return strings.Join(screen, "\n")
}
