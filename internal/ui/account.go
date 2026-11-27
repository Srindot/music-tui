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
	CreatePlaylist(ctx context.Context, name string, videoIDs []string) (string, error)
	AddToPlaylist(ctx context.Context, id string, videoIDs []string) error
	RemoveFromPlaylist(ctx context.Context, id string, t yt.Track) error
	MoveInPlaylist(ctx context.Context, id string, t yt.Track, before string) error
	RenamePlaylist(ctx context.Context, id, name string) error
	DeletePlaylist(ctx context.Context, id string) error
	Like(ctx context.Context, videoID string, on bool) error
	LikedSongs(ctx context.Context) ([]yt.Track, error)
}

const remoteIcon = "\U000F05C3" // YouTube's logo

type remoteListMsg struct {
	list []yt.RemotePlaylist
	err  error
}

type remoteTracksMsg struct {
	id     string
	tracks []yt.Track
	err    error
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
			remote = append(remote, p)
		}
		shown := m.playlistID()
		m.pls = append(remote, local...)
		m.showPlaylist(shown)
		return m, m.loadShown()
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
