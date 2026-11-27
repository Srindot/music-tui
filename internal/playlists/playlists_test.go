package playlists

import (
	"path/filepath"
	"testing"

	"github.com/Srindot/music-tui/internal/yt"
)

func TestSaveLoad(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sub", "playlists.json")
	if pls, err := Load(path); err != nil || pls != nil {
		t.Fatalf("missing file: %v %v", pls, err)
	}
	in := []Playlist{{Name: "Focus", Tracks: []yt.Track{{ID: "LUjGtyYEi90", Title: "Weird Fishes", Album: "In Rainbows"}}}, {Name: "Empty"}}
	if err := Save(path, in); err != nil {
		t.Fatal(err)
	}
	out, err := Load(path)
	if err != nil || len(out) != 2 || out[0].Tracks[0] != in[0].Tracks[0] || !out[0].Has("LUjGtyYEi90") || out[1].Has("x") {
		t.Fatalf("%+v %v", out, err)
	}
}
