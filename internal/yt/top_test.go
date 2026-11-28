package yt

import "testing"

func TestRank(t *testing.T) {
	up := func(id, title, artist string, official bool) Track {
		return Track{ID: id, Title: title, Artist: artist, Official: official}
	}
	tracks := []Track{
		up("aaaaaaaaaa1", "Kesariya (slowed + reverb)", "DJ X", false),
		up("aaaaaaaaaa2", "Kesariya (Cover)", "Someone", false),
		up("aaaaaaaaaa3", "Kesariya", "Arijit Singh", true),
		up("aaaaaaaaaa4", "Kesariya", "Arijit Singh", false), // a copy
		up("aaaaaaaaaa5", "Deva Deva", "Arijit Singh", true),
	}
	got := Rank(tracks, nil, "kesariya", "")
	if got[0].ID != "aaaaaaaaaa3" {
		t.Fatalf("first: %v", got[0])
	}
	if len(got) != 4 {
		t.Fatalf("the copy should go: %d songs", len(got))
	}
	if got[len(got)-1].Official {
		t.Fatalf("junk should be last: %v", got)
	}
	// the popular songs of the top artist lead
	got = Rank(tracks, []Track{up("aaaaaaaaaa5", "Deva Deva", "Arijit Singh", true)}, "arijit", "Arijit Singh")
	if got[0].ID != "aaaaaaaaaa5" {
		t.Fatalf("popular first: %v", got[0])
	}
}
