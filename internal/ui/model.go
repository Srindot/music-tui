// Package ui is the terminal interface: a spotify-player-style layout
// (playback panel with cover and bars, library, track table, lyrics) with
// vim keys, in dark Rosé Pine.
package ui

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/Srindot/music-tui/internal/history"
	"github.com/Srindot/music-tui/internal/lyrics"
	"github.com/Srindot/music-tui/internal/mpris"
	"github.com/Srindot/music-tui/internal/player"
	"github.com/Srindot/music-tui/internal/playlists"
	"github.com/Srindot/music-tui/internal/plays"
	"github.com/Srindot/music-tui/internal/yt"
)

// Finder finds songs; yt.Client implements it.
type Finder interface {
	FindAll(ctx context.Context, query string) (yt.Results, error)
	Find(ctx context.Context, query string, kind yt.Kind, n int) ([]yt.Track, []yt.Item, error)
	Open(ctx context.Context, item yt.Item) ([]yt.Track, error)
	Radio(ctx context.Context, t yt.Track) ([]yt.Track, error)
	StreamURL(ctx context.Context, t yt.Track) (string, error)
}

// Player plays them; *player.Player implements it.
type Player interface {
	Play(url string)
	Stop()
	TogglePause()
	Seek(seconds float64)
	SeekTo(seconds float64)
	AddVolume(percent int)
}

// Bars gives the visualiser's heights; *viz.Visualizer implements it.
type Bars interface {
	Bars(n int) []float64
}

// Options set up the interface.
type Options struct {
	Finder Finder
	Player Player
	Bars   Bars // nil: no visualiser

	// Cover draws t's cover in cols×rows cells; nil: no covers.
	Cover func(ctx context.Context, t yt.Track, cols, rows int) (string, error)
	// CellRatio is a cell's height over its width (about 2), for square covers.
	CellRatio float64
	// Lyrics finds t's lyrics; nil: no lyrics.
	Lyrics func(ctx context.Context, t yt.Track) (lyrics.Lyrics, error)

	// Account is your YouTube Music login; nil keeps playlists on this computer.
	Account Account

	// Thumb draws a picture from its address in cols×rows cells (round: an
	// artist's, as a circle); nil shows the results without pictures.
	// OnMedia is told what's playing, for the desktop's media controls; nil
	// skips it. It's called often, so it should only note the change.
	OnMedia func(mpris.State)
	Accent  func(ctx context.Context, t yt.Track) (string, error)
	Thumb   func(ctx context.Context, url string, cols, rows int, round bool) (string, error)

	Background bool // animated ASCII waves in the empty space
	Solid      bool // paint Rosé Pine's background instead of the terminal's (see-through) one

	HistoryPath   string // "" keeps no history
	BlockedPath   string // "" keeps no blocklist
	PlaysPath     string // "" keeps no play log
	ListsPath     string // "" keeps no history of playlists
	LikedPath     string // a copy of your liked songs, for the next session; "" keeps them only while running
	PendingPath   string // likes YouTube hasn't heard about yet
	Notice        string // shown at the start (a login that expired, say)
	PlaylistsPath string // "" keeps playlists only while running
	Volume        int
	Results       int // search results to show
}

// The fixed library entries; playlists follow them.
const (
	secNow  = iota // the home screen: what's playing, large
	secHome        // recommendations from YouTube Music
	secSearch
	secLiked
	secQueue
	secRadio
	secHistory
	secStats
	numFixed
)

var sectionNames = [numFixed]string{"Now Playing", "For You", "Search", "Liked Songs", "Queue", "Radio", "History", "Stats"}
var sectionIcons = [numFixed]string{"♫", "✦", "⌕", "♥", "≡", "◉", "↺", "∿"}

const playlistIcon = "\U000F0CB9"

type focus int

const (
	focusLibrary focus = iota
	focusMain
)

type promptKind int

const (
	promptNone promptKind = iota
	promptSearch
	promptNewPlaylist
	promptRename
	promptDelete
)

// picker chooses the playlist to add songs to.
type picker struct {
	tracks []yt.Track
	cursor int    // in choices(): 0 is "new playlist"
	filter string // typed: narrows the playlists, or names a new one
}

type lyricsState struct {
	lyrics  lyrics.Lyrics
	err     error
	loading bool
}

// Model is the interface's state.
type Model struct {
	opt  Options
	w, h int

	section int // the library entry shown
	focus   focus
	cursor  map[int]int
	offset  map[int]int
	lyrics  bool // the lyrics page instead of the songs
	help    bool
	lyrOff  int // scroll of lyrics that aren't timed

	search, radio, hist []yt.Track
	pending             []pendingLike   // likes not yet on YouTube
	liked               []yt.Track      // newest first
	likedSet            map[string]bool // ids of liked
	query, radioOf      string
	pls                 []playlists.Playlist

	queue     []yt.Track
	playing   int // index in queue; -1 when nothing
	queueFrom int // the section the queue was started from

	lists       []listPlay // playlists and albums played from
	histLists   bool       // History shows them
	shuffleNext bool       // shuffle-play what is being opened
	rowsFor     int        // which page the live rows belong to
	parked      rowsState  // the other page's rows
	remoteHist  []yt.Track // the account's history, from every device
	histRemote  bool       // History shows it
	histLoaded  bool
	suggestOf   string // the id of the playlist whose suggestions are listed

	plays     []plays.Play
	sleepOn   int       // 0 off, else the step of sleepSteps
	sleepAt   time.Time // when the timer ends
	sleepEnd  bool      // stop after the song playing
	speed     float64
	normalize bool
	lyrShift  map[string]float64  // per song: seconds the lyrics are moved
	blocked   map[string]yt.Track // songs never played

	shuffle  bool
	repeat   repeatMode
	original []yt.Track // the queue's order before shuffling

	pos, dur float64
	paused   bool
	loading  bool
	volume   float64
	failures int

	prompt   textinput.Model
	asking   promptKind
	askAbout int        // the playlist a rename or delete is about
	adding   []yt.Track // songs for the playlist being named
	pick     *picker
	lastPl   string // the playlist songs were last added to, offered first
	pendG    bool
	busy     string
	notice   string
	isError  bool

	frame *frameCache // the last screen drawn (shared by copies of the model)
	seq   int         // counts changes, so the cache knows when to redraw

	bars   []float64
	energy float64 // how loud the music is now, 0–1, smoothed

	start, now time.Time // for the background's animation

	kind      int                       // what a search looks for: an index of searchKinds
	rows      []resultRow               // what the search found, in sections
	opened    *yt.Item                  // the album, artist or playlist whose songs are shown
	rowsCur   int                       // the cursor in rows, kept while one is open
	searchSeq int                       // counts searches, so only the latest one shows
	picked    bool                      // a result was chosen with the arrows while typing
	uploading map[string]bool           // local playlists being put on YouTube
	accents   map[string]lipgloss.Color // each song's cover colour
	covers    map[string]string         // rendered covers by song
	lyr       map[string]*lyricsState

	plLoading map[string]bool // YouTube playlists being fetched

	urls     map[string]stream
	inflight map[string]bool
	waiting  string
	retried  string
	hoverSeq int
}

type searchMsg struct {
	seq   int
	query string
	rows  []resultRow
	err   error
}

type searchTick struct{ seq int }

type openedMsg struct {
	item   yt.Item
	tracks []yt.Track
	err    error
}

type radioMsg struct {
	seed   yt.Track
	tracks []yt.Track
	err    error
	more   bool // to continue the queue (autoplay), not to show
}

type coverMsg struct {
	id, text string
}

// accentMsg is a song's cover colour.
type accentMsg struct{ id, color string }

type lyricsMsg struct {
	id     string
	lyrics lyrics.Lyrics
	err    error
}

type frameMsg struct{}

// PlayerEvent wraps a player event for the program.
func PlayerEvent(e player.Event) tea.Msg { return e }

// New makes the interface.
func New(opt Options) Model {
	in := textinput.New()
	in.PromptStyle = sAccent
	in.TextStyle = sText
	in.Cursor.Style = sAccent
	if opt.Results == 0 {
		opt.Results = 25
	}
	if opt.CellRatio == 0 {
		opt.CellRatio = 2
	}
	solid = opt.Solid
	now := time.Now()
	m := Model{
		start: now, now: now, frame: &frameCache{},
		opt: opt, prompt: in, playing: -1, volume: float64(opt.Volume),
		cursor: map[int]int{}, offset: map[int]int{},
		accents: map[string]lipgloss.Color{}, uploading: map[string]bool{},
		covers: map[string]string{}, lyr: map[string]*lyricsState{},
		urls: map[string]stream{}, inflight: map[string]bool{}, plLoading: map[string]bool{},
	}
	m.blocked, m.speed = loadBlocked(opt.BlockedPath), 1
	m.lists = loadLists(opt.ListsPath)
	if opt.PlaysPath != "" {
		m.plays = plays.Load(opt.PlaysPath)
	}
	if opt.HistoryPath != "" {
		m.hist = history.Load(opt.HistoryPath)
	}
	m.setLiked(nil)
	if opt.LikedPath != "" {
		m.setLiked(history.Load(opt.LikedPath)) // YouTube's list replaces it when it arrives
	}
	if opt.PendingPath != "" {
		m.pending = loadPending(opt.PendingPath)
	}
	if opt.Notice != "" {
		m.setError(opt.Notice)
	}
	if opt.PlaylistsPath != "" {
		if pls, err := playlists.Load(opt.PlaylistsPath); err == nil {
			m.pls = pls
		} else {
			m.setError("couldn't read your playlists: " + err.Error())
		}
	}
	m.section, m.focus = secNow, focusLibrary // Now Playing, empty; s and / search
	return m
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{textinput.Blink, frame()}
	if m.opt.Account != nil {
		cmds = append(cmds, m.fetchRemoteList(), m.fetchLiked(), m.fetchHome())
	}
	return tea.Batch(cmds...)
}

func frame() tea.Cmd { return frameEvery(time.Second / 30) }

func frameEvery(d time.Duration) tea.Cmd {
	return tea.Tick(d, func(time.Time) tea.Msg { return frameMsg{} })
}

// nextFrame is 30 a second for the bars while music plays; the background
// alone moves slowly, so 10 is plenty.
func (m Model) nextFrame() tea.Cmd {
	if _, playing := m.current(); playing && !m.paused {
		return frame()
	}
	return frameEvery(time.Second / 10)
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	next, cmd := m.update(msg)
	nm := next.(Model)
	nm.reconcileRows()
	if nm.opt.OnMedia != nil {
		nm.opt.OnMedia(nm.mediaState())
	}
	return nm, tea.Batch(cmd, nm.ensureThumbs())
}

func (m Model) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m.seq++ // anything may change the screen
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.w, m.h = msg.Width, msg.Height
		m.prompt.Width = 0 // as wide as its text; the line around it truncates
		m.fixScroll()
		return m, m.ensureCovers()
	case frameMsg:
		m.now = time.Now()
		m = m.sleepDue()
		if n := m.barCount(); n > 0 && m.opt.Bars != nil {
			m.bars = m.opt.Bars.Bars(n)
			low := 0.0
			for _, b := range m.bars[:max(len(m.bars)/4, 1)] {
				low += b
			}
			m.energy = 0.85*m.energy + 0.15*low/float64(max(len(m.bars)/4, 1))
		} else {
			m.energy *= 0.9
		}
		return m, m.nextFrame()
	case searchTick:
		if msg.seq == m.searchSeq && m.asking == promptSearch {
			return m, m.runSearch(strings.TrimSpace(m.prompt.Value()))
		}
	case openedMsg:
		m.busy = ""
		if msg.err != nil {
			m.setError("couldn't open " + msg.item.Title + ": " + msg.err.Error())
			return m, nil
		}
		item := msg.item
		m.rowsCur = m.cursor[secSearch]
		m.opened, m.search = &item, msg.tracks
		m.cursor[secSearch], m.offset[secSearch] = 0, 0
		if m.shuffleNext {
			m.shuffleNext = false
			return m.playShuffled()
		}
		return m, m.prefetch(msg.tracks[:min(3, len(msg.tracks))]...)
	case tea.KeyMsg:
		if m.asking != promptNone {
			return m.handlePrompt(msg)
		}
		next, cmd := m.handleKey(msg)
		nm := next.(Model)
		nm.fixScroll()
		cmd = tea.Batch(cmd, nm.loadShown(), nm.ensureCovers())
		if nm.focus == focusMain && !nm.lyrics {
			cmd = tea.Batch(cmd, nm.hovered())
		}
		return nm, cmd
	case searchMsg:
		return m.gotResults(msg)
	case radioMsg:
		return m.gotRadio(msg)
	case resolvedMsg:
		return m.resolved(msg)
	case hoverMsg:
		if t, ok := m.selected(); ok && msg.seq == m.hoverSeq {
			return m, m.prefetch(t)
		}
	case MediaCommand:
		return m.media(msg)
	case coverMsg:
		m.covers[msg.id] = msg.text
	case accentMsg:
		m.accents[msg.id] = lipgloss.Color(msg.color)
	case lyricsMsg:
		m.lyr[msg.id] = &lyricsState{lyrics: msg.lyrics, err: msg.err}
	case player.Event:
		return m.playerEvent(msg)
	case likedMsg:
		m.gotLiked(msg)
	case likeSentMsg:
		m.likeSent(msg)
	case remoteListMsg, remoteTracksMsg, suggestedMsg, historyMsg, homeMsg, savedMsg, createdMsg, accountMsg, uploadedMsg:
		return m.accountUpdate(msg)
	}
	return m, nil
}

func (m *Model) setNotice(s string) { m.notice, m.isError = s, false }
func (m *Model) setError(s string)  { m.notice, m.isError = s, true }

// entries is the number of library entries: the fixed ones and playlists.
func (m Model) entries() int { return numFixed + len(m.pls) }

// playlist is the playlist shown, or -1.
func (m Model) playlist() int {
	if m.section >= numFixed && m.section-numFixed < len(m.pls) {
		return m.section - numFixed
	}
	return -1
}

// list is the shown section's songs.
func (m Model) list() []yt.Track {
	switch m.section {
	case secSearch, secHome:
		if m.opened != nil {
			return m.search
		}
		return m.rowTracks()
	case secLiked:
		return m.liked
	case secQueue:
		return m.queue
	case secRadio:
		return m.radio
	case secHistory:
		if m.histLists {
			return m.listTracks()
		}
		if m.histRemote {
			return m.remoteHist
		}
		return m.hist
	}
	if p := m.playlist(); p >= 0 {
		if m.suggesting() {
			return m.pls[p].Suggested
		}
		return m.pls[p].Tracks
	}
	return nil
}

// editable reports whether the shown list can be reordered and cut.
func (m Model) editable() bool {
	return m.section == secQueue || (m.playlist() >= 0 && !m.suggesting())
}

func (m Model) selected() (yt.Track, bool) {
	if m.rowsPage() && m.opened == nil {
		if r, ok := m.row(); ok && r.track != nil {
			return *r.track, true
		}
		return yt.Track{}, false
	}
	l := m.list()
	if c := m.cursor[m.section]; c < len(l) && !isListTrack(l[c]) {
		return l[c], true
	}
	return yt.Track{}, false
}

func (m Model) current() (yt.Track, bool) {
	if m.playing >= 0 && m.playing < len(m.queue) {
		return m.queue[m.playing], true
	}
	return yt.Track{}, false
}

// ---------- prompts ----------

func (m *Model) ask(kind promptKind, value string) tea.Cmd {
	m.asking = kind
	m.prompt.Prompt = map[promptKind]string{
		promptSearch: "", promptNewPlaylist: " new playlist: ",
		promptRename: " rename to: ", promptDelete: " ",
	}[kind]
	m.prompt.SetValue(value)
	m.prompt.CursorEnd()
	return m.prompt.Focus()
}

func (m *Model) closePrompt() {
	m.asking = promptNone
	m.prompt.Blur()
}

func (m Model) handlePrompt(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.asking == promptDelete {
		m.closePrompt()
		if key != "y" || m.askAbout >= len(m.pls) {
			return m, nil
		}
		pl := m.pls[m.askAbout]
		m.pls = slices.Delete(m.pls, m.askAbout, m.askAbout+1)
		m.section = min(m.section, m.entries()-1)
		m.setNotice("deleted " + pl.Name)
		if pl.Remote && pl.ID != "" {
			return m, m.change("delete the playlist", "", func(ctx context.Context, a Account) error {
				return a.DeletePlaylist(ctx, pl.ID)
			})
		}
		m.savePlaylists()
		return m, nil
	}
	if m.asking == promptSearch {
		return m.handleSearchKey(msg)
	}
	switch key {
	case "esc", "ctrl+c":
		m.closePrompt()
		m.adding = nil
		return m, nil
	case "enter":
		value := strings.TrimSpace(m.prompt.Value())
		kind := m.asking
		m.closePrompt()
		if value == "" {
			return m, nil
		}
		switch kind {
		case promptNewPlaylist:
			cmd := m.newPlaylist(value, m.adding)
			m.adding = nil
			return m, cmd
		case promptRename:
			pl := &m.pls[m.askAbout]
			pl.Name = value
			if pl.Remote && pl.ID != "" {
				id := pl.ID
				return m, m.change("rename the playlist", "", func(ctx context.Context, a Account) error {
					return a.RenamePlaylist(ctx, id, value)
				})
			}
			m.savePlaylists()
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.prompt, cmd = m.prompt.Update(msg)
	return m, cmd
}

// ---------- keys ----------

func (m Model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	key := msg.String()
	if m.help {
		if key == "?" || key == "esc" || key == "q" {
			m.help = false
		}
		return m, nil
	}
	if m.pick != nil {
		return m.handlePicker(msg)
	}
	if key != "g" {
		m.pendG = false
	}
	m.notice = ""

	// keys that work everywhere
	switch key {
	case "q", "ctrl+c":
		return m, tea.Quit
	case "?":
		m.help = true
		return m, nil
	case "/":
		return m.openSearch()
	case " ":
		if m.playing >= 0 {
			m.opt.Player.TogglePause()
		}
		return m, nil
	case "z":
		return m.toggleShuffle()
	case "T":
		return m.cycleSleep()
	case "w":
		return m.toggleNormalize()
	case "<":
		return m.changeSpeed(-0.25)
	case ">":
		return m.changeSpeed(0.25)
	case "|":
		return m.changeSpeed(0)
	case ",":
		return m.nudgeLyrics(-0.25)
	case ".":
		return m.nudgeLyrics(0.25)
	case "X":
		return m.toggleBlock()
	case "o":
		return m.cycleRepeat()
	case "m": // one key: in order → shuffle → repeat the song
		return m.cyclePlayMode()
	case "b": // save the playlist or album to the library
		return m.saveToLibrary()
	case "O": // keep playing this song
		if m.repeat == repeatOne {
			m.repeat = repeatOff
			m.setNotice("repeat off")
		} else {
			m.repeat = repeatOne
			m.setNotice("repeating this song · O stops it")
		}
		return m, nil
	case "n":
		return m.skip(1)
	case "p":
		return m.skip(-1)
	case "]", "}", "[", "{":
		m.opt.Player.Seek(map[string]float64{"]": 10, "}": 60, "[": -10, "{": -60}[key])
		return m, nil
	case "0":
		m.opt.Player.SeekTo(0)
		return m, nil
	case "+", "=":
		m.opt.Player.AddVolume(5)
		return m, nil
	case "-":
		m.opt.Player.AddVolume(-5)
		return m, nil
	case "L":
		m.lyrics = !m.lyrics
		m.lyrOff = 0
		if m.lyrics {
			m.focus = focusMain
			return m, m.fetchLyrics()
		}
		return m, nil
	case "tab":
		m.focus = 1 - m.focus
		return m, nil
	case "1", "2", "3", "4", "5", "6", "7", "8":
		m.section, m.focus, m.lyrics = int(key[0]-'1'), focusMain, false
		if m.section == secHome {
			return m.showHome()
		}
		return m, m.ensureCovers()
	case "s": // the Search page; / then types a search
		m.section, m.focus, m.lyrics, m.help, m.pick = secSearch, focusMain, false, false, nil
		return m, nil
	case "H": // the For You page (again: new recommendations)
		return m.showHome()
	case "N":
		m.adding = nil
		return m, m.ask(promptNewPlaylist, "")
	case "f":
		if t, ok := m.likeTarget(); ok {
			return m, m.toggleLike(t)
		}
		return m, nil
	case "F":
		if t, ok := m.current(); ok {
			return m, m.toggleLike(t)
		}
		return m, nil
	}
	if m.lyrics {
		return m.handleLyricsKey(key)
	}
	if m.focus == focusLibrary {
		return m.handleLibraryKey(key)
	}
	return m.handleListKey(key)
}

func (m Model) handleLibraryKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "j", "down":
		m.section = min(m.section+1, m.entries()-1)
	case "k", "up":
		m.section = max(m.section-1, 0)
	case "G":
		m.section = m.entries() - 1
	case "g":
		if m.pendG {
			m.section, m.pendG = 0, false
		} else {
			m.pendG = true
		}
	case "l", "right", "enter":
		m.focus = focusMain
	case "R":
		if p := m.playlist(); p >= 0 {
			m.askAbout = p
			return m, m.ask(promptRename, m.pls[p].Name)
		}
	case "D", "d":
		if p := m.playlist(); p >= 0 {
			m.askAbout = p
			cmd := m.ask(promptDelete, "")
			m.prompt.Prompt = fmt.Sprintf(" delete the playlist %q? y/n ", m.pls[p].Name)
			return m, cmd
		}
	}
	return m, nil
}

func (m Model) handleListKey(key string) (tea.Model, tea.Cmd) {
	if m.rowsPage() && m.opened == nil {
		switch key {
		case "i":
			return m.openSearch()
		case "l", "right", "enter":
			return m.activateRow()
		case "P": // shuffle-play: the playlist under the cursor, or every song shown
			if r, ok := m.row(); ok && r.item != nil {
				m.shuffleNext = true
				return m.activateRow()
			}
			return m.playShuffled()
		case "j", "down", "k", "up", "G", "ctrl+d", "ctrl+u":
			by := map[string]int{"j": 1, "down": 1, "k": -1, "up": -1, "G": 1 << 20, "ctrl+d": m.tableRows() / 2, "ctrl+u": -m.tableRows() / 2}[key]
			m.moveRow(by)
			return m, nil
		case "g":
			if m.pendG {
				m.cursor[secSearch], m.pendG = 0, false
				m.moveRow(1)
				m.moveRow(-1)
			} else {
				m.pendG = true
			}
			return m, nil
		}
	}
	if m.rowsPage() && m.opened != nil && key == "esc" {
		m.opened, m.search = nil, nil // back to the results
		m.cursor[secSearch] = m.rowsCur
		return m, nil
	}
	switch key {
	case "j", "down":
		m.move(1)
	case "k", "up":
		m.move(-1)
	case "ctrl+d":
		m.move(m.tableRows() / 2)
	case "ctrl+u":
		m.move(-m.tableRows() / 2)
	case "G":
		m.move(1 << 20)
	case "g":
		if m.pendG {
			m.move(-1 << 20)
			m.pendG = false
		} else {
			m.pendG = true
		}
	case "h", "left", "backspace":
		m.focus = focusLibrary
		m.suggestOf = ""
	case "R":
		if m.suggesting() { // new suggestions from YouTube
			p := m.playlist()
			m.pls[p].Suggests = false
			m.cursor[m.section], m.offset[m.section] = 0, 0
			m.setNotice("finding new suggestions…")
			return m, m.fetchSuggestions(m.pls[p].ID)
		}
	case "v":
		if m.section == secHistory {
			return m.toggleHistory()
		}
		return m.toggleSuggestions()
	case "esc":
		if m.suggesting() {
			return m.toggleSuggestions()
		}
	case "l", "right", "enter":
		return m.playSelected()
	case "e":
		if t, ok := m.selected(); ok && m.section != secQueue {
			m.queue = append(m.queue, t)
			m.setNotice("added to the queue: " + t.Title)
		}
	case "P":
		return m.playShuffled()
	case "A":
		if l := m.list(); m.section != secQueue && len(l) > 0 && !(m.section == secHistory && m.histLists) {
			m.queue = append(m.queue, l...)
			m.setNotice(fmt.Sprintf("added %d songs to the queue", len(l)))
		}
	case "r":
		if t, ok := m.selected(); ok {
			return m, m.fetchRadio(t, false)
		}
	case "a":
		if t, ok := m.likeTarget(); ok { // the song under the cursor, or the one playing
			m.pick = &picker{tracks: []yt.Track{t}, cursor: m.pickStart()}
		}
	case "S":
		if l := m.list(); len(l) > 0 && !(m.section == secHistory && m.histLists) {
			m.pick = &picker{tracks: slices.Clone(l), cursor: m.pickStart()}
		}
	case "d", "x":
		if m.section == secLiked {
			if t, ok := m.selected(); ok {
				return m, m.toggleLike(t)
			}
		}
		return m, m.removeSelected()
	case "J":
		return m, m.moveSelected(1)
	case "K":
		return m, m.moveSelected(-1)
	case "D":
		if m.section == secQueue {
			m.queue, m.playing = nil, -1
			m.opt.Player.Stop()
			m.pos, m.dur, m.loading = 0, 0, false
			m.setNotice("queue cleared")
		}
	}
	return m, nil
}

func (m Model) handleLyricsKey(key string) (tea.Model, tea.Cmd) {
	switch key {
	case "esc", "h", "backspace":
		m.lyrics = false
	case "j", "down":
		m.lyrOff++
	case "k", "up":
		m.lyrOff = max(m.lyrOff-1, 0)
	case "g", "G":
		m.lyrOff = 0
	}
	return m, nil
}

// addToPlaylist adds the songs it doesn't have yet to playlist i.
func (m *Model) addToPlaylist(i int, tracks []yt.Track) tea.Cmd {
	pl := &m.pls[i]
	if pl.Remote && pl.ID == "" {
		m.setError(pl.Name + " is still being made on YouTube; try again in a moment")
		return nil
	}
	var added []yt.Track
	for _, t := range tracks {
		if !pl.Has(t.ID) {
			pl.Tracks = append(pl.Tracks, t)
			added = append(added, t)
		}
	}
	if len(added) > 0 && len(pl.Suggested) > 0 { // no longer a suggestion
		pl.Suggested = slices.DeleteFunc(slices.Clone(pl.Suggested), func(s yt.Track) bool {
			return slices.ContainsFunc(added, func(a yt.Track) bool { return a.ID == s.ID })
		})
		if m.suggesting() && m.cursor[m.section] >= len(pl.Suggested) {
			m.cursor[m.section] = max(len(pl.Suggested)-1, 0)
		}
	}
	switch len(added) {
	case 0:
		m.setNotice("already in " + pl.Name)
		return nil
	case 1:
		m.setNotice("added to " + pl.Name)
	default:
		m.setNotice(fmt.Sprintf("added %d songs to %s", len(added), pl.Name))
	}
	if !pl.Remote {
		m.savePlaylists()
		return nil
	}
	id := pl.ID
	ids := make([]string, len(added))
	for i, t := range added {
		ids[i] = t.ID
	}
	return m.change("add to the playlist", id, func(ctx context.Context, a Account) error {
		return a.AddToPlaylist(ctx, id, ids)
	})
}

func (m *Model) savePlaylists() {
	if m.opt.PlaylistsPath == "" {
		return
	}
	if err := playlists.Save(m.opt.PlaylistsPath, m.pls); err != nil {
		m.setError("couldn't save your playlists: " + err.Error())
	}
}

// move moves the cursor of the shown list.
func (m *Model) move(by int) {
	n := len(m.list())
	if n == 0 {
		return
	}
	m.cursor[m.section] = min(max(m.cursor[m.section]+by, 0), n-1)
}

// ---------- playing ----------

// playSelected plays the song under the cursor; from a list other than the
// queue, that list becomes the queue, so the following songs play next.
func (m Model) playSelected() (tea.Model, tea.Cmd) {
	if m.section == secHistory && m.histLists {
		return m.openListEntry()
	}
	l := m.list()
	c := m.cursor[m.section]
	if c >= len(l) {
		return m, nil
	}
	if m.section != secQueue {
		m.recordSource()
		m.queue = slices.Clone(l)
		if m.shuffle { // the chosen song first, then the rest in a random order
			m.original = slices.Clone(l)
			c = m.shuffleQueue(c)
		}
	}
	return m.play(c)
}

// playShuffled plays the whole list in a random order.
func (m Model) playShuffled() (tea.Model, tea.Cmd) {
	l := m.list()
	if len(l) == 0 || (m.section == secHistory && m.histLists) {
		return m, nil
	}
	m.recordSource()
	m.queue, m.original, m.shuffle = slices.Clone(l), slices.Clone(l), true
	i := m.shuffleQueue(rand.IntN(len(l)))
	m.setNotice("shuffling " + fmt.Sprint(len(l)) + " songs")
	return m.play(i)
}

// shuffleQueue puts song i first and the songs after it in a random order;
// it returns where the playing song is (0).
func (m *Model) shuffleQueue(i int) int {
	if i < 0 || i >= len(m.queue) {
		return 0
	}
	first := m.queue[i]
	rest := slices.Delete(slices.Clone(m.queue), i, i+1)
	rand.Shuffle(len(rest), func(a, b int) { rest[a], rest[b] = rest[b], rest[a] })
	m.queue = append([]yt.Track{first}, rest...)
	return 0
}

// toggleShuffle shuffles the songs still to come, or puts the queue back in
// its order; the song playing goes on either way.
func (m Model) toggleShuffle() (tea.Model, tea.Cmd) {
	m.shuffle = !m.shuffle
	cur, has := m.current()
	if m.shuffle {
		m.original = slices.Clone(m.queue)
		if has {
			head := slices.Clone(m.queue[:m.playing+1])
			rest := slices.Clone(m.queue[m.playing+1:])
			rand.Shuffle(len(rest), func(a, b int) { rest[a], rest[b] = rest[b], rest[a] })
			m.queue = append(head, rest...)
		} else {
			m.shuffleQueue(0)
		}
		m.setNotice("shuffle on")
	} else {
		if len(m.original) > 0 {
			inQueue := map[string]bool{}
			for _, t := range m.queue {
				inQueue[t.ID] = true
			}
			var back []yt.Track
			seen := map[string]bool{}
			for _, t := range m.original {
				if inQueue[t.ID] && !seen[t.ID] {
					back = append(back, t)
					seen[t.ID] = true
				}
			}
			for _, t := range m.queue { // songs added while shuffled
				if !seen[t.ID] {
					back = append(back, t)
					seen[t.ID] = true
				}
			}
			m.queue = back
		}
		m.original = nil
		if has {
			m.playing = slices.IndexFunc(m.queue, func(t yt.Track) bool { return t.ID == cur.ID })
		}
		m.setNotice("shuffle off")
	}
	return m, m.prefetch(m.upcoming(2)...)
}

type repeatMode int

const (
	repeatOff repeatMode = iota
	repeatAll
	repeatOne
)

func (r repeatMode) String() string {
	return [...]string{"off", "the queue", "this song"}[r]
}

func (m Model) cycleRepeat() (tea.Model, tea.Cmd) {
	m.repeat = (m.repeat + 1) % 3
	m.setNotice("repeat " + m.repeat.String())
	return m, nil
}

func (m Model) play(i int) (tea.Model, tea.Cmd) {
	if i < 0 || i >= len(m.queue) {
		return m, nil
	}
	t := m.queue[i]
	m.playing = i
	m.pos, m.dur, m.loading, m.paused = 0, float64(t.Duration), true, false
	m.lyrOff = 0
	m.queueFrom = m.section
	cmds := []tea.Cmd{m.ensureCovers(), m.fetchLyrics()} // the lyrics also show on Now Playing
	if url := m.cachedURL(t.ID); url != "" {
		m.waiting = ""
		m.opt.Player.Play(url)
		return m, tea.Batch(cmds...)
	}
	// find the address first: quicker than mpv asking yt-dlp itself. If it's
	// already being looked up ahead of time, that answer starts it.
	m.opt.Player.Stop()
	m.waiting = t.ID
	return m, tea.Batch(append(cmds, m.lookup(t, true))...)
}

// skip goes forward or back in the queue; past the end, autoplay finds
// songs like the last one.
func (m Model) skip(by int) (tea.Model, tea.Cmd) {
	if m.playing < 0 {
		return m, nil
	}
	if by < 0 && m.pos > 5 { // as in most players: back to the start first
		m.opt.Player.SeekTo(0)
		return m, nil
	}
	next := m.playing + by
	if m.repeat == repeatAll && len(m.queue) > 0 {
		next = (next + len(m.queue)) % len(m.queue)
	}
	for next >= 0 && next < len(m.queue) && m.isBlocked(m.queue[next].ID) && next != m.playing {
		next += max(min(by, 1), -1) // past the blocked songs
	}
	if next >= len(m.queue) {
		return m, m.fetchRadio(m.queue[m.playing], true)
	}
	return m.play(max(next, 0))
}

func (m *Model) fetchRadio(t yt.Track, more bool) tea.Cmd {
	m.busy = "finding songs like " + t.Title + "…"
	f := m.opt.Finder
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		tracks, err := f.Radio(ctx, t)
		return radioMsg{seed: t, tracks: tracks, err: err, more: more}
	}
}

func (m Model) gotRadio(msg radioMsg) (tea.Model, tea.Cmd) {
	m.busy = ""
	if msg.err != nil {
		m.setError(msg.err.Error())
		return m, nil
	}
	if !msg.more {
		m.radio, m.radioOf = msg.tracks, msg.seed.Title
		m.cursor[secRadio], m.offset[secRadio] = 0, 0
		m.section, m.focus, m.lyrics = secRadio, focusMain, false
		return m, m.prefetch(msg.tracks[:min(2, len(msg.tracks))]...)
	}
	// autoplay: add the mix's songs that haven't played yet, and go on
	seen := map[string]bool{}
	for _, t := range m.queue {
		seen[t.ID] = true
	}
	start := len(m.queue)
	for _, t := range msg.tracks {
		if !seen[t.ID] && !m.isBlocked(t.ID) {
			m.queue = append(m.queue, t)
			seen[t.ID] = true
		}
	}
	if len(m.queue) == start {
		m.setNotice("end of the queue")
		return m, nil
	}
	return m.play(start)
}

// removeSelected takes the song under the cursor out of the queue or playlist.
func (m *Model) removeSelected() tea.Cmd {
	c := m.cursor[m.section]
	if !m.editable() || c >= len(m.list()) {
		return nil
	}
	var cmd tea.Cmd
	if p := m.playlist(); p >= 0 {
		pl := &m.pls[p]
		t := pl.Tracks[c]
		if pl.Remote {
			if t.SetID == "" || pl.ID == "" {
				m.setError("YouTube is still saving that song; try again in a moment")
				return nil
			}
			id := pl.ID
			cmd = m.change("remove the song", id, func(ctx context.Context, a Account) error {
				return a.RemoveFromPlaylist(ctx, id, t)
			})
		}
		pl.Tracks = slices.Delete(pl.Tracks, c, c+1)
		if !pl.Remote {
			m.savePlaylists()
		}
	} else {
		m.queue = slices.Delete(m.queue, c, c+1)
		switch {
		case c < m.playing:
			m.playing--
		case c == m.playing:
			m.playing = c - 1 // keeps playing; the next song is the one after it
		}
	}
	m.cursor[m.section] = min(c, max(len(m.list())-1, 0))
	return cmd
}

// moveSelected moves the song under the cursor down (1) or up (-1).
func (m *Model) moveSelected(by int) tea.Cmd {
	c := m.cursor[m.section]
	to := c + by
	l := m.list()
	if !m.editable() || c >= len(l) || to < 0 || to >= len(l) {
		return nil
	}
	if p := m.playlist(); p >= 0 && m.pls[p].Remote && (l[c].SetID == "" || l[to].SetID == "") {
		m.setError("YouTube is still saving that song; try again in a moment")
		return nil
	}
	l[c], l[to] = l[to], l[c]
	m.cursor[m.section] = to
	p := m.playlist()
	switch {
	case p < 0:
		switch m.playing {
		case c:
			m.playing = to
		case to:
			m.playing = c
		}
	case m.pls[p].Remote:
		id, t, before := m.pls[p].ID, l[to], ""
		if to+1 < len(l) {
			before = l[to+1].SetID
		}
		return m.change("move the song", "", func(ctx context.Context, a Account) error {
			return a.MoveInPlaylist(ctx, id, t, before)
		})
	default:
		m.savePlaylists()
	}
	return nil
}

func (m Model) playerEvent(e player.Event) (tea.Model, tea.Cmd) {
	switch e.Kind {
	case player.Position:
		m.pos = e.Value
	case player.Duration:
		m.dur = e.Value
	case player.Paused:
		m.paused = e.On
	case player.Volume:
		m.volume = e.Value
	case player.Loaded:
		m.loading, m.failures = false, 0
		if t, ok := m.current(); ok && m.opt.PlaysPath != "" {
			p := plays.Play{At: time.Now().Unix(), ID: t.ID, Title: t.Title, Artist: t.Artist}
			m.plays = append(m.plays, p)
			_ = plays.Append(m.opt.PlaysPath, p)
		}
		if t, ok := m.current(); ok && m.opt.HistoryPath != "" {
			m.hist = history.Add(m.hist, t)
			_ = history.Save(m.opt.HistoryPath, m.hist)
		}
		return m, m.prefetch(m.upcoming(2)...)
	case player.Ended:
		if m.sleepEnd {
			m.sleepEnd, m.sleepOn = false, 0
			m.paused, m.pos = true, 0
			m.setNotice("sleep timer: stopped after the song")
			return m, nil
		}
		if m.repeat == repeatOne && m.playing >= 0 {
			return m.play(m.playing)
		}
		return m.skip(1)
	case player.Failed:
		if t, ok := m.current(); ok {
			if _, known := m.urls[t.ID]; known && m.retried != t.ID {
				// the address went stale: find it again, once
				delete(m.urls, t.ID)
				m.retried = t.ID
				return m.play(m.playing)
			}
		}
		m.loading = false
		m.failures++
		m.setError("couldn't play that song: " + e.Err)
		if m.failures < 3 {
			return m.skip(1)
		}
	}
	return m, nil
}

// ---------- covers and lyrics ----------

// ensureCovers fetches the playing song's cover in the sizes on screen.
func (m *Model) ensureCovers() tea.Cmd {
	t, ok := m.current()
	if !ok || m.opt.Cover == nil {
		return nil
	}
	var cmds []tea.Cmd
	if _, ok := m.accents[t.ID]; !ok && m.opt.Accent != nil {
		m.accents[t.ID] = "" // being fetched
		accent := m.opt.Accent
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			if c, err := accent(ctx, t); err == nil {
				return accentMsg{id: t.ID, color: c}
			}
			return nil
		})
	}
	for _, size := range m.coverSizes() {
		key := coverKey(t.ID, size[0], size[1])
		if _, ok := m.covers[key]; ok || size[0] <= 0 || size[1] <= 0 {
			continue
		}
		m.covers[key] = "" // being fetched
		cover, cols, rows := m.opt.Cover, size[0], size[1]
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			text, err := cover(ctx, t, cols, rows)
			if err != nil {
				return nil // a missing cover just stays empty
			}
			return coverMsg{id: key, text: text}
		})
	}
	return tea.Batch(cmds...)
}

func coverKey(id string, cols, rows int) string { return fmt.Sprintf("%s@%dx%d", id, cols, rows) }

func (m *Model) fetchLyrics() tea.Cmd {
	t, ok := m.current()
	if !ok || m.opt.Lyrics == nil {
		return nil
	}
	if _, ok := m.lyr[t.ID]; ok {
		return nil
	}
	m.lyr[t.ID] = &lyricsState{loading: true}
	find := m.opt.Lyrics
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		l, err := find(ctx, t)
		return lyricsMsg{id: t.ID, lyrics: l, err: err}
	}
}
