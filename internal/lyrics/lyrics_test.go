package lyrics

import (
	"testing"
	"time"
)

func TestParseLRC(t *testing.T) {
	l := ParseLRC("[ar: Radiohead]\n[00:12.50] In the deepest ocean\n[00:05.00][00:30.00] Your eyes\nno time here\n[01:02.1] The bottom of the sea")
	if !l.Synced || len(l.Lines) != 4 {
		t.Fatalf("%+v", l)
	}
	want := []Line{{5 * time.Second, "Your eyes"}, {12500 * time.Millisecond, "In the deepest ocean"},
		{30 * time.Second, "Your eyes"}, {62100 * time.Millisecond, "The bottom of the sea"}}
	for i, w := range want {
		if l.Lines[i] != w {
			t.Errorf("line %d: %+v, want %+v", i, l.Lines[i], w)
		}
	}
	for pos, idx := range map[time.Duration]int{0: -1, 5 * time.Second: 0, 13 * time.Second: 1, time.Hour: 3} {
		if got := l.Current(pos); got != idx {
			t.Errorf("at %v: line %d, want %d", pos, got, idx)
		}
	}
}

func TestCleanTitle(t *testing.T) {
	for in, want := range map[string]string{
		"No Surprises (Official Video)":   "No Surprises",
		"Creep [Remastered 2009]":         "Creep",
		"Weird Fishes / Arpeggi":          "Weird Fishes / Arpeggi",
		"Karma Police (Lyric Video) [HD]": "Karma Police",
	} {
		if got := cleanTitle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
