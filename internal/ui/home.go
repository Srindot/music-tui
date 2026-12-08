package ui

import (
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
)

// accent is the colour of the song playing: its cover's, or the theme's.
func (m Model) accent() lipgloss.Color {
	if t, ok := m.current(); ok {
		if c := m.accents[t.ID]; c != "" {
			return c
		}
	}
	return cRose
}

// barStops colour the bars from left to right: the cover's colour with its
// neighbours on the colour wheel, or the theme's spectrum.
func (m Model) barStops() []lipgloss.Color {
	a := m.accent()
	if a == cRose {
		return themeBarStops
	}
	return []lipgloss.Color{mix(a, cFoam, 0.5), mix(a, cIris, 0.35), a, mix(a, cRose, 0.45), mix(a, cGold, 0.5)}
}

func (m Model) progressStops() []lipgloss.Color {
	a := m.accent()
	if a == cRose {
		return []lipgloss.Color{cFoam, cIris, cRose}
	}
	return []lipgloss.Color{mix(a, cFoam, 0.5), a, mix(a, cRose, 0.5)}
}

// spaced is "N O W  P L A Y I N G".
func spaced(s string) string {
	var b strings.Builder
	for i, r := range s {
		if i > 0 {
			b.WriteByte(' ')
		}
		if r == ' ' {
			b.WriteByte(' ')
			continue
		}
		b.WriteRune(r)
	}
	return b.String()
}

// eq is three little bars that move with the music, for the panel's title.
func (m Model) eq() string {
	if _, ok := m.current(); !ok || m.paused || len(m.bars) == 0 {
		return "▁▁▁"
	}
	levels := []rune("▁▂▃▄▅▆▇█")
	pick := func(i int) rune {
		v := m.bars[min(i, len(m.bars)-1)]
		return levels[min(int(v*float64(len(levels))*1.4), len(levels)-1)]
	}
	n := len(m.bars)
	return string([]rune{pick(n / 8), pick(n / 2), pick(n * 3 / 4)})
}

// lyricPair is the line being sung and the one after it, when the song's
// lyrics are synced.
func (m Model) lyricPair() (cur, next string, ok bool) {
	t, playing := m.current()
	if !playing {
		return "", "", false
	}
	st := m.lyr[t.ID]
	if st == nil || st.loading || st.err != nil || !st.lyrics.Synced || len(st.lyrics.Lines) == 0 {
		return "", "", false
	}
	l := st.lyrics
	i := l.Current(time.Duration(m.lyricClock() * float64(time.Second)))
	text := func(i int) string {
		if i < 0 || i >= len(l.Lines) || l.Lines[i].Text == "" {
			return "♪"
		}
		return l.Lines[i].Text
	}
	return text(i), text(i + 1), true
}

// info is the details beside (or under) the cover, w wide, centred if asked.
func (m Model) info(w int, centred bool) []string {
	t, _ := m.current()
	acc := m.accent()
	fit := func(s string) string {
		s = ansi.Truncate(s, w, "…")
		if centred {
			return lipgloss.PlaceHorizontal(w, lipgloss.Center, s)
		}
		return s
	}
	label := lipgloss.NewStyle().Foreground(acc).Faint(true).Bold(true).Render(spaced("NOW PLAYING"))
	title := lipgloss.NewStyle().Foreground(acc).Bold(true).Render(t.Title)
	if m.isLiked(t.ID) {
		title += lipgloss.NewStyle().Foreground(cLove).Render(" ♥")
	}
	by := sIris.Bold(true).Render(t.Artist)
	if t.Album != "" {
		by += sMuted.Render("  ·  ") + sSubtle.Render(t.Album)
	}
	lines := []string{fit(label), "", fit(title), fit(by), "", fit(m.details()), "", ""}
	lines[7] = m.renderProgress(w)
	if centred {
		lines[7] = lipgloss.PlaceHorizontal(w, lipgloss.Center, lines[7])
	}
	if cur, next, ok := m.lyricPair(); ok {
		lines = append(lines, "",
			fit(lipgloss.NewStyle().Foreground(acc).Bold(true).Render("♪ "+cur)),
			fit(sMuted.Render("  "+next)))
	} else {
		lines = append(lines, "", "", "")
	}
	return lines
}

// renderHome is the large Now Playing panel: the cover, big, beside the
// title, artist, progress and the line being sung (or, in a narrow window,
// above them), with the wave underneath, all in the cover's colours.
func (m Model) renderHome(w, h int) string {
	inner, rows := w-2, h-2
	t, playing := m.current()
	center := func(s string) string {
		return lipgloss.PlaceHorizontal(inner, lipgloss.Center, ansi.Truncate(s, inner, "…"))
	}
	var body []string
	acc := m.accent()
	if !playing {
		a := lipgloss.NewStyle().Foreground(cRose)
		body = []string{
			center(a.Render("♫") + sMuted.Render("  ") + sIris.Render("♪") + sMuted.Render("  ") + sFoam.Render("♫")), "",
			center(lipgloss.NewStyle().Foreground(cText).Bold(true).Render(spaced("NOTHING PLAYING"))), "",
			center(lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render("H") + sSubtle.Render("  recommendations for you") + sMuted.Render("   ·   ") +
				lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render("s") + sSubtle.Render("  search") + sMuted.Render("   ·   ") +
				lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render("1-8") + sSubtle.Render("  pages")), "",
			center(sMuted.Render("enter plays · space pauses · n p skip · L lyrics · ? every key")),
		}
	} else {
		coverRows := m.homeCoverRows()
		var cover []string
		cols := 0
		if coverRows > 0 {
			cols = m.coverColsFor(coverRows)
			if c := m.covers[coverKey(t.ID, cols, coverRows)]; c != "" {
				cover = strings.Split(c, "\n")
			} else {
				cover = emptyCover(cols, coverRows)
			}
		}
		side := inner / 10
		pad := strings.Repeat(" ", side)
		wave := m.renderWave(m.homeWaveRows(), inner-2*side)
		switch {
		case len(cover) > 0 && m.homeWide():
			gap := 5
			rightW := min(inner-cols-gap-4, 58)
			left := max((inner-cols-gap-rightW)/2, 1)
			text := m.info(rightW, false)
			off := max((len(cover)-len(text))/2, 0)
			for i, c := range cover {
				line := strings.Repeat(" ", left) + c
				if j := i - off; j >= 0 && j < len(text) {
					line += strings.Repeat(" ", gap) + text[j]
				}
				body = append(body, line)
			}
			body = append(body, "")
			for _, l := range wave {
				body = append(body, pad+l)
			}
		default:
			for _, c := range cover {
				body = append(body, center(c))
			}
			if len(cover) > 0 {
				body = append(body, "")
			}
			text := m.info(inner-2*side, true)
			body = append(body, text[2], text[3], "")
			for _, l := range wave {
				body = append(body, pad+l)
			}
			body = append(body, "", pad+text[7], text[5])
			body = append(body, text[8:]...)
		}
	}
	top := max((rows-len(body))/2, 0)
	lines := append(make([]string, top), body...)
	title := "Now Playing"
	if playing {
		title = m.eq() + " Now Playing"
	}
	return m.panel(title, lines, m.mainX(), 0, w, h, acc, m.focus == focusMain, acc)
}
