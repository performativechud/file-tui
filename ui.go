package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

type uiState int

const (
	stEmpty uiState = iota
	stReady
	stRunning
	stDone
	stError
)

type tickMsg struct{}
type infoMsg struct{ text string }
type progressMsg Progress
type suggMsg struct {
	id   int
	path string
	sugg []suggestion
}
type doneMsg struct {
	res Result
	err error
}

type hit struct {
	y int
	i int
}

type model struct {
	cfg   *Config
	tools *Tools

	width, height int
	vOffset       int // vertical offset for centered content
	in            string

	src  string
	kind Kind
	info string
	size int64

	all        []Target
	targets    []Target
	sel        int
	showLocked bool
	compact    bool // denser target list for small terminals
	preset     *PresetConfig // active conversion preset

	st         uiState
	out        string
	base       string
	prog       Progress
	res        Result
	errText    string
	toastText  string
	toastUntil time.Time

	spin    int
	pulse   int
	send    func(tea.Msg)
	cancel  func()
	started time.Time

	// Autocomplete state (empty state only).
	suggestions []suggestion
	selSugg     int
	suggReqID   int // request ID for stale-result prevention

	// Help state.
	showHelp  bool
	helpPulse int // pulse at which help was opened
	helpPage  int // 0 = empty state, 1 = other modes

	hits []hit

	// Paste buffer for terminals that send paste character-by-character (e.g., Hermes).
	pasteBuf    strings.Builder
	pasteBufTimer *time.Timer
}

func newModel(initial string, tools *Tools, cfg *Config, preset *PresetConfig) *model {
	if cfg == nil {
		cfg = DefaultConfig()
	}
	m := &model{cfg: cfg, tools: tools, width: 100, height: 32, showLocked: cfg.UI.ShowLockedDefault}
	applyTheme(cfg.UI.Theme)
	m.compact = cfg.UI.CompactMode
	if initial != "" {
		p, err := resolvePath(initial)
		if err != nil {
			m.toast(err.Error())
		} else {
			m.loadResolved(p, preset)
		}
	}
	return m
}

func (m *model) loadResolved(p string, preset *PresetConfig) {
	k, err := detectFile(p)
	if err != nil {
		m.toast("cannot read: " + err.Error())
		return
	}
	fi, err := os.Stat(p)
	if err != nil {
		m.toast("cannot read: " + err.Error())
		return
	}
	if fi.IsDir() {
		m.toast("that is a directory, drop a file")
		return
	}
	m.src, m.kind = p, k
	m.size = fi.Size()
	m.all = reorderTargets(targetsFor(k, m.tools), m.cfg.Tools.Prefer)
	m.preset = preset
	if preset != nil && len(preset.Targets) > 0 {
		m.filterPresetTargets()
	}
	m.showLocked = false
	m.rebuild()
	m.st = stReady
	m.errText = ""
	m.in = p
	m.prog = Progress{Percent: -1}
}

// filterPresetTargets keeps only targets whose extension is in the preset.
func (m *model) filterPresetTargets() {
	if m.preset == nil || len(m.preset.Targets) == 0 {
		return
	}
	filtered := m.all[:0]
	presetTargets := make(map[string]bool)
	for _, t := range m.preset.Targets {
		presetTargets[t] = true
	}
	for _, t := range m.all {
		if presetTargets[t.Ext] {
			filtered = append(filtered, t)
		}
	}
	m.all = filtered
}

// reorderTargets ranks targets whose engine appears in prefer earlier in the
// list; engines not listed keep their relative order after listed ones.
func reorderTargets(all []Target, prefer []string) []Target {
	if len(prefer) == 0 {
		return all
	}
	rank := make(map[string]int, len(prefer))
	for i, e := range prefer {
		rank[e] = i
	}
	sorted := append([]Target(nil), all...)
	sort.SliceStable(sorted, func(i, j int) bool {
		ri, oki := rank[sorted[i].Engine]
		rj, okj := rank[sorted[j].Engine]
		if oki && okj {
			return ri < rj
		}
		if oki {
			return true
		}
		if okj {
			return false
		}
		return false
	})
	return sorted
}

// size is kept apart from Result so the card can show it before converting.
func (m *model) rebuild() {
	// Remember the previously selected target's extension to preserve selection.
	var prevExt string
	if m.sel >= 0 && m.sel < len(m.targets) {
		prevExt = m.targets[m.sel].Ext
	}

	m.targets = nil
	for _, t := range m.all {
		if ok, _ := t.Available(m.tools); ok || m.showLocked {
			m.targets = append(m.targets, t)
		}
	}
	if len(m.targets) == 0 {
		m.sel = 0
		m.out = ""
		return
	}
	if m.sel >= len(m.targets) {
		m.sel = len(m.targets) - 1
	}
	if m.sel < 0 {
		m.sel = 0
	}
	// Try to restore selection to the same extension if it still exists.
	if prevExt != "" {
		for i, t := range m.targets {
			if t.Ext == prevExt {
				m.sel = i
				break
			}
		}
	} else {
		// Fallback: select first available target.
		for i, t := range m.targets {
			if ok, _ := t.Available(m.tools); ok {
				m.sel = i
				break
			}
		}
	}
	m.refreshOut()
}

func (m *model) refreshOut() {
	if len(m.targets) == 0 {
		m.out, m.base = "", ""
		return
	}
	m.out, m.base = planFor(m.src, m.targets[m.sel], m.cfg)
}

func (m *model) move(d int) {
	if len(m.targets) == 0 {
		return
	}
	m.sel = (m.sel + d + len(m.targets)) % len(m.targets)
	m.refreshOut()
}

func (m *model) reset() {
	m.src, m.kind, m.info = "", Kind{}, ""
	m.all, m.targets, m.sel = nil, nil, 0
	m.showLocked = false
	m.preset = nil
	m.st = stEmpty
	m.in = ""
	m.suggestions = nil
	m.selSugg = 0
	m.out, m.base = "", ""
	m.errText = ""
	m.prog = Progress{Percent: -1}
	m.res = Result{}
	m.toastText = ""
	m.toastUntil = time.Time{}
	m.size = 0
	m.showHelp = false
	m.helpPulse = 0
	m.helpPage = 0
	// Clear paste buffer.
	m.pasteBuf.Reset()
	if m.pasteBufTimer != nil {
		m.pasteBufTimer.Stop()
		m.pasteBufTimer = nil
	}
}

func (m *model) toast(s string) {
	m.toastText = s
	m.toastUntil = time.Now().Add(4 * time.Second)
}

func (m *model) Init() tea.Cmd {
	return tea.Batch(tickCmd(), m.infoCmd())
}

func tickCmd() tea.Cmd {
	return tea.Tick(110*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

func (m *model) infoCmd() tea.Cmd {
	if m.src == "" {
		return nil
	}
	src, kind, tools := m.src, m.kind, m.tools
	return func() tea.Msg {
		return infoMsg{text: probeInfo(src, kind, tools)}
	}
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
	case tickMsg:
		m.spin++
		m.pulse++
		if m.toastText != "" && time.Now().After(m.toastUntil) {
			m.toastText = ""
		}
		// Auto-close help after 3 pulses (~330ms).
		if m.showHelp && m.pulse-m.helpPulse >= 3 {
			m.showHelp = false
		}
		// Process paste buffer if it has content and timer expired.
		if m.pasteBufTimer != nil && m.pasteBuf.Len() > 0 {
			m.tryProcessPasteBuffer()
		}
		return m, tickCmd()
	case infoMsg:
		m.info = msg.text
	case suggMsg:
		// Only apply results if the request ID matches (prevents stale results).
		if msg.id == m.suggReqID {
			m.suggestions = msg.sugg
			m.selSugg = 0
		}
	case progressMsg:
		m.prog = Progress(msg)
	case doneMsg:
		m.cancel = nil
		if msg.err != nil {
			if errors.Is(msg.err, context.Canceled) {
				m.st = stReady
				m.toast("cancelled")
			} else {
				m.st = stError
				m.errText = msg.err.Error()
			}
		} else {
			m.st = stDone
			m.res = msg.res
		}
	case tea.KeyMsg:
		return m, m.key(msg)
	case tea.MouseMsg:
		return m, m.mouse(msg)
	}
	return m, nil
}

func (m *model) key(msg tea.KeyMsg) tea.Cmd {
	// F1 toggles help; auto-closes after a few pulses.
	if msg.Type == tea.KeyF1 {
		if !m.showHelp {
			m.showHelp = true
			m.helpPulse = m.pulse
			// Choose page based on current mode.
			if m.st == stEmpty {
				m.helpPage = 0
			} else {
				m.helpPage = 1
			}
		} else {
			m.showHelp = false
		}
	}
	// Ignore all other keys while help is showing.
	if m.showHelp {
		return nil
	}
	if msg.Type == tea.KeyCtrlC {
		// During a running conversion, Ctrl+C cancels instead of quitting so
		// the footer's "ctrl+c · cancel" hint matches behavior. Outside of
		// stRunning it remains the standard quit signal.
		if m.st == stRunning && m.cancel != nil {
			m.cancel()
			return nil
		}
		return tea.Quit
	}
	switch m.st {
	case stEmpty:
		// Handle suggestion navigation when suggestions are visible.
		if len(m.suggestions) > 0 {
			switch msg.Type {
			case tea.KeyUp:
				m.selSugg = (m.selSugg - 1 + len(m.suggestions)) % len(m.suggestions)
				return nil
			case tea.KeyDown:
				m.selSugg = (m.selSugg + 1) % len(m.suggestions)
				return nil
			case tea.KeyTab:
				if m.selSugg < len(m.suggestions) {
					m.in = m.suggestions[m.selSugg].path
					m.suggReqID++
					return fetchSuggestions(m.suggReqID, m.in)
				}
				return nil
			case tea.KeyEsc:
				m.suggestions = nil
				m.selSugg = 0
				return nil
			case tea.KeyEnter:
				if m.selSugg < len(m.suggestions) {
					s := m.suggestions[m.selSugg]
					if s.isDir {
						m.in = s.path
						m.suggReqID++
						return fetchSuggestions(m.suggReqID, m.in)
					}
					p, err := resolvePath(s.path)
					if err != nil {
						m.toast(err.Error())
						return nil
					}
					m.loadResolved(p, m.preset)
					m.suggestions = nil
					return m.infoCmd()
				}
				p, err := resolvePath(m.in)
				if err != nil {
					m.toast(err.Error())
					return nil
				}
				m.loadResolved(p, m.preset)
				m.suggestions = nil
				return m.infoCmd()
			}
		}
		switch msg.Type {
		case tea.KeyEnter:
			p, err := resolvePath(m.in)
			if err != nil {
				m.toast(err.Error())
				return nil
			}
			m.loadResolved(p, m.preset)
			m.suggestions = nil
			return m.infoCmd()
		case tea.KeyBackspace:
			r := []rune(m.in)
			if len(r) > 0 {
				m.in = string(r[:len(r)-1])
			}
			m.suggReqID++
			return fetchSuggestions(m.suggReqID, m.in)
		case tea.KeyEsc:
			if len(m.suggestions) > 0 {
				m.suggestions = nil
				m.selSugg = 0
				return nil
			}
			return tea.Quit
		case tea.KeyRunes:
			// Bracketed paste (drag-and-drop or ctrl+shift+v): resolve
			// the entire paste as a file path immediately.
			if msg.Paste && len(msg.Runes) > 0 {
				m.suggestions = nil
				p, err := resolvePath(string(msg.Runes))
				if err != nil {
					m.toast(err.Error())
					return nil
				}
				m.loadResolved(p, m.preset)
				return m.infoCmd()
			}
			// Fallback: some terminals don't send bracketed paste but still
			// deliver a large pasted chunk as a single KeyRunes. If the text
			// looks like a file path (contains /, ~, or file://), try it.
			if !msg.Paste && len(msg.Runes) > 3 {
				text := string(msg.Runes)
				if strings.Contains(text, "/") || strings.Contains(text, "~") || strings.HasPrefix(strings.ToLower(text), "file://") {
					m.suggestions = nil
					p, err := resolvePath(text)
					if err == nil {
						m.loadResolved(p, m.preset)
						return m.infoCmd()
					}
					// If it fails, fall through to normal input handling.
				}
			}
			// Character-by-character paste accumulation (e.g., Hermes).
			// Accumulate runes into pasteBuf; try to resolve when a pause
			// is detected (via timer in tickMsg) or a non-path char arrives.
			if !msg.Paste && len(msg.Runes) > 0 {
				// If we're already accumulating a paste buffer, or this chunk
				// looks like it could be part of a path, accumulate it.
				// Only fall through to normal input if we're NOT accumulating.
				if m.pasteBuf.Len() > 0 {
					// Already accumulating — add to buffer and process.
					m.pasteBuf.WriteString(string(msg.Runes))
					if m.pasteBufTimer != nil {
						m.pasteBufTimer.Stop()
					}
					m.pasteBufTimer = time.AfterFunc(50*time.Millisecond, func() {
						if m.send != nil {
							m.send(tickMsg{})
						}
					})
					m.flushPasteBufferIfComplete(msg.Runes)
					return nil // Don't leak paste chars into m.in
				}
				text := string(msg.Runes)
				// Detect start of a path: contains / or ~, or starts with file://
				if strings.ContainsAny(text, "/~") || strings.HasPrefix(strings.ToLower(text), "file://") {
					// Looks like start of a path — start accumulating.
					m.pasteBuf.WriteString(text)
					if m.pasteBufTimer != nil {
						m.pasteBufTimer.Stop()
					}
					m.pasteBufTimer = time.AfterFunc(50*time.Millisecond, func() {
						if m.send != nil {
							m.send(tickMsg{})
						}
					})
					m.flushPasteBufferIfComplete(msg.Runes)
					return nil // Don't leak paste chars into m.in
				}
			}
			// Normal typed input (not part of a paste).
			m.in += strings.ReplaceAll(string(msg.Runes), "\n", " ")
			m.suggReqID++
			return fetchSuggestions(m.suggReqID, m.in)
		case tea.KeySpace:
			m.in += " "
			m.suggReqID++
			return fetchSuggestions(m.suggReqID, m.in)
		}

	case stReady:
		switch {
		case msg.Type == tea.KeyUp:
			m.move(-1)
		case msg.Type == tea.KeyDown:
			m.move(1)
		case msg.Type == tea.KeyEnter:
			return m.start()
		case msg.Type == tea.KeyTab:
			m.showLocked = !m.showLocked
			m.rebuild()
			if m.showLocked {
				m.toast("showing locked targets · tab to hide")
			}
		case msg.Type == tea.KeyEsc:
			m.reset()
		case msg.Type == tea.KeyRunes && msg.String() == "q":
			return tea.Quit
		case msg.Type == tea.KeyRunes && msg.Paste && len(msg.Runes) > 0:
			// Bracketed paste (drag-and-drop): replace current file.
			p, err := resolvePath(string(msg.Runes))
			if err != nil {
				m.toast(err.Error())
				return nil
			}
			m.loadResolved(p, m.preset)
			return m.infoCmd()
		case msg.Type == tea.KeyRunes && !msg.Paste && len(msg.Runes) > 3:
			// Fallback: non-bracketed paste that looks like a path.
			text := string(msg.Runes)
			if strings.Contains(text, "/") || strings.Contains(text, "~") || strings.HasPrefix(strings.ToLower(text), "file://") {
				p, err := resolvePath(text)
				if err == nil {
					m.loadResolved(p, m.preset)
					return m.infoCmd()
				}
			}
		case msg.Type == tea.KeyRunes && !msg.Paste && len(msg.Runes) > 0:
			// Character-by-character paste accumulation (e.g., Hermes).
			if m.pasteBuf.Len() > 0 {
				m.pasteBuf.WriteString(string(msg.Runes))
				if m.pasteBufTimer != nil {
					m.pasteBufTimer.Stop()
				}
				m.pasteBufTimer = time.AfterFunc(50*time.Millisecond, func() {
					if m.send != nil {
						m.send(tickMsg{})
					}
				})
				m.flushPasteBufferIfComplete(msg.Runes)
				return nil // Don't process as regular key
			}
			text := string(msg.Runes)
			if strings.ContainsAny(text, "/~") || strings.HasPrefix(strings.ToLower(text), "file://") {
				m.pasteBuf.WriteString(text)
				if m.pasteBufTimer != nil {
					m.pasteBufTimer.Stop()
				}
				m.pasteBufTimer = time.AfterFunc(50*time.Millisecond, func() {
					if m.send != nil {
						m.send(tickMsg{})
					}
				})
				m.flushPasteBufferIfComplete(msg.Runes)
				return nil // Don't process as regular key
			}
		}

	case stRunning:
		if msg.Type == tea.KeyEsc {
			if m.cancel != nil {
				m.cancel()
			}
			m.toast("cancelling…")
		}

	case stDone:
		switch {
		case msg.Type == tea.KeyEsc:
			m.reset()
		case msg.Type == tea.KeyRunes && msg.String() == "o":
			openFolder(filepath.Dir(m.src))
		case msg.Type == tea.KeyRunes && msg.String() == "q":
			return tea.Quit
		}

	case stError:
		switch {
		case msg.Type == tea.KeyRunes && msg.String() == "r":
			return m.start()
		case msg.Type == tea.KeyEsc:
			m.reset()
		case msg.Type == tea.KeyRunes && msg.String() == "q":
			return tea.Quit
		}
	}
	return nil
}

func (m *model) mouse(msg tea.MouseMsg) tea.Cmd {
	if msg.Action != tea.MouseActionPress {
		return nil
	}
	switch msg.Button {
	case tea.MouseButtonWheelUp:
		if m.st == stReady {
			m.move(-1)
		}
	case tea.MouseButtonWheelDown:
		if m.st == stReady {
			m.move(1)
		}
	case tea.MouseButtonLeft:
		if m.st != stReady {
			return nil
		}
		for _, h := range m.hits {
			if msg.Y == h.y {
				if m.sel == h.i {
					return m.start()
				}
				m.sel = h.i
				m.refreshOut()
				return nil
			}
		}
	}
	return nil
}

func (m *model) start() tea.Cmd {
	if len(m.targets) == 0 {
		m.toast("no targets available")
		return nil
	}
	t := m.targets[m.sel]
	if ok, reason := t.Available(m.tools); !ok {
		m.toast(reason)
		return nil
	}
	out, base := planFor(m.src, t, m.cfg)
	m.out, m.base = out, base
	m.st = stRunning
	m.prog = Progress{Percent: -1, Label: toolName(t)}
	m.started = time.Now()
	m.errText = ""
	send := m.send
	src, kind := m.src, m.kind

	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel

	return func() tea.Msg {
		res, err := convert(ctx, src, kind, t, out, base, func(p Progress) {
			if send != nil {
				send(progressMsg(p))
			}
		}, m.cfg, m.preset)
		return doneMsg{res: res, err: err}
	}
}

func (m *model) View() string {
	m.hits = nil
	w := m.contentWidth()

	// If help is shown, render it as a centered overlay and return early.
	if m.showHelp {
		return m.helpView(w)
	}

	var lines []string
	lines = append(lines, m.header(w))

	switch m.st {
	case stEmpty:
		lines = append(lines, "", m.emptyZone(w), "", m.inputLine(w))
		if len(m.suggestions) > 0 {
			lines = append(lines, "")
			// Window the suggestion list so it never exceeds terminal height.
			visible := m.height - len(lines) - 4
			if visible < 3 {
				visible = 3
			}
			if visible > len(m.suggestions) {
				visible = len(m.suggestions)
			}
			start := 0
			if m.selSugg >= visible {
				start = m.selSugg - visible + 1
			}
			end := start + visible
			if end > len(m.suggestions) {
				end = len(m.suggestions)
			}
			for i := start; i < end; i++ {
				s := m.suggestions[i]
				mark := "  "
				if i == m.selSugg {
					mark = "▸ "
				}
				style := styleMuted
				if i == m.selSugg {
					style = styleAccent
				}
				lines = append(lines, style.Render(mark+s.name))
			}
			if len(m.suggestions) > visible {
				lines = append(lines, styleMuted.Render(fmt.Sprintf("  %d of %d", m.selSugg+1, len(m.suggestions))))
			}
		}
	case stDone:
		lines = append(lines, "")
		lines = append(lines, m.sourceSection(w)...)
		lines = append(lines, "", "", m.resultSection(w))
	case stError:
		lines = append(lines, "")
		lines = append(lines, m.sourceSection(w)...)
		lines = append(lines, "", "")
		firstRowY := lipgloss.Height(strings.Join(lines, "\n"))
		lines = append(lines, m.targetsSection(w, firstRowY))
		lines = append(lines, "", styleError.Render("✗  "+trunc(m.errText, w)))
	default:
		lines = append(lines, "")
		lines = append(lines, m.sourceSection(w)...)
		lines = append(lines, "", "")
		firstRowY := lipgloss.Height(strings.Join(lines, "\n"))
		panel := m.targetsSection(w, firstRowY)
		lines = append(lines, panel)
		if m.st == stRunning {
			lines = append(lines, "", m.progressLine(w))
		} else {
			lines = append(lines, "", m.outputLine(w))
		}
	}

	if m.toastText != "" {
		lines = append(lines, "", styleWarning.Render("! "+trunc(m.toastText, w)))
	}
	lines = append(lines, "", "", m.footer(w))

	frame := strings.Join(lines, "\n")
	placed := m.place(frame) // computes and stores vOffset
	// Adjust hitbox y-coordinates by the vertical centering offset so
	// mouse clicks land on the correct row after vertical centering.
	for i := range m.hits {
		m.hits[i].y += m.vOffset
	}
	return placed
}

func (m *model) place(frame string) string {
	fh := lipgloss.Height(frame)
	h := m.height
	if h < fh {
		h = fh
	}
	if m.width <= 0 {
		return frame
	}
	// Center the content block both horizontally and vertically within the
	// available terminal area. lipgloss.Place with Center vertical alignment
	// handles the vertical offset; we also store it so hitboxes can be adjusted.
	m.vOffset = (h - fh) / 2
	if m.vOffset < 0 {
		m.vOffset = 0
	}
	return lipgloss.Place(m.width, h, lipgloss.Center, lipgloss.Center, frame)
}

// helpView renders a man-page style help overlay with mode-specific shortcuts.
// Page 0: empty state help. Page 1: ready/running/done/error help.
func (m *model) helpView(w int) string {
	var lines []string

	// Title bar with pulsing accent.
	titleStyle := styleAccent
	if (m.pulse/3)%2 == 1 {
		titleStyle = stylePrimary
	}
	title := titleStyle.Render("╭─ help ─────────────────────────────╮")
	lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, title))

	if m.helpPage == 0 {
		// Empty state help.
		lines = append(lines,
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleMuted.Render("│ drop a file or paste a path        │")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleDim.Render("├──────────────────────────────────────┤")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, ""),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("enter")+styleMuted.Render("  load file")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("ctrl+c")+styleMuted.Render("  quit")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, ""),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleDim.Render("│ type to filter, tab to complete      │")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleDim.Render("│ ↑↓ to navigate, esc to clear         │")),
		)
	} else {
		// Ready/Running/Done/Error help.
		lines = append(lines,
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleMuted.Render("│ convert menu                         │")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleDim.Render("├──────────────────────────────────────┤")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, ""),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("↑↓")+styleMuted.Render("  select target")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("enter")+styleMuted.Render("  start conversion")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("tab")+styleMuted.Render("  toggle locked targets")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("esc")+styleMuted.Render("  new file / cancel")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("o")+styleMuted.Render("  open output folder (done)")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("r")+styleMuted.Render("  retry (error)")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("ctrl+c")+styleMuted.Render("  cancel / quit")),
			lipgloss.PlaceHorizontal(w, lipgloss.Center, styleAccent.Render("q")+styleMuted.Render("  quit")),
		)
	}

	lines = append(lines, "")
	// Bottom hint.
	hint := styleDim.Render("press f1 again to close")
	lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, hint))
	lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Center, titleStyle.Render("╰──────────────────────────────────────╯")))

	frame := strings.Join(lines, "\n")
	return lipgloss.Place(m.width, m.height, lipgloss.Center, lipgloss.Center, frame)
}

func (m *model) contentWidth() int {
	w := m.width
	if w > 100 {
		w = 100
	}
	if w < 20 {
		w = 20
	}
	return w
}

func (m *model) header(w int) string {
	left := styleAccent.Render("file-tui") + styleDim.Render("  ·  ") + styleMuted.Render("local converter")
	right := styleMuted.Render(m.stateLabel())
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		gap = 1
	}
	line := left + strings.Repeat(" ", gap) + right
	sep := styleDim.Render(strings.Repeat("─", w))
	return line + "\n" + sep
}

func (m *model) stateLabel() string {
	switch m.st {
	case stEmpty:
		return "waiting"
	case stReady:
		return "ready"
	case stRunning:
		return "working"
	case stDone:
		return "done"
	case stError:
		return "error"
	}
	return ""
}

func (m *model) emptyZone(w int) string {
	inside := lipgloss.JoinVertical(lipgloss.Center,
		stylePrimary.Render("drop a file here"),
		styleMuted.Render("or paste a path below"),
	)
	return lipgloss.PlaceHorizontal(w, lipgloss.Center, inside)
}

func (m *model) inputLine(w int) string {
	text := m.in
	if text == "" {
		text = styleMuted.Render("path/to/file")
	}
	cursor := "█"
	if (m.spin/5)%2 == 1 {
		cursor = " "
	}
	return styleAccent.Render("›  ") + trunc(text, w-6) + styleAccent.Render(cursor)
}

func (m *model) sourceSection(w int) []string {
	meta := m.kind.Label
	if m.size > 0 {
		meta += "  ·  " + humanSize(m.size)
	}
	if m.info != "" {
		meta += "  ·  " + m.info
	}

	return []string{
		styleLabel.Render("source"),
		stylePrimary.Render(trunc(m.src, w-2)),
		styleMuted.Render("  " + trunc(meta, w-4)),
	}
}

func (m *model) targetsSection(w int, firstRowY int) string {
	var lines []string
	lines = append(lines, styleLabel.Render("convert to"))

	if len(m.targets) == 0 {
		lines = append(lines, "", styleMuted.Render("no logical targets for this file"))
		return strings.Join(lines, "\n")
	}

	maxRows := m.height - 10
	if maxRows < 3 {
		maxRows = 3
	}
	cap := 12
	if m.compact {
		cap = m.height - 8
	}
	if maxRows > cap {
		maxRows = cap
	}

	start := 0
	if m.sel >= maxRows {
		start = m.sel - maxRows + 1
	}
	end := start + maxRows
	if end > len(m.targets) {
		end = len(m.targets)
	}

	for i := start; i < end; i++ {
		lines = append(lines, m.renderRow(i, w))
		if m.st == stReady {
			// The label line sits at firstRowY, target rows start one line below.
			m.hits = append(m.hits, hit{y: firstRowY + 1 + (i - start), i: i})
		}
	}

	if len(m.targets) > maxRows {
		lines = append(lines, styleMuted.Render(fmt.Sprintf("  %d of %d — scroll", m.sel+1, len(m.targets))))
	}

	return strings.Join(lines, "\n")
}

func (m *model) renderRow(i, w int) string {
	t := m.targets[i]
	avail, reason := t.Available(m.tools)

	mark := "  "
	if i == m.sel {
		mark = "▸ "
	}
	status := "ready"
	if !avail {
		status = "locked · " + reason
	} else if m.st == stRunning && i == m.sel {
		status = "working"
	}

	left := fmt.Sprintf("%s%-7s %s", mark, t.Label, t.Desc)
	if t.Warn != "" {
		left += "  (" + t.Warn + ")"
	}

	statusW := lipgloss.Width(status)
	if statusW > w-12 {
		status = trunc(status, w-12)
		statusW = lipgloss.Width(status)
	}
	leftW := w - statusW - 2
	if leftW < 8 {
		leftW = 8
	}
	left = padRight(trunc(left, leftW), leftW)
	plain := left + "  " + status

	if i == m.sel {
		fg := colFg
		if !avail {
			fg = colDim
		}
		return styleSelected.Foreground(fg).Render(plain)
	}
	leftPart := stylePrimary.Render(left)
	statusPart := styleSuccess.Render(status)
	if !avail {
		leftPart = styleMuted.Render(left)
		statusPart = styleMuted.Render(status)
	}
	return leftPart + "  " + statusPart
}

func (m *model) outputLine(w int) string {
	if m.out == "" {
		return styleMuted.Render("output: —")
	}
	return styleLabel.Render("output:") + "  " + stylePrimary.Render(trunc(m.out, w-12))
}

func (m *model) progressLine(w int) string {
	label := m.prog.Label
	if label == "" {
		label = "converting"
	}
	sp := spinFrames[m.spin%len(spinFrames)]
	elapsed := time.Since(m.started).Round(time.Second).String()
	if m.prog.Percent >= 0 {
		bar := progressBar(m.prog.Percent, 24)
		return styleAccent.Render(sp+" ") + padRight(trunc(label, 22), 22) + "  " +
			bar + "  " + stylePrimary.Render(fmt.Sprintf("%3d%%", m.prog.Percent)) + "  " + styleMuted.Render(elapsed)
	}
	bar := sliderBar(m.spin, 24)
	return styleAccent.Render(sp+" ") + padRight(trunc(label, 22), 22) + "  " +
		bar + "  " + styleMuted.Render(elapsed)
}

func (m *model) resultSection(w int) string {
	name := filepath.Base(strings.ReplaceAll(m.res.Out, "-<page>", ""))
	meta := humanSize(m.res.Size) + "  ·  " + m.res.Elapsed.Round(100*time.Millisecond).String()
	return strings.Join([]string{
		styleSuccess.Render("✓  converted"),
		"",
		stylePrimary.Render(trunc(name, w-2)),
		styleMuted.Render("  " + trunc(m.res.Out, w-4)),
		styleMuted.Render("  " + meta),
	}, "\n")
}

func (m *model) footer(w int) string {
	var items []string
	switch m.st {
	case stEmpty:
		items = []string{styleDim.Render("enter"), styleMuted.Render("load"), styleDim.Render("ctrl+c"), styleMuted.Render("quit")}
	case stReady:
		items = []string{styleDim.Render("↑↓"), styleMuted.Render("select"), styleDim.Render("enter"), styleMuted.Render("start"), styleDim.Render("⇥"), styleMuted.Render("locked"), styleDim.Render("esc"), styleMuted.Render("change"), styleDim.Render("q"), styleMuted.Render("quit")}
	case stRunning:
		items = []string{styleDim.Render("esc"), styleDim.Render("ctrl+c"), styleMuted.Render("cancel")}
	case stDone:
		items = []string{styleDim.Render("o"), styleMuted.Render("open folder"), styleDim.Render("esc"), styleMuted.Render("new file"), styleDim.Render("q"), styleMuted.Render("quit")}
	case stError:
		items = []string{styleDim.Render("r"), styleMuted.Render("retry"), styleDim.Render("esc"), styleMuted.Render("back"), styleDim.Render("q"), styleMuted.Render("quit")}
	}
	return strings.Join(items, "  ")
}

var (
	colFg     = lipgloss.Color("#d4d4d4") // soft white
	colMuted  = lipgloss.Color("#858585") // muted gray
	colDim    = lipgloss.Color("#5c5c5c") // darker subdued gray
	colAccent = lipgloss.Color("#f5871f") // warm orange / terracotta
	colGreen  = lipgloss.Color("#4caf50") // muted green
	colYellow = lipgloss.Color("#e5c07b") // soft yellow
	colRed    = lipgloss.Color("#e06c75") // muted red

	stylePrimary  lipgloss.Style
	styleMuted    lipgloss.Style
	styleDim      lipgloss.Style
	styleAccent   lipgloss.Style
	styleSuccess  lipgloss.Style
	styleWarning  lipgloss.Style
	styleError    lipgloss.Style
	styleLabel    lipgloss.Style
	styleSelected lipgloss.Style

	spinFrames = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}
)

func init() {
	rebuildStyles()
}

type palette struct {
	fg, muted, dim, accent, green, yellow, red string
}

// palettes maps a theme name to a color set. Unknown and "auto" fall back to
// the default dark palette.
var palettes = map[string]palette{
	"dark":       {"#d4d4d4", "#858585", "#5c5c5c", "#f5871f", "#4caf50", "#e5c07b", "#e06c75"},
	"auto":       {"#d4d4d4", "#858585", "#5c5c5c", "#f5871f", "#4caf50", "#e5c07b", "#e06c75"},
	"light":      {"#2b2b2b", "#6b6b6b", "#9a9a9a", "#c05621", "#2e7d32", "#9a7b1a", "#c0392b"},
	"catppuccin": {"#cdd6f4", "#a6adc8", "#6c7086", "#fab387", "#a6e3a1", "#f9e2af", "#f38ba8"},
	"nord":       {"#d8dee9", "#8fbcbb", "#495670", "#88c0d0", "#a3be8c", "#ebcb8b", "#bf616a"},
	"dracula":    {"#f8f8f2", "#6272a4", "#44475a", "#bd93f9", "#50fa7b", "#f1fa8c", "#ff5555"},
}

func applyTheme(name string) {
	p, ok := palettes[name]
	if !ok {
		p = palettes["dark"]
	}
	colFg, colMuted, colDim = lipgloss.Color(p.fg), lipgloss.Color(p.muted), lipgloss.Color(p.dim)
	colAccent, colGreen = lipgloss.Color(p.accent), lipgloss.Color(p.green)
	colYellow, colRed = lipgloss.Color(p.yellow), lipgloss.Color(p.red)
	rebuildStyles()
}

func rebuildStyles() {
	stylePrimary = lipgloss.NewStyle().Foreground(colFg)
	styleMuted = lipgloss.NewStyle().Foreground(colMuted)
	styleDim = lipgloss.NewStyle().Foreground(colDim)
	styleAccent = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
	styleSuccess = lipgloss.NewStyle().Foreground(colGreen)
	styleWarning = lipgloss.NewStyle().Foreground(colYellow)
	styleError = lipgloss.NewStyle().Foreground(colRed)
	styleLabel = lipgloss.NewStyle().Foreground(colMuted).Bold(true)
	styleSelected = lipgloss.NewStyle().Foreground(colAccent).Bold(true)
}

func trunc(s string, w int) string {
	if w <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	for len(r) > 0 && lipgloss.Width(string(r))+1 > w {
		r = r[:len(r)-1]
	}
	return string(r) + "…"
}

func padRight(s string, w int) string {
	gap := w - lipgloss.Width(s)
	if gap <= 0 {
		return s
	}
	return s + strings.Repeat(" ", gap)
}

func progressBar(pct, w int) string {
	if pct < 0 {
		pct = 0
	}
	if pct > 100 {
		pct = 100
	}
	fill := pct * w / 100
	full := strings.Repeat("▓", fill)
	rest := strings.Repeat("░", w-fill)
	return styleSuccess.Render(full) + styleMuted.Render(rest)
}

func sliderBar(step, w int) string {
	pos := (step / 2) % w
	cells := make([]rune, w)
	for i := range cells {
		cells[i] = '░'
	}
	for i := 0; i < 6 && pos+i < w; i++ {
		cells[pos+i] = '▓'
	}
	return styleAccent.Render(string(cells))
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for n/div >= unit && exp < 4 {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}

func folderOpenerBinary(goos string) string {
	switch goos {
	case "darwin":
		return "open"
	case "windows":
		return "explorer"
	default:
		return "xdg-open"
	}
}

func openFolder(dir string) {
	opener := folderOpenerBinary(runtime.GOOS)
	if _, err := exec.LookPath(opener); err != nil {
		return
	}
	cmd := exec.Command(opener, dir)
	_ = cmd.Start()
}

// tryProcessPasteBuffer attempts to resolve the accumulated paste buffer
// as a file path. Called when the paste buffer timer expires (after a
// short pause in incoming runes), indicating a paste may be complete.
func (m *model) tryProcessPasteBuffer() {
	if m.pasteBufTimer != nil {
		m.pasteBufTimer.Stop()
		m.pasteBufTimer = nil
	}
	text := m.pasteBuf.String()
	m.pasteBuf.Reset()
	if text == "" {
		return
	}
	// Only try if it looks like a path.
	if len(text) > 3 && (strings.Contains(text, "/") || strings.Contains(text, "~") || strings.HasPrefix(strings.ToLower(text), "file://")) {
		p, err := resolvePath(text)
		if err != nil {
			// Show toast for errors (e.g., directory dropped) so user gets feedback.
			m.toast(err.Error())
			return
		}
		// Only load if we're in a state that accepts new files.
		if m.st == stEmpty || m.st == stReady {
			m.loadResolved(p, m.preset)
			// Send info via command pipeline for consistency.
			if m.send != nil {
				m.send(infoMsg{text: probeInfo(p, m.kind, m.tools)})
			}
		}
	}
}

// flushPasteBufferIfComplete checks if the current rune chunk might be
// the end of a paste (single rune or non-path-like), and processes the
// buffer if so. This handles pastes sent character-by-character.
func (m *model) flushPasteBufferIfComplete(runes []rune) {
	// If this chunk doesn't look like part of a path (e.g., space, punctuation),
	// or if the buffer already has content and this chunk signals end-of-paste,
	// process the buffer.
	text := string(runes)
	isLikelyPathChar := strings.ContainsAny(text, "/~") || strings.HasPrefix(strings.ToLower(text), "file://")
	if m.pasteBuf.Len() > 0 && !isLikelyPathChar {
		m.tryProcessPasteBuffer()
	}
}
