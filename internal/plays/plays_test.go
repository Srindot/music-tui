package plays

import (
	"path/filepath"
	"testing"
	"time"
)

func TestStats(t *testing.T) {
	now := time.Date(2026, 11, 28, 20, 0, 0, 0, time.Local)
	at := func(daysAgo int) int64 { return now.AddDate(0, 0, -daysAgo).Unix() }
	log := []Play{
		{At: at(0), ID: "a", Title: "A", Artist: "X"}, {At: at(1), ID: "a", Title: "A", Artist: "X"},
		{At: at(1), ID: "b", Title: "B", Artist: "X"}, {At: at(2), ID: "c", Title: "C", Artist: "Y"},
		{At: at(10), ID: "c", Title: "C", Artist: "Y"}, {At: at(11), ID: "c", Title: "C", Artist: "Y"},
	}
	cur, best := Streak(log, now)
	if cur != 3 || best != 3 {
		t.Fatalf("streak %d best %d", cur, best)
	}
	top := Top(log, time.Time{}, 5, false)
	if top[0].Name != "C" || top[0].N != 3 {
		t.Fatalf("top %+v", top)
	}
	if a := Top(log, time.Time{}, 5, true); a[0].Name != "X" && a[0].N != 3 {
		t.Fatalf("artists %+v", a)
	}
	d := PerDay(log, now, 3)
	if d[2] != 1 || d[1] != 2 || d[0] != 1 {
		t.Fatalf("per day %v", d)
	}
	if cur, _ := Streak(log[3:], now); cur != 0 && cur != 1 {
		t.Fatalf("a broken streak: %d", cur)
	}
	p := filepath.Join(t.TempDir(), "plays.jsonl")
	_ = Append(p, log[0])
	_ = Append(p, log[1])
	if got := Load(p); len(got) != 2 || got[1].ID != "a" {
		t.Fatalf("round trip %v", got)
	}
}
