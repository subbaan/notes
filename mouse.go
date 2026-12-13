package main

import (
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

type dragTick uint64

func (e *Editor) textHeight() int {
	if e.searching && e.height > 1 {
		return e.height - 1
	}
	return max(1, e.height)
}

func (e *Editor) moveMouse(x, y int) {
	e.cursorRow, e.cursorCol = e.mouseToPosition(x, y)
	e.updateDesiredCol()
	if e.selecting {
		e.hasSelection = e.GetCursor() != e.selectionAnchor
	}
}

func (e *Editor) stopDrag() {
	e.selecting = false
	e.dragPending = false
	e.dragID++
}

func (e *Editor) dragDirection() int {
	top, bottom := e.yOffset, e.yOffset+e.textHeight()-1
	switch {
	case e.dragY <= top && (top != bottom || e.dragY < top):
		return -1
	case e.dragY >= bottom:
		return 1
	}
	return 0
}

// Terminals send no further motion events while the pointer is held still.
func (e *Editor) scheduleDrag() tea.Cmd {
	if e.dragPending || e.dragDirection() == 0 {
		return nil
	}
	e.dragPending = true
	id := e.dragID
	return tea.Tick(75*time.Millisecond, func(time.Time) tea.Msg { return id })
}

func (e *Editor) autoScroll(id dragTick) tea.Cmd {
	if !e.selecting || id != e.dragID {
		return nil
	}
	e.dragPending = false
	before := e.viewportRow
	switch e.dragDirection() {
	case -1:
		e.scrollUp(1)
	case 1:
		e.scrollDown(1)
	}
	if e.viewportRow == before {
		return nil
	}
	e.moveMouse(e.dragX, e.dragY)
	return e.scheduleDrag()
}

func (e *Editor) mouse(msg tea.MouseMsg) tea.Cmd {
	if e.showHelp {
		return nil
	}
	if msg.Action == tea.MouseActionRelease {
		if e.selecting && (msg.Button == tea.MouseButtonLeft || msg.Button == tea.MouseButtonNone) {
			e.moveMouse(msg.X, msg.Y)
			e.stopDrag()
			if e.hasSelection {
				e.primary = e.getSelectedText()
				e.killBuffer = e.primary
				copyToPrimarySelection(e.primary)
			}
		}
		return nil
	}
	if msg.Action == tea.MouseActionMotion {
		if !e.selecting {
			return nil
		}
	} else {
		inside := msg.Y >= e.yOffset && msg.Y < e.yOffset+e.textHeight()
		switch msg.Button {
		case tea.MouseButtonLeft:
			if !inside {
				return nil
			}
			e.clearSelection()
			e.moveMouse(msg.X, msg.Y)
			e.selectionAnchor = e.GetCursor()
			e.selecting = true
			return nil
		case tea.MouseButtonWheelUp:
			e.scrollUp(3)
		case tea.MouseButtonWheelDown:
			e.scrollDown(3)
		case tea.MouseButtonMiddle:
			if inside {
				if text := readPrimarySelection(e.primary); text != "" {
					e.clearSelection()
					e.moveMouse(msg.X, msg.Y)
					e.replaceSelection(text)
				}
			}
			return nil
		default:
			return nil
		}
		if !e.selecting {
			return nil
		}
	}
	e.dragX, e.dragY = msg.X, msg.Y
	e.moveMouse(msg.X, msg.Y)
	return e.scheduleDrag()
}
