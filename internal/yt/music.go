package yt

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/Srindot/music-tui/internal/netx"
)

// YouTube Music's own web API (InnerTube): a search takes about half a
// second, where yt-dlp needs two, and it knows each song's album and cover.

// musicAPI is where requests go (a test server in tests).
var musicAPI = "https://music.youtube.com/youtubei/v1/"

const (
	clientVersion = "1.20251015.03.00"
	songsOnly     = "EgWKAQIIAWoKEAkQBRAKEAMQBA==" // the "Songs" search filter
)

func (c Client) music(ctx context.Context, endpoint string, body map[string]any) (any, error) {
	return musicCall(ctx, endpoint, body, nil)
}

// musicCall posts to YouTube Music's API, with headers (a login) if given.
func musicCall(ctx context.Context, endpoint string, body map[string]any, headers map[string]string) (any, error) {
	body["context"] = map[string]any{"client": map[string]any{
		"clientName": "WEB_REMIX", "clientVersion": clientVersion, "hl": "en", "gl": "US",
	}}
	data, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, musicAPI+endpoint+"?prettyPrint=false", bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://music.youtube.com")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := netx.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("YouTube Music: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, fmt.Errorf("YouTube Music: %s: %w", resp.Status, ErrRejected)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("YouTube Music: %s", resp.Status)
	}
	var out any
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		return nil, fmt.Errorf("YouTube Music: %w", err)
	}
	return out, nil
}

// musicSearch finds songs on YouTube Music.
func (c Client) musicSearch(ctx context.Context, query string, n int) ([]Track, error) {
	resp, err := c.music(ctx, "search", map[string]any{"query": query, "params": songsOnly})
	if err != nil {
		return nil, err
	}
	var tracks []Track
	for _, item := range find(resp, "musicResponsiveListItemRenderer") {
		if t, ok := searchItem(item); ok {
			tracks = append(tracks, t)
		}
		if len(tracks) == n {
			break
		}
	}
	return tracks, nil
}

// musicRadio is YouTube Music's endless mix for t.
func (c Client) musicRadio(ctx context.Context, t Track) ([]Track, error) {
	resp, err := c.music(ctx, "next", map[string]any{
		"videoId": t.ID, "playlistId": "RDAMVM" + t.ID, "isAudioOnly": true,
	})
	if err != nil {
		return nil, err
	}
	var tracks []Track
	seen := map[string]bool{}
	for _, item := range find(resp, "playlistPanelVideoRenderer") {
		if t, ok := radioItem(item); ok && !seen[t.ID] {
			seen[t.ID] = true
			tracks = append(tracks, t)
		}
	}
	return tracks, nil
}

func searchItem(item any) (Track, bool) {
	cols := list(get(item, "flexColumns"))
	if len(cols) < 2 {
		return Track{}, false
	}
	titleRuns := list(get(cols[0], "musicResponsiveListItemFlexColumnRenderer", "text", "runs"))
	if len(titleRuns) == 0 {
		return Track{}, false
	}
	t := Track{
		ID:    str(get(titleRuns[0], "navigationEndpoint", "watchEndpoint", "videoId")),
		Title: str(get(titleRuns[0], "text")),
		Thumb: bigThumb(lastThumb(get(item, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"))),
	}
	if t.ID == "" {
		t.ID = str(get(item, "playlistItemData", "videoId"))
	}
	t.Official = officialType(str(get(titleRuns[0], "navigationEndpoint", "watchEndpoint",
		"watchEndpointMusicSupportedConfigs", "watchEndpointMusicConfig", "musicVideoType")))
	byline(&t, list(get(cols[1], "musicResponsiveListItemFlexColumnRenderer", "text", "runs")))
	return t, len(t.ID) == 11 && t.Title != ""
}

func radioItem(item any) (Track, bool) {
	t := Track{
		ID:    str(get(item, "videoId")),
		Title: str(get(list(get(item, "title", "runs")), 0, "text")),
		Thumb: bigThumb(lastThumb(get(item, "thumbnail", "thumbnails"))),
	}
	byline(&t, list(get(item, "longBylineText", "runs")))
	if d := parseClock(str(get(list(get(item, "lengthText", "runs")), 0, "text"))); d > 0 {
		t.Duration = d
	}
	return t, len(t.ID) == 11 && t.Title != ""
}

// byline reads "Artist • Album • 4:09"-style runs: links say what they are.
func byline(t *Track, runs []any) {
	var artists []string
	var plain []string
	for _, r := range runs {
		text := str(get(r, "text"))
		switch str(get(r, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs",
			"browseEndpointContextMusicConfig", "pageType")) {
		case "MUSIC_PAGE_TYPE_ARTIST", "MUSIC_PAGE_TYPE_USER_CHANNEL":
			artists = append(artists, text)
		case "MUSIC_PAGE_TYPE_ALBUM":
			t.Album = text
		default:
			if d := parseClock(text); d > 0 {
				t.Duration = d
			} else if s := strings.TrimSpace(text); s != "" && s != "•" && s != "&" && s != "," && !kindLabels[s] {
				plain = append(plain, s)
			}
		}
	}
	if len(artists) == 0 && len(plain) > 0 {
		artists = plain[:1] // an artist without a page
	}
	t.Artist = strings.Join(artists, ", ")
}

// kindLabels are the words YouTube puts before a result's details.
var kindLabels = map[string]bool{"Song": true, "Video": true, "Single": true, "EP": true, "Album": true,
	"Playlist": true, "Artist": true}

var clockRe = regexp.MustCompile(`^\d+(:\d{2}){1,2}$`)

// parseClock reads "4:09" or "1:02:03" as seconds; 0 if it isn't one.
func parseClock(s string) int {
	if !clockRe.MatchString(s) {
		return 0
	}
	total := 0
	for _, p := range strings.Split(s, ":") {
		n, _ := strconv.Atoi(p)
		total = total*60 + n
	}
	return total
}

var thumbSize = regexp.MustCompile(`=w\d+-h\d+`)

// bigThumb asks for the cover at 544 pixels instead of the list's 60.
func bigThumb(url string) string {
	if thumbSize.MatchString(url) {
		return thumbSize.ReplaceAllString(url, "=w544-h544")
	}
	return url
}

func lastThumb(v any) string {
	l := list(v)
	if len(l) == 0 {
		return ""
	}
	return str(get(l[len(l)-1], "url"))
}

// find collects every value under key, anywhere in v.
func find(v any, key string) []any {
	var out []any
	var walk func(any)
	walk = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			keys := make([]string, 0, len(x))
			for k := range x {
				keys = append(keys, k)
			}
			sort.Strings(keys) // the same order every time
			for _, k := range keys {
				if k == key {
					out = append(out, x[k])
				}
				walk(x[k])
			}
		case []any:
			for _, child := range x {
				walk(child)
			}
		}
	}
	walk(v)
	return out
}

// get follows a path of keys (strings) and indexes (ints); nil if it breaks.
func get(v any, path ...any) any {
	for _, p := range path {
		switch k := p.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				return nil
			}
			v = m[k]
		case int:
			l, ok := v.([]any)
			if !ok || k >= len(l) {
				return nil
			}
			v = l[k]
		}
	}
	return v
}

func list(v any) []any {
	l, _ := v.([]any)
	return l
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
