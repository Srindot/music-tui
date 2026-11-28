// Package playlists keeps your playlists in a file.
package playlists

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/Srindot/music-tui/internal/yt"
)

// Playlist is a named list of songs.
type Playlist struct {
	Name   string     `json:"name"`
	Tracks []yt.Track `json:"tracks"`

	// On your YouTube Music account (not saved in the file):
	ID     string `json:"-"` // YouTube's id; "" while being made
	Remote bool   `json:"-"`
	Loaded bool   `json:"-"` // its songs have been fetched

	Suggested []yt.Track `json:"-"` // YouTube's suggestions for it
	Suggests  bool       `json:"-"` // they have been fetched
}

// Load reads the playlists in path (none if it doesn't exist yet).
func Load(path string) ([]Playlist, error) {
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var pls []Playlist
	return pls, json.Unmarshal(data, &pls)
}

// Save writes pls to path, replacing it in one step; playlists on your
// YouTube account aren't written.
func Save(path string, pls []Playlist) error {
	var local []Playlist
	for _, p := range pls {
		if !p.Remote {
			local = append(local, p)
		}
	}
	pls = local
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(pls, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Has reports whether p holds the song.
func (p Playlist) Has(id string) bool {
	for _, t := range p.Tracks {
		if t.ID == id {
			return true
		}
	}
	return false
}
