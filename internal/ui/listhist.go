package ui

import (
	"encoding/json"
	"os"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/yt"
)

// The History page's playlists view: the playlists and albums you played
// songs from, kept apart from the history of single songs.

type listPlay struct {
	Kind     yt.Kind `json:"kind"`
	BrowseID string  `json:"id"`
	Title    string  `json:"title"`
	Sub      string  `json:"sub"`
	Thumb    string  `json:"thumb"`
	Library  bool    `json:"library"` // one of your own playlists
}

const listTrackPrefix = "pl:"

func loadLists(path string) []listPlay {
	var out []listPlay
	if path == "" {
		return nil
	}
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &out)
	}
	return out
}

// recordList puts a playlist or album first in the history of playlists.
func (m *Model) recordList(e listPlay) {
	if e.BrowseID == "" || e.Title == "" {
		return
	}
	m.lists = slices.DeleteFunc(m.lists, func(x listPlay) bool { return x.BrowseID == e.BrowseID })
	m.lists = append([]listPlay{e}, m.lists...)
	if len(m.lists) > 100 {
		m.lists = m.lists[:100]
	}
	if m.opt.ListsPath != "" {
		data, _ := json.Marshal(m.lists)
		tmp := m.opt.ListsPath + ".tmp"
		if os.WriteFile(tmp, data, 0o644) == nil {
			_ = os.Rename(tmp, m.opt.ListsPath)
		}
	}
}

// recordSource notes the playlist or album the songs now playing come from.
func (m *Model) recordSource() {
	switch {
	case m.rowsPage() && m.opened != nil:
		it := m.opened
		m.recordList(listPlay{Kind: it.Kind, BrowseID: it.BrowseID, Title: it.Title, Sub: it.Subtitle, Thumb: it.Thumb})
	case m.playlist() >= 0 && m.pls[m.playlist()].Remote && m.pls[m.playlist()].ID != "":
		p := m.pls[m.playlist()]
		m.recordList(listPlay{Kind: yt.Playlists, BrowseID: "VL" + p.ID, Title: p.Name, Sub: "your playlist", Library: true})
	}
}

// listTracks are the entries shown as rows of the History table: a cover,
// the name, and what it is.
func (m Model) listTracks() []yt.Track {
	out := make([]yt.Track, len(m.lists))
	for i, e := range m.lists {
		sub := e.Sub
		if sub == "" {
			sub = map[yt.Kind]string{yt.Albums: "album", yt.Playlists: "playlist"}[e.Kind]
		}
		out[i] = yt.Track{ID: listTrackPrefix + e.BrowseID, Title: e.Title, Artist: sub, Thumb: e.Thumb}
	}
	return out
}

func isListTrack(t yt.Track) bool { return strings.HasPrefix(t.ID, listTrackPrefix) }

// openListEntry opens the playlist or album under the cursor in History:
// your own playlists in the sidebar, the rest on the Search page.
func (m Model) openListEntry() (tea.Model, tea.Cmd) {
	c := m.cursor[secHistory]
	if c >= len(m.lists) {
		return m, nil
	}
	e := m.lists[c]
	if e.Library {
		for i, p := range m.pls {
			if p.Remote && "VL"+p.ID == e.BrowseID {
				m.section, m.focus = numFixed+i, focusMain
				return m, m.loadShown()
			}
		}
	}
	item := yt.Item{Kind: e.Kind, BrowseID: e.BrowseID, Title: e.Title, Subtitle: e.Sub, Thumb: e.Thumb}
	m.section, m.focus, m.query = secSearch, focusMain, ""
	m.reconcileRows()
	return m, m.openItem(item)
}
