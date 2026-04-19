package ui

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"openvpn3-tui/internal/config"
	"openvpn3-tui/internal/openvpn"

	"github.com/charmbracelet/bubbles/spinner"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
)

// View represents the current view/tab
type View int

const (
	ViewProfiles View = iota
	ViewSessions
)

// InputMode represents what input we're collecting
type InputMode int

const (
	InputNone InputMode = iota
	InputProfilePath
	InputProfileName
	InputFilter
)

// ConfirmMode represents what confirmation we're requesting
type ConfirmMode int

const (
	ConfirmNone ConfirmMode = iota
	ConfirmDeleteProfile
	ConfirmDisconnectSession
)

const (
	sessionRefreshInterval = 3 * time.Second
	statsRefreshInterval   = 2 * time.Second
	logBufferMax           = 200
	connectTimeout         = 30 * time.Second
	toastDuration          = 4 * time.Second
)

// Model is the main application model
type Model struct {
	// Core state
	config   *config.Config
	client   *openvpn.Client
	sessions []openvpn.Session

	// UI state
	currentView   View
	profileCursor int
	sessionCursor int
	profileValid  []bool
	selectedStats *openvpn.SessionStats
	loading       bool
	loadingMsg    string
	spinner       spinner.Model
	styles        *Styles

	// Input state
	inputMode  InputMode
	textInput  textinput.Model
	newProfile config.Profile
	completer  *PathCompleter
	editIndex  int // -1 when adding a new profile, else the profile being edited

	// Filter state (profiles)
	filterText string

	// Confirm state
	confirmMode   ConfirmMode
	confirmTarget string
	confirmIndex  int
	confirmPath   string

	// Toast expiry generation; incremented each time a message is set so
	// stale expiry ticks don't clear a newer message.
	toastGen int

	// Log view state
	logVisible     bool
	logLines       []string
	logSessionPath string
	logCancel      context.CancelFunc
	logChan        <-chan string
	logGen         int

	// Messages
	statusMsg string
	errorMsg  string

	// Dimensions
	width  int
	height int
}

// sessionRefreshMsg is sent when sessions need to be refreshed
type sessionRefreshMsg struct {
	sessions []openvpn.Session
	err      error
	silent   bool // auto-refresh: don't clobber loading state / show errors
}

// statsRefreshMsg is sent when stats are fetched
type statsRefreshMsg struct {
	stats  *openvpn.SessionStats
	err    error
	silent bool
}

// connectMsg is sent after a connection attempt
type connectMsg struct {
	err error
}

// disconnectMsg is sent after a disconnect attempt
type disconnectMsg struct {
	err error
}

// pauseMsg is sent after a pause/resume attempt
type pauseMsg struct {
	err    error
	resume bool
}

// tickMsg drives periodic auto-refresh
type tickMsg time.Time

// toastExpireMsg clears status/error messages whose generation matches.
type toastExpireMsg struct {
	gen int
}

// restartMsg is sent after a reconnect attempt
type restartMsg struct {
	err error
}

// importConfigsMsg carries the result of a configs-list fetch
type importConfigsMsg struct {
	configs []openvpn.Config
	err     error
}

// logLineMsg carries a single line from the log stream
type logLineMsg struct {
	line string
	gen  int // generation id so stale streams are ignored
}

// logEndedMsg signals the stream closed
type logEndedMsg struct {
	gen int
}

// NewModel creates a new application model
func NewModel(cfg *config.Config) Model {
	theme := LoadTheme()
	styles := NewStyles(theme)

	ti := textinput.New()
	ti.Placeholder = "Enter path to .ovpn file (start with ~ or /)"
	ti.CharLimit = 256
	ti.Width = 60

	s := spinner.New()
	s.Spinner = spinner.Dot
	s.Style = styles.Spinner

	return Model{
		config:       cfg,
		client:       openvpn.NewClient(),
		profileValid: cfg.ValidateProfiles(),
		textInput:    ti,
		completer:    NewPathCompleter(),
		spinner:      s,
		styles:       styles,
		loading:      true,
		loadingMsg:   "Fetching sessions...",
		editIndex:    -1,
	}
}

// Init initializes the model
func (m Model) Init() tea.Cmd {
	return tea.Batch(m.spinner.Tick, m.refreshSessions(false), WatchTheme(), tickCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(sessionRefreshInterval, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

// Update handles messages
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	prevStatus, prevError := m.statusMsg, m.errorMsg

	newModel, cmd := m.update(msg)
	mm := newModel.(Model)

	// If a status/error message was newly set, schedule its expiry.
	if (mm.statusMsg != prevStatus || mm.errorMsg != prevError) &&
		(mm.statusMsg != "" || mm.errorMsg != "") {
		mm.toastGen++
		cmd = tea.Batch(cmd, toastExpireCmd(mm.toastGen))
	}
	return mm, cmd
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	var cmds []tea.Cmd

	switch msg := msg.(type) {
	case spinner.TickMsg:
		var cmd tea.Cmd
		m.spinner, cmd = m.spinner.Update(msg)
		return m, cmd

	case tickMsg:
		cmds = append(cmds, tickCmd())
		if !m.loading && m.inputMode == InputNone && m.confirmMode == ConfirmNone {
			if m.currentView == ViewSessions {
				cmds = append(cmds, m.refreshSessions(true))
				if m.selectedStats != nil && m.sessionCursor < len(m.sessions) {
					cmds = append(cmds, m.fetchStats(m.sessions[m.sessionCursor].Path, true))
				}
			}
		}
		return m, tea.Batch(cmds...)

	case tea.KeyMsg:
		if m.logVisible {
			return m.handleLogMode(msg)
		}
		if m.inputMode != InputNone {
			return m.handleInputMode(msg)
		}
		if m.confirmMode != ConfirmNone {
			return m.handleConfirmMode(msg)
		}

		switch msg.String() {
		case "q", "ctrl+c":
			m = m.stopLogStream()
			return m, tea.Quit

		case "tab":
			if m.currentView == ViewProfiles {
				m.currentView = ViewSessions
			} else {
				m.currentView = ViewProfiles
			}
			m = m.clearMessages()

		case "up", "k":
			m = m.moveCursorUp()

		case "down", "j":
			m = m.moveCursorDown()

		case "enter":
			return m.handleEnter()

		case "a":
			if m.currentView == ViewProfiles {
				return m.startAddProfile()
			}

		case "e":
			if m.currentView == ViewProfiles && len(m.config.Profiles) > 0 {
				return m.startEditProfile()
			}

		case "/":
			if m.currentView == ViewProfiles {
				return m.startFilter()
			}

		case "i":
			if m.currentView == ViewProfiles {
				m = m.clearMessages()
				m.statusMsg = "Fetching openvpn3 configs..."
				return m, m.fetchConfigs()
			}

		case "d", "delete":
			return m.handleDelete()

		case "r":
			m = m.clearMessages()
			m.loading = true
			m.loadingMsg = "Refreshing sessions..."
			return m, tea.Batch(m.spinner.Tick, m.refreshSessions(false))

		case "s":
			if m.currentView == ViewSessions && len(m.sessions) > 0 {
				m.loading = true
				m.loadingMsg = "Fetching stats..."
				return m, tea.Batch(m.spinner.Tick, m.fetchStats(m.sessions[m.sessionCursor].Path, false))
			}

		case "p":
			if m.currentView == ViewSessions && len(m.sessions) > 0 {
				session := m.sessions[m.sessionCursor]
				m = m.clearMessages()
				m.statusMsg = fmt.Sprintf("Pausing %s...", session.ConfigName)
				return m, m.pause(session.Path)
			}

		case "P":
			if m.currentView == ViewSessions && len(m.sessions) > 0 {
				session := m.sessions[m.sessionCursor]
				m = m.clearMessages()
				m.statusMsg = fmt.Sprintf("Resuming %s...", session.ConfigName)
				return m, m.resume(session.Path)
			}

		case "R":
			if m.currentView == ViewSessions && len(m.sessions) > 0 {
				session := m.sessions[m.sessionCursor]
				m = m.clearMessages()
				m.statusMsg = fmt.Sprintf("Reconnecting %s...", session.ConfigName)
				m.loading = true
				m.loadingMsg = "Reconnecting..."
				return m, tea.Batch(m.spinner.Tick, m.restart(session.Path))
			}

		case "l":
			if m.currentView == ViewSessions && len(m.sessions) > 0 {
				return m.openLog()
			}
		}

	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height

	case sessionRefreshMsg:
		if !msg.silent {
			m.loading = false
		}
		if msg.err != nil {
			if !msg.silent {
				m.errorMsg = fmt.Sprintf("Failed to fetch sessions: %v", msg.err)
			}
		} else {
			m.sessions = msg.sessions
			if m.sessionCursor >= len(m.sessions) {
				m.sessionCursor = max(0, len(m.sessions)-1)
			}
			m.profileValid = m.config.ValidateProfiles()
		}

	case statsRefreshMsg:
		if !msg.silent {
			m.loading = false
		}
		if msg.err != nil {
			if !msg.silent {
				m.errorMsg = fmt.Sprintf("Failed to fetch stats: %v", msg.err)
			}
		} else {
			m.selectedStats = msg.stats
		}

	case connectMsg:
		m.loading = false
		if msg.err != nil {
			m.errorMsg = fmt.Sprintf("Connection failed: %v", msg.err)
		} else {
			m.statusMsg = "Connected successfully!"
			m.loading = true
			m.loadingMsg = "Refreshing sessions..."
			cmds = append(cmds, m.spinner.Tick, m.refreshSessions(false))
		}

	case disconnectMsg:
		m.loading = false
		if msg.err != nil {
			m.errorMsg = fmt.Sprintf("Disconnect failed: %v", msg.err)
		} else {
			m.statusMsg = "Disconnected successfully!"
			m.selectedStats = nil
			m.loading = true
			m.loadingMsg = "Refreshing sessions..."
			cmds = append(cmds, m.spinner.Tick, m.refreshSessions(false))
		}

	case pauseMsg:
		if msg.err != nil {
			verb := "Pause"
			if msg.resume {
				verb = "Resume"
			}
			m.errorMsg = fmt.Sprintf("%s failed: %v", verb, msg.err)
			m.statusMsg = ""
		} else {
			if msg.resume {
				m.statusMsg = "Resumed"
			} else {
				m.statusMsg = "Paused"
			}
			cmds = append(cmds, m.refreshSessions(true))
		}

	case logLineMsg:
		if msg.gen == m.logGen && m.logVisible {
			m.logLines = append(m.logLines, msg.line)
			if len(m.logLines) > logBufferMax {
				m.logLines = m.logLines[len(m.logLines)-logBufferMax:]
			}
			cmds = append(cmds, m.waitLogLine(msg.gen))
		}

	case logEndedMsg:
		if msg.gen == m.logGen && m.logVisible {
			m.logLines = append(m.logLines, "-- stream ended --")
		}

	case ThemeChangedMsg:
		theme := LoadTheme()
		m.styles = NewStyles(theme)
		m.spinner.Style = m.styles.Spinner
		cmds = append(cmds, WatchTheme())

	case toastExpireMsg:
		if msg.gen == m.toastGen {
			m.statusMsg = ""
			m.errorMsg = ""
		}

	case restartMsg:
		m.loading = false
		if msg.err != nil {
			m.errorMsg = fmt.Sprintf("Reconnect failed: %v", msg.err)
		} else {
			m.statusMsg = "Reconnecting..."
			m.loading = true
			m.loadingMsg = "Refreshing sessions..."
			cmds = append(cmds, m.spinner.Tick, m.refreshSessions(false))
		}

	case importConfigsMsg:
		if msg.err != nil {
			m.errorMsg = fmt.Sprintf("Import failed: %v", msg.err)
			m.statusMsg = ""
			break
		}
		existing := map[string]bool{}
		for _, p := range m.config.Profiles {
			existing[p.Name] = true
		}
		added := 0
		for _, cfg := range msg.configs {
			if existing[cfg.Name] {
				continue
			}
			m.config.AddManagedProfile(cfg.Name, cfg.Name)
			added++
		}
		if added > 0 {
			if err := m.config.Save(); err != nil {
				m.errorMsg = fmt.Sprintf("Saved %d but write failed: %v", added, err)
			} else {
				m.statusMsg = fmt.Sprintf("Imported %d profile(s)", added)
			}
			m.profileValid = m.config.ValidateProfiles()
		} else {
			m.statusMsg = fmt.Sprintf("Nothing new to import (%d already known)", len(msg.configs))
		}
	}

	return m, tea.Batch(cmds...)
}

// --- log view -------------------------------------------------------------

func (m Model) openLog() (tea.Model, tea.Cmd) {
	if len(m.sessions) == 0 {
		return m, nil
	}
	session := m.sessions[m.sessionCursor]
	m = m.stopLogStream()
	m = m.clearMessages()
	m.logVisible = true
	m.logLines = nil
	m.logSessionPath = session.Path
	m.logGen++

	ctx, cancel := context.WithCancel(context.Background())
	ch, err := m.client.StreamLog(ctx, session.Path)
	if err != nil {
		cancel()
		m.logVisible = false
		m.errorMsg = fmt.Sprintf("Failed to open log: %v", err)
		return m, nil
	}
	m.logCancel = cancel
	m.logChan = ch
	return m, m.waitLogLine(m.logGen)
}

func (m Model) stopLogStream() Model {
	if m.logCancel != nil {
		m.logCancel()
		m.logCancel = nil
	}
	m.logChan = nil
	m.logVisible = false
	m.logSessionPath = ""
	return m
}

func (m Model) waitLogLine(gen int) tea.Cmd {
	ch := m.logChan
	if ch == nil {
		return nil
	}
	return func() tea.Msg {
		line, ok := <-ch
		if !ok {
			return logEndedMsg{gen: gen}
		}
		return logLineMsg{line: line, gen: gen}
	}
}

func (m Model) handleLogMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "l", "q":
		m = m.stopLogStream()
		return m, nil
	case "ctrl+c":
		m = m.stopLogStream()
		return m, tea.Quit
	case "c":
		m.logLines = nil
	}
	return m, nil
}

// --- input / confirm ------------------------------------------------------

func (m Model) handleInputMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.inputMode == InputFilter {
		return m.handleFilterInput(msg)
	}

	switch msg.String() {
	case "esc":
		m.inputMode = InputNone
		m.newProfile = config.Profile{}
		m.editIndex = -1
		m.completer.Clear()
		return m, nil

	case "tab":
		if m.inputMode == InputProfilePath && m.completer.HasSuggestions() {
			m.completer.SelectNext()
			if selected := m.completer.GetSelected(); selected != "" {
				m.textInput.SetValue(selected)
				m.textInput.CursorEnd()
				m.completer.Update(selected)
			}
		}
		return m, nil

	case "shift+tab":
		if m.inputMode == InputProfilePath && m.completer.HasSuggestions() {
			m.completer.SelectPrev()
			if selected := m.completer.GetSelected(); selected != "" {
				m.textInput.SetValue(selected)
				m.textInput.CursorEnd()
				m.completer.Update(selected)
			}
		}
		return m, nil

	case "enter":
		value := strings.TrimSpace(m.textInput.Value())
		if value == "" {
			return m, nil
		}

		if m.inputMode == InputProfilePath {
			expandedPath := value
			if strings.HasPrefix(value, "~") {
				if home, err := os.UserHomeDir(); err == nil {
					expandedPath = home + value[1:]
				}
			}
			if _, err := os.Stat(expandedPath); err != nil {
				m.errorMsg = fmt.Sprintf("Path not readable: %v", err)
				return m, nil
			}
			m.newProfile.Path = expandedPath
			m.inputMode = InputProfileName
			if m.editIndex >= 0 {
				m.textInput.SetValue(m.newProfile.Name)
				m.textInput.CursorEnd()
			} else {
				m.textInput.SetValue("")
			}
			m.textInput.Placeholder = "Enter a friendly name"
			m.completer.Clear()
			m = m.clearMessages()
			return m, nil
		}

		if m.inputMode == InputProfileName {
			m.newProfile.Name = value
			var verb string
			if m.editIndex >= 0 && m.editIndex < len(m.config.Profiles) {
				m.config.Profiles[m.editIndex] = m.newProfile
				verb = "Updated"
			} else {
				m.config.AddProfile(m.newProfile.Name, m.newProfile.Path)
				verb = "Added"
			}
			if err := m.config.Save(); err != nil {
				m.errorMsg = fmt.Sprintf("Failed to save config: %v", err)
			} else {
				m.statusMsg = fmt.Sprintf("%s profile: %s", verb, m.newProfile.Name)
			}
			m.profileValid = m.config.ValidateProfiles()
			m.inputMode = InputNone
			m.newProfile = config.Profile{}
			m.editIndex = -1
			m.completer.Clear()
			return m, nil
		}
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)

	if m.inputMode == InputProfilePath {
		m.completer.Update(m.textInput.Value())
	}

	return m, cmd
}

func (m Model) handleFilterInput(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc":
		m.filterText = ""
		m.inputMode = InputNone
		m.profileCursor = 0
		return m, nil
	case "enter":
		m.filterText = strings.TrimSpace(m.textInput.Value())
		m.inputMode = InputNone
		m.profileCursor = 0
		return m, nil
	}

	var cmd tea.Cmd
	m.textInput, cmd = m.textInput.Update(msg)
	m.filterText = m.textInput.Value()
	m.profileCursor = 0
	return m, cmd
}

func (m Model) handleConfirmMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "y", "Y", "enter":
		var cmd tea.Cmd
		switch m.confirmMode {
		case ConfirmDeleteProfile:
			name := m.confirmTarget
			m.config.RemoveProfile(m.confirmIndex)
			if err := m.config.Save(); err != nil {
				m.errorMsg = fmt.Sprintf("Failed to save config: %v", err)
			} else {
				m.statusMsg = fmt.Sprintf("Removed profile: %s", name)
			}
			m.profileValid = m.config.ValidateProfiles()
			if visible := len(m.visibleProfileIndices()); m.profileCursor >= visible {
				m.profileCursor = max(0, visible-1)
			}
		case ConfirmDisconnectSession:
			m.statusMsg = fmt.Sprintf("Disconnecting %s...", m.confirmTarget)
			cmd = m.disconnect(m.confirmPath)
		}
		m.confirmMode = ConfirmNone
		m.confirmTarget = ""
		m.confirmPath = ""
		m.confirmIndex = 0
		return m, cmd

	case "n", "N", "esc":
		m.confirmMode = ConfirmNone
		m.confirmTarget = ""
		m.confirmPath = ""
		m.confirmIndex = 0
		return m, nil
	}

	return m, nil
}

func (m Model) startAddProfile() (tea.Model, tea.Cmd) {
	m.inputMode = InputProfilePath
	m.editIndex = -1
	m.textInput.SetValue("")
	m.textInput.Placeholder = "Enter path to .ovpn file"
	m.textInput.Focus()
	m = m.clearMessages()
	return m, textinput.Blink
}

func (m Model) startFilter() (tea.Model, tea.Cmd) {
	m.inputMode = InputFilter
	m.textInput.SetValue(m.filterText)
	m.textInput.CursorEnd()
	m.textInput.Placeholder = "Filter profiles"
	m.textInput.Focus()
	m.completer.Clear()
	m = m.clearMessages()
	return m, textinput.Blink
}

func (m Model) startEditProfile() (tea.Model, tea.Cmd) {
	idx := m.selectedProfileIndex()
	if idx < 0 {
		return m, nil
	}
	current := m.config.Profiles[idx]
	m.inputMode = InputProfilePath
	m.editIndex = idx
	m.newProfile = current
	m.textInput.SetValue(CompactPath(current.Path))
	m.textInput.CursorEnd()
	m.textInput.Placeholder = "Path to .ovpn file"
	m.textInput.Focus()
	m.completer.Update(m.textInput.Value())
	m = m.clearMessages()
	return m, textinput.Blink
}

func (m Model) handleEnter() (tea.Model, tea.Cmd) {
	m = m.clearMessages()

	if m.currentView == ViewProfiles {
		idx := m.selectedProfileIndex()
		if idx < 0 {
			return m, nil
		}
		if idx >= len(m.profileValid) || !m.profileValid[idx] {
			m.errorMsg = "Config file not found"
			return m, nil
		}
		profile := m.config.Profiles[idx]

		if m.isProfileInUse(profile.Path, profile.Name) {
			m.errorMsg = fmt.Sprintf("'%s' is already connected", profile.Name)
			return m, nil
		}

		m.statusMsg = fmt.Sprintf("Connecting to %s...", profile.Name)
		m.loading = true
		m.loadingMsg = "Connecting..."
		return m, tea.Batch(m.spinner.Tick, m.connect(profile.Path))
	}

	if m.currentView == ViewSessions {
		if len(m.sessions) > 0 {
			m.loading = true
			m.loadingMsg = "Fetching stats..."
			return m, tea.Batch(m.spinner.Tick, m.fetchStats(m.sessions[m.sessionCursor].Path, false))
		}
	}

	return m, nil
}

// isProfileConnected checks if a profile is already connected by comparing
// full config paths, falling back to basename if openvpn3 doesn't have the
// full path available for an orphaned session. Callers may pass the profile
// name separately so managed profiles (which don't have filesystem paths)
// can be matched by openvpn3's reported Config name.
func (m Model) isProfileConnected(profilePath string) bool {
	return m.isProfileInUse(profilePath, "")
}

func (m Model) isProfileInUse(profilePath, profileName string) bool {
	profileBase := strings.TrimSuffix(baseName(profilePath), ".ovpn")
	for _, session := range m.sessions {
		if session.ConfigPath != "" && session.ConfigPath == profilePath {
			return true
		}
		if session.ConfigPath == "" && session.ConfigName == profileBase {
			return true
		}
		if profileName != "" && session.ConfigName == profileName {
			return true
		}
	}
	return false
}

func baseName(path string) string {
	if idx := strings.LastIndex(path, "/"); idx != -1 {
		return path[idx+1:]
	}
	return path
}

func (m Model) handleDelete() (tea.Model, tea.Cmd) {
	m = m.clearMessages()

	if m.currentView == ViewProfiles {
		idx := m.selectedProfileIndex()
		if idx >= 0 {
			m.confirmMode = ConfirmDeleteProfile
			m.confirmTarget = m.config.Profiles[idx].Name
			m.confirmIndex = idx
		}
		return m, nil
	}

	if m.currentView == ViewSessions {
		if len(m.sessions) > 0 {
			session := m.sessions[m.sessionCursor]
			m.confirmMode = ConfirmDisconnectSession
			m.confirmTarget = session.ConfigName
			m.confirmPath = session.Path
			m.confirmIndex = m.sessionCursor
		}
	}

	return m, nil
}

func (m Model) moveCursorUp() Model {
	if m.currentView == ViewProfiles {
		if m.profileCursor > 0 {
			m.profileCursor--
		}
	} else {
		if m.sessionCursor > 0 {
			m.sessionCursor--
		}
	}
	m.selectedStats = nil
	return m
}

func (m Model) moveCursorDown() Model {
	if m.currentView == ViewProfiles {
		if m.profileCursor < len(m.visibleProfileIndices())-1 {
			m.profileCursor++
		}
	} else {
		if m.sessionCursor < len(m.sessions)-1 {
			m.sessionCursor++
		}
	}
	m.selectedStats = nil
	return m
}

func (m Model) clearMessages() Model {
	m.statusMsg = ""
	m.errorMsg = ""
	m.toastGen++
	return m
}

// setStatus records a status message and schedules it to expire.
func (m *Model) setStatus(msg string) tea.Cmd {
	m.statusMsg = msg
	m.errorMsg = ""
	m.toastGen++
	return toastExpireCmd(m.toastGen)
}

// setError records an error message and schedules it to expire.
func (m *Model) setError(msg string) tea.Cmd {
	m.errorMsg = msg
	m.statusMsg = ""
	m.toastGen++
	return toastExpireCmd(m.toastGen)
}

func toastExpireCmd(gen int) tea.Cmd {
	return tea.Tick(toastDuration, func(time.Time) tea.Msg {
		return toastExpireMsg{gen: gen}
	})
}

// --- commands -------------------------------------------------------------

func (m Model) refreshSessions(silent bool) tea.Cmd {
	return func() tea.Msg {
		sessions, err := m.client.ListSessions()
		return sessionRefreshMsg{sessions: sessions, err: err, silent: silent}
	}
}

func (m Model) fetchStats(path string, silent bool) tea.Cmd {
	return func() tea.Msg {
		stats, err := m.client.GetSessionStats(path)
		return statsRefreshMsg{stats: stats, err: err, silent: silent}
	}
}

func (m Model) connect(configPath string) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		err := m.client.Connect(ctx, configPath)
		return connectMsg{err: err}
	}
}

func (m Model) restart(sessionPath string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.Restart(sessionPath)
		return restartMsg{err: err}
	}
}

func (m Model) fetchConfigs() tea.Cmd {
	return func() tea.Msg {
		configs, err := m.client.ListConfigs()
		return importConfigsMsg{configs: configs, err: err}
	}
}

func (m Model) disconnect(sessionPath string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.Disconnect(sessionPath)
		return disconnectMsg{err: err}
	}
}

func (m Model) pause(sessionPath string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.Pause(sessionPath)
		return pauseMsg{err: err, resume: false}
	}
}

func (m Model) resume(sessionPath string) tea.Cmd {
	return func() tea.Msg {
		err := m.client.Resume(sessionPath)
		return pauseMsg{err: err, resume: true}
	}
}

// --- view -----------------------------------------------------------------

func (m Model) View() string {
	var b strings.Builder

	b.WriteString(m.styles.Title.Render("OpenVPN3 TUI"))
	b.WriteString("\n")

	b.WriteString(m.renderTabs())
	b.WriteString("\n\n")

	if m.logVisible {
		b.WriteString(m.renderLog())
		return b.String()
	}

	if m.confirmMode != ConfirmNone {
		b.WriteString(m.renderConfirmMode())
		return b.String()
	}

	if m.inputMode != InputNone && m.inputMode != InputFilter {
		b.WriteString(m.renderInputMode())
		return b.String()
	}

	if m.inputMode == InputFilter {
		b.WriteString(m.renderFilterPrompt())
		b.WriteString("\n")
	}

	if m.currentView == ViewProfiles {
		b.WriteString(m.renderProfiles())
	} else {
		b.WriteString(m.renderSessions())
	}

	if m.loading {
		b.WriteString("\n")
		b.WriteString(fmt.Sprintf("%s %s", m.spinner.View(), m.loadingMsg))
	}

	if m.errorMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.styles.Error.Render(m.errorMsg))
	}
	if m.statusMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.styles.Success.Render(m.statusMsg))
	}

	b.WriteString("\n")
	b.WriteString(m.renderHelp())

	return b.String()
}

func (m Model) renderTabs() string {
	var tabs []string

	if m.currentView == ViewProfiles {
		tabs = append(tabs, m.styles.ActiveTab.Render("Profiles"))
		tabs = append(tabs, m.styles.InactiveTab.Render("Sessions"))
	} else {
		tabs = append(tabs, m.styles.InactiveTab.Render("Profiles"))
		tabs = append(tabs, m.styles.ActiveTab.Render("Sessions"))
	}

	return strings.Join(tabs, "  ")
}

func (m Model) renderInputMode() string {
	var b strings.Builder

	prefix := "Add Profile"
	if m.editIndex >= 0 {
		prefix = "Edit Profile"
	}
	title := prefix + " - Enter Path"
	if m.inputMode == InputProfileName {
		title = prefix + " - Enter Name"
	}

	b.WriteString(m.styles.Subtitle.Render(title))
	b.WriteString("\n")
	b.WriteString(m.textInput.View())
	b.WriteString("\n")

	if m.inputMode == InputProfilePath && m.completer.HasSuggestions() {
		b.WriteString("\n")
		suggestions := m.completer.Suggestions()
		selectedIdx := m.completer.SelectedIndex()

		for i, suggestion := range suggestions {
			displayPath := CompactPath(suggestion)
			if i == selectedIdx {
				b.WriteString(m.styles.SuggestionSelected.Render("  > " + displayPath))
			} else {
				b.WriteString(m.styles.Suggestion.Render("    " + displayPath))
			}
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	if m.inputMode == InputProfilePath {
		b.WriteString(m.styles.Help.Render("tab: complete • enter: confirm • esc: cancel"))
	} else {
		b.WriteString(m.styles.Help.Render("enter: confirm • esc: cancel"))
	}

	if m.errorMsg != "" {
		b.WriteString("\n")
		b.WriteString(m.styles.Error.Render(m.errorMsg))
	}

	return m.styles.Box.Render(b.String())
}

func (m Model) renderFilterPrompt() string {
	var b strings.Builder
	b.WriteString(m.styles.Subtitle.Render("Filter"))
	b.WriteString("\n")
	b.WriteString("/ ")
	b.WriteString(m.textInput.View())
	b.WriteString("\n")
	b.WriteString(m.styles.Help.Render("enter: apply • esc: clear"))
	return b.String()
}

func (m Model) renderConfirmMode() string {
	var b strings.Builder

	var title, question string
	switch m.confirmMode {
	case ConfirmDisconnectSession:
		title = "Confirm Disconnect"
		question = fmt.Sprintf("Disconnect session '%s'?", m.confirmTarget)
	default:
		title = "Confirm Delete"
		question = fmt.Sprintf("Delete profile '%s'?", m.confirmTarget)
	}

	b.WriteString(m.styles.Subtitle.Render(title))
	b.WriteString("\n\n")
	b.WriteString(question)
	b.WriteString("\n\n")
	b.WriteString(m.styles.Help.Render("y/enter: confirm • n/esc: cancel"))

	return m.styles.Box.Render(b.String())
}

func (m Model) renderProfiles() string {
	var b strings.Builder

	if len(m.config.Profiles) == 0 {
		b.WriteString(m.styles.Subtitle.Render("No profiles configured"))
		b.WriteString("\n")
		b.WriteString("Press 'a' to add a profile")
		return b.String()
	}

	if m.filterText != "" {
		b.WriteString(m.styles.Help.Render(fmt.Sprintf("filter: /%s  (esc while filtering to clear)", m.filterText)))
		b.WriteString("\n")
	}

	visible := m.visibleProfileIndices()
	if len(visible) == 0 {
		b.WriteString(m.styles.Subtitle.Render("No profiles match filter"))
		b.WriteString("\n")
		return b.String()
	}

	start, end := visibleWindow(len(visible), m.profileCursor, m.listCapacity())
	if start > 0 {
		b.WriteString(m.styles.Help.Render(fmt.Sprintf("  ↑ %d more", start)))
		b.WriteString("\n")
	}

	for vi := start; vi < end; vi++ {
		i := visible[vi]
		profile := m.config.Profiles[i]
		cursor := "  "
		if vi == m.profileCursor {
			cursor = "> "
		}

		isConnected := m.isProfileInUse(profile.Path, profile.Name)
		suffix := ""
		if profile.Managed {
			suffix = " (managed)"
		}
		line := fmt.Sprintf("%s%s%s", cursor, profile.Name, suffix)

		if vi == m.profileCursor {
			b.WriteString(m.styles.Selected.Render(line))
			if isConnected {
				b.WriteString(" ")
				b.WriteString(m.styles.Connected.Render("[connected]"))
			}
		} else if i < len(m.profileValid) && !m.profileValid[i] {
			b.WriteString(m.styles.Invalid.Render(line + " (file not found)"))
		} else if isConnected {
			b.WriteString(m.styles.Normal.Render(line))
			b.WriteString(" ")
			b.WriteString(m.styles.Connected.Render("[connected]"))
		} else {
			b.WriteString(m.styles.Normal.Render(line))
		}
		b.WriteString("\n")
	}

	if end < len(visible) {
		b.WriteString(m.styles.Help.Render(fmt.Sprintf("  ↓ %d more", len(visible)-end)))
		b.WriteString("\n")
	}

	return b.String()
}

func (m Model) renderSessions() string {
	var b strings.Builder

	if len(m.sessions) == 0 {
		b.WriteString(m.styles.Subtitle.Render("No active sessions"))
		return b.String()
	}

	capacity := m.listCapacity()
	if m.selectedStats != nil {
		capacity = max(3, capacity-8) // leave room for stats box
	}
	start, end := visibleWindow(len(m.sessions), m.sessionCursor, capacity)
	if start > 0 {
		b.WriteString(m.styles.Help.Render(fmt.Sprintf("  ↑ %d more", start)))
		b.WriteString("\n")
	}

	for i := start; i < end; i++ {
		session := m.sessions[i]
		cursor := "  "
		if i == m.sessionCursor {
			cursor = "> "
		}

		status := session.Status
		var statusStyled string
		switch {
		case strings.Contains(strings.ToLower(status), "connected"):
			statusStyled = m.styles.Connected.Render(status)
		case strings.Contains(strings.ToLower(status), "paused"):
			statusStyled = m.styles.Paused.Render(status)
		default:
			statusStyled = m.styles.Disconnected.Render(status)
		}

		name := fmt.Sprintf("%s%s", cursor, session.ConfigName)
		if i == m.sessionCursor {
			b.WriteString(m.styles.Selected.Render(name))
		} else {
			b.WriteString(m.styles.Normal.Render(name))
		}
		b.WriteString(" [")
		b.WriteString(statusStyled)
		b.WriteString("]")
		b.WriteString("\n")
	}

	if end < len(m.sessions) {
		b.WriteString(m.styles.Help.Render(fmt.Sprintf("  ↓ %d more", len(m.sessions)-end)))
		b.WriteString("\n")
	}

	if m.selectedStats != nil && m.sessionCursor < len(m.sessions) {
		b.WriteString(m.renderStats())
	}

	return b.String()
}

func (m Model) renderStats() string {
	stats := m.selectedStats
	session := m.sessions[m.sessionCursor]
	var sb strings.Builder

	ipv4, ipv6 := openvpn.TunnelIPs(session.Device)

	if session.Device != "" {
		sb.WriteString(fmt.Sprintf("Device:      %s\n", session.Device))
	}
	if ipv4 != "" {
		sb.WriteString(fmt.Sprintf("Tunnel IPv4: %s\n", ipv4))
	}
	if ipv6 != "" {
		sb.WriteString(fmt.Sprintf("Tunnel IPv6: %s\n", ipv6))
	}
	if session.ConnectedTo != "" {
		sb.WriteString(fmt.Sprintf("Remote:      %s\n", session.ConnectedTo))
	}
	if session.Created != "" {
		sb.WriteString(fmt.Sprintf("Connected:   %s\n", session.Created))
	}
	sb.WriteString(fmt.Sprintf("Bytes In:    %s\n", stats.BytesIn))
	sb.WriteString(fmt.Sprintf("Bytes Out:   %s\n", stats.BytesOut))
	sb.WriteString(fmt.Sprintf("Packets In:  %s\n", stats.PacketsIn))
	sb.WriteString(fmt.Sprintf("Packets Out: %s", stats.PacketsOut))

	return m.styles.StatsBox.Render(sb.String())
}

func (m Model) renderLog() string {
	var b strings.Builder
	b.WriteString(m.styles.Subtitle.Render("Session log (live)"))
	b.WriteString("\n")
	if m.logSessionPath != "" {
		b.WriteString(m.styles.Help.Render(m.logSessionPath))
		b.WriteString("\n")
	}
	b.WriteString("\n")

	maxLines := 25
	if m.height > 10 {
		maxLines = m.height - 8
	}
	lines := m.logLines
	if len(lines) > maxLines {
		lines = lines[len(lines)-maxLines:]
	}
	if len(lines) == 0 {
		b.WriteString(m.styles.Help.Render("Waiting for events... (openvpn3 log streams events as they occur)"))
		b.WriteString("\n")
	} else {
		for _, line := range lines {
			b.WriteString(line)
			b.WriteString("\n")
		}
	}

	b.WriteString("\n")
	b.WriteString(m.styles.Help.Render("l/esc: close • c: clear • q: quit"))
	return b.String()
}

func (m Model) renderHelp() string {
	var help string
	if m.currentView == ViewProfiles {
		help = "tab: switch • j/k: nav • enter: connect • a: add • e: edit • i: import • /: filter • d: delete • r: refresh • q: quit"
	} else {
		help = "tab: switch • j/k: nav • enter/s: stats • p: pause • P: resume • R: reconnect • l: log • d: disconnect • r: refresh • q: quit"
	}
	style := m.styles.Help
	if m.width > 0 {
		style = style.Width(m.width)
	}
	return style.Render(help)
}

// visibleProfileIndices returns indices into config.Profiles that match the
// active filter. With no filter, returns every index in order.
func (m Model) visibleProfileIndices() []int {
	if m.filterText == "" {
		out := make([]int, len(m.config.Profiles))
		for i := range out {
			out[i] = i
		}
		return out
	}
	lower := strings.ToLower(m.filterText)
	var out []int
	for i, p := range m.config.Profiles {
		if strings.Contains(strings.ToLower(p.Name), lower) {
			out = append(out, i)
		}
	}
	return out
}

// selectedProfileIndex returns the real index into config.Profiles of the row
// currently highlighted, or -1 if nothing is visible.
func (m Model) selectedProfileIndex() int {
	visible := m.visibleProfileIndices()
	if len(visible) == 0 || m.profileCursor < 0 || m.profileCursor >= len(visible) {
		return -1
	}
	return visible[m.profileCursor]
}

// listCapacity returns how many list rows fit in the current terminal, after
// reserving space for the title, tabs, help line and message toasts. Falls
// back to a sensible default when WindowSize hasn't arrived yet.
func (m Model) listCapacity() int {
	if m.height <= 0 {
		return 15
	}
	reserved := 7 // title + tabs + spacing + help + one message line
	capacity := m.height - reserved
	if capacity < 3 {
		return 3
	}
	return capacity
}

// visibleWindow returns the half-open [start, end) range of indices to
// display so that cursor is kept in view.
func visibleWindow(total, cursor, capacity int) (int, int) {
	if total <= capacity {
		return 0, total
	}
	start := cursor - capacity/2
	if start < 0 {
		start = 0
	}
	if start+capacity > total {
		start = total - capacity
	}
	return start, start + capacity
}
