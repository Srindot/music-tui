package yt

import (
	"context"
	"strings"
)

// Kind is what a search looks for.
type Kind int

const (
	Songs Kind = iota
	Videos
	Albums
	Artists
	Playlists
	numKinds
)

// Kinds are the search kinds, in the order tab cycles through them.
var Kinds = []Kind{Songs, Videos, Albums, Artists, Playlists}

func (k Kind) String() string {
	return [numKinds]string{"songs", "videos", "albums", "artists", "playlists"}[k]
}

// Next is the kind after k.
func (k Kind) Next() Kind { return (k + 1) % numKinds }

// searchParams are YouTube Music's search filters.
var searchParams = [numKinds]string{
	Songs:     "EgWKAQIIAWoKEAkQBRAKEAMQBA==",
	Videos:    "EgWKAQIQAWoKEAkQChAFEAMQBA==",
	Albums:    "EgWKAQIYAWoKEAkQChAFEAMQBA==",
	Artists:   "EgWKAQIgAWoKEAkQChAFEAMQBA==",
	Playlists: "EgeKAQQoAEABagoQAxAEEAkQChAF",
}

// Item is an album, artist or playlist found by a search.
type Item struct {
	Kind     Kind
	BrowseID string
	Title    string
	Subtitle string // "Album • Radiohead • 2003" and the like
	Thumb    string
}

// Find searches for query: songs and videos come back as tracks, albums,
// artists and playlists as items to open.
func (c Client) Find(ctx context.Context, query string, kind Kind, n int) ([]Track, []Item, error) {
	if kind == Songs {
		tracks, err := c.Search(ctx, query, n)
		return tracks, nil, err
	}
	resp, err := c.music(ctx, "search", map[string]any{"query": query, "params": searchParams[kind]})
	if err != nil {
		return nil, nil, err
	}
	var tracks []Track
	var items []Item
	for _, it := range find(resp, "musicResponsiveListItemRenderer") {
		if kind == Videos {
			if t, ok := searchItem(it); ok {
				tracks = append(tracks, t)
			}
		} else if item, ok := collectionItem(it, kind); ok {
			items = append(items, item)
		}
		if len(tracks)+len(items) == n {
			break
		}
	}
	return tracks, items, nil
}

func collectionItem(it any, kind Kind) (Item, bool) {
	cols := list(get(it, "flexColumns"))
	if len(cols) == 0 {
		return Item{}, false
	}
	text := func(col any) string {
		var b strings.Builder
		for _, r := range list(get(col, "musicResponsiveListItemFlexColumnRenderer", "text", "runs")) {
			b.WriteString(str(get(r, "text")))
		}
		return b.String()
	}
	item := Item{
		Kind:     kind,
		BrowseID: str(get(it, "navigationEndpoint", "browseEndpoint", "browseId")),
		Title:    text(cols[0]),
		Thumb:    bigThumb(lastThumb(get(it, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails"))),
	}
	if len(cols) > 1 {
		item.Subtitle = text(cols[1])
	}
	return item, item.BrowseID != "" && item.Title != ""
}

// Suggest completes what's being typed, as YouTube Music's search box does.
func (c Client) Suggest(ctx context.Context, typed string) ([]string, error) {
	resp, err := c.music(ctx, "music/get_search_suggestions", map[string]any{"input": typed})
	if err != nil {
		return nil, err
	}
	var out []string
	for _, s := range find(resp, "searchSuggestionRenderer") {
		var b strings.Builder
		for _, r := range list(get(s, "suggestion", "runs")) {
			b.WriteString(str(get(r, "text")))
		}
		if b.Len() > 0 {
			out = append(out, b.String())
		}
	}
	return out, nil
}

// Open lists the songs of an album, artist (their top songs) or playlist.
func (c Client) Open(ctx context.Context, item Item) ([]Track, error) {
	switch item.Kind {
	case Albums:
		return c.album(ctx, item.BrowseID)
	case Artists:
		return c.artist(ctx, item.BrowseID)
	}
	return browsePlaylist(ctx, c.music, strings.TrimPrefix(item.BrowseID, "VL"), false)
}

func (c Client) album(ctx context.Context, id string) ([]Track, error) {
	resp, err := c.music(ctx, "browse", map[string]any{"browseId": id})
	if err != nil {
		return nil, err
	}
	// the album's name, artist and cover are in its header, not its rows
	var album, artist, thumb string
	for _, h := range find(resp, "musicResponsiveHeaderRenderer") {
		album = str(get(list(get(h, "title", "runs")), 0, "text"))
		var names []string
		for _, r := range list(get(h, "straplineTextOne", "runs")) {
			if s := strings.TrimSpace(str(get(r, "text"))); s != "" && s != "&" && s != "," && s != "•" {
				names = append(names, s)
			}
		}
		artist = strings.Join(names, ", ")
		thumb = bigThumb(lastThumb(get(h, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails")))
		break
	}
	var tracks []Track
	for _, it := range find(resp, "musicResponsiveListItemRenderer") {
		if t, ok := playlistItem(it); ok {
			if t.Artist == "" || strings.HasSuffix(t.Artist, "plays") {
				t.Artist = artist
			}
			t.Album, t.Thumb = album, thumb
			tracks = append(tracks, t)
		}
	}
	return tracks, nil
}

func (c Client) artist(ctx context.Context, id string) ([]Track, error) {
	resp, err := c.music(ctx, "browse", map[string]any{"browseId": id})
	if err != nil {
		return nil, err
	}
	// "Top songs" links to a playlist of all their songs
	for _, shelf := range find(resp, "musicShelfRenderer") {
		for _, b := range find(get(shelf, "bottomEndpoint"), "browseId") {
			if pl := str(b); strings.HasPrefix(pl, "VL") {
				if tracks, err := browsePlaylist(ctx, c.music, strings.TrimPrefix(pl, "VL"), false); err == nil && len(tracks) > 0 {
					return tracks, nil
				}
			}
		}
	}
	var tracks []Track
	for _, it := range find(resp, "musicResponsiveListItemRenderer") {
		if t, ok := playlistItem(it); ok {
			tracks = append(tracks, t)
		}
	}
	return tracks, nil
}

type caller func(ctx context.Context, endpoint string, body map[string]any) (any, error)

// browsePlaylist lists a playlist's songs, page after page.
// browsePlaylist lists a playlist's songs. For your own playlists (owned),
// only rows with a playlistSetVideoId are songs in it: YouTube also sends a
// "suggestions" section in the same page, whose rows have none, and listing
// those would show songs you never added.
func browsePlaylist(ctx context.Context, call caller, id string, owned bool) ([]Track, error) {
	songs, _, err := browsePlaylistAll(ctx, call, id, owned)
	return songs, err
}

// browsePlaylistAll also returns the suggested songs (owned playlists only),
// each once and none that the playlist already has.
func browsePlaylistAll(ctx context.Context, call caller, id string, owned bool) ([]Track, []Track, error) {
	resp, err := call(ctx, "browse", map[string]any{"browseId": "VL" + id})
	if err != nil {
		return nil, nil, err
	}
	var tracks, extra []Track
	for page := 0; page < 40; page++ {
		for _, item := range find(resp, "musicResponsiveListItemRenderer") {
			if t, ok := playlistItem(item); ok {
				if !owned || t.SetID != "" {
					tracks = append(tracks, t)
				} else {
					extra = append(extra, t)
				}
			}
		}
		token := continuation(resp)
		if token == "" {
			break
		}
		if resp, err = call(ctx, "browse", map[string]any{"continuation": token}); err != nil {
			return tracks, nil, err
		}
	}
	if !owned {
		return tracks, nil, nil
	}
	in := map[string]bool{}
	for _, t := range tracks {
		in[t.ID] = true
	}
	var sugg []Track
	for _, t := range extra {
		if !in[t.ID] {
			in[t.ID] = true
			sugg = append(sugg, t)
		}
	}
	return tracks, sugg, nil
}

// Results is everything a search found, in sections.
type Results struct {
	Top                        *Top // the best match, first
	Artists, Albums, Playlists []Item
	Songs, Videos              []Track
}

// Empty reports whether nothing was found.
func (r Results) Empty() bool {
	return len(r.Artists)+len(r.Albums)+len(r.Playlists)+len(r.Songs)+len(r.Videos) == 0
}

// FindAll searches songs, videos, albums, artists and playlists at once,
// as YouTube Music's own search box does; it's as quick as one search. An
// error comes back only when every search failed.
func (c Client) FindAll(ctx context.Context, query string) (Results, error) {
	type part struct {
		kind   Kind
		tracks []Track
		items  []Item
		err    error
	}
	limits := map[Kind]int{Songs: 30, Videos: 8, Albums: 6, Artists: 4, Playlists: 5}
	type topPart struct {
		top   *Top
		songs []Track
	}
	topc := make(chan topPart, 1)
	go func() {
		top, songs, _ := c.FindTop(ctx, query) // the extras are only extras
		topc <- topPart{top, songs}
	}()
	parts := make(chan part, len(limits))
	for kind, n := range limits {
		go func() {
			tracks, items, err := c.Find(ctx, query, kind, n)
			parts <- part{kind, tracks, items, err}
		}()
	}
	var r Results
	var firstErr error
	failed := 0
	for range limits {
		p := <-parts
		if p.err != nil {
			failed++
			firstErr = p.err
			continue
		}
		switch p.kind {
		case Songs:
			r.Songs = p.tracks
		case Videos:
			r.Videos = p.tracks
		case Albums:
			r.Albums = p.items
		case Artists:
			r.Artists = p.items
		case Playlists:
			r.Playlists = p.items
		}
	}
	if failed == len(limits) {
		return r, firstErr
	}
	tp := <-topc
	r.Top = tp.top
	artist := ""
	if tp.top != nil && tp.top.Item != nil && tp.top.Item.Kind == Artists {
		artist = tp.top.Item.Title
	}
	popular := tp.songs
	if tp.top != nil && tp.top.Track != nil { // the best match leads the songs too
		popular = append([]Track{*tp.top.Track}, popular...)
	}
	r.Songs = Rank(r.Songs, popular, query, artist)
	if r.Top == nil && len(r.Songs) > 0 { // no usable card: the likeliest song
		first := r.Songs[0]
		r.Top = &Top{Track: &first}
	}
	r.Videos = Rank(r.Videos, nil, query, artist)
	return r, nil
}
