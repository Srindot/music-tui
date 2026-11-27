package ui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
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
	m = keys(m, "s", "enter") // the picker offers Gym first
	m = keys(m, "j", "s")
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
