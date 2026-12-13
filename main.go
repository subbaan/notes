package main

import (
	_ "embed"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

//go:embed VERSION
var versionFile string

func getVersion() string {
	return strings.TrimSpace(versionFile)
}

type ColorConfig struct {
	TitleBg       int `json:"title_bg"`
	TitleFg       int `json:"title_fg"`
	StatusBg      int `json:"status_bg"`
	StatusFg      int `json:"status_fg"`
	BorderColor   int `json:"border_color"`
	SelectedFg    int `json:"selected_fg"`
	FavoriteColor int `json:"favorite_color"`
	TagBarBg      int `json:"tag_bar_bg"`
	TagBarFg      int `json:"tag_bar_fg"`
	TagSelectedBg int `json:"tag_selected_bg"`
	TagSelectedFg int `json:"tag_selected_fg"`
}

type Config struct {
	NotesPath      string      `json:"notes_path"`
	ExternalEditor string      `json:"external_editor"`
	Colors         ColorConfig `json:"colors"`
}

var (
	config        Config
	notesPath     string
	tagRegex      = regexp.MustCompile(`(^|\s)#(\w+)`)
	statusStyle   lipgloss.Style
	contentStyle  lipgloss.Style
	titleStyle    lipgloss.Style
	borderStyle   lipgloss.Style
	selectedStyle lipgloss.Style
	favoriteStyle lipgloss.Style
)

func getConfigPath() string {
	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, ".config", "notes", "config.json")
}

func getCursorPositionsPath() string {
	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, ".config", "notes", "cursor_positions.json")
}

type appState struct {
	RecentPaths    []string `json:"recent_paths,omitempty"`
	LastEditedPath string   `json:"last_edited_path"`
}

func getStatePath() string {
	homeDir, _ := os.UserHomeDir()
	return filepath.Join(homeDir, ".config", "notes", "state.json")
}

func loadState() appState {
	var state appState
	data, err := os.ReadFile(getStatePath())
	if err != nil {
		return state
	}
	_ = json.Unmarshal(data, &state)
	return state
}

func saveState(state appState) error {
	if err := os.MkdirAll(filepath.Dir(getStatePath()), 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	// Replace older state files with a private file now that history contains paths.
	f, err := os.CreateTemp(filepath.Dir(getStatePath()), ".state-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), getStatePath())
}

func loadCursorPositions() map[string]int {
	positions := make(map[string]int)
	data, err := os.ReadFile(getCursorPositionsPath())
	if err != nil {
		return positions
	}
	_ = json.Unmarshal(data, &positions)
	return positions
}

func saveCursorPositions(positions map[string]int) error {
	configDir := filepath.Dir(getCursorPositionsPath())
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(positions, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(getCursorPositionsPath(), data, 0644)
}

func getDefaultConfig() Config {
	homeDir, _ := os.UserHomeDir()
	return Config{
		NotesPath:      filepath.Join(homeDir, "Documents", "notes"),
		ExternalEditor: "nano",
		Colors: ColorConfig{
			TitleBg:       4,   // Blue
			TitleFg:       15,  // Bright White
			StatusBg:      8,   // Dark Gray
			StatusFg:      7,   // Light Gray
			BorderColor:   12,  // Bright Blue
			SelectedFg:    11,  // Bright Yellow
			FavoriteColor: 9,   // Bright Red
			TagBarBg:      235, // Dark Gray
			TagBarFg:      250, // Light Gray
			TagSelectedBg: 11,  // Bright Yellow
			TagSelectedFg: 0,   // Black
		},
	}
}

func loadConfig() Config {
	configPath := getConfigPath()
	data, err := os.ReadFile(configPath)
	if err != nil {
		cfg := getDefaultConfig()
		saveConfig(cfg)
		return cfg
	}

	var cfg Config
	if err := json.Unmarshal(data, &cfg); err != nil {
		log.Printf("Error parsing config, using defaults: %v", err)
		return getDefaultConfig()
	}
	return cfg
}

func saveConfig(cfg Config) error {
	configPath := getConfigPath()
	configDir := filepath.Dir(configPath)
	if err := os.MkdirAll(configDir, 0755); err != nil {
		return err
	}

	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}

	return os.WriteFile(configPath, data, 0644)
}

func applyColorConfig() {
	titleStyle = lipgloss.NewStyle().
		Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TitleBg))).
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TitleFg))).
		Padding(0, 1)

	statusStyle = lipgloss.NewStyle().
		Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusBg))).
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusFg)))

	borderStyle = lipgloss.NewStyle().
		BorderStyle(lipgloss.RoundedBorder()).
		BorderForeground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.BorderColor)))

	selectedStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.SelectedFg))).
		Bold(true)

	favoriteStyle = lipgloss.NewStyle().
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.FavoriteColor)))

	contentStyle = lipgloss.NewStyle()
}

type viewMode int
type sortMode int

const (
	navigationView viewMode = iota
	editingView
	creatingFolderView
	trashView
	tagBrowserView
	configView
	helpView
	searchView
)

const (
	sortByName sortMode = iota
	sortByDate
)

type note struct {
	title    string
	content  string
	path     string
	isDir    bool
	favorite bool
	tags     []string
	children []*note
	parent   *note
	modTime  os.FileInfo
}

type searchResult struct {
	note        *note
	lineNum     int
	lineContent string
	isTitle     bool
}

type model struct {
	switcher      *quickSwitcher
	recentPaths   []string
	mode          viewMode
	previousMode  viewMode
	currentNode   *note
	trashNode     *note
	cursor        int
	listTop       int
	sort          sortMode
	editor        Editor
	quitting      bool
	isNameTaken   bool
	width         int
	height        int
	allTags       []string
	selectedTag   string
	filteredNotes []*note
	configCursor  int
	tempConfig    ColorConfig
	editingPath   bool
	pathInput     string
	editingEditor bool
	editorInput   string
	// Tag picker state
	showTagPicker     bool
	tagPickerFilter   string
	tagPickerCursor   int
	tagPickerFiltered []string
	// Cursor position tracking
	cursorPositions map[string]int // note path -> cursor position
	currentNotePath string         // path of currently edited note
	lastEditedPath  string         // persisted path of the last successfully saved note
	// Rename popup state
	showRenamePopup bool
	renameInput     string
	renamingNode    *note // the note/folder being renamed
	// Folder creation popup state
	showFolderPopup bool
	folderInput     string
	// Global search state
	searchInput   string
	searchResults []searchResult
	searchCursor  int
	// Discard confirmation popup state
	showDiscardPopup bool
	// Unsaved indicator pulse animation
	unsavedPulseOn bool
}

// unsavedPulseMsg drives the pulsing animation on the [UNSAVED] title bar indicator.
type unsavedPulseMsg struct{}

func unsavedPulseTick() tea.Cmd {
	return tea.Tick(600*time.Millisecond, func(time.Time) tea.Msg {
		return unsavedPulseMsg{}
	})
}

func (m *model) filterTags() {
	if m.tagPickerFilter == "" {
		m.tagPickerFiltered = m.allTags
	} else {
		m.tagPickerFiltered = []string{}
		filterLower := strings.ToLower(m.tagPickerFilter)
		for _, tag := range m.allTags {
			if strings.Contains(strings.ToLower(tag), filterLower) {
				m.tagPickerFiltered = append(m.tagPickerFiltered, tag)
			}
		}
	}
	if m.tagPickerCursor >= len(m.tagPickerFiltered) {
		m.tagPickerCursor = 0
	}
}

func (m *model) performGlobalSearch(query string) {
	m.searchResults = nil
	m.searchCursor = 0
	trimmed := strings.TrimSpace(query)
	if trimmed == "" {
		return
	}
	queryLower := strings.ToLower(trimmed)

	root := m.currentNode
	for root.parent != nil {
		root = root.parent
	}

	var walk func(n *note)
	walk = func(n *note) {
		if !n.isDir {
			if strings.Contains(strings.ToLower(n.title), queryLower) {
				m.searchResults = append(m.searchResults, searchResult{
					note:        n,
					lineNum:     1,
					lineContent: n.title,
					isTitle:     true,
				})
			}
			lines := strings.Split(n.content, "\n")
			for i, line := range lines {
				if strings.Contains(strings.ToLower(line), queryLower) {
					m.searchResults = append(m.searchResults, searchResult{
						note:        n,
						lineNum:     i + 1,
						lineContent: strings.TrimSpace(line),
						isTitle:     false,
					})
				}
			}
		}
		for _, child := range n.children {
			walk(child)
		}
	}
	walk(root)
}

func (m *model) checkName(name string) {
	sanitized := sanitizeTitle(name)
	if sanitized == "" {
		m.isNameTaken = false
		return
	}

	var path string
	if m.mode == creatingFolderView {
		path = filepath.Join(m.currentNode.path, sanitized)
	} else {
		path = filepath.Join(m.currentNode.path, sanitized+".txt")
	}
	_, err := os.Stat(path)
	m.isNameTaken = !os.IsNotExist(err)
}

func (m *model) checkNameForRename(name string) {
	sanitized := sanitizeTitle(name)
	if sanitized == "" {
		m.isNameTaken = false
		return
	}

	var newPath string
	parentPath := filepath.Dir(m.renamingNode.path)
	if m.renamingNode.isDir {
		newPath = filepath.Join(parentPath, sanitized)
	} else {
		ext := filepath.Ext(m.renamingNode.path)
		if ext == "" {
			ext = ".txt"
		}
		newPath = filepath.Join(parentPath, sanitized+ext)
	}

	if newPath != m.renamingNode.path {
		_, err := os.Stat(newPath)
		m.isNameTaken = !os.IsNotExist(err)
	} else {
		m.isNameTaken = false
	}
}

func (m *model) checkNameForFolder(name string) {
	sanitized := sanitizeTitle(name)
	if sanitized == "" {
		m.isNameTaken = false
		return
	}

	path := filepath.Join(m.currentNode.path, sanitized)
	_, err := os.Stat(path)
	m.isNameTaken = !os.IsNotExist(err)
}

func sanitizeTitle(title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return "Untitled"
	}
	var sb strings.Builder
	lastDash := false
	for _, r := range title {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' {
			sb.WriteRune(r)
			lastDash = false
		} else if r == ' ' || r == '-' || r == '.' {
			if !lastDash && sb.Len() > 0 {
				sb.WriteRune('-')
				lastDash = true
			}
		}
	}
	res := strings.Trim(sb.String(), "-.")
	if res == "" {
		return "Untitled"
	}
	return res
}

func updateDescendantPaths(n *note, oldPath, newPath string) {
	for _, child := range n.children {
		if strings.HasPrefix(child.path, oldPath) {
			child.path = filepath.Join(newPath, strings.TrimPrefix(child.path, oldPath))
		}
		if child.isDir {
			updateDescendantPaths(child, oldPath, newPath)
		}
	}
}

func newNote(parent *note, path, title, content string, isDir, favorite bool, modTime os.FileInfo, tags []string) *note {
	return &note{
		parent:   parent,
		path:     path,
		title:    title,
		content:  content,
		isDir:    isDir,
		favorite: favorite,
		modTime:  modTime,
		tags:     tags,
	}
}

func collectAllTags(n *note, tags map[string]bool) {
	if !n.isDir {
		for _, tag := range n.tags {
			tags[tag] = true
		}
	}
	for _, child := range n.children {
		collectAllTags(child, tags)
	}
}

func getAllTags(root *note) []string {
	tagMap := make(map[string]bool)
	collectAllTags(root, tagMap)
	tags := make([]string, 0, len(tagMap))
	for tag := range tagMap {
		tags = append(tags, tag)
	}
	sort.Strings(tags)
	return tags
}

func findNotesByTag(n *note, tag string, results *[]*note) {
	if !n.isDir {
		for _, t := range n.tags {
			if t == tag {
				*results = append(*results, n)
				break
			}
		}
	}
	for _, child := range n.children {
		findNotesByTag(child, tag, results)
	}
}

func findNoteByPath(root *note, path string) *note {
	if root == nil {
		return nil
	}
	if root.path == path {
		return root
	}
	for _, child := range root.children {
		if n := findNoteByPath(child, path); n != nil {
			return n
		}
	}
	return nil
}

func loadNotes(rootPath string) *note {
	root := &note{title: "All Notes", path: rootPath, isDir: true}
	nodes := map[string]*note{rootPath: root}

	filepath.WalkDir(rootPath, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == rootPath {
			return nil
		}
		// Skip .trash directory
		if d.Name() == ".trash" && d.IsDir() {
			return filepath.SkipDir
		}
		parentPath := filepath.Dir(path)
		parent, exists := nodes[parentPath]
		if !exists {
			return nil
		}
		info, _ := d.Info()
		title := d.Name()
		if !d.IsDir() {
			title = strings.TrimSuffix(title, filepath.Ext(title))
		}
		title = strings.ReplaceAll(title, "-", " ")
		var content string
		var favorite bool
		var tags []string
		if !d.IsDir() {
			fileContent, err := os.ReadFile(path)
			if err == nil {
				content = string(fileContent)
				if strings.HasPrefix(content, "favorite: true\n") {
					favorite = true
					content = strings.TrimPrefix(content, "favorite: true\n")
				}
				matches := tagRegex.FindAllStringSubmatch(content, -1)
				for _, match := range matches {
					tags = append(tags, match[2])
				}
			}
		}
		n := newNote(parent, path, title, content, d.IsDir(), favorite, info, tags)
		parent.children = append(parent.children, n)
		if d.IsDir() {
			nodes[path] = n
		}
		return nil
	})
	return root
}

func (m model) Init() tea.Cmd {
	return nil
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	m.syncEditorLayout()
	defer m.syncEditorLayout()
	defer m.syncList()

	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case unsavedPulseMsg:
		m.unsavedPulseOn = !m.unsavedPulseOn
		if m.mode == editingView {
			return m, unsavedPulseTick()
		}
		return m, nil
	case externalEditorFinishedMsg:
		if msg.err != nil {
			log.Printf("External editor error: %v", msg.err)
			return m, nil
		}
		fileBytes, err := os.ReadFile(msg.path)
		if err != nil {
			log.Printf("Could not reload note from disk: %v", err)
			return m, nil
		}
		content := string(fileBytes)
		favorite := false
		if strings.HasPrefix(content, "favorite: true\n") {
			favorite = true
			content = strings.TrimPrefix(content, "favorite: true\n")
		}
		matches := tagRegex.FindAllStringSubmatch(content, -1)
		var tags []string
		for _, match := range matches {
			tags = append(tags, match[2])
		}
		fileInfo, _ := os.Stat(msg.path)

		root := m.currentNode
		for root.parent != nil {
			root = root.parent
		}
		n := findNoteByPath(root, msg.path)
		if n != nil {
			n.content = content
			n.favorite = favorite
			n.tags = tags
			if fileInfo != nil {
				n.modTime = fileInfo
			}
		}

		if m.mode == editingView && m.currentNotePath == msg.path {
			m.editor.SetValue(content)
			m.editor.ClearDirty()
		}
		if m.mode == navigationView {
			m.sortNotes()
		}
		m.rememberLastEdited(msg.path)
		return m, nil
	case tea.MouseMsg:
		if m.switcher != nil {
			return m, m.switchMouse(msg)
		}
		if m.showRenamePopup || m.showFolderPopup || m.showDiscardPopup {
			return m, nil
		}
		if cursor, count := m.listCursor(); cursor != nil && count > 0 {
			switch msg.Button {
			case tea.MouseButtonWheelUp:
				*cursor = max(0, *cursor-1)
				m.listTop = max(0, m.listTop-1)
			case tea.MouseButtonWheelDown:
				*cursor = min(count-1, *cursor+1)
				m.listTop++
			}
		}
	case tea.KeyMsg:
		if m.editor.selecting {
			m.editor.stopDrag()
		}
		if m.switcher != nil {
			return m, m.switchKey(msg)
		}
		if msg.String() == "ctrl+p" && m.canSwitch() {
			m.startSwitcher()
			return m, nil
		}
		if msg.String() == "ctrl+c" {
			return m, nil
		}
		if m.mode == navigationView && msg.String() == "q" {
			m.quitting = true
			return m, tea.Quit
		}
		switch m.mode {
		case navigationView:
			return m.updateNavigationView(msg)
		case editingView:
			return m.updateEditingView(msg)
		case creatingFolderView:
			return m.updateCreatingFolderView(msg)
		case trashView:
			return m.updateTrashView(msg)
		case tagBrowserView:
			return m.updateTagBrowserView(msg)
		case configView:
			return m.updateConfigView(msg)
		case helpView:
			return m.updateHelpView(msg)
		case searchView:
			return m.updateSearchView(msg)
		}
	}

	if m.mode == editingView || m.mode == creatingFolderView {
		cmd = m.editor.Update(msg)
		if m.mode == creatingFolderView {
			m.checkName(m.editor.Value())
		} else if m.mode == editingView && m.cursor == -1 {
			lines := strings.SplitN(m.editor.Value(), "\n", 2)
			m.checkName(lines[0])
		}
		return m, cmd
	}

	return m, nil
}

func (m *model) sortNotes() {
	switch m.sort {
	case sortByName:
		sort.Slice(m.currentNode.children, func(i, j int) bool {
			return m.currentNode.children[i].title < m.currentNode.children[j].title
		})
	case sortByDate:
		sort.Slice(m.currentNode.children, func(i, j int) bool {
			return m.currentNode.children[i].modTime.ModTime().After(m.currentNode.children[j].modTime.ModTime())
		})
	}
}

func (m *model) rememberLastEdited(path string) {
	if path == "" {
		return
	}
	m.lastEditedPath = path
	m.recordRecent(path)
}

func (m *model) remapLastEdited(oldPath, newPath string) {
	remap := func(path string) string {
		if path == oldPath || strings.HasPrefix(path, oldPath+string(os.PathSeparator)) {
			return newPath + strings.TrimPrefix(path, oldPath)
		}
		return path
	}
	m.lastEditedPath = remap(m.lastEditedPath)
	for i, path := range m.recentPaths {
		m.recentPaths[i] = remap(path)
	}
	m.persistHistory()
}

func (m *model) openNote(n *note) tea.Cmd {
	fromEditor := m.mode == editingView
	m.currentNode = n.parent
	for i, child := range n.parent.children {
		if child == n {
			m.cursor = i
			break
		}
	}
	m.recordRecent(n.path)
	m.isNameTaken = false
	m.editor.showHelp = false
	m.mode = editingView
	m.currentNotePath = n.path
	m.editor.SetValue(n.content)

	if savedPos, exists := m.cursorPositions[n.path]; exists {
		maxPos := len([]rune(n.content))
		if savedPos > maxPos {
			savedPos = maxPos
		}
		m.editor.SetCursor(savedPos)
	}

	m.editor.Focus()
	if fromEditor {
		return nil
	}
	return unsavedPulseTick()
}

func (m *model) openLastEdited() tea.Cmd {
	if m.lastEditedPath == "" {
		return nil
	}
	root := m.currentNode
	for root.parent != nil {
		root = root.parent
	}
	n := findNoteByPath(root, m.lastEditedPath)
	if n == nil || n.isDir || n.parent == nil {
		return nil
	}

	return m.openNote(n)
}

func (m *model) updateNavigationView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.showRenamePopup {
		switch msg.String() {
		case "enter":
			if m.isNameTaken {
				return m, nil
			}
			newName := m.renameInput
			sanitizedName := sanitizeTitle(newName)
			if sanitizedName != "" && m.renamingNode != nil {
				oldPath := m.renamingNode.path
				parentPath := filepath.Dir(oldPath)

				var newPath string
				if m.renamingNode.isDir {
					newPath = filepath.Join(parentPath, sanitizedName)
				} else {
					ext := filepath.Ext(oldPath)
					if ext == "" {
						ext = ".txt"
					}
					newPath = filepath.Join(parentPath, sanitizedName+ext)
				}

				if oldPath != newPath {
					if err := os.Rename(oldPath, newPath); err != nil {
						log.Printf("Error renaming: %v", err)
					} else {
						m.remapLastEdited(oldPath, newPath)
						m.renamingNode.title = newName
						m.renamingNode.path = newPath
						if m.renamingNode.isDir {
							updateDescendantPaths(m.renamingNode, oldPath, newPath)
						} else {
							if pos, exists := m.cursorPositions[oldPath]; exists {
								delete(m.cursorPositions, oldPath)
								m.cursorPositions[newPath] = pos
								saveCursorPositions(m.cursorPositions)
							}
						}
					}
				} else {
					m.renamingNode.title = newName
				}
			}
			m.showRenamePopup = false
			m.renameInput = ""
			m.renamingNode = nil
			m.isNameTaken = false
			return m, nil
		case "esc":
			m.showRenamePopup = false
			m.renameInput = ""
			m.renamingNode = nil
			m.isNameTaken = false
			return m, nil
		case "backspace":
			if len(m.renameInput) > 0 {
				runes := []rune(m.renameInput)
				m.renameInput = string(runes[:len(runes)-1])
				m.checkNameForRename(m.renameInput)
			}
			return m, nil
		default:
			if len(msg.Runes) > 0 {
				for _, r := range msg.Runes {
					if r != '\n' && r != '\r' {
						m.renameInput += string(r)
					}
				}
				m.checkNameForRename(m.renameInput)
			}
			return m, nil
		}
	}

	if m.showFolderPopup {
		switch msg.String() {
		case "enter":
			if m.isNameTaken {
				return m, nil
			}
			folderName := m.folderInput
			sanitizedName := sanitizeTitle(folderName)
			if sanitizedName != "" {
				newPath := filepath.Join(m.currentNode.path, sanitizedName)
				if err := os.MkdirAll(newPath, 0755); err != nil {
					log.Printf("Error creating directory: %v", err)
				} else {
					n := newNote(m.currentNode, newPath, folderName, "", true, false, nil, nil)
					m.currentNode.children = append(m.currentNode.children, n)
				}
			}
			m.showFolderPopup = false
			m.folderInput = ""
			m.isNameTaken = false
			return m, nil
		case "esc":
			m.showFolderPopup = false
			m.folderInput = ""
			m.isNameTaken = false
			return m, nil
		case "backspace":
			if len(m.folderInput) > 0 {
				runes := []rune(m.folderInput)
				m.folderInput = string(runes[:len(runes)-1])
				m.checkNameForFolder(m.folderInput)
			}
			return m, nil
		default:
			if len(msg.Runes) > 0 {
				for _, r := range msg.Runes {
					if r != '\n' && r != '\r' {
						m.folderInput += string(r)
					}
				}
				m.checkNameForFolder(m.folderInput)
			}
			return m, nil
		}
	}

	switch msg.String() {
	case "pgup", "pgdown", "home", "end":
		_, rows := m.listSize()
		last := max(0, len(m.currentNode.children)-1)
		switch msg.String() {
		case "pgup":
			m.cursor = max(0, m.cursor-rows)
		case "pgdown":
			m.cursor = min(last, m.cursor+rows)
		case "home":
			m.cursor = 0
		case "end":
			m.cursor = last
		}
	case "up", "k":
		if len(m.currentNode.children) > 0 {
			if m.cursor > 0 {
				m.cursor--
			} else {
				m.cursor = len(m.currentNode.children) - 1
			}
		}
	case "down", "j":
		if len(m.currentNode.children) > 0 {
			if m.cursor < len(m.currentNode.children)-1 {
				m.cursor++
			} else {
				m.cursor = 0
			}
		}
	case "right", "enter":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			if selectedNote.isDir {
				m.currentNode = selectedNote
				m.cursor = 0
				m.sortNotes()
			} else {
				return m, m.openNote(selectedNote)
			}
		}
	case "l":
		return m, m.openLastEdited()
	case "left", "esc":
		if m.currentNode.parent != nil {
			previousNode := m.currentNode
			m.currentNode = m.currentNode.parent
			m.sortNotes()
			for i, child := range m.currentNode.children {
				if child == previousNode {
					m.cursor = i
					break
				}
			}
		}
	case "/":
		m.previousMode = m.mode
		m.mode = searchView
		m.searchInput = ""
		m.searchResults = nil
		m.searchCursor = 0
		return m, nil
	case "n":
		m.mode = editingView
		m.currentNotePath = ""
		m.editor.SetValue("")
		m.editor.SetPlaceholder("New Note: first line is the title. ESC to save.")
		m.editor.Focus()
		m.isNameTaken = false
		m.cursor = -1
		return m, unsavedPulseTick()
	case "F":
		m.showFolderPopup = true
		m.folderInput = ""
		m.isNameTaken = false
		return m, nil
	case "ctrl+t":
		m.previousMode = m.mode
		m.mode = trashView
		m.trashNode = loadNotes(filepath.Join(notesPath, ".trash"))
		m.currentNode = m.trashNode
		m.cursor = 0
		return m, nil
	case "g":
		m.previousMode = m.mode
		m.mode = tagBrowserView
		rootNote := m.currentNode
		for rootNote.parent != nil {
			rootNote = rootNote.parent
		}
		m.allTags = getAllTags(rootNote)
		m.cursor = 0
		return m, nil
	case "c":
		m.previousMode = m.mode
		m.mode = configView
		m.configCursor = 0
		m.tempConfig = config.Colors
		return m, nil
	case "?":
		m.previousMode = m.mode
		m.mode = helpView
		return m, nil
	case "t":
		m.sort = (m.sort + 1) % 2
		m.sortNotes()
		return m, nil
	case "f":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			if !selectedNote.isDir {
				selectedNote.favorite = !selectedNote.favorite
				var content string
				if selectedNote.favorite {
					content = "favorite: true\n" + selectedNote.content
				} else {
					content = selectedNote.content
				}
				if err := os.WriteFile(selectedNote.path, []byte(content), 0644); err != nil {
					log.Printf("Could not update note: %v", err)
				}
			}
		}
		return m, nil
	case "r":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			m.renamingNode = selectedNote
			m.showRenamePopup = true
			m.renameInput = selectedNote.title
			m.isNameTaken = false
			return m, nil
		}
		return m, nil
	case "d":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			trashPath := filepath.Join(notesPath, ".trash")
			baseName := filepath.Base(selectedNote.path)
			newPath := filepath.Join(trashPath, baseName)
			if err := os.Rename(selectedNote.path, newPath); err != nil {
				log.Printf("Could not move to trash: %v", err)
			}
			m.currentNode.children = append(m.currentNode.children[:m.cursor], m.currentNode.children[m.cursor+1:]...)
			if m.cursor > 0 {
				m.cursor--
			}
			m.trashNode = loadNotes(trashPath)
		}
		return m, nil
	case "ctrl+e":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			if !selectedNote.isDir {
				return m, openInExternalEditor(selectedNote.path)
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *model) updateSearchView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.mode = m.previousMode
		m.searchInput = ""
		m.searchResults = nil
		m.searchCursor = 0
		return m, nil
	case "up", "ctrl+p":
		if len(m.searchResults) > 0 {
			if m.searchCursor > 0 {
				m.searchCursor--
			} else {
				m.searchCursor = len(m.searchResults) - 1
			}
		}
		return m, nil
	case "down", "ctrl+n":
		if len(m.searchResults) > 0 {
			if m.searchCursor < len(m.searchResults)-1 {
				m.searchCursor++
			} else {
				m.searchCursor = 0
			}
		}
		return m, nil
	case "enter":
		if len(m.searchResults) > 0 {
			res := m.searchResults[m.searchCursor]
			selectedNote := res.note
			cmd := m.openNote(selectedNote)
			lines := strings.Split(selectedNote.content, "\n")
			targetPos := 0
			for i := 0; i < res.lineNum-1 && i < len(lines); i++ {
				targetPos += len([]rune(lines[i])) + 1
			}
			m.editor.SetCursor(targetPos)
			m.searchInput = ""
			m.searchResults = nil
			m.searchCursor = 0
			return m, cmd
		}
		return m, nil
	case "backspace":
		if len(m.searchInput) > 0 {
			runes := []rune(m.searchInput)
			m.searchInput = string(runes[:len(runes)-1])
			m.performGlobalSearch(m.searchInput)
		}
		return m, nil
	default:
		if len(msg.Runes) > 0 {
			for _, r := range msg.Runes {
				if r != '\n' && r != '\r' {
					m.searchInput += string(r)
				}
			}
			m.performGlobalSearch(m.searchInput)
			return m, nil
		}
	}
	return m, nil
}

func (m *model) updateTrashView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if len(m.currentNode.children) > 0 {
			if m.cursor > 0 {
				m.cursor--
			} else {
				m.cursor = len(m.currentNode.children) - 1
			}
		}
	case "down", "j":
		if len(m.currentNode.children) > 0 {
			if m.cursor < len(m.currentNode.children)-1 {
				m.cursor++
			} else {
				m.cursor = 0
			}
		}
	case "esc":
		m.mode = m.previousMode
		m.currentNode = loadNotes(notesPath)
		m.cursor = 0
		return m, nil
	case "r":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			baseName := filepath.Base(selectedNote.path)
			newPath := filepath.Join(notesPath, baseName)
			if _, err := os.Stat(newPath); err == nil {
				ext := filepath.Ext(baseName)
				stem := strings.TrimSuffix(baseName, ext)
				newPath = filepath.Join(notesPath, fmt.Sprintf("%s-restored%s", stem, ext))
			}
			if err := os.Rename(selectedNote.path, newPath); err != nil {
				log.Printf("Could not restore note: %v", err)
			}
			m.trashNode = loadNotes(filepath.Join(notesPath, ".trash"))
			m.currentNode = m.trashNode
			if m.cursor >= len(m.currentNode.children) && m.cursor > 0 {
				m.cursor--
			}
		}
		return m, nil
	case "d":
		if len(m.currentNode.children) > 0 {
			selectedNote := m.currentNode.children[m.cursor]
			if err := os.RemoveAll(selectedNote.path); err != nil {
				log.Printf("Could not delete note: %v", err)
			}
			m.currentNode.children = append(m.currentNode.children[:m.cursor], m.currentNode.children[m.cursor+1:]...)
			if m.cursor >= len(m.currentNode.children) && m.cursor > 0 {
				m.cursor--
			}
		}
		return m, nil
	}
	return m, nil
}

func (m *model) updateTagBrowserView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "up", "k":
		if len(m.filteredNotes) > 0 {
			if m.cursor > 0 {
				m.cursor--
			} else {
				m.cursor = len(m.filteredNotes) - 1
			}
		} else if len(m.allTags) > 0 {
			if m.cursor > 0 {
				m.cursor--
			} else {
				m.cursor = len(m.allTags) - 1
			}
		}
	case "down", "j":
		if len(m.filteredNotes) > 0 {
			if m.cursor < len(m.filteredNotes)-1 {
				m.cursor++
			} else {
				m.cursor = 0
			}
		} else if len(m.allTags) > 0 {
			if m.cursor < len(m.allTags)-1 {
				m.cursor++
			} else {
				m.cursor = 0
			}
		}
	case "esc":
		if len(m.filteredNotes) > 0 {
			m.filteredNotes = nil
			m.selectedTag = ""
			m.cursor = 0
		} else {
			m.mode = m.previousMode
			m.cursor = 0
		}
		return m, nil
	case "enter":
		if len(m.filteredNotes) > 0 {
			selectedNote := m.filteredNotes[m.cursor]
			m.filteredNotes = nil
			m.selectedTag = ""
			return m, m.openNote(selectedNote)
		} else if len(m.allTags) > 0 {
			m.selectedTag = m.allTags[m.cursor]
			m.filteredNotes = make([]*note, 0)
			rootNote := m.currentNode
			for rootNote.parent != nil {
				rootNote = rootNote.parent
			}
			findNotesByTag(rootNote, m.selectedTag, &m.filteredNotes)
			m.cursor = 0
		}
		return m, nil
	}
	return m, nil
}

func (m *model) updateHelpView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "q", "?":
		m.mode = m.previousMode
		return m, nil
	}
	return m, nil
}

func (m *model) updateConfigView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const numConfigElements = 13

	if m.editingPath {
		switch msg.String() {
		case "enter", "esc":
			if msg.String() == "enter" && m.pathInput != "" {
				config.NotesPath = m.pathInput
				saveConfig(config)
			}
			m.editingPath = false
			m.pathInput = ""
			return m, nil
		case "backspace":
			if len(m.pathInput) > 0 {
				runes := []rune(m.pathInput)
				m.pathInput = string(runes[:len(runes)-1])
			}
			return m, nil
		default:
			if len(msg.Runes) > 0 {
				for _, r := range msg.Runes {
					if r != '\n' && r != '\r' {
						m.pathInput += string(r)
					}
				}
			}
			return m, nil
		}
	}

	if m.editingEditor {
		switch msg.String() {
		case "enter", "esc":
			if msg.String() == "enter" && m.editorInput != "" {
				config.ExternalEditor = m.editorInput
				saveConfig(config)
			}
			m.editingEditor = false
			m.editorInput = ""
			return m, nil
		case "backspace":
			if len(m.editorInput) > 0 {
				runes := []rune(m.editorInput)
				m.editorInput = string(runes[:len(runes)-1])
			}
			return m, nil
		default:
			if len(msg.Runes) > 0 {
				for _, r := range msg.Runes {
					if r != '\n' && r != '\r' {
						m.editorInput += string(r)
					}
				}
			}
			return m, nil
		}
	}

	switch msg.String() {
	case "up", "k":
		if m.configCursor > 0 {
			m.configCursor--
		} else {
			m.configCursor = numConfigElements - 1
		}
	case "down", "j":
		if m.configCursor < numConfigElements-1 {
			m.configCursor++
		} else {
			m.configCursor = 0
		}
	case "enter":
		if m.configCursor == 0 {
			m.editingPath = true
			m.pathInput = config.NotesPath
			return m, nil
		}
		if m.configCursor == 1 {
			m.editingEditor = true
			m.editorInput = config.ExternalEditor
			return m, nil
		}
	case "left", "h":
		if m.configCursor > 1 {
			switch m.configCursor {
			case 2:
				m.tempConfig.TitleBg = (m.tempConfig.TitleBg - 1 + 256) % 256
			case 3:
				m.tempConfig.TitleFg = (m.tempConfig.TitleFg - 1 + 256) % 256
			case 4:
				m.tempConfig.StatusBg = (m.tempConfig.StatusBg - 1 + 256) % 256
			case 5:
				m.tempConfig.StatusFg = (m.tempConfig.StatusFg - 1 + 256) % 256
			case 6:
				m.tempConfig.BorderColor = (m.tempConfig.BorderColor - 1 + 256) % 256
			case 7:
				m.tempConfig.SelectedFg = (m.tempConfig.SelectedFg - 1 + 256) % 256
			case 8:
				m.tempConfig.FavoriteColor = (m.tempConfig.FavoriteColor - 1 + 256) % 256
			case 9:
				m.tempConfig.TagBarBg = (m.tempConfig.TagBarBg - 1 + 256) % 256
			case 10:
				m.tempConfig.TagBarFg = (m.tempConfig.TagBarFg - 1 + 256) % 256
			case 11:
				m.tempConfig.TagSelectedBg = (m.tempConfig.TagSelectedBg - 1 + 256) % 256
			case 12:
				m.tempConfig.TagSelectedFg = (m.tempConfig.TagSelectedFg - 1 + 256) % 256
			}
			config.Colors = m.tempConfig
			applyColorConfig()
		}
	case "right", "l":
		if m.configCursor > 1 {
			switch m.configCursor {
			case 2:
				m.tempConfig.TitleBg = (m.tempConfig.TitleBg + 1) % 256
			case 3:
				m.tempConfig.TitleFg = (m.tempConfig.TitleFg + 1) % 256
			case 4:
				m.tempConfig.StatusBg = (m.tempConfig.StatusBg + 1) % 256
			case 5:
				m.tempConfig.StatusFg = (m.tempConfig.StatusFg + 1) % 256
			case 6:
				m.tempConfig.BorderColor = (m.tempConfig.BorderColor + 1) % 256
			case 7:
				m.tempConfig.SelectedFg = (m.tempConfig.SelectedFg + 1) % 256
			case 8:
				m.tempConfig.FavoriteColor = (m.tempConfig.FavoriteColor + 1) % 256
			case 9:
				m.tempConfig.TagBarBg = (m.tempConfig.TagBarBg + 1) % 256
			case 10:
				m.tempConfig.TagBarFg = (m.tempConfig.TagBarFg + 1) % 256
			case 11:
				m.tempConfig.TagSelectedBg = (m.tempConfig.TagSelectedBg + 1) % 256
			case 12:
				m.tempConfig.TagSelectedFg = (m.tempConfig.TagSelectedFg + 1) % 256
			}
			config.Colors = m.tempConfig
			applyColorConfig()
		}
	case "esc":
		config.Colors = m.tempConfig
		saveConfig(config)
		applyColorConfig()
		m.mode = m.previousMode
		return m, nil
	}
	return m, nil
}

func (m *model) updateEditingView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd

	if m.showDiscardPopup {
		switch msg.String() {
		case "y", "Y", "enter":
			m.showDiscardPopup = false
			m.editor.ClearDirty()
			if m.cursor >= 0 && m.cursor < len(m.currentNode.children) {
				m.editor.SetValue(m.currentNode.children[m.cursor].content)
			} else {
				m.editor.SetValue("")
			}
			m.mode = navigationView
			return m, nil
		case "n", "N", "esc":
			m.showDiscardPopup = false
			return m, nil
		default:
			return m, nil
		}
	}

	if m.showTagPicker {
		switch msg.String() {
		case "up", "ctrl+p":
			if m.tagPickerCursor > 0 {
				m.tagPickerCursor--
			} else if len(m.tagPickerFiltered) > 0 {
				m.tagPickerCursor = len(m.tagPickerFiltered) - 1
			}
			return m, nil
		case "down", "ctrl+n":
			if len(m.tagPickerFiltered) > 0 {
				if m.tagPickerCursor < len(m.tagPickerFiltered)-1 {
					m.tagPickerCursor++
				} else {
					m.tagPickerCursor = 0
				}
			}
			return m, nil
		case "enter":
			if len(m.tagPickerFiltered) > 0 {
				selectedTag := m.tagPickerFiltered[m.tagPickerCursor]
				currentText := m.editor.Value()
				runes := []rune(currentText)
				cursorPos := m.editor.GetCursor()
				if cursorPos > len(runes) {
					cursorPos = len(runes)
				}

				hashPos := -1
				for i := cursorPos - 1; i >= 0; i-- {
					if runes[i] == '#' {
						hashPos = i
						break
					}
					if runes[i] == ' ' || runes[i] == '\n' {
						break
					}
				}

				if hashPos >= 0 {
					beforeHash := string(runes[:hashPos])
					afterCursor := string(runes[cursorPos:])
					newText := beforeHash + "#" + selectedTag + " " + afterCursor
					m.editor.SetValue(newText)
					newCursor := hashPos + 1 + len([]rune(selectedTag)) + 1
					m.editor.SetCursor(newCursor)
					m.editor.MarkDirty()
				}
			}
			m.showTagPicker = false
			m.tagPickerFilter = ""
			m.tagPickerFiltered = nil
			m.tagPickerCursor = 0
			return m, nil
		case "esc":
			m.showTagPicker = false
			m.tagPickerFilter = ""
			m.tagPickerFiltered = nil
			m.tagPickerCursor = 0
			return m, nil
		case "backspace":
			if len(m.tagPickerFilter) > 0 {
				runes := []rune(m.tagPickerFilter)
				m.tagPickerFilter = string(runes[:len(runes)-1])
				m.filterTags()
			} else {
				m.showTagPicker = false
				m.tagPickerFiltered = nil
			}
			cmd = m.editor.Update(msg)
			return m, cmd
		default:
			key := msg.String()
			if len(key) == 1 {
				char := key[0]
				if (char >= 'a' && char <= 'z') || (char >= 'A' && char <= 'Z') ||
					(char >= '0' && char <= '9') || char == '-' || char == '_' {
					m.tagPickerFilter += key
					m.filterTags()
					cmd = m.editor.Update(msg)
					return m, cmd
				} else {
					m.showTagPicker = false
					m.tagPickerFilter = ""
					m.tagPickerFiltered = nil
					m.tagPickerCursor = 0
					cmd = m.editor.Update(msg)
					return m, cmd
				}
			}
			cmd = m.editor.Update(msg)
			return m, cmd
		}
	}

	if msg.String() == "#" {
		cursorPos := m.editor.GetCursor()
		val := m.editor.Value()
		runes := []rune(val)
		if cursorPos == 0 || (cursorPos > 0 && cursorPos <= len(runes) && (runes[cursorPos-1] == ' ' || runes[cursorPos-1] == '\t' || runes[cursorPos-1] == '\n')) {
			rootNote := m.currentNode
			for rootNote.parent != nil {
				rootNote = rootNote.parent
			}
			m.allTags = getAllTags(rootNote)
			m.showTagPicker = true
			m.tagPickerFilter = ""
			m.tagPickerFiltered = m.allTags
			m.tagPickerCursor = 0
		}
		cmd = m.editor.Update(msg)
		return m, cmd
	}

	switch msg.String() {
	case "ctrl+q":
		if m.editor.Dirty() {
			m.showDiscardPopup = true
			return m, nil
		}
		m.mode = navigationView
		return m, nil
	case "ctrl+o", "alt+e":
		var noteToUpdate *note
		content := m.editor.Value()

		if m.cursor == -1 {
			if content != "" {
				lines := strings.SplitN(content, "\n", 2)
				title := strings.TrimSpace(lines[0])
				sanitizedTitle := sanitizeTitle(title)
				path := filepath.Join(m.currentNode.path, sanitizedTitle+".txt")
				matches := tagRegex.FindAllStringSubmatch(content, -1)
				var tags []string
				for _, match := range matches {
					tags = append(tags, match[2])
				}
				noteToUpdate = newNote(m.currentNode, path, title, content, false, false, nil, tags)
				m.currentNode.children = append(m.currentNode.children, noteToUpdate)
				m.cursor = len(m.currentNode.children) - 1
				m.currentNotePath = noteToUpdate.path
				var contentToSave string
				if noteToUpdate.favorite {
					contentToSave = "favorite: true\n" + noteToUpdate.content
				} else {
					contentToSave = noteToUpdate.content
				}
				os.WriteFile(noteToUpdate.path, []byte(contentToSave), 0644)
				m.editor.ClearDirty()
				return m, openInExternalEditor(noteToUpdate.path)
			}
		} else {
			noteToUpdate = m.currentNode.children[m.cursor]
			noteToUpdate.content = content
			var contentToSave string
			if noteToUpdate.favorite {
				contentToSave = "favorite: true\n" + noteToUpdate.content
			} else {
				contentToSave = noteToUpdate.content
			}
			os.WriteFile(noteToUpdate.path, []byte(contentToSave), 0644)
			m.editor.ClearDirty()
			return m, openInExternalEditor(noteToUpdate.path)
		}
		return m, nil
	case "ctrl+s", "esc":
		if err := m.saveCurrentNote(); err != nil {
			log.Printf("Error saving note: %v", err)
			return m, nil
		}
		if msg.String() == "esc" {
			m.editor.Blur()
			m.mode = navigationView
		}
		return m, nil
	}

	cmd = m.editor.Update(msg)
	return m, cmd
}

// Commit changes to the in-memory tree only after the write succeeds.
func (m *model) saveCurrentNote() error {
	content := m.editor.Value()
	var n *note
	creating := m.cursor == -1
	if creating {
		if content == "" {
			return nil
		}
		title, _, _ := strings.Cut(content, "\n")
		title = strings.TrimSpace(title)
		path := filepath.Join(m.currentNode.path, sanitizeTitle(title)+".txt")
		n = newNote(m.currentNode, path, title, content, false, false, nil, nil)
	} else {
		n = m.currentNode.children[m.cursor]
	}
	data := content
	if n.favorite {
		data = "favorite: true\n" + data
	}
	if creating {
		f, err := os.OpenFile(n.path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
		if err != nil {
			m.isNameTaken = os.IsExist(err)
			return err
		}
		_, err = f.WriteString(data)
		closeErr := f.Close()
		if err != nil {
			return err
		}
		if closeErr != nil {
			return closeErr
		}
		m.currentNode.children = append(m.currentNode.children, n)
		m.cursor = len(m.currentNode.children) - 1
		m.currentNotePath = n.path
		m.isNameTaken = false
	} else if err := os.WriteFile(n.path, []byte(data), 0644); err != nil {
		return err
	}
	n.content = content
	n.tags = nil
	for _, match := range tagRegex.FindAllStringSubmatch(content, -1) {
		n.tags = append(n.tags, match[2])
	}
	n.modTime, _ = os.Stat(n.path)
	m.rememberLastEdited(n.path)
	m.storePosition()
	m.editor.ClearDirty()
	return nil
}

func (m *model) storePosition() {
	if m.currentNotePath == "" {
		return
	}
	if m.cursorPositions == nil {
		m.cursorPositions = make(map[string]int)
	}
	m.cursorPositions[m.currentNotePath] = m.editor.GetCursor()
	saveCursorPositions(m.cursorPositions)
}

func (m *model) updateCreatingFolderView(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	switch msg.String() {
	case "enter":
		if m.isNameTaken {
			return m, nil
		}
		folderName := m.editor.Value()
		sanitizedName := sanitizeTitle(folderName)
		if sanitizedName != "" {
			newPath := filepath.Join(m.currentNode.path, sanitizedName)
			if err := os.MkdirAll(newPath, 0755); err != nil {
				log.Printf("Error creating directory: %v", err)
			} else {
				n := newNote(m.currentNode, newPath, folderName, "", true, false, nil, nil)
				m.currentNode.children = append(m.currentNode.children, n)
			}
		}
		m.mode = navigationView
		m.editor.Blur()
		return m, nil
	case "esc":
		m.mode = navigationView
		m.editor.Blur()
		return m, nil
	}
	cmd = m.editor.Update(msg)
	return m, cmd
}

func (m model) titleView() string {
	var title string
	switch m.mode {
	case trashView:
		title = "Notes v" + getVersion() + " - Trash"
	case configView:
		title = "Notes v" + getVersion() + " - Configuration"
	case searchView:
		title = "Notes v" + getVersion() + " - Search"
	case tagBrowserView:
		if len(m.filteredNotes) > 0 {
			title = "Notes v" + getVersion() + " - Tag: #" + m.selectedTag
		} else {
			title = "Notes v" + getVersion() + " - Tags"
		}
	case navigationView:
		if m.currentNode.parent == nil {
			title = "Notes v" + getVersion()
		} else {
			title = "Notes v" + getVersion() + " - " + m.currentNode.title
		}
	default:
		title = "Notes v" + getVersion()
	}

	w := m.width
	if w <= 0 {
		w = 80
	}

	if m.mode == editingView && m.editor.Dirty() {
		badgeText := " [UNSAVED]"
		fg := "88"
		bold := false
		if m.unsavedPulseOn {
			fg = "196"
			bold = true
		}
		badgeStyle := lipgloss.NewStyle().
			Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TitleBg))).
			Foreground(lipgloss.Color(fg)).
			Bold(bold)
		mainWidth := w - lipgloss.Width(badgeText)
		if mainWidth < 0 {
			mainWidth = 0
		}
		return renderBar(titleStyle, title, mainWidth) + badgeStyle.Render(ansi.Truncate(badgeText, w-mainWidth, ""))
	}

	return renderBar(titleStyle, title, w)
}

func (m model) tagPickerView() string {
	if !m.showTagPicker {
		return ""
	}

	var tags strings.Builder

	tagBarStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TagBarBg))).
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TagBarFg))).
		Padding(0, 1)

	highlightStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TagSelectedBg))).
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TagSelectedFg))).
		Bold(true).
		Padding(0, 1)

	tagStyle := lipgloss.NewStyle().
		Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TagBarBg))).
		Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.TagBarFg))).
		Padding(0, 1)

	prefix := "Tags"
	if m.tagPickerFilter != "" {
		prefix += ": #" + m.tagPickerFilter
	}
	tags.WriteString(prefix + " │ ")

	if len(m.tagPickerFiltered) == 0 {
		tags.WriteString(tagStyle.Render("No matches"))
	} else {
		availableWidth := m.width - len(prefix) - 4
		currentWidth := 0
		displayedCount := 0

		for i, tag := range m.tagPickerFiltered {
			tagText := "#" + tag
			tagWidth := len(tagText) + 3

			if currentWidth+tagWidth > availableWidth {
				remaining := len(m.tagPickerFiltered) - displayedCount
				if remaining > 0 {
					tags.WriteString(tagStyle.Render(fmt.Sprintf("... %d more", remaining)))
				}
				break
			}

			if i == m.tagPickerCursor {
				tags.WriteString(highlightStyle.Render(tagText))
			} else {
				tags.WriteString(tagStyle.Render(tagText))
			}

			if i < len(m.tagPickerFiltered)-1 {
				tags.WriteString(" ")
			}

			currentWidth += tagWidth
			displayedCount++
		}
	}

	w := m.width
	if w <= 0 {
		w = 80
	}
	return renderBar(tagBarStyle, tags.String(), w)
}

func (m model) getStatusBarHeight() int {
	w := m.width
	if w <= 0 {
		w = 80
	}

	switch m.mode {
	case navigationView:
		if w > 105 {
			return 2
		} else if w > 65 {
			return 3
		} else {
			return 4
		}
	case editingView, creatingFolderView, trashView, tagBrowserView, configView, helpView, searchView:
		return 1
	default:
		return 2
	}
}

func (m model) statusView() string {
	var status string
	w := m.width
	if w <= 0 {
		w = 80
	}

	switch m.mode {
	case navigationView:
		if w > 105 {
			line1 := "↑/↓: nav | ←/esc: back | →/enter: open | Ctrl+P: switch | n: note | F: folder | /: search | l: last"
			line2 := "g: tags | c: config | ?: help | f: fav | t: sort | r: rename | d: del | ctrl+t: trash | q: quit"
			status = line1 + "\n" + line2
		} else if w > 65 {
			line1 := "↑/↓: nav | ←/esc: back | →/enter: open | Ctrl+P: switch | /: search"
			line2 := "n: new note | F: folder | r: rename | d: del | f: fav | t: sort"
			line3 := "g: tags | c: config | ctrl+e: editor | ctrl+t: trash | ?: help | q: quit"
			status = line1 + "\n" + line2 + "\n" + line3
		} else {
			line1 := "↑/↓ k/j  ←/esc  →/enter  Ctrl+P: switch  /: search"
			line2 := "n: note  F: folder  r: rename"
			line3 := "f: fav  t: sort  d: del"
			line4 := "g: tags  c: config  ?: help  q: quit"
			status = line1 + "\n" + line2 + "\n" + line3 + "\n" + line4
		}
	case searchView:
		status = "↑/↓: select match | enter: jump to note | esc: cancel search"
	case editingView:
		if m.isNameTaken {
			status = "NAME TAKEN! | esc: cancel"
		} else {
			ln, col := m.editor.CursorPosition()
			posStr := fmt.Sprintf("Ln %d, Col %d", ln, col)
			if w > 90 {
				status = fmt.Sprintf("esc: save & close | ctrl+s: save | ctrl+f: find | ctrl+z: undo | ctrl+o: editor | ctrl+q: discard | %s", posStr)
			} else if w > 65 {
				status = fmt.Sprintf("esc: save | ctrl+s: save | ctrl+f: find | ctrl+z: undo | ctrl+q: discard | %s", posStr)
			} else {
				status = fmt.Sprintf("esc: save | ctrl+f: find | %s", posStr)
			}
		}
	case creatingFolderView:
		if m.isNameTaken {
			status = "NAME TAKEN! | esc: cancel"
		} else {
			status = "enter: create | esc: cancel"
		}
	case trashView:
		if w > 70 {
			status = "↑/↓: nav | r: restore | d: delete permanently | esc: back"
		} else {
			status = "↑/↓ k/j | r: restore | d: delete | esc: back"
		}
	case tagBrowserView:
		if len(m.filteredNotes) > 0 {
			if w > 70 {
				status = "↑/↓: nav | enter: open note | esc: back to tags"
			} else {
				status = "↑/↓ k/j | enter: open | esc: back"
			}
		} else {
			if w > 70 {
				status = "↑/↓: nav | enter: filter by tag | esc: back"
			} else {
				status = "↑/↓ k/j | enter: filter | esc: back"
			}
		}
	case configView:
		if w > 80 {
			status = "↑/↓: select element | ←/→: adjust color index (0-255) | esc: save & exit"
		} else if w > 60 {
			status = "↑/↓: select | ←/→: adjust color (0-255) | esc: save"
		} else {
			status = "↑/↓ ←/→: adjust color | esc: save"
		}
	case helpView:
		status = "esc/q/?: close help"
	}

	return renderBar(statusStyle, status, w)
}

// renderBar keeps each intentional bar row within the terminal width.
func renderBar(style lipgloss.Style, text string, width int) string {
	if width <= 0 {
		return ""
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = ansi.Truncate(line, max(0, width-style.GetHorizontalFrameSize()), "")
	}
	return style.Width(width).MaxWidth(width).Render(strings.Join(lines, "\n"))
}

func (m model) contentHeight() int {
	height := m.height - 1 - m.getStatusBarHeight()
	if m.showTagPicker {
		height--
	}
	return max(0, height)
}

func (m *model) syncEditorLayout() {
	if m.width <= 0 || m.height <= 0 {
		return
	}
	height := max(1, m.contentHeight())
	if m.editor.width == m.width && m.editor.height == height && m.editor.yOffset == 1 {
		return
	}
	m.editor.SetWidth(m.width)
	m.editor.SetHeight(height)
	m.editor.SetYOffset(1)
	if len(m.editor.lines) > 0 {
		m.editor.updateDesiredCol()
	}
	m.editor.ensureCursorVisible()
}

func (m model) View() string {
	if m.quitting {
		return ""
	}

	contentHeight := m.contentHeight()
	borderedHeight := max(0, contentHeight-2)

	var mainContent string
	switch m.mode {
	case editingView, creatingFolderView:
		editorView := m.editor.View()
		mainContent = contentStyle.Width(m.width).Height(contentHeight).Render(editorView)
	case navigationView, searchView, trashView, tagBrowserView:
		mainContent = m.listView()
	case helpView:
		var s strings.Builder
		s.WriteString("Notes v" + getVersion() + " - Help\n\n")
		s.WriteString("NAVIGATION VIEW\n")
		s.WriteString("  ↑/↓, k/j     Navigate up/down (wraps)\n")
		s.WriteString("  PgUp/PgDn    Move by page, Home/End jump to first/last\n")
		s.WriteString("  ←, esc       Go back to parent folder\n")
		s.WriteString("  →, enter     Open note/folder\n")
		s.WriteString("  Ctrl+P       Switch notes by title or folder\n")
		s.WriteString("  l            Open last edited note\n")
		s.WriteString("  /            Global search across all notes\n")
		s.WriteString("  n            Create new note\n")
		s.WriteString("  F            Create new folder\n")
		s.WriteString("  f            Toggle favorite\n")
		s.WriteString("  t            Toggle sort (name/date)\n")
		s.WriteString("  r            Rename note/folder\n")
		s.WriteString("  d            Move to trash\n")
		s.WriteString("  g            Open tag browser\n")
		s.WriteString("  c            Open configuration\n")
		s.WriteString("  ctrl+t       View trash\n")
		s.WriteString("  ctrl+e       Open in external editor\n")
		s.WriteString("  ?            Show this help\n")
		s.WriteString("  q            Quit\n\n")

		s.WriteString("EDITING VIEW\n")
		s.WriteString("  esc          Save and close\n")
		s.WriteString("  ctrl+s       Save note without closing\n")
		s.WriteString("  ctrl+f       Find / Search within note\n")
		s.WriteString("  ctrl+z       Undo last edit\n")
		s.WriteString("  ctrl+r       Redo undone edit\n")
		s.WriteString("  ctrl+o       Open in external editor (also Alt+E)\n")
		s.WriteString("  ctrl+q       Discard changes & exit\n")
		s.WriteString("  #            Trigger tag picker\n")
		s.WriteString("  ctrl+h       Toggle editor keybindings overlay\n\n")

		s.WriteString("SEARCH VIEW\n")
		s.WriteString("  ↑/↓, k/j     Navigate results\n")
		s.WriteString("  enter        Jump to note at matched line\n")
		s.WriteString("  esc          Exit search\n\n")

		s.WriteString("TAG BROWSER\n")
		s.WriteString("  ↑/↓, k/j     Navigate tags/notes\n")
		s.WriteString("  enter        Filter by tag / Open note\n")
		s.WriteString("  esc          Back to tags / Exit\n\n")

		s.WriteString("TRASH VIEW\n")
		s.WriteString("  ↑/↓, k/j     Navigate items\n")
		s.WriteString("  r            Restore item\n")
		s.WriteString("  d            Delete permanently\n")
		s.WriteString("  esc          Back to notes\n\n")

		s.WriteString("CONFIGURATION\n")
		s.WriteString("  ↑/↓, k/j     Select element\n")
		s.WriteString("  ←/→, h/l     Adjust color index\n")
		s.WriteString("  esc          Save and exit\n\n")

		s.WriteString("GENERAL\n")
		s.WriteString("  q            Quit (from navigation view)\n")

		bordered := borderStyle.Width(m.width - 4).Height(borderedHeight).Render(s.String())
		mainContent = contentStyle.Width(m.width).Height(contentHeight).Render(bordered)
	case configView:
		var s strings.Builder
		s.WriteString("Configuration\n\n")

		pathCursor := "  "
		if m.configCursor == 0 {
			pathCursor = "> "
		}
		pathValue := config.NotesPath
		if m.editingPath {
			pathValue = m.pathInput + "█"
		}
		pathLine := fmt.Sprintf("%s%-20s %s", pathCursor, "Notes Path:", pathValue)
		if m.configCursor == 0 {
			pathLine = selectedStyle.Render(pathLine)
		}
		s.WriteString(pathLine + "\n")
		if m.editingPath {
			s.WriteString("  (Type path, Enter to save, Esc to cancel)\n")
		} else if m.configCursor == 0 {
			s.WriteString("  (Press Enter to edit)\n")
		}
		s.WriteString("\n")

		editorCursor := "  "
		if m.configCursor == 1 {
			editorCursor = "> "
		}
		editorValue := config.ExternalEditor
		if m.editingEditor {
			editorValue = m.editorInput + "█"
		}
		editorLine := fmt.Sprintf("%s%-20s %s", editorCursor, "External Editor:", editorValue)
		if m.configCursor == 1 {
			editorLine = selectedStyle.Render(editorLine)
		}
		s.WriteString(editorLine + "\n")
		if m.editingEditor {
			s.WriteString("  (Type editor command, Enter to save, Esc to cancel)\n")
		} else if m.configCursor == 1 {
			s.WriteString("  (Press Enter to edit)\n")
		}
		s.WriteString("\n")

		colorElements := []struct {
			name  string
			value int
		}{
			{"Title Background", m.tempConfig.TitleBg},
			{"Title Foreground", m.tempConfig.TitleFg},
			{"Status Background", m.tempConfig.StatusBg},
			{"Status Foreground", m.tempConfig.StatusFg},
			{"Border Color", m.tempConfig.BorderColor},
			{"Selected Item", m.tempConfig.SelectedFg},
			{"Favorite Marker", m.tempConfig.FavoriteColor},
			{"Tag Bar Background", m.tempConfig.TagBarBg},
			{"Tag Bar Foreground", m.tempConfig.TagBarFg},
			{"Tag Selected Bg", m.tempConfig.TagSelectedBg},
			{"Tag Selected Fg", m.tempConfig.TagSelectedFg},
		}

		for i, elem := range colorElements {
			cursor := "  "
			if m.configCursor == i+2 {
				cursor = "> "
			}
			line := fmt.Sprintf("%s%-20s %3d", cursor, elem.name+":", elem.value)
			if m.configCursor == i+2 {
				line = selectedStyle.Render(line)
			}
			s.WriteString(line + "\n")
		}

		s.WriteString("\n--- Live Preview ---\n\n")

		previewTitle := titleStyle.Render(" Notes v" + getVersion() + " - Preview ")
		s.WriteString(previewTitle + "\n\n")

		previewNav := "  Sample Folder/\n"
		previewNav += selectedStyle.Render("> Selected Note") + "\n"
		previewNav += "  " + favoriteStyle.Render("★") + " Favorite Note\n"
		previewNav += "  Regular Note\n"
		previewBordered := borderStyle.Width(40).Render(previewNav)
		s.WriteString(previewBordered + "\n\n")

		tagBarPreviewStyle := lipgloss.NewStyle().
			Background(lipgloss.Color(fmt.Sprintf("%d", m.tempConfig.TagBarBg))).
			Foreground(lipgloss.Color(fmt.Sprintf("%d", m.tempConfig.TagBarFg))).
			Padding(0, 1)

		tagSelectedPreviewStyle := lipgloss.NewStyle().
			Background(lipgloss.Color(fmt.Sprintf("%d", m.tempConfig.TagSelectedBg))).
			Foreground(lipgloss.Color(fmt.Sprintf("%d", m.tempConfig.TagSelectedFg))).
			Bold(true).
			Padding(0, 1)

		tagUnselectedPreviewStyle := lipgloss.NewStyle().
			Background(lipgloss.Color(fmt.Sprintf("%d", m.tempConfig.TagBarBg))).
			Foreground(lipgloss.Color(fmt.Sprintf("%d", m.tempConfig.TagBarFg))).
			Padding(0, 1)

		previewTagBar := "Tags: #filter │ " +
			tagUnselectedPreviewStyle.Render("#example") + " " +
			tagSelectedPreviewStyle.Render("#selected") + " " +
			tagUnselectedPreviewStyle.Render("#another")

		s.WriteString(tagBarPreviewStyle.Width(40).Render(previewTagBar) + "\n\n")

		previewStatus := statusStyle.Render(" Status bar example ")
		s.WriteString(previewStatus + "\n")

		bordered := borderStyle.Width(m.width - 4).Height(borderedHeight).Render(s.String())
		mainContent = contentStyle.Width(m.width).Height(contentHeight).Render(bordered)
	}

	// Height is a minimum in Lip Gloss; cap overflowing content explicitly.
	if contentHeight == 0 {
		mainContent = ""
	} else {
		mainContent = lipgloss.NewStyle().MaxWidth(max(1, m.width)).MaxHeight(contentHeight).Render(mainContent)
	}

	components := []string{
		m.titleView(),
		mainContent,
	}

	tagPicker := m.tagPickerView()
	if tagPicker != "" {
		components = append(components, tagPicker)
	}

	components = append(components, m.statusView())

	baseView := lipgloss.JoinVertical(lipgloss.Left, components...)
	if m.switcher != nil {
		return m.switchView(baseView)
	}

	if m.showDiscardPopup {
		popupStyle := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.BorderColor))).
			Padding(1, 2).
			Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusBg))).
			Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusFg)))

		var content strings.Builder
		content.WriteString(lipgloss.NewStyle().Bold(true).Render("Discard Unsaved Changes?") + "\n\n")
		content.WriteString("All unsaved modifications will be lost.\n\n")
		content.WriteString(lipgloss.NewStyle().Foreground(lipgloss.Color("9")).Render("y: discard | n / esc: keep editing"))
		popup := popupStyle.Render(content.String())
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, popup)
	}

	if m.showRenamePopup {
		popupStyle := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.BorderColor))).
			Padding(1, 2).
			Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusBg))).
			Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusFg)))

		var content strings.Builder
		itemType := "note"
		if m.renamingNode != nil && m.renamingNode.isDir {
			itemType = "folder"
		}

		content.WriteString(lipgloss.NewStyle().Bold(true).Render("Rename "+itemType) + "\n\n")
		inputDisplay := m.renameInput + "█"
		content.WriteString(inputDisplay + "\n\n")

		if m.isNameTaken {
			errorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
			content.WriteString(errorStyle.Render("⚠ Name already exists!") + "\n\n")
		}

		helpStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusFg)))
		content.WriteString(helpStyle.Render("Enter: confirm | Esc: cancel"))

		popup := popupStyle.Render(content.String())
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, popup)
	}

	if m.showFolderPopup {
		popupStyle := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.BorderColor))).
			Padding(1, 2).
			Background(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusBg))).
			Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusFg)))

		var content strings.Builder
		content.WriteString(lipgloss.NewStyle().Bold(true).Render("New Folder") + "\n\n")
		inputDisplay := m.folderInput + "█"
		content.WriteString(inputDisplay + "\n\n")

		if m.isNameTaken {
			errorStyle := lipgloss.NewStyle().Foreground(lipgloss.Color("9"))
			content.WriteString(errorStyle.Render("⚠ Name already exists!") + "\n\n")
		}

		helpStyle := lipgloss.NewStyle().Foreground(lipgloss.Color(fmt.Sprintf("%d", config.Colors.StatusFg)))
		content.WriteString(helpStyle.Render("Enter: create | Esc: cancel"))

		popup := popupStyle.Render(content.String())
		return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, popup)
	}

	return baseView
}

type externalEditorFinishedMsg struct {
	path string
	err  error
}

func openInExternalEditor(path string) tea.Cmd {
	editor := config.ExternalEditor
	return tea.ExecProcess(exec.Command(editor, path), func(err error) tea.Msg {
		return externalEditorFinishedMsg{
			path: path,
			err:  err,
		}
	})
}

func min(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func main() {
	versionFlag := flag.Bool("v", false, "Print version and exit")
	versionFlagLong := flag.Bool("version", false, "Print version and exit")
	flag.Parse()

	if *versionFlag || *versionFlagLong {
		fmt.Println("notes version", getVersion())
		os.Exit(0)
	}

	config = loadConfig()
	notesPath = config.NotesPath
	applyColorConfig()

	if err := os.MkdirAll(notesPath, 0755); err != nil {
		log.Fatal("Could not create notes directory:", err)
	}
	trashPath := filepath.Join(notesPath, ".trash")
	if err := os.MkdirAll(trashPath, 0755); err != nil {
		log.Fatal("Could not create trash directory:", err)
	}

	rootNote := loadNotes(notesPath)
	trashNote := loadNotes(trashPath)

	cursorPositions := loadCursorPositions()
	state := loadState()

	editor := NewEditor()
	editor.SetPlaceholder("Start typing your note...")

	initialModel := model{
		mode:            navigationView,
		currentNode:     rootNote,
		trashNode:       trashNote,
		editor:          editor,
		cursorPositions: cursorPositions,
		lastEditedPath:  state.LastEditedPath,
		recentPaths:     state.RecentPaths,
	}
	initialModel.sortNotes()

	p := tea.NewProgram(&initialModel, tea.WithAltScreen(), tea.WithMouseCellMotion())
	if _, err := p.Run(); err != nil {
		fmt.Printf("Alas, there's been an error: %v", err)
		os.Exit(1)
	}
}
