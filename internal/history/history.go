// Package history remembers the songs you played.
package history

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Srindot/music-tui/internal/yt"
)

const limit = 200

// Load returns the songs in path, most recent first.
func Load(path string) []yt.Track {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	var tracks []yt.Track
	_ = json.Unmarshal(data, &tracks)
	return tracks
}

// Add puts t first in list, without a duplicate, keeping it short.
func Add(list []yt.Track, t yt.Track) []yt.Track {
	out := []yt.Track{t}
	for _, x := range list {
		if x.ID != t.ID && len(out) < limit {
			out = append(out, x)
		}
	}
	return out
}

// Save writes list to path.
func Save(path string, list []yt.Track) error { return SaveAll(path, list) }

// SaveAll writes list to path, however long.
func SaveAll(path string, list []yt.Track) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(list)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
