package ui

import (
	"context"
	"slices"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/playlists"
	"github.com/Srindot/music-tui/internal/yt"
)

// Account is your YouTube Music account; *yt.Account implements it. Its
// playlists are the ones your phone's YouTube Music apps show.
type Account interface {
	Playlists(ctx context.Context) ([]yt.RemotePlaylist, error)
	PlaylistTracks(ctx context.Context, id string) ([]yt.Track, error)
	PlaylistSuggestions(ctx context.Context, id string) ([]yt.Track, error)
	CreatePlaylist(ctx context.Context, name string, videoIDs []string) (string, error)
	AddToPlaylist(ctx context.Context, id string, videoIDs []string) error
	RemoveFromPlaylist(ctx context.Context, id string, t yt.Track) error
	MoveInPlaylist(ctx context.Context, id string, t yt.Track, before string) error
	RenamePlaylist(ctx context.Context, id, name string) error
	DeletePlaylist(ctx context.Context, id string) error
	Like(ctx context.Context, videoID string, on bool) error
	LikedSongs(ctx context.Context) ([]yt.Track, error)
	SaveToLibrary(ctx context.Context, item yt.Item) error
	History(ctx context.Context) ([]yt.Track, error)
	Home(ctx context.Context) ([]yt.HomeShelf, error)
}

const remoteIcon = "\U000F05C3" // YouTube's logo

type remoteListMsg struct {
	list []yt.RemotePlaylist
	err  error
}

type homeMsg struct {
	shelves []yt.HomeShelf
	err     error
}

type historyMsg struct {
	tracks []yt.Track
	err    error
}

type suggestedMsg struct {
	id     string
	tracks []yt.Track
	err    error
}

type remoteTracksMsg struct {
	id     string
	tracks []yt.Track
	err    error
}

// uploadedMsg reports a playlist kept on this computer being put on YouTube.
type uploadedMsg struct {
	name, id string
	err      error
}

type createdMsg struct {
	name, id string
	err      error
}

// accountMsg reports a change made on the account; refresh is a playlist
// to fetch again (for YouTube's ids of new entries, or after a failure).
type accountMsg struct {
	what    string
	err     error
	refresh string
}

const accountLimit = 30 * time.Second

func (m Model) fetchRemoteList() tea.Cmd {
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		list, err := a.Playlists(ctx)
		return remoteListMsg{list: list, err: err}
	}
}

func (m *Model) fetchRemoteTracks(id string) tea.Cmd {
	if m.opt.Account == nil || id == "" || m.plLoading[id] {
		return nil
	}
	m.plLoading[id] = true
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		tracks, err := a.PlaylistTracks(ctx, id)
		return remoteTracksMsg{id: id, tracks: tracks, err: err}
	}
}

func (m *Model) fetchHome() tea.Cmd {
	acc := m.opt.Account
	if acc == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		shelves, err := acc.Home(ctx)
		return homeMsg{shelves: shelves, err: err}
	}
}

// homeRows lays shelves out as search rows, so the page works like search results.
func homeRows(shelves []yt.HomeShelf) []resultRow {
	var rows []resultRow
	for _, sh := range shelves {
		rows = append(rows, resultRow{header: sh.Title})
		for _, c := range sh.Cards {
			rows = append(rows, resultRow{track: c.Track, item: c.Item})
		}
	}
	return rows
}

// showHome goes to the For You page and asks for new recommendations.
func (m Model) showHome() (tea.Model, tea.Cmd) {
	m.section, m.focus, m.lyrics, m.help, m.pick = secHome, focusMain, false, false, nil
	m.closePrompt()
	m.reconcileRows()
	if m.opt.Account == nil {
		return m, nil
	}
	if len(m.rows) == 0 {
		m.busy = "finding recommendations…"
	}
	return m, m.fetchHome()
}

func (m *Model) fetchHistory() tea.Cmd {
	a := m.opt.Account
	if a == nil {
		return nil
	}
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		tracks, err := a.History(ctx)
		return historyMsg{tracks: tracks, err: err}
	}
}

// toggleHistory cycles History: the songs played here, the playlists and
// albums played from, and (logged in) everything the account played anywhere
// (Metrolist on the phone, for one).
func (m Model) toggleHistory() (tea.Model, tea.Cmd) {
	m.cursor[secHistory], m.offset[secHistory] = 0, 0
	switch {
	case !m.histLists && !m.histRemote:
		m.histLists = true
	case m.histLists:
		m.histLists = false
		if m.opt.Account != nil {
			m.histRemote = true
			return m, m.fetchHistory()
		}
	default:
		m.histRemote = false
	}
	return m, nil
}

// savedMsg is the answer to adding a playlist or album to the library.
type savedMsg struct {
	item yt.Item
	err  error
}

// saveToLibrary adds the playlist or album under the cursor (or open) to
// your YouTube Music library.
func (m Model) saveToLibrary() (tea.Model, tea.Cmd) {
	var item *yt.Item
	switch {
	case m.rowsPage() && m.opened != nil:
		item = m.opened
	case m.rowsPage():
		if r, ok := m.row(); ok {
			item = r.item
		}
	}
	if item == nil {
		return m, nil
	}
	if m.opt.Account == nil {
		m.setNotice("log in (music-tui login) to save to your library")
		return m, nil
	}
	if item.Kind == yt.Artists {
		m.setNotice("artists can't be saved here: open them and save a playlist")
		return m, nil
	}
	it, acc := *item, m.opt.Account
	m.setNotice("saving " + it.Title + "…")
	return m, func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		return savedMsg{item: it, err: acc.SaveToLibrary(ctx, it)}
	}
}

func (m *Model) fetchSuggestions(id string) tea.Cmd {
	if m.opt.Account == nil || id == "" {
		return nil
	}
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		tracks, err := a.PlaylistSuggestions(ctx, id)
		return suggestedMsg{id: id, tracks: tracks, err: err}
	}
}

// toggleSuggestions switches the shown YouTube playlist between its songs
// and the songs YouTube suggests for it.
func (m Model) toggleSuggestions() (tea.Model, tea.Cmd) {
	p := m.playlist()
	if p < 0 || !m.pls[p].Remote || m.pls[p].ID == "" {
		return m, nil
	}
	if m.suggestOf == m.pls[p].ID {
		m.suggestOf = ""
		m.cursor[m.section], m.offset[m.section] = 0, 0
		return m, nil
	}
	m.suggestOf = m.pls[p].ID
	m.cursor[m.section], m.offset[m.section] = 0, 0
	if !m.pls[p].Suggests {
		return m, m.fetchSuggestions(m.pls[p].ID)
	}
	return m, nil
}

// suggesting reports whether the suggestions of the shown playlist are listed.
func (m Model) suggesting() bool {
	p := m.playlist()
	return p >= 0 && m.suggestOf != "" && m.pls[p].ID == m.suggestOf
}

// loadShown fetches the songs of the YouTube playlist shown, the first time.
func (m *Model) loadShown() tea.Cmd {
	if p := m.playlist(); p >= 0 && m.pls[p].Remote && !m.pls[p].Loaded {
		return m.fetchRemoteTracks(m.pls[p].ID)
	}
	return nil
}

// change runs an edit on the account in the background.
func (m Model) change(what, refresh string, do func(ctx context.Context, a Account) error) tea.Cmd {
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		return accountMsg{what: what, err: do(ctx, a), refresh: refresh}
	}
}

func (m Model) accountUpdate(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case remoteListMsg:
		if msg.err != nil {
			m.setError("couldn't load your YouTube playlists: " + msg.err.Error())
			return m, nil
		}
		old := map[string]playlists.Playlist{}
		var local []playlists.Playlist
		for _, p := range m.pls {
			if p.Remote {
				old[p.ID] = p
			} else {
				local = append(local, p)
			}
		}
		var remote []playlists.Playlist
		for _, r := range msg.list {
			if r.ID == "LM" {
				continue // Liked Music is Liked Songs, in the menu
			}
			p := playlists.Playlist{Name: r.Name, ID: r.ID, Remote: true}
			if o, ok := old[r.ID]; ok && o.Loaded {
				p.Tracks, p.Loaded = o.Tracks, true
			}
			if o, ok := old[r.ID]; ok {
				p.Suggested, p.Suggests = o.Suggested, o.Suggests
			}
			remote = append(remote, p)
		}
		shown := m.playlistID()
		m.pls = append(remote, local...)
		m.showPlaylist(shown)
		cmds := []tea.Cmd{m.loadShown()}
		for _, p := range local { // playlists made before logging in go up now
			cmds = append(cmds, m.upload(p))
		}
		return m, tea.Batch(cmds...)
	case uploadedMsg:
		delete(m.uploading, msg.name)
		if msg.err != nil {
			m.setError("couldn't put the playlist " + msg.name + " on YouTube (it stays here): " + msg.err.Error())
			return m, nil
		}
		// YouTube has it: the copy here goes, so it isn't uploaded twice
		m.pls = slices.DeleteFunc(m.pls, func(p playlists.Playlist) bool { return !p.Remote && p.Name == msg.name })
		m.savePlaylists()
		m.section = min(m.section, m.entries()-1)
		m.setNotice("put the playlist " + msg.name + " on YouTube Music")
		return m, m.fetchRemoteList()
	case remoteTracksMsg:
		delete(m.plLoading, msg.id)
		if msg.err != nil {
			m.setError("couldn't load the playlist: " + msg.err.Error())
			return m, nil
		}
		for i := range m.pls {
			if m.pls[i].Remote && m.pls[i].ID == msg.id {
				m.pls[i].Tracks, m.pls[i].Loaded = msg.tracks, true
				if m.playlist() == i {
					m.cursor[m.section] = min(m.cursor[m.section], max(len(msg.tracks)-1, 0))
				}
			}
		}
	case savedMsg:
		if msg.err != nil {
			m.setError("couldn't save " + msg.item.Title + ": " + msg.err.Error())
			return m, nil
		}
		m.setNotice("saved " + msg.item.Title + " to your library")
		return m, m.fetchRemoteList() // it shows in the sidebar
	case homeMsg:
		m.busy = ""
		if msg.err != nil {
			m.setError("couldn't load your recommendations: " + msg.err.Error())
			return m, nil
		}
		rows := homeRows(msg.shelves)
		if m.section != secHome { // parked: the page isn't shown now
			m.parked.rows, m.parked.cursor, m.parked.offset, m.parked.opened = rows, 0, 0, nil
			for m.parked.cursor < len(rows) && !rows[m.parked.cursor].selectable() {
				m.parked.cursor++
			}
			return m, nil
		}
		m.rows, m.opened, m.search = rows, nil, nil
		m.cursor[secSearch], m.offset[secSearch] = 0, 0
		m.moveRow(1)
		m.moveRow(-1)
		tracks := m.rowTracks()
		return m, m.prefetch(tracks[:min(2, len(tracks))]...)
	case historyMsg:
		if msg.err != nil {
			m.setError("couldn't load your YouTube history: " + msg.err.Error())
			return m, nil
		}
		m.remoteHist, m.histLoaded = msg.tracks, true
	case suggestedMsg:
		if msg.err != nil {
			m.setError("couldn't load the suggestions: " + msg.err.Error())
			return m, nil
		}
		for i := range m.pls {
			if m.pls[i].Remote && m.pls[i].ID == msg.id {
				m.pls[i].Suggested, m.pls[i].Suggests = msg.tracks, true
			}
		}
	case createdMsg:
		if msg.err != nil {
			m.setError("couldn't make the playlist on YouTube: " + msg.err.Error())
			return m, m.fetchRemoteList()
		}
		for i := range m.pls {
			if m.pls[i].Remote && m.pls[i].ID == "" && m.pls[i].Name == msg.name {
				m.pls[i].ID = msg.id
				return m, m.fetchRemoteTracks(msg.id) // YouTube's ids for its songs
			}
		}
	case accountMsg:
		if msg.err != nil {
			m.setError("couldn't " + msg.what + " on YouTube: " + msg.err.Error())
			// show what YouTube really has
			for i := range m.pls {
				if m.pls[i].ID == msg.refresh {
					m.pls[i].Loaded = false
				}
			}
			return m, tea.Batch(m.fetchRemoteList(), m.fetchRemoteTracks(msg.refresh))
		}
		if msg.refresh != "" {
			return m, m.fetchRemoteTracks(msg.refresh)
		}
	}
	return m, nil
}

// playlistID is the shown playlist's YouTube id or name, to find it again.
func (m Model) playlistID() string {
	if p := m.playlist(); p >= 0 {
		if m.pls[p].Remote {
			return "id:" + m.pls[p].ID
		}
		return "name:" + m.pls[p].Name
	}
	return ""
}

// showPlaylist keeps showing the playlist key names after the list changed.
func (m *Model) showPlaylist(key string) {
	if key == "" {
		return
	}
	for i, p := range m.pls {
		if (p.Remote && key == "id:"+p.ID) || (!p.Remote && key == "name:"+p.Name) {
			m.section = numFixed + i
			return
		}
	}
	m.section = min(m.section, m.entries()-1)
}

// upload creates a playlist kept on this computer on YouTube. Only when
// YouTube has it does uploadedMsg let the copy here go.
func (m *Model) upload(p playlists.Playlist) tea.Cmd {
	if m.opt.Account == nil || p.Name == "" || m.uploading[p.Name] {
		return nil
	}
	m.uploading[p.Name] = true
	ids := make([]string, len(p.Tracks))
	for i, t := range p.Tracks {
		ids[i] = t.ID
	}
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		id, err := a.CreatePlaylist(ctx, p.Name, ids)
		return uploadedMsg{name: p.Name, id: id, err: err}
	}
}

// newPlaylist makes a playlist holding tracks: on YouTube when logged in.
func (m *Model) newPlaylist(name string, tracks []yt.Track) tea.Cmd {
	pl := playlists.Playlist{Name: name, Tracks: slices.Clone(tracks)}
	if m.opt.Account == nil {
		m.pls = append(m.pls, pl)
		m.savePlaylists()
		m.setNotice("made the playlist " + name)
		return nil
	}
	pl.Remote, pl.Loaded = true, true
	// YouTube's own playlists go first in the library
	at := 0
	for at < len(m.pls) && m.pls[at].Remote {
		at++
	}
	m.pls = slices.Insert(m.pls, at, pl)
	if m.section >= numFixed+at {
		m.section++
	}
	m.setNotice("made the playlist " + name + " on YouTube Music")
	ids := make([]string, len(tracks))
	for i, t := range tracks {
		ids[i] = t.ID
	}
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		id, err := a.CreatePlaylist(ctx, name, ids)
		return createdMsg{name: name, id: id, err: err}
	}
}
