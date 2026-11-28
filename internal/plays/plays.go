// Package plays keeps a log of every song you start, for the stats page
// (the play counts and streaks of koel, the history stats of Metrolist).
package plays

import (
	"bufio"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Play is one song started.
type Play struct {
	At     int64  `json:"t"` // unix seconds
	ID     string `json:"id"`
	Title  string `json:"title"`
	Artist string `json:"artist"`
}

// Load reads the log in path (empty if there is none).
func Load(path string) []Play {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	var out []Play
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var p Play
		if json.Unmarshal(sc.Bytes(), &p) == nil && p.ID != "" {
			out = append(out, p)
		}
	}
	return out
}

// Append adds p to the log in path, one line.
func Append(path string, p Play) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()
	data, _ := json.Marshal(p)
	_, err = f.Write(append(data, '\n'))
	return err
}

// Count is something played n times.
type Count struct {
	Name, Sub string // the song and its artist, or the artist alone
	N         int
}

// Top returns the n most played songs (byArtist false) or artists since
// since (zero: ever), most first; ties go to the more recent.
func Top(log []Play, since time.Time, n int, byArtist bool) []Count {
	idx := map[string]int{}
	var out []Count
	last := map[string]int64{}
	for _, p := range log {
		if p.At < since.Unix() {
			continue
		}
		key, name, sub := p.ID, p.Title, p.Artist
		if byArtist {
			if p.Artist == "" {
				continue
			}
			key, name, sub = p.Artist, p.Artist, ""
		}
		i, ok := idx[key]
		if !ok {
			i = len(out)
			idx[key] = i
			out = append(out, Count{Name: name, Sub: sub})
		}
		out[i].N++
		last[key] = max(last[key], p.At)
	}
	sort.SliceStable(out, func(a, b int) bool { return out[a].N > out[b].N })
	if len(out) > n {
		out = out[:n]
	}
	return out
}

// PerDay is the plays on each of the last days days, oldest first, ending on now's day.
func PerDay(log []Play, now time.Time, days int) []int {
	out := make([]int, days)
	today := day(now)
	for _, p := range log {
		d := int(today.Sub(day(time.Unix(p.At, 0))).Hours()/24 + 0.5)
		if d >= 0 && d < days {
			out[days-1-d]++
		}
	}
	return out
}

func day(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 12, 0, 0, 0, t.Location())
}

// Streak is the days in a row, up to today (or yesterday: today isn't over), with a play;
// Best is the longest run ever.
func Streak(log []Play, now time.Time) (current, best int) {
	seen := map[time.Time]bool{}
	for _, p := range log {
		seen[day(time.Unix(p.At, 0))] = true
	}
	var days []time.Time
	for d := range seen {
		days = append(days, d)
	}
	sort.Slice(days, func(a, b int) bool { return days[a].Before(days[b]) })
	run := 0
	for i, d := range days {
		if i > 0 && int(d.Sub(days[i-1]).Hours()/24+0.5) == 1 {
			run++
		} else {
			run = 1
		}
		best = max(best, run)
		if last := days[len(days)-1]; i == len(days)-1 {
			gap := int(day(now).Sub(last).Hours()/24 + 0.5)
			if gap <= 1 {
				current = run
			}
		}
	}
	return current, best
}
