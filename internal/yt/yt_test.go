package yt

import "testing"

func TestParse(t *testing.T) {
	out := "TNRCvG9YtYI\tWeird Fishes\tRadiohead\t356\n" +
		"pcEJyvv6_kc\tLive: a\ttitle\tNA\tNA\n" + // a tab in the title: skipped
		"short\tx\ty\t1\n" +
		"ZVgHPSyEIqk\tLet Down\tNA\t300.0\n" +
		"FM7ALFsOH4g\tAll I Need\tRadiohead\tNA\n"
	got := parse(out)
	if len(got) != 3 {
		t.Fatalf("%d tracks: %+v", len(got), got)
	}
	if got[0] != (Track{ID: "TNRCvG9YtYI", Title: "Weird Fishes", Artist: "Radiohead", Duration: 356}) {
		t.Errorf("first: %+v", got[0])
	}
	if got[1].Artist != "" || got[1].Duration != 300 {
		t.Errorf("unknown channel / float duration: %+v", got[1])
	}
	if got[2].Duration != 0 {
		t.Errorf("unknown duration: %+v", got[2])
	}
	if u := got[0].URL(); u != "https://www.youtube.com/watch?v=TNRCvG9YtYI" {
		t.Errorf("url %s", u)
	}
}
