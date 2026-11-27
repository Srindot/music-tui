package yt

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const cookieFile = `# Netscape HTTP Cookie File
.youtube.com	TRUE	/	TRUE	0	SID	sid-value
#HttpOnly_.youtube.com	TRUE	/	TRUE	0	HSID	hsid-value
.youtube.com	TRUE	/	TRUE	0	SAPISID	sapisid-value
.google.com	TRUE	/	TRUE	0	OTHER	not-for-youtube
`

func testAccount(t *testing.T) *Account {
	t.Helper()
	path := filepath.Join(t.TempDir(), "cookies.txt")
	if err := os.WriteFile(path, []byte(cookieFile), 0o600); err != nil {
		t.Fatal(err)
	}
	a, err := LoadAccount(path)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestLoadAccount(t *testing.T) {
	a := testAccount(t)
	if a.cookie != "SID=sid-value; HSID=hsid-value; SAPISID=sapisid-value" {
		t.Fatalf("cookie %q", a.cookie)
	}
	h := a.headers(time.Unix(1700000000, 0))
	// sha1("1700000000 sapisid-value https://music.youtube.com")
	if !strings.HasPrefix(h["Authorization"], "SAPISIDHASH 1700000000_") || len(h["Authorization"]) != len("SAPISIDHASH 1700000000_")+40 {
		t.Fatalf("auth %q", h["Authorization"])
	}
	if _, err := LoadAccount(filepath.Join(t.TempDir(), "none")); err != ErrNoLogin {
		t.Fatalf("missing file: %v", err)
	}
	path := filepath.Join(t.TempDir(), "c.txt")
	_ = os.WriteFile(path, []byte(".youtube.com\tTRUE\t/\tTRUE\t0\tPREF\tx\n"), 0o600)
	if _, err := LoadAccount(path); err == nil {
		t.Fatal("cookies without a login were accepted")
	}
}

// fakeYouTube records the requests and answers with reply(endpoint).
func fakeYouTube(t *testing.T, reply func(endpoint string, body map[string]any) any) *[]map[string]any {
	t.Helper()
	var got []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Cookie") == "" || !strings.HasPrefix(r.Header.Get("Authorization"), "SAPISIDHASH ") {
			http.Error(w, "no login", http.StatusUnauthorized)
			return
		}
		data, _ := io.ReadAll(r.Body)
		var body map[string]any
		_ = json.Unmarshal(data, &body)
		endpoint := strings.TrimPrefix(r.URL.Path, "/")
		body["_endpoint"] = endpoint
		got = append(got, body)
		_ = json.NewEncoder(w).Encode(reply(endpoint, body))
	}))
	t.Cleanup(srv.Close)
	old := musicAPI
	musicAPI = srv.URL + "/"
	t.Cleanup(func() { musicAPI = old })
	return &got
}

func TestPlaylistEdits(t *testing.T) {
	a := testAccount(t)
	got := fakeYouTube(t, func(endpoint string, _ map[string]any) any {
		if endpoint == "playlist/create" {
			return map[string]any{"playlistId": "PLnew"}
		}
		return map[string]any{"status": "STATUS_SUCCEEDED"}
	})
	ctx := context.Background()
	id, err := a.CreatePlaylist(ctx, "Focus", []string{"LUjGtyYEi90"})
	if err != nil || id != "PLnew" {
		t.Fatalf("create: %q %v", id, err)
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(a.AddToPlaylist(ctx, "PLnew", []string{"FM7ALFsOH4g"}))
	must(a.RemoveFromPlaylist(ctx, "PLnew", Track{ID: "FM7ALFsOH4g", SetID: "S2"}))
	must(a.MoveInPlaylist(ctx, "PLnew", Track{ID: "LUjGtyYEi90", SetID: "S1"}, "S3"))
	must(a.RenamePlaylist(ctx, "PLnew", "Deep work"))
	must(a.DeletePlaylist(ctx, "PLnew"))
	must(a.Like(ctx, "LUjGtyYEi90", true))
	must(a.Like(ctx, "LUjGtyYEi90", false))

	want := []string{
		`{"_endpoint":"playlist/create","description":"","privacyStatus":"PRIVATE","title":"Focus","videoIds":["LUjGtyYEi90"]}`,
		`{"_endpoint":"browse/edit_playlist","actions":[{"action":"ACTION_ADD_VIDEO","addedVideoId":"FM7ALFsOH4g"}],"playlistId":"PLnew"}`,
		`{"_endpoint":"browse/edit_playlist","actions":[{"action":"ACTION_REMOVE_VIDEO","removedVideoId":"FM7ALFsOH4g","setVideoId":"S2"}],"playlistId":"PLnew"}`,
		`{"_endpoint":"browse/edit_playlist","actions":[{"action":"ACTION_MOVE_VIDEO_BEFORE","movedSetVideoIdSuccessor":"S3","setVideoId":"S1"}],"playlistId":"PLnew"}`,
		`{"_endpoint":"browse/edit_playlist","actions":[{"action":"ACTION_SET_PLAYLIST_NAME","playlistName":"Deep work"}],"playlistId":"PLnew"}`,
		`{"_endpoint":"playlist/delete","playlistId":"PLnew"}`,
		`{"_endpoint":"like/like","target":{"videoId":"LUjGtyYEi90"}}`,
		`{"_endpoint":"like/removelike","target":{"videoId":"LUjGtyYEi90"}}`,
	}
	if len(*got) != len(want) {
		t.Fatalf("%d requests", len(*got))
	}
	for i, body := range *got {
		delete(body, "context")
		data, _ := json.Marshal(body)
		if string(data) != want[i] {
			t.Errorf("request %d:\n got %s\nwant %s", i, data, want[i])
		}
	}
}

func TestPlaylistsAndTracks(t *testing.T) {
	a := testAccount(t)
	row := func(id, set, title string) map[string]any {
		return map[string]any{
			"playlistItemData": map[string]any{"videoId": id, "playlistSetVideoId": set},
			"flexColumns": []any{
				map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{map[string]any{"text": title}}}}},
				map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{artistRun("Radiohead")}}}},
				map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{albumRun("In Rainbows")}}}},
			},
			"fixedColumns": []any{map[string]any{"musicResponsiveListItemFixedColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{map[string]any{"text": "4:09"}}}}}},
		}
	}
	fakeYouTube(t, func(endpoint string, body map[string]any) any {
		switch {
		case body["browseId"] == "FEmusic_liked_playlists":
			two := func(id, name string) any {
				return map[string]any{"musicTwoRowItemRenderer": map[string]any{
					"title":              map[string]any{"runs": []any{map[string]any{"text": name}}},
					"navigationEndpoint": map[string]any{"browseEndpoint": map[string]any{"browseId": id}},
				}}
			}
			return map[string]any{"grid": []any{two("", "New playlist"), two("VLLM", "Liked Music"), two("VLPLabc", "Focus")}}
		case body["browseId"] == "VLPLabc":
			return map[string]any{"contents": []any{
				map[string]any{"musicResponsiveListItemRenderer": row("LUjGtyYEi90", "S1", "Weird Fishes")},
				map[string]any{"continuationItemRenderer": map[string]any{"continuationEndpoint": map[string]any{"continuationCommand": map[string]any{"token": "more"}}}},
			}}
		case body["continuation"] == "more":
			return map[string]any{"contents": []any{map[string]any{"musicResponsiveListItemRenderer": row("FM7ALFsOH4g", "S2", "All I Need")}}}
		}
		return map[string]any{}
	})
	pls, err := a.Playlists(context.Background())
	if err != nil || len(pls) != 2 || pls[0] != (RemotePlaylist{ID: "LM", Name: "Liked Music"}) || pls[1].ID != "PLabc" {
		t.Fatalf("playlists %+v %v", pls, err)
	}
	tracks, err := a.PlaylistTracks(context.Background(), "PLabc")
	if err != nil || len(tracks) != 2 {
		t.Fatalf("tracks %+v %v", tracks, err)
	}
	want := Track{ID: "LUjGtyYEi90", SetID: "S1", Title: "Weird Fishes", Artist: "Radiohead", Album: "In Rainbows", Duration: 249}
	if tracks[0] != want || tracks[1].SetID != "S2" {
		t.Fatalf("got %+v", tracks)
	}
}
