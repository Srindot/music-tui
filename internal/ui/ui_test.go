package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/music-tui/internal/lyrics"
	"github.com/Srindot/music-tui/internal/player"
	"github.com/Srindot/music-tui/internal/playlists"
	"github.com/Srindot/music-tui/internal/yt"
)

type fakeFinder struct{ radio []yt.Track }

func (f fakeFinder) FindAll(_ context.Context, q string) (yt.Results, error) {
	return yt.Results{Songs: tracks("s", 5), Albums: fakeAlbums()}, nil
}
func (f fakeFinder) Find(_ context.Context, q string, kind yt.Kind, n int) ([]yt.Track, []yt.Item, error) {
	if kind == yt.Albums {
		return nil, fakeAlbums(), nil
	}
	return tracks("s", 5), nil, nil
}
func fakeAlbums() []yt.Item {
	return []yt.Item{{Kind: yt.Albums, BrowseID: "MPREa", Title: "Record A"}, {Kind: yt.Albums, BrowseID: "MPREb", Title: "Record B"}}
}
func (f fakeFinder) Open(_ context.Context, item yt.Item) ([]yt.Track, error) {
	return tracks("o", 3), nil
}
func (f fakeFinder) Radio(context.Context, yt.Track) ([]yt.Track, error) { return f.radio, nil }
func (f fakeFinder) StreamURL(_ context.Context, t yt.Track) (string, error) {
	return "https://audio.example/" + t.ID, nil
}

type fakePlayer struct {
	played, urls []string
	toggles      int
}

func (p *fakePlayer) Play(url string) {
	p.played = append(p.played, url[len(url)-11:])
	p.urls = append(p.urls, url)
}
func (p *fakePlayer) Stop()          {}
func (p *fakePlayer) TogglePause()   { p.toggles++ }
func (p *fakePlayer) Seek(float64)   {}
func (p *fakePlayer) SeekTo(float64) {}
func (p *fakePlayer) AddVolume(int)  {}

type flatBars struct{}

func (flatBars) Bars(n int) []float64 { return make([]float64, n) }

func tracks(prefix string, n int) []yt.Track {
	var out []yt.Track
	for i := range n {
		id := fmt.Sprintf("%s%010d", prefix, i)
		out = append(out, yt.Track{ID: id, Title: "Song " + id, Artist: "Band", Album: "Record", Duration: 200})
	}
	return out
}

func setup(t *testing.T, radio []yt.Track) (Model, *fakePlayer) {
	hoverDelay, searchDelay = time.Millisecond, time.Millisecond
	pl := &fakePlayer{}
	dir := t.TempDir()
	m := New(Options{
		Finder: fakeFinder{radio: radio}, Player: pl, Bars: flatBars{}, Background: true,
		HistoryPath: filepath.Join(dir, "h.json"), PlaylistsPath: filepath.Join(dir, "p.json"),
		Cover: func(_ context.Context, t yt.Track, cols, rows int) (string, error) {
			return strings.TrimSuffix(strings.Repeat(strings.Repeat("#", cols)+"\n", rows), "\n"), nil
		},
		Lyrics: func(context.Context, yt.Track) (lyrics.Lyrics, error) {
			return lyrics.ParseLRC("[00:00.00] first line\n[00:10.00] second line\n[00:20.00] third line"), nil
		},
	})
	m = step(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	return step(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("/")}), pl // most tests start by searching
}

// step runs msg and the commands it returns that finish at once.
func step(m Model, msg tea.Msg) Model {
	next, cmd := m.Update(msg)
	return run(next.(Model), cmd)
}

func run(m Model, cmd tea.Cmd) Model {
	if cmd == nil {
		return m
	}
	switch out := cmd().(type) {
	case searchMsg, radioMsg, resolvedMsg, coverMsg, lyricsMsg, hoverMsg, searchTick, openedMsg,
		remoteListMsg, remoteTracksMsg, suggestedMsg, historyMsg, homeMsg, savedMsg, createdMsg, accountMsg, likedMsg, likeSentMsg, uploadedMsg:
		return step(m, out)
	case tea.BatchMsg:
		for _, c := range out {
			m = run(m, c)
		}
	}
	return m
}

func keys(m Model, ks ...string) Model {
	for _, k := range ks {
		var msg tea.KeyMsg
		switch k {
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "tab":
			msg = tea.KeyMsg{Type: tea.KeyTab}
		case " ":
			msg = tea.KeyMsg{Type: tea.KeySpace}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		m = step(m, msg)
	}
	return m
}

// typeText types s into the open prompt and presses enter.
func typeText(m Model, s string) Model {
	for _, r := range s {
		m = step(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	return keys(m, "enter")
}

func TestSearchPlayAndContinue(t *testing.T) {
	radio := append(tracks("s", 2), tracks("r", 3)...) // the mix repeats what played
	m, pl := setup(t, radio)
	m = typeText(m, "we")
	if len(m.list()) != 5 || m.focus != focusMain || m.section != secSearch {
		t.Fatalf("search results not shown: %d %v %d", len(m.search), m.focus, m.section)
	}
	m = keys(m, "j", "j", "l") // play the third; the rest follow
	if len(pl.played) != 1 || pl.played[0] != m.list()[2].ID || len(m.queue) != 5 || m.playing != 2 {
		t.Fatalf("played %v queue %d playing %d", pl.played, len(m.queue), m.playing)
	}
	fetched := false
	for key, text := range m.covers {
		fetched = fetched || strings.HasPrefix(key, m.list()[2].ID+"@") && text != ""
	}
	if !fetched {
		t.Fatalf("no cover fetched for the playing song: %v", m.covers)
	}
	m = step(m, player.Event{Kind: player.Loaded})
	if len(m.hist) != 1 || m.hist[0].ID != m.list()[2].ID {
		t.Fatalf("history %v", m.hist)
	}
	m = step(m, player.Event{Kind: player.Ended})
	m = step(m, player.Event{Kind: player.Ended})
	m = step(m, player.Event{Kind: player.Ended}) // past the end: songs like the last one
	if len(m.queue) != 8 || m.playing != 5 || m.queue[5].ID != radio[2].ID {
		t.Fatalf("autoplay: queue %d playing %d", len(m.queue), m.playing)
	}
}

func TestPlaysFromFoundAddress(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "j", "j", "j", "j", "enter") // the last song; its address found while the cursor rested on it
	if len(pl.urls) != 1 || !strings.HasPrefix(pl.urls[0], "https://audio.example/") {
		t.Fatalf("played %v; want the found address", pl.urls)
	}
	m = step(m, player.Event{Kind: player.Failed, Err: "403"}) // stale: looked up again, once
	if len(pl.urls) != 2 || m.playing != 4 || m.failures != 0 {
		t.Fatalf("after a failure: played %v playing %d failures %d", pl.urls, m.playing, m.failures)
	}
}

func TestQueueEditing(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "e", "j", "e", "j", "e", "5")
	if m.section != secQueue || len(m.queue) != 3 {
		t.Fatalf("section %d queue %d", m.section, len(m.queue))
	}
	m = keys(m, "enter")
	first := m.queue[0].ID
	m = keys(m, "J") // the playing song moves with the cursor
	if m.queue[1].ID != first || m.playing != 1 || m.cursor[secQueue] != 1 {
		t.Fatalf("move: playing %d", m.playing)
	}
	m = keys(m, "k", "d")
	if len(m.queue) != 2 || m.queue[0].ID != first || m.playing != 0 {
		t.Fatalf("remove: playing %d", m.playing)
	}
}

func TestPlaylists(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "a", "enter") // add to a new playlist
	if m.asking != promptNewPlaylist {
		t.Fatal("no name asked for the new playlist")
	}
	m = typeText(m, "Focus")
	m = keys(m, "j", "a", "enter") // second song: the picker offers Focus first
	m = keys(m, "a", "enter")      // the second again: no duplicate
	if len(m.pls) != 1 || m.pls[0].Name != "Focus" || len(m.pls[0].Tracks) != 2 {
		t.Fatalf("playlists %+v", m.pls)
	}
	saved, err := playlists.Load(m.opt.PlaylistsPath)
	if err != nil || len(saved) != 1 || len(saved[0].Tracks) != 2 {
		t.Fatalf("saved %+v %v", saved, err)
	}
	// open it from the library, reorder, rename, delete
	m = keys(m, "h", "G")
	if m.playlist() != 0 || len(m.list()) != 2 {
		t.Fatalf("playlist not shown: section %d", m.section)
	}
	m = keys(m, "l", "J")
	if m.pls[0].Tracks[1].ID != saved[0].Tracks[0].ID {
		t.Fatal("move in playlist")
	}
	m = keys(m, "h", "R")
	m.prompt.SetValue("")
	m = typeText(m, "Deep work")
	if m.pls[0].Name != "Deep work" {
		t.Fatalf("rename: %q", m.pls[0].Name)
	}
	m = keys(m, "D", "y")
	if len(m.pls) != 0 || m.section >= m.entries() {
		t.Fatalf("after delete: %+v section %d", m.pls, m.section)
	}
}

func TestLyrics(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "enter", "L")
	m = step(m, player.Event{Kind: player.Position, Value: 12})
	if !m.lyrics {
		t.Fatal("lyrics page not open")
	}
	view := ansi.Strip(m.View())
	if !strings.Contains(view, "second line") || !strings.Contains(view, "Lyrics · Song") {
		t.Fatalf("lyrics not shown:\n%s", view)
	}
}

func TestNavigation(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "G")
	if m.cursor[secSearch] != len(m.rows)-1 {
		t.Fatalf("G: %d", m.cursor[secSearch])
	}
	m = keys(m, "g", "g") // the first result, past its heading
	if m.cursor[secSearch] != 1 {
		t.Fatalf("gg: %d", m.cursor[secSearch])
	}
	m = keys(m, "h", "j", "j")
	if m.focus != focusLibrary || m.section != secQueue {
		t.Fatalf("h then j: focus %v section %d", m.focus, m.section)
	}
	m = keys(m, "l")
	if m.focus != focusMain {
		t.Fatal("l moves into the songs")
	}
}

func TestViewFitsTheWindow(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "enter", "N")
	m = typeText(m, "Mix")
	for _, size := range [][2]int{{120, 40}, {80, 24}, {60, 15}, {200, 60}, {40, 10}} {
		m = step(m, tea.WindowSizeMsg{Width: size[0], Height: size[1]})
		for _, page := range []string{"songs", "help", "lyrics", "picker", "home"} {
			m.help, m.lyrics, m.pick = page == "help", page == "lyrics", nil
			m.section = secSearch
			if page == "home" {
				m.section = secNow
			}
			m.seq++ // changed here directly, not through Update
			if page == "picker" {
				m.pick = &picker{tracks: tracks("p", 1)}
			}
			lines := strings.Split(m.View(), "\n")
			if len(lines) != size[1] {
				t.Errorf("%v %s: %d lines", size, page, len(lines))
			}
			for i, l := range lines {
				if w := lipgloss.Width(l); w != size[0] {
					t.Errorf("%v %s: line %d is %d wide", size, page, i, w)
				}
			}
		}
	}
}

func TestSearchAsYouType(t *testing.T) {
	m, pl := setup(t, nil)
	for _, r := range "radio" {
		m = step(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{r}})
	}
	// results came while typing, the box still open, the first song picked
	if m.asking != promptSearch || m.query != "radio" || len(m.rowTracks()) != 5 {
		t.Fatalf("asking %v query %q rows %d", m.asking, m.query, len(m.rows))
	}
	if r, _ := m.row(); r.track == nil || r.track.ID != tracks("s", 5)[0].ID {
		t.Fatalf("cursor not on the first song: %+v", r)
	}
	view := ansi.Strip(m.View())
	for _, want := range []string{"SONGS", "ALBUMS", "Record A", "radio"} {
		if !strings.Contains(view, want) {
			t.Fatalf("%q not shown:\n%s", want, view)
		}
	}
	// down past the songs to the albums, still typing; enter opens it
	for range 5 {
		m = step(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if r, _ := m.row(); r.item == nil || r.item.Title != "Record A" {
		t.Fatalf("cursor on %+v", r)
	}
	m = keys(m, "enter")
	if m.opened == nil || m.opened.Title != "Record A" || len(m.list()) != 3 {
		t.Fatalf("opened %+v", m.opened)
	}
	m = keys(m, "enter")
	if len(pl.played) != 1 || pl.played[0] != tracks("o", 3)[0].ID {
		t.Fatalf("played %v", pl.played)
	}
	m = keys(m, "esc") // back to the results, where it was
	if r, _ := m.row(); m.opened != nil || r.item == nil || r.item.Title != "Record A" {
		t.Fatalf("back: %+v", r)
	}
	// tab narrows the search to one kind
	m = keys(m, "/")
	m = step(m, tea.KeyMsg{Type: tea.KeyTab})
	m = step(m, tea.KeyMsg{Type: tea.KeyTab})
	m = step(m, tea.KeyMsg{Type: tea.KeyTab})
	if searchKinds[m.kind] != "albums" || len(m.rowTracks()) != 0 || len(m.rows) != 3 {
		t.Fatalf("kind %s rows %d", searchKinds[m.kind], len(m.rows))
	}
}

func TestBackground(t *testing.T) {
	m, _ := setup(t, nil)
	m = keys(m, "esc")
	// the background fills empty space without changing the screen's size
	lines := strings.Split(m.View(), "\n")
	if len(lines) != 40 || lipgloss.Width(lines[20]) != 120 {
		t.Fatalf("%d lines, width %d", len(lines), lipgloss.Width(lines[20]))
	}
	if !strings.ContainsAny(ansi.Strip(m.View()), "·•") {
		t.Fatal("no background drawn")
	}
}

func TestLikes(t *testing.T) {
	m, _ := setup(t, nil)
	m.opt.LikedPath = filepath.Join(t.TempDir(), "liked.json")
	m = typeText(m, "x")
	m = keys(m, "f", "j", "f")
	if len(m.liked) != 2 || !m.isLiked(m.list()[0].ID) || m.liked[0].ID != m.list()[1].ID {
		t.Fatalf("liked %+v", m.liked)
	}
	if !strings.Contains(ansi.Strip(m.View()), "♥") {
		t.Fatal("no heart on liked songs")
	}
	m = keys(m, "f") // again: unliked
	if len(m.liked) != 1 {
		t.Fatalf("after unliking: %d", len(m.liked))
	}
	m = keys(m, "4") // Liked Songs
	if m.section != secLiked || len(m.list()) != 1 {
		t.Fatalf("section %d list %d", m.section, len(m.list()))
	}
	m = keys(m, "d")
	if len(m.liked) != 0 {
		t.Fatal("d didn't unlike")
	}
}

func TestPickerTyping(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "a")
	m = typeText(m, "Road trip") // no such playlist: made, with the song
	m = keys(m, "j", "a")
	m = typeText(m, "road") // finds it, case aside
	if len(m.pls) != 1 || len(m.pls[0].Tracks) != 2 || m.pls[0].Name != "Road trip" {
		t.Fatalf("playlists %+v", m.pls)
	}
}

// The song you play is looked up at once, even when lookups made ahead of
// time are running.
func TestPlayIsntBlockedByLookups(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	for i := range maxInflight + 2 {
		m.inflight[fmt.Sprintf("busy%07d", i)] = true
	}
	m = keys(m, "j", "enter")
	if len(pl.played) != 1 || pl.played[0] != m.list()[1].ID {
		t.Fatalf("played %v", pl.played)
	}
}
