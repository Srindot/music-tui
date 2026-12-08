package yt

import (
	"context"
	"strings"
)

// Card is one thing on a home shelf: a song, or an album, artist or playlist.
type Card struct {
	Track *Track
	Item  *Item
}

// HomeShelf is a titled row of recommendations ("Listen again", "Mixed for you"…).
type HomeShelf struct {
	Title string
	Cards []Card
}

// Home returns the recommendations of YouTube Music's home page, made for
// your account: its first shelves, and a few pages more.
func (a *Account) Home(ctx context.Context) ([]HomeShelf, error) {
	resp, err := a.call(ctx, "browse", map[string]any{"browseId": "FEmusic_home"})
	if err != nil {
		return nil, err
	}
	var out []HomeShelf
	for page := 0; page < 4; page++ {
		out = append(out, parseHome(resp)...)
		token := continuation(resp)
		if token == "" {
			break
		}
		if resp, err = a.call(ctx, "browse", map[string]any{"continuation": token}); err != nil {
			break // what came so far is still good
		}
	}
	return out, nil
}

func parseHome(resp any) []HomeShelf {
	var out []HomeShelf
	add := func(title string, contents any) {
		sh := HomeShelf{Title: title}
		for _, c := range list(contents) {
			if card, ok := homeCard(c); ok {
				sh.Cards = append(sh.Cards, card)
			}
		}
		if title != "" && len(sh.Cards) > 0 {
			out = append(out, sh)
		}
	}
	for _, s := range find(resp, "musicCarouselShelfRenderer") {
		add(str(get(list(get(s, "header", "musicCarouselShelfBasicHeaderRenderer", "title", "runs")), 0, "text")), get(s, "contents"))
	}
	for _, s := range find(resp, "musicShelfRenderer") { // Quick picks and the like
		add(str(get(list(get(s, "title", "runs")), 0, "text")), get(s, "contents"))
	}
	return out
}

// homeCard reads a shelf's entry: a two-row card, or a song row.
func homeCard(c any) (Card, bool) {
	if row := get(c, "musicResponsiveListItemRenderer"); row != nil {
		if t, ok := playlistItem(row); ok {
			return Card{Track: &t}, true
		}
		return Card{}, false
	}
	card := get(c, "musicTwoRowItemRenderer")
	if card == nil {
		return Card{}, false
	}
	title := str(get(list(get(card, "title", "runs")), 0, "text"))
	runs := list(get(card, "subtitle", "runs"))
	thumb := bigThumb(lastThumb(get(card, "thumbnailRenderer", "musicThumbnailRenderer", "thumbnail", "thumbnails")))
	if id := str(get(card, "navigationEndpoint", "watchEndpoint", "videoId")); len(id) == 11 && title != "" {
		t := Track{ID: id, Title: title, Thumb: thumb}
		byline(&t, runs)
		return Card{Track: &t}, true
	}
	id := str(get(card, "navigationEndpoint", "browseEndpoint", "browseId"))
	var kind Kind
	switch str(get(card, "navigationEndpoint", "browseEndpoint", "browseEndpointContextSupportedConfigs",
		"browseEndpointContextMusicConfig", "pageType")) {
	case "MUSIC_PAGE_TYPE_ALBUM":
		kind = Albums
	case "MUSIC_PAGE_TYPE_ARTIST":
		kind = Artists
	case "MUSIC_PAGE_TYPE_PLAYLIST":
		kind = Playlists
	default:
		return Card{}, false
	}
	if id == "" || id == "VLLM" || id == "LM" || title == "" { // Liked Music is in the library
		return Card{}, false
	}
	var sub strings.Builder
	for _, r := range runs {
		sub.WriteString(str(get(r, "text")))
	}
	return Card{Item: &Item{Kind: kind, BrowseID: id, Title: title, Subtitle: strings.TrimSpace(sub.String()), Thumb: thumb}}, true
}
