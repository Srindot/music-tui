package ui

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/music-tui/internal/player"
)

func TestBlockedSongsAreSkipped(t *testing.T) {
	m, _ := setup(t, nil)
	m.opt.BlockedPath = filepath.Join(t.TempDir(), "b.json")
	m = typeText(m, "x")
	m = keys(m, "l")           // plays the first
	m = keys(m, "j", "X", "h") // blocks the second
	m = keys(m, "n")
	if m.queue[m.playing].ID != m.queue[2].ID {
		t.Fatalf("playing %d, should have skipped the blocked second song", m.playing)
	}
	if got := loadBlocked(m.opt.BlockedPath); len(got) != 1 {
		t.Fatalf("not saved: %v", got)
	}
}

func TestSleepAfterSong(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l", "T", "T", "T", "T") // 15, 30, 60, after the song
	if !m.sleepEnd {
		t.Fatal("not set to stop after the song")
	}
	n := len(pl.played)
	m = step(m, player.Event{Kind: player.Ended})
	if len(pl.played) != n || m.sleepEnd {
		t.Fatalf("went on after the sleep timer: %d", len(pl.played))
	}
}

func TestSleepTimerPauses(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l", "T")
	m.sleepAt = time.Now().Add(-time.Second)
	m = step(m, frameMsg{})
	if pl.toggles != 1 || !m.sleepAt.IsZero() {
		t.Fatalf("toggles %d", pl.toggles)
	}
}

func TestLyricOffset(t *testing.T) {
	m, _ := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l", ".", ".")
	id := m.queue[m.playing].ID
	if m.lyrShift[id] != 0.5 {
		t.Fatalf("shift %v", m.lyrShift[id])
	}
	m = keys(m, ",")
	if m.lyricClock() != m.pos+0.3+0.25 {
		t.Fatalf("clock %v", m.lyricClock())
	}
}

func TestSpeedKeys(t *testing.T) {
	m, _ := setup(t, nil)
	m = keys(m, "esc", ">", ">", ">", ">", ">", ">", ">")
	if m.speed != 2 {
		t.Fatalf("speed %v", m.speed)
	}
	m = keys(m, "|")
	if m.speed != 1 {
		t.Fatalf("speed %v", m.speed)
	}
}

func TestStatsPage(t *testing.T) {
	m, _ := setup(t, nil)
	m.opt.PlaysPath = filepath.Join(t.TempDir(), "plays.jsonl")
	m = typeText(m, "x")
	m = keys(m, "l")
	m = step(m, player.Event{Kind: player.Loaded})
	m = step(m, player.Event{Kind: player.Loaded})
	if len(m.plays) != 2 {
		t.Fatalf("plays %d", len(m.plays))
	}
	m = keys(m, "8")
	if m.section != secStats {
		t.Fatalf("section %d", m.section)
	}
	v := m.View()
	for _, want := range []string{"streak", "Most played songs", "2×"} {
		if !strings.Contains(ansi.Strip(v), want) {
			t.Fatalf("stats page lacks %q:\n%s", want, ansi.Strip(v))
		}
	}
}

// With covers available, every song table shows each song on two lines with its cover.
func TestSongTablesShowCovers(t *testing.T) {
	m, _ := setup(t, nil)
	m.opt.Thumb = func(_ context.Context, _ string, cols, rows int, _ bool) (string, error) {
		return strings.TrimSuffix(strings.Repeat(strings.Repeat("@", cols)+"\n", rows), "\n"), nil
	}
	m = typeText(m, "x")
	m = keys(m, "l", "h", "4") // Liked Songs is empty: use the queue instead
	m = keys(m, "5")
	if len(m.list()) == 0 {
		t.Fatal("no songs in the queue")
	}
	m = run(m, m.ensureThumbs())
	v := ansi.Strip(m.View())
	if !strings.Contains(v, "@@") {
		t.Fatalf("no covers in the table:\n%s", v)
	}
	if m.rowStride() != 2 {
		t.Fatal("rows should take two lines")
	}
	w, h := 120, 40
	if lines := strings.Count(v, "\n") + 1; lines > h {
		t.Fatalf("view too tall: %d lines for %d", lines, h)
	}
	_ = w
}

// s goes to the Search page without opening its box; / opens it.
func TestSearchPageDoesNotStealFocus(t *testing.T) {
	m, _ := setup(t, nil)
	m = keys(m, "esc", "4", "s")
	if m.section != secSearch || m.asking == promptSearch {
		t.Fatalf("s: section %d asking %v", m.section, m.asking)
	}
	m = keys(m, "h", "tab", "2")
	if m.asking == promptSearch {
		t.Fatal("tab and 2 opened the search box")
	}
	m = keys(m, "/")
	if m.asking != promptSearch {
		t.Fatal("/ should open the search box")
	}
}

func TestRepeatThisSongKey(t *testing.T) {
	m, pl := setup(t, nil)
	m = typeText(m, "x")
	m = keys(m, "l", "O")
	if m.repeat != repeatOne {
		t.Fatal("O should repeat the song")
	}
	n, cur := len(pl.played), m.playing
	m = step(m, player.Event{Kind: player.Ended})
	if m.playing != cur || len(pl.played) != n+1 {
		t.Fatal("the song should play again")
	}
	if m = keys(m, "O"); m.repeat != repeatOff {
		t.Fatal("O again should stop it")
	}
}

// For You is a page of its own: Search keeps its results while it's shown.
func TestForYouKeepsSearchApart(t *testing.T) {
	m, _ := accountSetup(t)
	m = typeText(m, "x") // not logged in the helper's search: results appear
	m = keys(m, "esc")
	found := len(m.rows)
	if found == 0 {
		t.Fatal("no search results")
	}
	m = keys(m, "2")
	if m.section != secHome || len(m.rows) == found {
		t.Fatalf("For You shows the search rows: section %d rows %d", m.section, len(m.rows))
	}
	m = keys(m, "3")
	if m.section != secSearch || len(m.rows) != found {
		t.Fatalf("Search lost its results: %d vs %d", len(m.rows), found)
	}
}
