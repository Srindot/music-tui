package yt

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"
)

// Account is your YouTube Music account, signed in with your browser's
// cookies: its playlists are the ones every YouTube Music app shows.
type Account struct {
	cookie  string // the Cookie header
	sapisid string // signs each request
}

// ErrNoLogin means no account is set up (see "music-tui login").
var ErrNoLogin = errors.New("not logged in")

// ErrRejected means YouTube didn't accept the saved login (its cookies
// expired or were rotated): log in again.
var ErrRejected = errors.New("YouTube didn't accept the login")

// LoadAccount reads the cookies yt-dlp saved (Netscape cookie file format).
func LoadAccount(path string) (*Account, error) {
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return nil, ErrNoLogin
	}
	if err != nil {
		return nil, err
	}
	defer f.Close()
	cookies := map[string]string{}
	var order []string
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimPrefix(sc.Text(), "#HttpOnly_")
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		f := strings.Split(line, "\t")
		if len(f) != 7 || !strings.HasSuffix(strings.TrimPrefix(f[0], "."), "youtube.com") {
			continue
		}
		if _, seen := cookies[f[5]]; !seen {
			order = append(order, f[5])
		}
		cookies[f[5]] = f[6]
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	sapisid := cookies["SAPISID"]
	if sapisid == "" {
		sapisid = cookies["__Secure-3PAPISID"]
	}
	if sapisid == "" {
		return nil, fmt.Errorf("%s has no YouTube login: are you logged in to YouTube in that browser?", path)
	}
	parts := make([]string, len(order))
	for i, name := range order {
		parts[i] = name + "=" + cookies[name]
	}
	return &Account{cookie: strings.Join(parts, "; "), sapisid: sapisid}, nil
}

// headers sign a request the way the YouTube Music website does.
func (a *Account) headers(now time.Time) map[string]string {
	ts := fmt.Sprint(now.Unix())
	sum := sha1.Sum([]byte(ts + " " + a.sapisid + " https://music.youtube.com"))
	return map[string]string{
		"Cookie":          a.cookie,
		"Authorization":   "SAPISIDHASH " + ts + "_" + hex.EncodeToString(sum[:]),
		"X-Origin":        "https://music.youtube.com",
		"X-Goog-AuthUser": "0",
	}
}

func (a *Account) call(ctx context.Context, endpoint string, body map[string]any) (any, error) {
	return musicCall(ctx, endpoint, body, a.headers(time.Now()))
}

// RemotePlaylist is a playlist in your library.
type RemotePlaylist struct {
	ID   string // without the "VL" prefix
	Name string
}

// Playlists lists the playlists in your library (Liked Music included).
func (a *Account) Playlists(ctx context.Context) ([]RemotePlaylist, error) {
	resp, err := a.call(ctx, "browse", map[string]any{"browseId": "FEmusic_liked_playlists"})
	if err != nil {
		return nil, err
	}
	var out []RemotePlaylist
	seen := map[string]bool{}
	for _, item := range find(resp, "musicTwoRowItemRenderer") {
		id := str(get(item, "navigationEndpoint", "browseEndpoint", "browseId"))
		name := str(get(list(get(item, "title", "runs")), 0, "text"))
		if !strings.HasPrefix(id, "VL") || name == "" || seen[id] {
			continue // "New playlist" and the like
		}
		seen[id] = true
		out = append(out, RemotePlaylist{ID: strings.TrimPrefix(id, "VL"), Name: name})
	}
	if out == nil && len(find(resp, "musicTwoRowItemRenderer")) == 0 && len(find(resp, "gridRenderer")) == 0 {
		return nil, fmt.Errorf("%w: run music-tui login again", ErrRejected)
	}
	return out, nil
}

// PlaylistTracks lists the songs of a playlist (up to a few thousand).
func (a *Account) PlaylistTracks(ctx context.Context, id string) ([]Track, error) {
	return browsePlaylist(ctx, a.call, id, true)
}

// History lists what you played on any device signed in to the account
// (Metrolist, YouTube Music, ...), the latest first.
func (a *Account) History(ctx context.Context) ([]Track, error) {
	resp, err := a.call(ctx, "browse", map[string]any{"browseId": "FEmusic_history"})
	if err != nil {
		return nil, err
	}
	var out []Track
	for _, item := range find(resp, "musicResponsiveListItemRenderer") {
		if t, ok := playlistItem(item); ok {
			out = append(out, t)
		}
	}
	return out, nil
}

// SaveToLibrary adds a playlist or an album to your library (it shows in
// YouTube Music and Metrolist). Artists aren't supported.
func (a *Account) SaveToLibrary(ctx context.Context, item Item) error {
	id := ""
	switch item.Kind {
	case Playlists:
		id = strings.TrimPrefix(item.BrowseID, "VL")
	case Albums: // an album is a playlist underneath: OLAK5uy…
		resp, err := a.call(ctx, "browse", map[string]any{"browseId": item.BrowseID})
		if err != nil {
			return err
		}
		for _, v := range find(resp, "playlistId") {
			if s := str(v); strings.HasPrefix(s, "OLAK5uy") {
				id = s
				break
			}
		}
	default:
		return errors.New("only playlists and albums can be saved")
	}
	if id == "" {
		return errors.New("couldn't find the album's playlist")
	}
	_, err := a.call(ctx, "like/like", map[string]any{"target": map[string]any{"playlistId": id}})
	return err
}

// PlaylistSuggestions lists the songs YouTube Music suggests for a playlist
// of yours, as under it in the app.
func (a *Account) PlaylistSuggestions(ctx context.Context, id string) ([]Track, error) {
	_, s, err := browsePlaylistAll(ctx, a.call, id, true)
	return s, err
}

func continuation(resp any) string {
	for _, c := range find(resp, "continuationCommand") {
		if t := str(get(c, "token")); t != "" {
			return t
		}
	}
	for _, c := range find(resp, "nextContinuationData") {
		if t := str(get(c, "continuation")); t != "" {
			return t
		}
	}
	return ""
}

// playlistItem reads a song row of a playlist page.
func playlistItem(item any) (Track, bool) {
	cols := list(get(item, "flexColumns"))
	if len(cols) == 0 {
		return Track{}, false
	}
	t := Track{
		ID:     str(get(item, "playlistItemData", "videoId")),
		SetID:  str(get(item, "playlistItemData", "playlistSetVideoId")),
		Title:  str(get(list(get(cols[0], "musicResponsiveListItemFlexColumnRenderer", "text", "runs")), 0, "text")),
		Thumb:  bigThumb(lastThumb(get(item, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"))),
		Artist: "",
	}
	var runs []any
	for _, c := range cols[1:] {
		runs = append(runs, list(get(c, "musicResponsiveListItemFlexColumnRenderer", "text", "runs"))...)
	}
	byline(&t, runs)
	for _, c := range list(get(item, "fixedColumns")) {
		text := str(get(list(get(c, "musicResponsiveListItemFixedColumnRenderer", "text", "runs")), 0, "text"))
		if text == "" {
			text = str(get(c, "musicResponsiveListItemFixedColumnRenderer", "text", "simpleText"))
		}
		if d := parseClock(text); d > 0 {
			t.Duration = d
		}
	}
	return t, len(t.ID) == 11 && t.Title != ""
}

// CreatePlaylist makes a private playlist holding videoIDs; it returns its id.
func (a *Account) CreatePlaylist(ctx context.Context, name string, videoIDs []string) (string, error) {
	body := map[string]any{"title": name, "description": "", "privacyStatus": "PRIVATE"}
	if len(videoIDs) > 0 {
		body["videoIds"] = videoIDs
	}
	resp, err := a.call(ctx, "playlist/create", body)
	if err != nil {
		return "", err
	}
	id := str(get(resp, "playlistId"))
	if id == "" {
		return "", errors.New("YouTube didn't make the playlist")
	}
	return id, nil
}

// AddToPlaylist adds songs to the end of a playlist.
func (a *Account) AddToPlaylist(ctx context.Context, id string, videoIDs []string) error {
	var actions []any
	for _, v := range videoIDs {
		actions = append(actions, map[string]any{"action": "ACTION_ADD_VIDEO", "addedVideoId": v})
	}
	return a.edit(ctx, id, actions)
}

// RemoveFromPlaylist takes a song out (t must come from PlaylistTracks).
func (a *Account) RemoveFromPlaylist(ctx context.Context, id string, t Track) error {
	return a.edit(ctx, id, []any{map[string]any{
		"action": "ACTION_REMOVE_VIDEO", "setVideoId": t.SetID, "removedVideoId": t.ID,
	}})
}

// MoveInPlaylist puts t just before before (or last, when before is empty).
func (a *Account) MoveInPlaylist(ctx context.Context, id string, t Track, before string) error {
	action := map[string]any{"action": "ACTION_MOVE_VIDEO_BEFORE", "setVideoId": t.SetID}
	if before != "" {
		action["movedSetVideoIdSuccessor"] = before
	}
	return a.edit(ctx, id, []any{action})
}

// RenamePlaylist renames a playlist.
func (a *Account) RenamePlaylist(ctx context.Context, id, name string) error {
	return a.edit(ctx, id, []any{map[string]any{"action": "ACTION_SET_PLAYLIST_NAME", "playlistName": name}})
}

// DeletePlaylist deletes a playlist.
func (a *Account) DeletePlaylist(ctx context.Context, id string) error {
	_, err := a.call(ctx, "playlist/delete", map[string]any{"playlistId": id})
	return err
}

func (a *Account) edit(ctx context.Context, id string, actions []any) error {
	resp, err := a.call(ctx, "browse/edit_playlist", map[string]any{"playlistId": id, "actions": actions})
	if err != nil {
		return err
	}
	if s := str(get(resp, "status")); s != "" && s != "STATUS_SUCCEEDED" {
		return fmt.Errorf("YouTube: %s", s)
	}
	return nil
}

// Like likes a song (it joins Liked Music on every device) or, with on
// false, takes the like back.
func (a *Account) Like(ctx context.Context, videoID string, on bool) error {
	endpoint := "like/like"
	if !on {
		endpoint = "like/removelike"
	}
	_, err := a.call(ctx, endpoint, map[string]any{"target": map[string]any{"videoId": videoID}})
	return err
}

// LikedSongs lists Liked Music, newest first.
func (a *Account) LikedSongs(ctx context.Context) ([]Track, error) {
	return a.PlaylistTracks(ctx, "LM")
}
