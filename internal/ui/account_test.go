package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Srindot/music-tui/internal/yt"
)

// fakeAccount is a YouTube Music library in memory.
type fakeAccount struct {
	lists  []yt.RemotePlaylist
	tracks map[string][]yt.Track
	calls  []string
	nextID int
}

func (a *fakeAccount) Playlists(context.Context) ([]yt.RemotePlaylist, error) { return a.lists, nil }
func (a *fakeAccount) PlaylistTracks(_ context.Context, id string) ([]yt.Track, error) {
	return append([]yt.Track(nil), a.tracks[id]...), nil
}
func (a *fakeAccount) Home(context.Context) ([]yt.HomeShelf, error) {
	t := tracks("hm", 2)
	return []yt.HomeShelf{{Title: "Listen again", Cards: []yt.Card{{Track: &t[0]}, {Track: &t[1]}}},
		{Title: "Mixed for you", Cards: []yt.Card{{Item: &yt.Item{Kind: yt.Playlists, BrowseID: "VLRDx", Title: "Mix 1"}}}}}, nil
}
func (a *fakeAccount) SaveToLibrary(_ context.Context, item yt.Item) error {
	a.calls = append(a.calls, "save "+item.BrowseID)
	return nil
}
func (a *fakeAccount) History(context.Context) ([]yt.Track, error) { return tracks("hh", 4), nil }
func (a *fakeAccount) PlaylistSuggestions(context.Context, string) ([]yt.Track, error) {
	return tracks("sg", 3), nil
}
func (a *fakeAccount) CreatePlaylist(_ context.Context, name string, ids []string) (string, error) {
	a.nextID++
	id := fmt.Sprintf("PL%d", a.nextID)
	a.lists = append(a.lists, yt.RemotePlaylist{ID: id, Name: name})
	for _, v := range ids {
		a.add(id, v)
	}
	a.calls = append(a.calls, "create "+name)
	return id, nil
}
func (a *fakeAccount) add(id, v string) {
	a.tracks[id] = append(a.tracks[id], yt.Track{ID: v, Title: "Song " + v, SetID: "set-" + v})
}
func (a *fakeAccount) AddToPlaylist(_ context.Context, id string, ids []string) error {
	for _, v := range ids {
		a.add(id, v)
	}
	a.calls = append(a.calls, fmt.Sprintf("add %s %v", id, ids))
	return nil
}
func (a *fakeAccount) RemoveFromPlaylist(_ context.Context, id string, t yt.Track) error {
	a.tracks[id] = slices.DeleteFunc(a.tracks[id], func(x yt.Track) bool { return x.SetID == t.SetID })
	a.calls = append(a.calls, "remove "+id+" "+t.SetID)
	return nil
}
func (a *fakeAccount) MoveInPlaylist(_ context.Context, id string, t yt.Track, before string) error {
	l := slices.DeleteFunc(a.tracks[id], func(x yt.Track) bool { return x.SetID == t.SetID })
	at := len(l)
	for i, x := range l {
		if x.SetID == before {
			at = i
		}
	}
	a.tracks[id] = slices.Insert(l, at, t)
	a.calls = append(a.calls, "move "+id+" "+t.SetID+" before "+before)
	return nil
}
func (a *fakeAccount) RenamePlaylist(_ context.Context, id, name string) error {
	a.calls = append(a.calls, "rename "+id+" "+name)
	return nil
}
func (a *fakeAccount) Like(_ context.Context, id string, on bool) error {
	a.calls = append(a.calls, fmt.Sprintf("like %s %v", id, on))
	return nil
}
func (a *fakeAccount) LikedSongs(context.Context) ([]yt.Track, error) { return a.tracks["LM"], nil }
func (a *fakeAccount) DeletePlaylist(_ context.Context, id string) error {
	a.calls = append(a.calls, "delete "+id)
	return nil
}

func accountSetup(t *testing.T) (Model, *fakeAccount) {
	acc := &fakeAccount{
		lists:  []yt.RemotePlaylist{{ID: "PLa", Name: "Gym"}},
		tracks: map[string][]yt.Track{},
	}
	acc.add("PLa", "aaaaaaaaaa1")
	acc.add("PLa", "aaaaaaaaaa2")
	m, _ := setup(t, nil)
	m.opt.Account = acc
	m.opt.PlaylistsPath = filepath.Join(t.TempDir(), "p.json")
	m = run(m, m.fetchRemoteList())
	return m, acc
}

func TestYouTubePlaylists(t *testing.T) {
	m, acc := accountSetup(t)
	if len(m.pls) != 1 || !m.pls[0].Remote || m.pls[0].Name != "Gym" {
		t.Fatalf("library: %+v", m.pls)
	}
	// opening it loads its songs from YouTube
	m = keys(m, "esc", "h", "G")
	if m.playlist() != 0 || len(m.list()) != 2 {
		t.Fatalf("songs not loaded: %+v", m.list())
	}
	// reorder and remove go to YouTube, with YouTube's entry ids
	m = keys(m, "l", "J", "d")
	if len(m.list()) != 1 {
		t.Fatalf("after remove: %+v", m.list())
	}
	// search, add a song to it, then make a new playlist with another
	m = keys(m, "/")
	m = typeText(m, "x")
	m = keys(m, "a", "enter") // the picker offers Gym first
	m = keys(m, "j", "a")
	m = typeText(m, "Chill") // a new name, typed in the picker: made at once
	if len(m.pls) != 2 || m.pls[1].Name != "Chill" || !m.pls[1].Remote || m.pls[1].ID == "" {
		t.Fatalf("new playlist: %+v", m.pls)
	}
	if len(m.pls[1].Tracks) != 1 || m.pls[1].Tracks[0].SetID == "" {
		t.Fatalf("new playlist songs not fetched back: %+v", m.pls[1].Tracks)
	}
	// rename and delete
	m = keys(m, "h", "G", "R")
	m.prompt.SetValue("")
	m = typeText(m, "Calm")
	m = keys(m, "D", "y")
	want := []string{
		"move PLa set-aaaaaaaaaa1 before ",
		"remove PLa set-aaaaaaaaaa1", // the cursor follows the moved song
		"add PLa [s0000000000]",
		"create Chill",
		"rename PL1 Calm",
		"delete PL1",
	}
	if fmt.Sprint(acc.calls) != fmt.Sprint(want) {
		t.Fatalf("calls\n got %q\nwant %q", acc.calls, want)
	}
}

// A playlist made before logging in goes up to YouTube, and the copy kept
// here goes only once YouTube has it.
func TestLocalPlaylistsGoUp(t *testing.T) {
	acc := &fakeAccount{tracks: map[string][]yt.Track{}}
	m, _ := setup(t, nil)
	m.opt.PlaylistsPath = filepath.Join(t.TempDir(), "p.json")
	m.pls = append(m.pls, playlistsOf("ROCKnROLL", tracks("r", 2)))
	m.opt.Account = acc
	m = run(m, m.fetchRemoteList())
	if len(acc.lists) != 1 || acc.lists[0].Name != "ROCKnROLL" || len(acc.tracks[acc.lists[0].ID]) != 2 {
		t.Fatalf("not uploaded: %+v %+v", acc.lists, acc.tracks)
	}
	for _, p := range m.pls {
		if !p.Remote {
			t.Fatalf("local copy still here: %+v", m.pls)
		}
	}
	if len(m.pls) != 1 || m.pls[0].Name != "ROCKnROLL" || !m.pls[0].Remote {
		t.Fatalf("library: %+v", m.pls)
	}
	if len(acc.calls) != 1 { // one create, not repeated by the refreshes after it
		t.Fatalf("calls: %v", acc.calls)
	}
}

// v lists the songs YouTube suggests for a playlist; a adds one to it.
func TestPlaylistSuggestions(t *testing.T) {
	m, acc := accountSetup(t)
	m = keys(m, "esc", "h", "G", "l")
	m = keys(m, "v")
	if !m.suggesting() || len(m.list()) != 3 {
		t.Fatalf("suggestions not shown: %v %d", m.suggesting(), len(m.list()))
	}
	if m.editable() {
		t.Fatal("suggestions can't be reordered or removed")
	}
	m = keys(m, "j", "a")
	if m.pick == nil || m.pick.cursor != 1 { // Gym is offered first
		t.Fatalf("picker: %+v", m.pick)
	}
	m = keys(m, "enter")
	if len(m.pls[0].Tracks) != 3 || len(m.pls[0].Suggested) != 2 {
		t.Fatalf("added %d, suggested %d", len(m.pls[0].Tracks), len(m.pls[0].Suggested))
	}
	if got := acc.calls[len(acc.calls)-1]; got != "add PLa [sg1111111]" && !strings.HasPrefix(got, "add PLa") {
		t.Fatalf("calls %q", acc.calls)
	}
	m = keys(m, "esc")
	if m.suggesting() {
		t.Fatal("esc should go back to the playlist")
	}
}

// v in History shows what the whole account played, as Metrolist reports it.
func TestAccountHistory(t *testing.T) {
	m, _ := accountSetup(t)
	m = keys(m, "esc", "7")
	if m.section != secHistory || len(m.list()) != 0 {
		t.Fatalf("local history: %d", len(m.list()))
	}
	m = keys(m, "v", "v") // songs → playlists → the account's songs
	if !m.histRemote || len(m.list()) != 4 {
		t.Fatalf("account history: %v %d", m.histRemote, len(m.list()))
	}
	m = keys(m, "v")
	if m.histRemote || m.histLists {
		t.Fatal("v should go back to the songs here")
	}
}

// R in the suggestions asks YouTube for new ones.
func TestRefreshSuggestions(t *testing.T) {
	m, _ := accountSetup(t)
	m = keys(m, "esc", "h", "G", "l", "v")
	m.pls[0].Suggested = tracks("old", 1) // as if these were shown before
	m = keys(m, "R")
	if len(m.pls[0].Suggested) != 3 || m.pls[0].Suggested[0].ID == tracks("old", 1)[0].ID {
		t.Fatalf("not refreshed: %+v", m.pls[0].Suggested)
	}
	if !m.suggesting() {
		t.Fatal("should stay in the suggestions")
	}
}

// H shows YouTube Music's recommendations on the Search page: songs play, mixes open.
func TestRecommendations(t *testing.T) {
	m, _ := accountSetup(t)
	m = keys(m, "esc", "H")
	if m.section != secHome || m.asking == promptSearch {
		t.Fatalf("H: section %d asking %v", m.section, m.asking)
	}
	var heads, songs, items int
	for _, r := range m.rows {
		switch {
		case r.header != "":
			heads++
		case r.track != nil:
			songs++
		case r.item != nil:
			items++
		}
	}
	if heads != 2 || songs != 2 || items != 1 {
		t.Fatalf("rows: %d shelves %d songs %d mixes", heads, songs, items)
	}
	if r, _ := m.row(); r.track == nil || m.mainTitle() != "For You · made by YouTube Music · "+remoteIcon {
		t.Fatalf("cursor row %+v title %q", r, m.mainTitle())
	}
}

// On For You: b saves a playlist to the library, P shuffle-plays it, and
// the History page keeps playlists apart from songs.
func TestForYouPlaylistActions(t *testing.T) {
	m, acc := accountSetup(t)
	m = keys(m, "esc", "2")
	// the cursor starts on the first song; go down to the mix
	for i := 0; i < 5 && func() bool { r, _ := m.row(); return r.item == nil }(); i++ {
		m = keys(m, "j")
	}
	if r, _ := m.row(); r.item == nil {
		t.Fatal("no mix on For You")
	}
	m = keys(m, "b")
	if got := acc.calls[len(acc.calls)-1]; got != "save VLRDx" {
		t.Fatalf("calls %q", acc.calls)
	}
	m = keys(m, "P") // opens it and shuffle-plays what is inside
	if !m.shuffle || m.opened == nil || len(m.queue) == 0 {
		t.Fatalf("shuffle play: shuffle %v opened %v queue %d", m.shuffle, m.opened != nil, len(m.queue))
	}
	if len(m.lists) != 1 || m.lists[0].Title != "Mix 1" {
		t.Fatalf("playlist history: %+v", m.lists)
	}
	m = keys(m, "h", "7") // History: songs first, then playlists with v
	if m.histLists || m.section != secHistory {
		t.Fatalf("history: lists %v section %d", m.histLists, m.section)
	}
	m = keys(m, "v")
	if !m.histLists || len(m.list()) != 1 || m.list()[0].Title != "Mix 1" {
		t.Fatalf("playlists view: %v %+v", m.histLists, m.list())
	}
	if _, ok := m.selected(); ok {
		t.Fatal("a playlist entry isn't a song to like or queue")
	}
}

func TestPlayModeKey(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l", "m")
	if !m.shuffle || m.repeat != repeatOff {
		t.Fatalf("1st press: shuffle %v repeat %v", m.shuffle, m.repeat)
	}
	m = keys(m, "m")
	if m.shuffle || m.repeat != repeatOne {
		t.Fatalf("2nd press: shuffle %v repeat %v", m.shuffle, m.repeat)
	}
	m = keys(m, "m")
	if m.shuffle || m.repeat != repeatOff {
		t.Fatalf("3rd press: shuffle %v repeat %v", m.shuffle, m.repeat)
	}
}
