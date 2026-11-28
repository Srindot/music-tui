package yt

import (
	"context"
	"sort"
	"strings"
)

// officialType reports whether a musicVideoType is YouTube Music's own audio
// (ATV, "art track") or the artist's own video (OMV), as against an upload.
func officialType(t string) bool {
	return t == "MUSIC_VIDEO_TYPE_ATV" || t == "MUSIC_VIDEO_TYPE_OMV"
}

// Top is the best match of a search, the card YouTube Music shows first: a
// song or video (Track), or an artist, album or playlist (Item).
type Top struct {
	Track *Track
	Item  *Item
}

// topCard reads the "top result" card of an unfiltered search: the best
// match, and that artist's (or album's) most popular songs under it.
func topCard(resp any) (top *Top, songs []Track) {
	cards := find(resp, "musicCardShelfRenderer")
	if len(cards) == 0 {
		return nil, nil
	}
	card := cards[0]
	title := list(get(card, "title", "runs"))
	if len(title) == 0 {
		return nil, nil
	}
	name := str(get(title[0], "text"))
	thumb := bigThumb(lastThumb(get(card, "thumbnail", "musicThumbnailRenderer", "thumbnail", "thumbnails")))
	runs := list(get(card, "subtitle", "runs"))
	var sub []string
	for _, r := range runs {
		sub = append(sub, str(get(r, "text")))
	}
	subtitle := strings.TrimSpace(strings.Join(sub, ""))

	if id := str(get(card, "onTap", "watchEndpoint", "videoId")); id != "" { // a song or video
		t := Track{ID: id, Title: name, Thumb: thumb}
		t.Official = officialType(str(get(card, "onTap", "watchEndpoint",
			"watchEndpointMusicSupportedConfigs", "watchEndpointMusicConfig", "musicVideoType")))
		if len(runs) > 1 {
			byline(&t, runs[1:]) // after "Song" / "Video"
		}
		if len(id) != 11 {
			return nil, nil
		}
		top = &Top{Track: &t}
	} else if b := get(card, "onTap", "browseEndpoint"); b != nil {
		kind := map[string]Kind{
			"MUSIC_PAGE_TYPE_ARTIST":   Artists,
			"MUSIC_PAGE_TYPE_ALBUM":    Albums,
			"MUSIC_PAGE_TYPE_PLAYLIST": Playlists,
		}[str(get(b, "browseEndpointContextSupportedConfigs", "browseEndpointContextMusicConfig", "pageType"))]
		if kind == Songs { // not one of the three: unknown
			return nil, nil
		}
		top = &Top{Item: &Item{Kind: kind, BrowseID: str(get(b, "browseId")), Title: name, Subtitle: subtitle, Thumb: thumb}}
	} else {
		return nil, nil
	}
	for _, it := range find(card, "musicResponsiveListItemRenderer") {
		if t, ok := searchItem(it); ok {
			songs = append(songs, t)
		}
	}
	return top, songs
}

// FindTop is the best match for query, with its popular songs.
func (c Client) FindTop(ctx context.Context, query string) (*Top, []Track, error) {
	resp, err := c.music(ctx, "search", map[string]any{"query": query})
	if err != nil {
		return nil, nil, err
	}
	top, songs := topCard(resp)
	return top, songs, nil
}

// junk are marks of songs that are rarely what you looked for: covers,
// remixes and the like. They sink unless the query itself has the word.
var junk = []string{"cover", "karaoke", "remix", "slowed", "reverb", "sped up", "nightcore", "8d",
	"lofi", "lo-fi", "tribute", "mashup", "bass boosted", "instrumental", "reprise", "acoustic version"}

func squash(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Rank puts the songs you most likely want first: songs of the top result
// (its popular songs lead), official ones before uploads, no copies of the
// same song, and covers, remixes and the like last. Anything else keeps the
// order YouTube Music gave it.
func Rank(tracks, popular []Track, query, artist string) []Track {
	q := strings.ToLower(query)
	score := map[string]float64{}
	var all []Track
	seen := map[string]int{}
	add := func(t Track, base float64) {
		key := squash(t.Title) + "|" + squash(t.Artist)
		if i, dup := seen[key]; dup {
			if t.Official && !all[i].Official { // keep the official copy
				score[t.ID] = score[all[i].ID]
				all[i] = t
			}
			return
		}
		s := base
		if t.Official {
			s -= 6
		}
		if artist != "" && strings.Contains(strings.ToLower(t.Artist), strings.ToLower(artist)) {
			s -= 3
		}
		title := strings.ToLower(t.Title + " " + t.Album)
		for _, j := range junk {
			if strings.Contains(title, j) && !strings.Contains(q, j) {
				s += 12
				break
			}
		}
		seen[key] = len(all)
		score[t.ID] = s
		all = append(all, t)
	}
	for i, t := range popular {
		add(t, float64(i)-40) // the top result's popular songs lead
	}
	for i, t := range tracks {
		add(t, float64(i))
	}
	sort.SliceStable(all, func(i, j int) bool { return score[all[i].ID] < score[all[j].ID] })
	return all
}
