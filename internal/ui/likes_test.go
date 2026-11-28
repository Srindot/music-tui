package ui

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/playlists"
	"github.com/Srindot/music-tui/internal/yt"
)

// flakyAccount is a fakeAccount whose likes can fail (YouTube out of reach).
type flakyAccount struct {
	*fakeAccount
	down  bool
	liked []yt.Track
}

func (a *flakyAccount) Like(_ context.Context, id string, on bool) error {
	if a.down {
		return errors.New("offline")
	}
	a.liked = applyPending(a.liked, []pendingLike{{Track: yt.Track{ID: id, Title: id}, On: on}})
	return nil
}
func (a *flakyAccount) LikedSongs(context.Context) ([]yt.Track, error) { return a.liked, nil }

func TestLikesSurviveASession(t *testing.T) {
	dir := t.TempDir()
	opt := Options{
		LikedPath:   filepath.Join(dir, "liked.json"),
		PendingPath: filepath.Join(dir, "pending.json"),
	}
	acct := &flakyAccount{fakeAccount: &fakeAccount{tracks: map[string][]yt.Track{}}, down: true}
	opt.Account = acct

	// session 1: YouTube can't be reached, the like is kept anyway
	m := New(opt)
	song := yt.Track{ID: "aaaaaaaaaaa", Title: "Song"}
	m = step(m, runCmd(m.toggleLike(song)))
	if !m.isLiked(song.ID) || len(m.pending) != 1 {
		t.Fatalf("liked %v, pending %v", m.isLiked(song.ID), m.pending)
	}

	// session 2: starts with it, and sends it once YouTube answers
	acct.down = false
	m = New(opt)
	if !m.isLiked(song.ID) {
		t.Fatal("the like didn't survive a restart")
	}
	m = step(m, runCmd(m.fetchLiked()))
	if len(acct.liked) != 1 || len(m.pending) != 0 || !m.isLiked(song.ID) {
		t.Fatalf("youtube has %v, pending %v, liked %v", acct.liked, m.pending, m.isLiked(song.ID))
	}

	// session 3: nothing waiting, still there
	m = New(opt)
	if len(m.pending) != 0 || !m.isLiked(song.ID) {
		t.Fatalf("pending %v, liked %v", m.pending, m.isLiked(song.ID))
	}
}

// runCmd runs a command and returns its message.
func runCmd(cmd func() tea.Msg) tea.Msg { return cmd() }

func TestTopResultLeads(t *testing.T) {
	songs := []yt.Track{{ID: "aaaaaaaaaa1", Title: "One"}, {ID: "aaaaaaaaaa2", Title: "Two"}}
	artist := yt.Item{Kind: yt.Artists, BrowseID: "UC1", Title: "Band"}
	rows := rowsOf(yt.Results{Top: &yt.Top{Item: &artist}, Songs: songs, Artists: []yt.Item{artist}})
	if len(rows) < 4 || rows[0].header != "Top result" || !rows[1].top || rows[1].item == nil {
		t.Fatalf("rows: %+v", rows)
	}
	for _, r := range rows {
		if r.header == "Artists" { // the artist is the top result already
			t.Fatalf("artist listed twice: %+v", rows)
		}
	}
	// the best match being a song keeps it out of the song list
	rows = rowsOf(yt.Results{Top: &yt.Top{Track: &songs[0]}, Songs: songs})
	n := 0
	for _, r := range rows {
		if r.track != nil && r.track.ID == songs[0].ID {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("top song shown %d times", n)
	}
}

func playlistsOf(name string, ts []yt.Track) playlists.Playlist {
	return playlists.Playlist{Name: name, Tracks: ts}
}
