package ui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/music-tui/internal/plays"
)

// renderStats is the Stats page: the streak, the last two weeks as bars,
// and what you play most.
func (m Model) renderStats(w, rows int) []string {
	if len(m.plays) == 0 {
		return []string{"", sMuted.Render("  nothing yet · every song you play is counted here")}
	}
	now := time.Now()
	cur, best := plays.Streak(m.plays, now)
	week := now.AddDate(0, 0, -7)
	inWeek := 0
	for _, p := range m.plays {
		if p.At >= week.Unix() {
			inWeek++
		}
	}
	sep := sMuted.Render("  ·  ")
	big := func(v any, label string, st lipgloss.Style) string {
		return st.Bold(true).Render(fmt.Sprint(v)) + sMuted.Render(" "+label)
	}
	lines := []string{"",
		"  " + big(cur, "day streak 🔥", sGold) + sep + big(best, "best", sIris) + sep +
			big(inWeek, "plays this week", sFoam) + sep + big(len(m.plays), "plays in all", lipgloss.NewStyle().Foreground(cRose)),
		"",
	}
	lines = append(lines, m.heatmap(now, w)...)
	lines = append(lines, "")
	top := min(max(rows-len(lines)-3, 3), 10)
	col := func(title string, rows []plays.Count, width int) []string {
		out := []string{sIris.Bold(true).Render(title)}
		for i, r := range rows {
			name := r.Name
			if r.Sub != "" {
				name += sMuted.Render(" · " + r.Sub)
			}
			n := sGold.Render(fmt.Sprintf("%3d×", r.N))
			out = append(out, n+" "+ansi.Truncate(fmt.Sprintf("%s%s", sMuted.Render(fmt.Sprintf("%d ", i+1)), name), width-6, "…"))
		}
		return out
	}
	songs := col("Most played songs", plays.Top(m.plays, time.Time{}, top, false), w/2-3)
	artists := col("Most played artists", plays.Top(m.plays, time.Time{}, top, true), w/2-3)
	if w < 90 {
		for _, l := range append(songs, append([]string{""}, artists...)...) {
			lines = append(lines, "  "+l)
		}
		return lines
	}
	half := w/2 - 1
	for i := range max(len(songs), len(artists)) {
		l, r := "", ""
		if i < len(songs) {
			l = songs[i]
		}
		if i < len(artists) {
			r = artists[i]
		}
		lines = append(lines, "  "+l+strings.Repeat(" ", max(half-lipgloss.Width(l), 1))+r)
	}
	return lines
}

// heat is the colour of a day's plays: grey for none, then Rosé Pine's pine,
// foam, iris and love as the day gets busier.
var heat = []lipgloss.Color{cHighHi, cPine, cFoam, cIris, cLove}

// heatmap draws the plays of the last months as GitHub does: a column a
// week, a row a weekday, the brighter the more songs.
func (m Model) heatmap(now time.Time, w int) []string {
	weeks := min(max((w-8)/2, 8), 53)
	wd := int(now.Weekday()) // Sunday is the top row
	days := 7*(weeks-1) + wd + 1
	counts := plays.PerDay(m.plays, now, days)
	most := 1
	for _, c := range counts {
		most = max(most, c)
	}
	start := now.AddDate(0, 0, -(days - 1))
	cell := func(col, row int) string {
		k := col*7 + row
		if k >= days {
			return "  "
		}
		level := 0
		if n := counts[k]; n > 0 {
			level = min((n*4+most-1)/most, 4)
		}
		return lipgloss.NewStyle().Foreground(heat[level]).Render("■ ")
	}
	months := []rune(strings.Repeat(" ", weeks*2+2))
	last := time.Month(0)
	for col := range weeks {
		d := start.AddDate(0, 0, col*7)
		if d.Month() != last && col*2+3 < len(months) {
			last = d.Month()
			copy(months[col*2:], []rune(d.Format("Jan")))
		}
	}
	lines := []string{"  " + sIris.Bold(true).Render("Listening") + sMuted.Render(fmt.Sprintf(" · %d weeks", weeks)),
		"      " + sMuted.Render(string(months[:weeks*2]))}
	names := []string{"", "Mon", "", "Wed", "", "Fri", ""}
	for row := range 7 {
		var b strings.Builder
		b.WriteString("  " + sMuted.Render(fmt.Sprintf("%-4s", names[row])))
		for col := range weeks {
			b.WriteString(cell(col, row))
		}
		lines = append(lines, b.String())
	}
	legend := "  " + strings.Repeat(" ", 4) + sMuted.Render("less ")
	for _, c := range heat {
		legend += lipgloss.NewStyle().Foreground(c).Render("■ ")
	}
	lines = append(lines, legend+sMuted.Render("more"))
	return lines
}
