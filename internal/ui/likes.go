package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/history"
	"github.com/Srindot/music-tui/internal/yt"
)

// Liking a song (f) puts it in Liked Songs: Liked Music on your YouTube
// account when you're logged in, so your phone has it too; a list on this
// computer otherwise.

// A like is kept in three places: the screen, a copy on this computer
// (liked.json, so the next session starts with it), and YouTube. When
// YouTube can't be reached the like waits in liked-pending.json and goes up
// the next time the app starts, so nothing is lost.

// pendingLike is a like (or taken-back like) YouTube hasn't heard about yet.
type pendingLike struct {
	Track yt.Track `json:"track"`
	On    bool     `json:"on"`
}

type likedMsg struct {
	tracks []yt.Track
	done   []pendingLike // the pending likes that went up just now
	err    error
}

// likeSentMsg reports a like sent to YouTube.
type likeSentMsg struct {
	p   pendingLike
	err error
}

func (m Model) isLiked(id string) bool { return m.likedSet[id] }

func (m *Model) setLiked(tracks []yt.Track) {
	m.liked = tracks
	m.likedSet = map[string]bool{}
	for _, t := range tracks {
		m.likedSet[t.ID] = true
	}
}

// saveLiked keeps the copy on this computer.
func (m *Model) saveLiked() {
	if m.opt.LikedPath == "" {
		return
	}
	if err := history.SaveAll(m.opt.LikedPath, m.liked); err != nil {
		m.setError("couldn't save your liked songs: " + err.Error())
	}
}

func (m *Model) savePending() {
	if m.opt.PendingPath == "" {
		return
	}
	data, err := json.Marshal(m.pending)
	if err == nil {
		tmp := m.opt.PendingPath + ".tmp"
		if err = os.WriteFile(tmp, data, 0o644); err == nil {
			err = os.Rename(tmp, m.opt.PendingPath)
		}
	}
	if err != nil {
		m.setError("couldn't save your unsent likes: " + err.Error())
	}
}

func loadPending(path string) []pendingLike {
	var p []pendingLike
	if data, err := os.ReadFile(path); err == nil {
		_ = json.Unmarshal(data, &p)
	}
	return p
}

// queueLike remembers a like for YouTube, replacing an older one of the song.
func (m *Model) queueLike(p pendingLike) {
	m.pending = slices.DeleteFunc(m.pending, func(x pendingLike) bool { return x.Track.ID == p.Track.ID })
	m.pending = append(m.pending, p)
	m.savePending()
}

// applyPending lays the likes YouTube hasn't heard about over its list.
func applyPending(tracks []yt.Track, pending []pendingLike) []yt.Track {
	for _, p := range pending {
		tracks = slices.DeleteFunc(slices.Clone(tracks), func(x yt.Track) bool { return x.ID == p.Track.ID })
		if p.On {
			tracks = append([]yt.Track{p.Track}, tracks...)
		}
	}
	return tracks
}

// fetchLiked sends the waiting likes, then reads Liked Music.
func (m Model) fetchLiked() tea.Cmd {
	a := m.opt.Account
	pending := slices.Clone(m.pending)
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		var done []pendingLike
		for _, p := range pending {
			if err := a.Like(ctx, p.Track.ID, p.On); err != nil {
				break // still can't reach YouTube: keep the rest waiting
			}
			done = append(done, p)
		}
		tracks, err := a.LikedSongs(ctx)
		return likedMsg{tracks: tracks, done: done, err: err}
	}
}

func (m *Model) gotLiked(msg likedMsg) {
	m.pending = slices.DeleteFunc(m.pending, func(x pendingLike) bool {
		return slices.ContainsFunc(msg.done, func(d pendingLike) bool { return d.Track.ID == x.Track.ID && d.On == x.On })
	})
	m.savePending()
	if msg.err != nil {
		// keep the copy from last time instead of showing nothing
		m.setError("couldn't load your liked songs from YouTube (showing the saved ones): " + msg.err.Error())
		return
	}
	m.setLiked(applyPending(msg.tracks, m.pending))
	m.saveLiked()
	if n := len(m.pending); n > 0 {
		m.setError(fmt.Sprintf("%d liked songs are waiting to go up to YouTube", n))
	}
}

// likeTarget is the song f acts on: the one under the cursor, or the one
// playing only when there's no list (Now Playing, lyrics).
func (m Model) likeTarget() (yt.Track, bool) {
	if m.homeShown() || m.lyrics {
		return m.current()
	}
	// on a list the cursor decides, never the song playing: if it rests on
	// something that isn't a song (an artist, a heading), nothing is liked
	return m.selected()
}

// toggleLike likes t, or takes the like back.
func (m *Model) toggleLike(t yt.Track) tea.Cmd {
	on := !m.isLiked(t.ID)
	if on {
		m.setLiked(append([]yt.Track{t}, m.liked...))
		m.setNotice("♥ liked " + t.Title)
	} else {
		m.setLiked(slices.DeleteFunc(slices.Clone(m.liked), func(x yt.Track) bool { return x.ID == t.ID }))
		m.setNotice("removed from Liked Songs: " + t.Title)
		if m.section == secLiked {
			m.cursor[secLiked] = min(m.cursor[secLiked], max(len(m.liked)-1, 0))
		}
	}
	m.saveLiked()
	p := pendingLike{Track: t, On: on}
	if m.opt.Account == nil {
		m.queueLike(p) // goes up when you log in
		return nil
	}
	a := m.opt.Account
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), accountLimit)
		defer cancel()
		return likeSentMsg{p: p, err: a.Like(ctx, p.Track.ID, p.On)}
	}
}

func (m *Model) likeSent(msg likeSentMsg) {
	if msg.err == nil {
		m.pending = slices.DeleteFunc(m.pending, func(x pendingLike) bool { return x.Track.ID == msg.p.Track.ID })
		m.savePending()
		return
	}
	m.queueLike(msg.p)
	m.setError("saved here, but couldn't reach YouTube yet (it will retry next time): " + msg.err.Error())
}
