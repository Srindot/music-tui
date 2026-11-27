package yt

import (
	"encoding/json"
	"testing"
)

func artistRun(name string) map[string]any {
	return map[string]any{"text": name, "navigationEndpoint": map[string]any{"browseEndpoint": map[string]any{
		"browseEndpointContextSupportedConfigs": map[string]any{"browseEndpointContextMusicConfig": map[string]any{
			"pageType": "MUSIC_PAGE_TYPE_ARTIST"}}}}}
}

func albumRun(name string) map[string]any {
	r := artistRun(name)
	r["navigationEndpoint"].(map[string]any)["browseEndpoint"].(map[string]any)["browseEndpointContextSupportedConfigs"].(map[string]any)["browseEndpointContextMusicConfig"].(map[string]any)["pageType"] = "MUSIC_PAGE_TYPE_ALBUM"
	return r
}

// roundTrip turns Go values into what json.Decode gives, as the API's are.
func roundTrip(v any) any {
	data, _ := json.Marshal(v)
	var out any
	_ = json.Unmarshal(data, &out)
	return out
}

func TestSearchItem(t *testing.T) {
	item := roundTrip(map[string]any{
		"thumbnail": map[string]any{"musicThumbnailRenderer": map[string]any{"thumbnail": map[string]any{"thumbnails": []any{
			map[string]any{"url": "https://yt3.example/x=w60-h60-l90-rj"},
			map[string]any{"url": "https://yt3.example/x=w120-h120-l90-rj"},
		}}}},
		"flexColumns": []any{
			map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{
				map[string]any{"text": "Weird Fishes / Arpeggi", "navigationEndpoint": map[string]any{
					"watchEndpoint": map[string]any{"videoId": "LUjGtyYEi90"}}},
			}}}},
			map[string]any{"musicResponsiveListItemFlexColumnRenderer": map[string]any{"text": map[string]any{"runs": []any{
				artistRun("Radiohead"), map[string]any{"text": " • "}, albumRun("In Rainbows"),
				map[string]any{"text": " • "}, map[string]any{"text": "5:18"},
			}}}},
		},
	})
	got, ok := searchItem(item)
	want := Track{ID: "LUjGtyYEi90", Title: "Weird Fishes / Arpeggi", Artist: "Radiohead", Album: "In Rainbows",
		Duration: 318, Thumb: "https://yt3.example/x=w544-h544-l90-rj"}
	if !ok || got != want {
		t.Fatalf("got %+v\nwant %+v", got, want)
	}
}

func TestRadioItem(t *testing.T) {
	item := roundTrip(map[string]any{
		"videoId":        "CvjRlYpXS5U",
		"title":          map[string]any{"runs": []any{map[string]any{"text": "Jigsaw Falling Into Place"}}},
		"lengthText":     map[string]any{"runs": []any{map[string]any{"text": "4:09"}}},
		"longBylineText": map[string]any{"runs": []any{artistRun("Radiohead"), map[string]any{"text": " • "}, albumRun("In Rainbows"), map[string]any{"text": " • "}, map[string]any{"text": "2007"}}},
	})
	got, ok := radioItem(item)
	if !ok || got.Artist != "Radiohead" || got.Album != "In Rainbows" || got.Duration != 249 {
		t.Fatalf("got %+v", got)
	}
}

func TestParseClock(t *testing.T) {
	for in, want := range map[string]int{"4:09": 249, "1:02:03": 3723, "2007": 0, "abc": 0, "": 0} {
		if got := parseClock(in); got != want {
			t.Errorf("%q: %d, want %d", in, got, want)
		}
	}
}
