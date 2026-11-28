package yt

import (
	"context"
	"testing"
)

func row(id, set string) any {
	data := map[string]any{"videoId": id}
	if set != "" {
		data["playlistSetVideoId"] = set
	}
	return map[string]any{"musicResponsiveListItemRenderer": map[string]any{
		"playlistItemData": data,
		"flexColumns": []any{map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{
			"text": map[string]any{"runs": []any{map[string]any{"text": "Song " + id}}}}}},
	}}
}

// YouTube's "suggestions" rows come in the same page, with no set id: they
// aren't in the playlist.
func TestOwnedPlaylistSkipsSuggestions(t *testing.T) {
	pages := []any{
		map[string]any{"contents": []any{row("aaaaaaaaaaa", "S1")},
			"continuations": []any{map[string]any{"nextContinuationData": map[string]any{"continuation": "tok"}}}},
		map[string]any{"contents": []any{row("bbbbbbbbbbb", ""), row("bbbbbbbbbbb", ""), row("ccccccccccc", "")}},
	}
	n := 0
	call := func(context.Context, string, map[string]any) (any, error) { n++; return pages[n-1], nil }
	got, err := browsePlaylist(context.Background(), call, "PL", true)
	if err != nil || len(got) != 1 || got[0].ID != "aaaaaaaaaaa" {
		t.Fatalf("owned: %v %v", got, err)
	}
	n = 0
	if got, _ = browsePlaylist(context.Background(), call, "PL", false); len(got) != 4 {
		t.Fatalf("public playlists keep every row: %d", len(got))
	}
}
