// Package lyrics gets song lyrics from LRCLIB (https://lrclib.net), timed
// to the music when it has them.
package lyrics

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/Srindot/music-tui/internal/netx"
)

// Line is one line of lyrics; At is when it's sung (-1 when not timed).
type Line struct {
	At   time.Duration
	Text string
}

// Lyrics are a song's lines.
type Lyrics struct {
	Lines  []Line
	Synced bool // the lines have times
}

// ErrNotFound means LRCLIB has no lyrics for the song.
var ErrNotFound = errors.New("no lyrics found")

const api = "https://lrclib.net/api/"

type record struct {
	TrackName    string  `json:"trackName"`
	ArtistName   string  `json:"artistName"`
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  string  `json:"plainLyrics"`
	SyncedLyrics string  `json:"syncedLyrics"`
}

// Get finds the lyrics of a song: an exact match first, then a search.
func Get(ctx context.Context, title, artist, album string, seconds int) (Lyrics, error) {
	title = cleanTitle(title)
	q := url.Values{"track_name": {title}, "artist_name": {artist}}
	if album != "" {
		q.Set("album_name", album)
	}
	if seconds > 0 {
		q.Set("duration", strconv.Itoa(seconds))
	}
	var exact record
	if err := fetch(ctx, "get?"+q.Encode(), &exact); err == nil && (exact.SyncedLyrics != "" || exact.PlainLyrics != "") {
		return toLyrics(exact), nil
	}
	var found []record
	if err := fetch(ctx, "search?"+url.Values{"track_name": {title}, "artist_name": {artist}}.Encode(), &found); err != nil {
		return Lyrics{}, err
	}
	// prefer timed lyrics of a song about as long as this one
	sort.SliceStable(found, func(i, j int) bool { return score(found[i], seconds) > score(found[j], seconds) })
	for _, r := range found {
		if r.SyncedLyrics != "" || r.PlainLyrics != "" {
			return toLyrics(r), nil
		}
	}
	return Lyrics{}, ErrNotFound
}

func score(r record, seconds int) int {
	s := 0
	if r.SyncedLyrics != "" {
		s += 2
	}
	if seconds > 0 && abs(int(r.Duration)-seconds) <= 3 {
		s += 3
	}
	return s
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

func fetch(ctx context.Context, path string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "music-tui")
	resp, err := netx.Client.Do(req)
	if err != nil {
		return fmt.Errorf("lyrics: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return ErrNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("lyrics: %s", resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

func toLyrics(r record) Lyrics {
	if r.SyncedLyrics != "" {
		if l := ParseLRC(r.SyncedLyrics); len(l.Lines) > 0 {
			return l
		}
	}
	var lines []Line
	for _, t := range strings.Split(r.PlainLyrics, "\n") {
		lines = append(lines, Line{At: -1, Text: strings.TrimSpace(t)})
	}
	return Lyrics{Lines: lines}
}

var lrcTime = regexp.MustCompile(`\[(\d+):(\d+(?:\.\d+)?)\]`)

// ParseLRC reads timed lyrics: "[01:23.45] text" lines, in time order.
func ParseLRC(s string) Lyrics {
	var lines []Line
	for _, raw := range strings.Split(s, "\n") {
		stamps := lrcTime.FindAllStringSubmatchIndex(raw, -1)
		if len(stamps) == 0 {
			continue
		}
		text := strings.TrimSpace(raw[stamps[len(stamps)-1][1]:])
		for _, st := range stamps { // a line may be sung several times
			min, _ := strconv.Atoi(raw[st[2]:st[3]])
			sec, _ := strconv.ParseFloat(raw[st[4]:st[5]], 64)
			lines = append(lines, Line{At: time.Duration((float64(min)*60 + sec) * float64(time.Second)), Text: text})
		}
	}
	sort.SliceStable(lines, func(i, j int) bool { return lines[i].At < lines[j].At })
	return Lyrics{Lines: lines, Synced: true}
}

// Current is the index of the line being sung at pos, or -1 before the first.
func (l Lyrics) Current(pos time.Duration) int {
	if !l.Synced {
		return -1
	}
	return sort.Search(len(l.Lines), func(i int) bool { return l.Lines[i].At > pos }) - 1
}

var noise = regexp.MustCompile(`(?i)\s*[\(\[](official|lyric|audio|video|visuali[sz]er|remaster|hd|4k|mv)[^\)\]]*[\)\]]`)

// cleanTitle drops "(Official Video)"-style tags that lyrics sites don't have.
func cleanTitle(t string) string {
	return strings.TrimSpace(noise.ReplaceAllString(t, ""))
}
