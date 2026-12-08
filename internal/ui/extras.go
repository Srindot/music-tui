package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/Srindot/music-tui/internal/yt"
)

// Small player extras taken from the players in resources/: a sleep timer
// (LX Music, Metrolist), playback speed (pear-desktop), a lyric offset per
// song (LX Music, Metrolist) and a blocklist of songs to skip (LX Music's
// dislike list, pear-desktop's skip-disliked-songs).

// cyclePlayMode is the one key for how songs go on: in order, shuffled, or
// the same song again.
func (m Model) cyclePlayMode() (tea.Model, tea.Cmd) {
	switch {
	case m.repeat == repeatOne: // → in order
		m.repeat = repeatOff
		m.setNotice("play mode: in order")
		if m.shuffle {
			return m.toggleShuffle()
		}
		return m, nil
	case m.shuffle: // → repeat the song
		m.repeat = repeatOne
		m.setNotice("play mode: repeat this song")
		return m.toggleShuffleQuiet()
	}
	m.repeat = repeatOff // in order → shuffle
	next, cmd := m.toggleShuffle()
	nm := next.(Model)
	nm.setNotice("play mode: shuffle")
	return nm, cmd
}

// toggleShuffleQuiet turns shuffle off, keeping the notice already set.
func (m Model) toggleShuffleQuiet() (tea.Model, tea.Cmd) {
	next, cmd := m.toggleShuffle()
	nm := next.(Model)
	nm.setNotice("play mode: repeat this song")
	return nm, cmd
}

// ---------- sleep timer ----------

// sleepSteps are what T cycles through: minutes, and 0 for "after this song".
var sleepSteps = []int{15, 30, 60, 0}

func (m Model) cycleSleep() (tea.Model, tea.Cmd) {
	switch {
	case m.sleepOn == 0:
		m.sleepOn = 1
	case m.sleepOn > len(sleepSteps):
		m.sleepOn = 0
	default:
		m.sleepOn++
	}
	m.sleepAt, m.sleepEnd = time.Time{}, false
	switch {
	case m.sleepOn == 0 || m.sleepOn > len(sleepSteps):
		m.sleepOn = 0
		m.setNotice("sleep timer off")
	case sleepSteps[m.sleepOn-1] == 0:
		m.sleepEnd = true
		m.setNotice("sleep: stops after this song")
	default:
		d := time.Duration(sleepSteps[m.sleepOn-1]) * time.Minute
		m.sleepAt = time.Now().Add(d)
		m.setNotice(fmt.Sprintf("sleep: stops in %d minutes", int(d.Minutes())))
	}
	return m, nil
}

// sleepDue pauses the music when the timer ran out.
func (m Model) sleepDue() Model {
	if !m.sleepAt.IsZero() && time.Now().After(m.sleepAt) {
		m.sleepAt, m.sleepOn = time.Time{}, 0
		if m.playing >= 0 && !m.paused {
			m.opt.Player.TogglePause()
		}
		m.setNotice("sleep timer: paused")
	}
	return m
}

// sleepLabel is "⏾ 12:30" or "⏾ song end" for the status line.
func (m Model) sleepLabel() string {
	switch {
	case m.sleepEnd:
		return "⏾ song end"
	case !m.sleepAt.IsZero():
		left := max(time.Until(m.sleepAt), 0)
		return fmt.Sprintf("⏾ %d:%02d", int(left.Minutes()), int(left.Seconds())%60)
	}
	return ""
}

// ---------- playback speed ----------

// SpeedPlayer is a Player that can change its speed.
type SpeedPlayer interface{ SetSpeed(x float64) }

func (m Model) changeSpeed(by float64) (tea.Model, tea.Cmd) {
	if m.speed == 0 {
		m.speed = 1
	}
	m.speed = min(max(m.speed+by, 0.5), 2)
	if by == 0 {
		m.speed = 1
	}
	if sp, ok := m.opt.Player.(SpeedPlayer); ok {
		sp.SetSpeed(m.speed)
	}
	m.setNotice(fmt.Sprintf("speed %.2g×", m.speed))
	return m, nil
}

// ---------- volume levelling ----------

// NormalizePlayer is a Player that can even out the loudness of songs.
type NormalizePlayer interface{ SetNormalize(on bool) }

func (m Model) toggleNormalize() (tea.Model, tea.Cmd) {
	m.normalize = !m.normalize
	if np, ok := m.opt.Player.(NormalizePlayer); ok {
		np.SetNormalize(m.normalize)
	}
	if m.normalize {
		m.setNotice("volume levelling on: songs play equally loud")
	} else {
		m.setNotice("volume levelling off")
	}
	return m, nil
}

// ---------- lyric offset ----------

// lyricClock is the playing time the lyrics follow, shifted by the song's offset.
func (m Model) lyricClock() float64 {
	if t, ok := m.current(); ok {
		return m.pos + 0.3 + m.lyrShift[t.ID]
	}
	return m.pos + 0.3
}

// nudgeLyrics moves the lyrics of the playing song earlier (-) or later (+).
func (m Model) nudgeLyrics(by float64) (tea.Model, tea.Cmd) {
	t, ok := m.current()
	if !ok {
		return m, nil
	}
	if m.lyrShift == nil {
		m.lyrShift = map[string]float64{}
	}
	if by == 0 {
		delete(m.lyrShift, t.ID)
	} else {
		m.lyrShift[t.ID] += by
	}
	m.setNotice(fmt.Sprintf("lyrics %+.2g s", m.lyrShift[t.ID]))
	return m, nil
}

// ---------- blocklist ----------

func (m Model) isBlocked(id string) bool { _, ok := m.blocked[id]; return ok }

func loadBlocked(path string) map[string]yt.Track {
	out := map[string]yt.Track{}
	if path == "" {
		return out
	}
	var l []yt.Track
	if data, err := os.ReadFile(path); err == nil && json.Unmarshal(data, &l) == nil {
		for _, t := range l {
			out[t.ID] = t
		}
	}
	return out
}

func (m *Model) saveBlocked() {
	if m.opt.BlockedPath == "" {
		return
	}
	l := make([]yt.Track, 0, len(m.blocked))
	for _, t := range m.blocked {
		l = append(l, t)
	}
	data, _ := json.Marshal(l)
	tmp := m.opt.BlockedPath + ".tmp"
	if os.WriteFile(tmp, data, 0o644) == nil {
		_ = os.Rename(tmp, m.opt.BlockedPath)
	}
}

// toggleBlock blocks the song under the cursor (the playing one on Now
// Playing): it's skipped from then on. Again takes it back.
func (m Model) toggleBlock() (tea.Model, tea.Cmd) {
	t, ok := m.likeTarget()
	if !ok {
		return m, nil
	}
	if m.blocked == nil {
		m.blocked = map[string]yt.Track{}
	}
	if m.isBlocked(t.ID) {
		delete(m.blocked, t.ID)
		m.setNotice("unblocked " + t.Title)
		m.saveBlocked()
		return m, nil
	}
	m.blocked[t.ID] = t
	m.saveBlocked()
	m.setNotice("blocked " + t.Title + " · X brings it back")
	if cur, ok := m.current(); ok && cur.ID == t.ID {
		return m.skip(1)
	}
	return m, nil
}
