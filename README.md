# Notes

A fast, simple terminal note-taking app. No databases, no sync services, no complexity - just plain txt files in folders.

Built with Go and [Bubble Tea](https://github.com/charmbracelet/bubbletea).

![Main navigation view](images/mainmenu.png)

## Philosophy

Notes keeps things simple:

- **Plain files** - Your notes are just `.txt` files in directories. Use them with any other tool, back them up however you want, grep them from the command line.
- **No lock-in** - There's no proprietary format or database. Your notes folder works fine without this app.
- **Fast startup** - Opens instantly. No waiting for sync or database initialization.
- **Keyboard-driven** - Everything accessible without touching the mouse.

## Features

- Hierarchical folders for organization
- Global full-text search across all notes (`/`)
- In-note search with live match navigation (`Ctrl+f`)
- Undo / Redo history (`Ctrl+z`, `Ctrl+r`)
- Inline tags (`#project`, `#urgent`, `#idea`)
- Tag browser to find notes by tag (`g`)
- Favorites for quick access (`f`)
- Trash with restore (`Ctrl+t`)
- Built-in editor with Emacs-style keys and mouse selection (OSC 52)
- External editor support (`Ctrl+o` / `Alt+e`)
- Fully customizable colors (256-color palette)
- Cursor position remembered between sessions
- Reopen the last edited note from the main menu (`l`)

![Editing a note](images/notecontent.png)

## Installation

```bash
git clone https://github.com/subbaan/notes
cd notes
go build -o notes
./notes
```

Or just `go install` if you prefer.

## Quick Start

1. Run `./notes`
2. Press `n` to create your first note
3. Type your content (markdown supported)
4. Press `Esc` to save and close
5. Press `F` to create folders for organization
6. Press `/` to search across all notes

## Quick switcher

Press `Ctrl+P` from the list or editor. Type part of a title or folder to filter as you type. Words can appear in any order. For example, `work plan` finds “Plan” in the “Work” folder. The current note is omitted so `Ctrl+P` then `Enter` takes you back to your previous note.

Use the arrows, Page Up/Down or mouse wheel to browse. Press `Enter` or click a result to open it. `Ctrl+U` clears the filter. `Esc` cancels. Switching saves pending edits and restores the destination’s cursor. If saving fails, the draft stays open.

A dot marks recent notes. Notes stores up to 20 recent file paths in `~/.config/notes/state.json`. The filter only checks titles and folder names. Use `/` from the list for a content search.

## Tags

Add tags anywhere in your notes using `#tagname`:

```markdown
# Meeting Notes

Discussed the new API design with the team.

#meeting #api #q1
```

Press `g` to open the tag browser and see all notes with a specific tag. When editing, type `#` to get a tag picker showing existing tags.

## Favorites

Press `f` on any note to mark it as a favorite. Favorites are shown with a `*` marker and can help you quickly find important notes.

## Keybindings

### Navigation

| Key | Action |
|-----|--------|
| `↑`/`↓`, `k`/`j` or mouse wheel | Move selection |
| `Page Up` / `Page Down` | Move by a page in the notes list |
| `Home` / `End` | Jump to the first or last entry |
| `Enter` or `→` | Open note/folder |
| `Ctrl+p` | Quick switcher |
| `l` | Open last edited note |
| `Esc` or `←` | Go back |
| `/` | Global search across notes |
| `n` | New note |
| `F` | New folder |
| `f` | Toggle favorite |
| `r` | Rename |
| `d` | Delete (move to trash) |
| `t` | Toggle sort (name/date) |
| `g` | Tag browser |
| `c` | Configuration |
| `Ctrl+t` | View trash |
| `Ctrl+e` | Open in external editor |
| `?` | Help |
| `q` | Quit |

### Editor

| Key | Action |
|-----|--------|
| `Esc` | Save and close |
| `Ctrl+s` | Save (keep editing) |
| `Ctrl+p` | Quick switcher |
| `Ctrl+f` | Find / Search in note |
| `Ctrl+z` | Undo |
| `Ctrl+r` | Redo |
| `Ctrl+o` / `Alt+e` | External editor |
| `Ctrl+q` | Discard changes & exit |
| `#` | Tag picker |
| `Ctrl+h` | Editor help overlay |
| `Ctrl+a` / `Home` | Start of line |
| `Ctrl+e` / `End` | End of line |
| `Ctrl+u` | Delete to line start |
| `Ctrl+k` | Delete to line end |
| `Ctrl+w` | Delete word backward |
| `Ctrl+y` | Yank (paste killed text) |
| `Ctrl+←`/`→` | Jump by word |

### Mouse selection and paste

Drag to select text. Hold at the top or bottom of the editor to keep scrolling, or turn the wheel during a drag. Release to copy to PRIMARY. Middle-click to insert PRIMARY at the pointer. Use your terminal’s usual paste shortcut for the regular clipboard.

For cross-application PRIMARY support, Notes uses `xclip` or `xsel` on X11 and `wl-copy` / `wl-paste` on Wayland. Without a helper, Notes tries OSC 52 for copying and middle-click pastes the last selection made inside Notes.

## Configuration

Press `c` to open the configuration screen.

![Configuration screen](images/notesconfig.png)

Options:
- **Notes path** - Where your notes live (default: `~/Documents/notes`)
- **External editor** - Command to run for `Ctrl+e` (default: `nano`)
- **Colors** - Customize every UI element with 256-color ANSI codes

The live preview shows your changes in real-time.

Config is stored at `~/.config/notes/config.json`.

## Storage

```
~/Documents/notes/          # Your notes (configurable)
├── Work/
│   ├── project-plan.md
│   └── meeting-notes.md
├── Personal/
│   └── ideas.md
├── quick-note.md
└── .trash/                 # Deleted items go here
```

Notes are plain markdown. Favorites have a `favorite: true` line at the top (hidden in the UI). That's it - no hidden metadata, no databases.

Cursor positions are saved separately at `~/.config/notes/cursor_positions.json` so you pick up where you left off.

## License

MIT
