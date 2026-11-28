// Package yt finds music on YouTube through yt-dlp.
package yt

import (
	"bufio"
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// Track is one song (a YouTube video).
type Track struct {
	ID       string `json:"id"`
	Title    string `json:"title"`
	Artist   string `json:"artist"`   // the channel
	Duration int    `json:"duration"` // seconds; 0 when unknown
	Album    string `json:"album,omitempty"`
	Thumb    string `json:"thumb,omitempty"`    // cover picture
	Official bool   `json:"official,omitempty"` // YouTube Music's own audio or the artist's video, not an upload
	SetID    string `json:"-"`                  // its entry in a YouTube playlist
}

// Cover is the address of t's picture: the album cover, or the video's.
func (t Track) Cover() string {
	if t.Thumb != "" {
		return t.Thumb
	}
	return "https://i.ytimg.com/vi/" + t.ID + "/hqdefault.jpg"
}

// URL is where mpv plays the track from.
func (t Track) URL() string { return "https://www.youtube.com/watch?v=" + t.ID }

// Client runs yt-dlp.
type Client struct {
	Path    string // the yt-dlp command
	helpers *helpers
}

// NewClient finds songs' audio with the yt-dlp at path, kept running between
// lookups. Close stops it.
func NewClient(path string) Client { return Client{Path: path, helpers: newHelpers(path)} }

// Warm starts the kept-running yt-dlp now, so the first song doesn't wait
// for it.
func (c Client) Warm() {
	if c.helpers != nil {
		go c.helpers.once.Do(c.helpers.start)
	}
}

// Close stops the yt-dlp kept running.
func (c Client) Close() {
	if c.helpers != nil {
		c.helpers.close()
	}
}

// fields are what each result line holds, tab separated.
const fields = "%(id)s\t%(title)s\t%(channel)s\t%(duration)s"

// Search returns up to n songs for query, from YouTube Music; from YouTube
// through yt-dlp if that fails.
func (c Client) Search(ctx context.Context, query string, n int) ([]Track, error) {
	if tracks, err := c.musicSearch(ctx, query, n); err == nil && len(tracks) > 0 {
		return tracks, nil
	}
	return c.list(ctx, fmt.Sprintf("ytsearch%d:%s", n, query))
}

// Radio returns songs like t: YouTube Music's mix for it, starting with t.
func (c Client) Radio(ctx context.Context, t Track) ([]Track, error) {
	if tracks, err := c.musicRadio(ctx, t); err == nil && len(tracks) > 1 {
		return tracks, nil
	}
	return c.list(ctx, "https://www.youtube.com/watch?v="+t.ID+"&list=RD"+t.ID, "--playlist-end", "40")
}

// StreamURL finds the address of t's audio, for the player to open directly
// (much quicker than letting it ask yt-dlp itself). It works for some hours.
func (c Client) StreamURL(ctx context.Context, t Track) (string, error) {
	if c.helpers != nil {
		if url, ok, err := c.helpers.streamURL(ctx, t.ID, isUrgent(ctx)); ok {
			return url, err
		}
	}
	out, err := exec.CommandContext(ctx, c.Path, "-f", "bestaudio/best", "-g", "--no-warnings",
		"--no-playlist", "--", t.URL()).Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return "", fmt.Errorf("yt-dlp: %s", lastLine(string(ee.Stderr)))
		}
		return "", fmt.Errorf("yt-dlp: %w", err)
	}
	url := strings.TrimSpace(strings.SplitN(string(out), "\n", 2)[0])
	if !strings.HasPrefix(url, "http") {
		return "", fmt.Errorf("yt-dlp gave no audio address for %s", t.ID)
	}
	return url, nil
}

func (c Client) list(ctx context.Context, target string, extra ...string) ([]Track, error) {
	args := append([]string{"--flat-playlist", "--no-warnings", "--print", fields}, extra...)
	cmd := exec.CommandContext(ctx, c.Path, append(args, "--", target)...)
	out, err := cmd.Output()
	if err != nil {
		if ee, ok := err.(*exec.ExitError); ok && len(ee.Stderr) > 0 {
			return nil, fmt.Errorf("yt-dlp: %s", lastLine(string(ee.Stderr)))
		}
		return nil, fmt.Errorf("yt-dlp: %w", err)
	}
	return parse(string(out)), nil
}

// parse reads yt-dlp's result lines, skipping anything malformed.
func parse(out string) []Track {
	var tracks []Track
	sc := bufio.NewScanner(strings.NewReader(out))
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		f := strings.Split(sc.Text(), "\t")
		if len(f) != 4 || len(f[0]) != 11 {
			continue
		}
		t := Track{ID: f[0], Title: f[1], Artist: f[2]}
		if t.Artist == "NA" {
			t.Artist = ""
		}
		if d, err := strconv.ParseFloat(f[3], 64); err == nil {
			t.Duration = int(d)
		}
		tracks = append(tracks, t)
	}
	return tracks
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimPrefix(lines[len(lines)-1], "ERROR: ")
}
