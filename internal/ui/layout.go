package ui

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/music-tui/internal/yt"
)

// The layout follows spotify-tui's: three columns, each a rounded panel.
//   - the sidebar: a greeting, the menu and the playlists
//   - the middle: Now Playing, large, on the home screen; any other page has
//     a slim now-playing strip under it
//   - Up Next: the songs that follow in the queue
//
// Narrow windows drop Up Next first, then the sidebar.

const (
	sidebarW       = 30
	queueW         = 32
	sidebarMinW    = 80
	queueMinW      = 120
	stripWaveRows  = 2
	stripRows      = stripWaveRows + 2 // wave, title, progress
	stripH         = stripRows + 2
	maxCoverRows   = 22
	homeMarginRows = 2
)

func (m Model) showSidebar() bool { return m.w >= sidebarMinW }
func (m Model) showQueue() bool   { return m.w >= queueMinW }

// bodyH is the height of the columns (the status line is under them).
func (m Model) bodyH() int { return max(m.h-1, 3) }

// mainX is where the middle column starts.
func (m Model) mainX() int {
	if m.showSidebar() {
		return sidebarW
	}
	return 0
}

func (m Model) mainW() int {
	w := m.w
	if m.showSidebar() {
		w -= sidebarW
	}
	if m.showQueue() {
		w -= queueW
	}
	return max(w, 10)
}

// homeShown reports whether the middle shows the large Now Playing.
func (m Model) homeShown() bool {
	return m.section == secNow && !m.lyrics && !m.help && m.pick == nil && m.asking != promptSearch
}

// stripShown reports whether a page has the slim now-playing strip.
func (m Model) stripShown() bool {
	_, playing := m.current()
	return playing && !m.homeShown() && m.bodyH() >= stripH+6
}

// pageH is the height of the page panel above the strip.
func (m Model) pageH() int {
	if m.stripShown() {
		return m.bodyH() - stripH
	}
	return m.bodyH()
}

// tableRows is how many songs a page shows.
func (m Model) tableRows() int { return max((m.pageH()-3)/m.rowStride(), 1) }

// rowStride is the lines a song takes: two, with its cover beside it.
func (m Model) rowStride() int {
	if m.opt.Thumb != nil {
		return 2
	}
	return 1
}

// homeWaveRows is the height of the large wave.
func (m Model) homeWaveRows() int {
	if m.opt.Bars == nil {
		return 1
	}
	return min(max((m.bodyH()-2)/5, 3), 8)
}

// homeWide reports whether Now Playing puts the cover beside the details.
func (m Model) homeWide() bool { return m.mainW()-2 >= 64 && m.bodyH() >= 20 }

// homeCoverRows is the height of the large cover (0: none).
func (m Model) homeCoverRows() int {
	if m.opt.Cover == nil {
		return 0
	}
	if m.homeWide() { // beside the details: the wave and a line under it
		rows := min(m.bodyH()-2-m.homeWaveRows()-4, maxCoverRows)
		rows = min(rows, int(float64(m.mainW()-2-42)/m.opt.CellRatio)) // room for the details
		if rows < 6 {
			return 0
		}
		return rows
	}
	text := 2 + 1 + m.homeWaveRows() + 1 + 1 + 1 + homeMarginRows + 3
	rows := min(m.bodyH()-2-text, maxCoverRows)
	if rows < 4 {
		return 0
	}
	return rows
}

func (m Model) coverColsFor(rows int) int {
	return min(int(float64(rows)*m.opt.CellRatio+0.5), max(m.mainW()-6, 0))
}

// stripCover is the strip's cover size (cols 0: none).
func (m Model) stripCover() (cols, rows int) {
	if m.opt.Cover == nil {
		return 0, 0
	}
	cols = m.coverColsFor(stripRows)
	if m.mainW()-2 <= cols+20 {
		return 0, 0
	}
	return cols, stripRows
}

// coverSizes are the cover sizes on screen now, as {cols, rows}.
func (m Model) coverSizes() [][2]int {
	if m.homeShown() {
		if r := m.homeCoverRows(); r > 0 {
			return [][2]int{{m.coverColsFor(r), r}}
		}
		return nil
	}
	if m.stripShown() {
		if c, r := m.stripCover(); c > 0 {
			return [][2]int{{c, r}}
		}
	}
	return nil
}

// waveW is the width of the wave on screen.
func (m Model) waveW() int {
	inner := m.mainW() - 2
	if m.homeShown() {
		return inner - 2*(inner/10)
	}
	if m.stripShown() {
		if c, _ := m.stripCover(); c > 0 {
			return inner - c - 1
		}
		return inner
	}
	return 0
}

// barCount is how many bars fit: two columns each, one apart.
func (m Model) barCount() int {
	if m.opt.Bars == nil {
		return 0
	}
	if _, playing := m.current(); !playing {
		return 0
	}
	return max((m.waveW()+1)/3, 0)
}

// fixScroll keeps each list's cursor inside its visible rows.
func (m *Model) fixScroll() {
	rows := m.tableRows()
	m.fixSearchScroll()
	for s, c := range m.cursor {
		if s == secSearch {
			continue
		}
		off := m.offset[s]
		if c < off {
			off = c
		}
		if c >= off+rows {
			off = c - rows + 1
		}
		m.offset[s] = max(off, 0)
	}
}

// ---------- drawing ----------

// frameCache keeps the last drawn screen, for when nothing has changed.
type frameCache struct {
	now  time.Time
	seq  int
	w, h int
	out  string
}

func (m Model) View() string {
	if m.w == 0 {
		return ""
	}
	f := m.frame
	if f.out != "" && f.now.Equal(m.now) && f.seq == m.seq && f.w == m.w && f.h == m.h {
		return f.out
	}
	f.out = m.draw()
	f.now, f.seq, f.w, f.h = m.now, m.seq, m.w, m.h
	return f.out
}

func (m Model) draw() string {
	h := m.bodyH()
	var cols []string
	if m.showSidebar() {
		cols = append(cols, m.renderSidebar(sidebarW, h))
	}
	var middle string
	if m.homeShown() {
		middle = m.renderHome(m.mainW(), h)
	} else {
		middle = m.renderMain(m.mainW(), m.pageH())
		if m.stripShown() {
			middle += "\n" + m.renderStrip(m.mainW())
		}
	}
	cols = append(cols, middle)
	if m.showQueue() {
		cols = append(cols, m.renderUpNext(queueW, h))
	}
	out := lipgloss.JoinHorizontal(lipgloss.Top, cols...) + "\n" + m.renderStatus()
	if m.opt.Solid {
		out = paintBackground(out, backgroundSeq())
	}
	return out
}

// panel draws lines in a rounded box w×h (borders included) whose corner
// is at screen cell (x, y): its border a dim accent, its title the accent in
// bold, and the background in its empty space.
func (m Model) panel(title string, lines []string, x, y, w, h int, accent lipgloss.Color, focused bool, strong ...lipgloss.Color) string {
	focus := cAccent // what the focused panel is drawn in
	if len(strong) > 0 {
		focus = strong[0]
	}
	border := lipgloss.NewStyle().Foreground(accent).Faint(true)
	titleStyle := lipgloss.NewStyle().Foreground(accent).Bold(true)
	if focused { // the strong accent shows where the keys go
		border = lipgloss.NewStyle().Foreground(focus)
		titleStyle = lipgloss.NewStyle().Foreground(focus).Bold(true)
	}
	inner := max(w-2, 0)
	top := border.Render("╭" + strings.Repeat("─", inner) + "╮")
	if title != "" {
		t := ansi.Truncate(" "+title+" ", max(inner-2, 0), "…")
		top = border.Render("╭─") + titleStyle.Render(t) + border.Render(strings.Repeat("─", max(inner-1-lipgloss.Width(t), 0))+"╮")
	}
	out := []string{top}
	for i := range max(h-2, 0) {
		l := ""
		if i < len(lines) {
			l = ansi.Truncate(lines[i], inner, "…")
		}
		l = m.withBackground(l, x+1, y+1+i, inner)
		l += strings.Repeat(" ", max(inner-lipgloss.Width(l), 0))
		out = append(out, border.Render("│")+l+border.Render("│"))
	}
	out = append(out, border.Render("╰"+strings.Repeat("─", inner)+"╯"))
	return strings.Join(out, "\n")
}

var accents = []lipgloss.Color{cRose, cGold, cFoam, cIris, cLove, cPine}

// menuColors give each menu entry its own colour.
var menuColors = [numFixed]lipgloss.Color{cRose, cGold, cFoam, cLove, cGold, cIris, cPine, cRose}

func greeting(hour int) string {
	switch {
	case hour >= 5 && hour < 12:
		return "Good morning"
	case hour >= 12 && hour < 17:
		return "Good afternoon"
	case hour >= 17 && hour < 22:
		return "Good evening"
	}
	return "Hey"
}

func userName() string {
	if u := os.Getenv("USER"); u != "" {
		return u
	}
	return "friend"
}

// ---------- sidebar ----------

func (m Model) renderSidebar(w, h int) string {
	inner := w - 2
	lines := []string{
		sGold.Render(" ✦ " + greeting(time.Now().Hour()) + ","),
		lipgloss.NewStyle().Foreground(cRose).Bold(true).Render("   " + userName()),
		"",
	}
	active := m.focus == focusLibrary && !m.help && m.pick == nil
	row := func(i int, icon string, iconColor lipgloss.Color, name, hint string) string {
		open := i == m.section
		bg := lipgloss.NewStyle()
		if open && active {
			bg = hl(bg, cSelect)
		}
		nameStyle := bg.Foreground(cText)
		if open {
			nameStyle = bg.Foreground(iconColor).Bold(true)
		}
		lead := " "
		if open && active {
			lead = "▌"
		}
		left := bg.Foreground(iconColor).Render(lead+icon+" ") + nameStyle.Render(ansi.Truncate(name, inner-6-len(hint), "…"))
		gap := max(inner-lipgloss.Width(left)-len(hint)-1, 1)
		return left + bg.Render(strings.Repeat(" ", gap)) + bg.Foreground(cMuted).Render(hint+" ")
	}
	for s := range numFixed {
		lines = append(lines, row(s, sectionIcons[s], menuColors[s], sectionNames[s], strconv.Itoa(s+1)))
	}
	heading := lipgloss.NewStyle().Foreground(cIris).Bold(true).Render(" Playlists") + sMuted.Render(fmt.Sprintf(" · %d", len(m.pls)))
	if m.opt.Account != nil {
		heading += sMuted.Render(" · " + remoteIcon)
	}
	lines = append(lines, "", heading)
	if len(m.pls) == 0 {
		hint := " N makes one"
		if m.opt.Account != nil && len(m.plLoading) == 0 {
			hint = " N makes one on YouTube Music"
		}
		lines = append(lines, sMuted.Render(hint))
	}
	playingFrom := -1
	if _, ok := m.current(); ok && m.queueFrom >= numFixed {
		playingFrom = m.queueFrom
	}
	first := len(lines)
	for i, p := range m.pls {
		dot := "•"
		if !p.Remote && m.opt.Account != nil {
			dot = "◦" // kept on this computer, not on YouTube
		}
		if numFixed+i == playingFrom {
			dot = "♪"
		}
		lines = append(lines, row(numFixed+i, dot, accents[i%len(accents)], p.Name, ""))
	}
	// keep the selected playlist in view
	if over := first + (m.section - numFixed) + 1 - (h - 2); m.section >= numFixed && over > 0 {
		lines = append(lines[:first], lines[first+over:]...)
	}
	return m.panel("", lines, 0, 0, w, h, cIris, active)
}

// ---------- now playing ----------

// renderStrip is the slim now-playing panel under a page.
func (m Model) renderStrip(w int) string {
	t, _ := m.current()
	inner := w - 2
	cols, rows := m.stripCover()
	var cover []string
	if cols > 0 {
		if c := m.covers[coverKey(t.ID, cols, rows)]; c != "" {
			cover = strings.Split(c, "\n")
		} else {
			cover = emptyCover(cols, rows)
		}
	}
	textW := inner
	if cols > 0 {
		textW -= cols + 1
	}
	icon := lipgloss.NewStyle().Foreground(cRose).Bold(true).Render("▶ ")
	if m.paused {
		icon = lipgloss.NewStyle().Foreground(cRose).Bold(true).Render("▌▌ ")
	}
	text := append(m.renderWave(stripWaveRows, textW),
		ansi.Truncate(icon+sTitle.Render(t.Title)+m.heart(t)+sMuted.Render("  ·  ")+sIris.Render(t.Artist), textW, "…"),
		m.renderProgress(textW))
	lines := make([]string, rows)
	if rows == 0 {
		rows = stripRows
		lines = make([]string, rows)
	}
	for r := range rows {
		l := ""
		if len(cover) > 0 {
			l = cover[min(r, len(cover)-1)] + " "
		}
		if r < len(text) {
			l += text[r]
		}
		lines[r] = l
	}
	return m.panel("", lines, m.mainX(), m.pageH(), w, stripH, cRose, false)
}

// details is "▶ playing · 󰕾 70% · 3 of 20".
func (m Model) details() string {
	status := "▶ playing"
	switch {
	case m.loading:
		status = "◌ loading"
	case m.paused:
		status = "▌▌ paused"
	}
	sep := sMuted.Render("  ·  ")
	return lipgloss.NewStyle().Foreground(cRose).Bold(true).Render(status) +
		sep + sFoam.Render(fmt.Sprintf("󰕾 %d%%", int(m.volume+0.5))) +
		sep + sIris.Render(fmt.Sprintf("%d of %d", m.playing+1, len(m.queue))) +
		sep + m.modes()
}

// modes shows shuffle and repeat: "󰒟 shuffle · 󰑖 all", or "autoplay" when both are off.
func (m Model) modes() string {
	var parts []string
	if m.shuffle {
		parts = append(parts, sFoam.Render("󰒝 shuffle"))
	}
	switch m.repeat {
	case repeatAll:
		parts = append(parts, sFoam.Render("󰑖 repeat"))
	case repeatOne:
		parts = append(parts, sFoam.Render("󰑘 repeat one"))
	}
	if m.speed != 0 && m.speed != 1 {
		parts = append(parts, sFoam.Render(fmt.Sprintf("%.2g×", m.speed)))
	}
	if m.normalize {
		parts = append(parts, sFoam.Render("≋ levelled"))
	}
	if s := m.sleepLabel(); s != "" {
		parts = append(parts, sIris.Render(s))
	}
	if len(parts) == 0 {
		return sGold.Render("autoplay")
	}
	return strings.Join(parts, sMuted.Render("  ·  "))
}

// renderProgress is "2:31  ━━━━━━●───── 5:07", the played part fading
// foam → iris → rose.
func (m Model) renderProgress(w int) string {
	elapsed, total := clock(int(m.pos)), clock(int(m.dur))
	barW := w - len(elapsed) - len(total) - 4
	if barW < 4 {
		return ""
	}
	filled := 0
	if m.dur > 0 {
		filled = min(int(m.pos/m.dur*float64(barW)), barW-1)
	}
	stops := m.progressStops()
	var b strings.Builder
	b.WriteString(sFoam.Render(elapsed + "  "))
	for x := range filled {
		b.WriteString(lipgloss.NewStyle().Foreground(gradient(stops, float64(x)/float64(barW))).Render("━"))
	}
	b.WriteString(lipgloss.NewStyle().Foreground(gradient(stops, float64(filled)/float64(barW))).Bold(true).Render("●"))
	b.WriteString(lipgloss.NewStyle().Foreground(cHighHi).Render(strings.Repeat("─", max(barW-filled-1, 0))))
	b.WriteString(sAccent.Render("  " + total))
	return b.String()
}

// clock is a time as "m:ss" ("0:00" for nothing yet).
func clock(s int) string {
	if s < 0 {
		s = 0
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// gradient is the colour pos (0–1) of the way along evenly spaced stops.
func gradient(stops []lipgloss.Color, pos float64) lipgloss.Color {
	pos = min(max(pos, 0), 1)
	scaled := pos * float64(len(stops)-1)
	seg := min(int(scaled), len(stops)-2)
	frac := scaled - float64(seg)
	a, b := rgb(stops[seg]), rgb(stops[seg+1])
	mix := func(x, y int) int { return int(float64(x) + (float64(y)-float64(x))*frac + 0.5) }
	return lipgloss.Color(hexColor(mix(a[0], b[0]), mix(a[1], b[1]), mix(a[2], b[2])))
}

// rgb reads "#rrggbb".
func rgb(c lipgloss.Color) [3]int {
	h := string(c)
	if len(h) != 7 {
		return [3]int{}
	}
	v, _ := strconv.ParseUint(h[1:], 16, 32)
	return [3]int{int(v >> 16 & 0xff), int(v >> 8 & 0xff), int(v & 0xff)}
}

// the theme's bar colours, from left to right
var themeBarStops = []lipgloss.Color{cFoam, cIris, cRose, cLove, cGold}

// renderWave draws the bars, w wide: solid blocks, each its own colour
// along the spectrum, fading as they rise. A quiet line without sound.
func (m Model) renderWave(rows, w int) []string {
	if rows <= 0 || w <= 0 {
		return nil
	}
	n := (w + 1) / 3
	bars := m.bars
	if len(bars) != n {
		bars = make([]float64, n)
	}
	quiet := true
	for _, b := range bars {
		quiet = quiet && b < 0.02
	}
	out := make([]string, rows)
	if quiet {
		out[rows-1] = lipgloss.NewStyle().Foreground(cHighHi).Render(strings.Repeat("▁", w))
		return out
	}
	levels := []rune(" ▁▂▃▄▅▆▇█")
	pad := max((w-(n*3-1))/2, 0)
	for r := range rows {
		level := rows - 1 - r // from the bottom
		fade := float64(level) / float64(rows) * 0.75
		var b strings.Builder
		b.WriteString(strings.Repeat(" ", pad))
		for i, h := range bars {
			if i > 0 {
				b.WriteByte(' ')
			}
			f := min(max(int(h*float64(rows*8))-level*8, 0), 8)
			if f == 0 {
				b.WriteString("  ")
				continue
			}
			color := mix(gradient(m.barStops(), float64(i)/float64(max(n-1, 1))), cBase, fade)
			b.WriteString(lipgloss.NewStyle().Foreground(color).Render(strings.Repeat(string(levels[f]), 2)))
		}
		out[r] = b.String()
	}
	return out
}

func emptyCover(cols, rows int) []string {
	out := make([]string, rows)
	box := hl(lipgloss.NewStyle().Foreground(cHighHi), cSurface)
	for r := range rows {
		text := strings.Repeat(" ", cols)
		switch {
		case rows < 3 || cols < 4:
			if r == rows/2 {
				text = lipgloss.PlaceHorizontal(cols, lipgloss.Center, "♫")
			}
		case r == 0:
			text = "╭" + strings.Repeat("─", cols-2) + "╮"
		case r == rows-1:
			text = "╰" + strings.Repeat("─", cols-2) + "╯"
		case r == rows/2:
			text = "│" + lipgloss.PlaceHorizontal(cols-2, lipgloss.Center, "♫") + "│"
		default:
			text = "│" + strings.Repeat(" ", cols-2) + "│"
		}
		out[r] = box.Render(text)
	}
	return out
}

// ---------- up next ----------

func (m Model) renderUpNext(w, h int) string {
	inner := w - 2
	var lines []string
	next := m.upcoming(len(m.queue))
	if len(next) == 0 {
		lines = []string{sMuted.Render(" Nothing queued")}
		if _, ok := m.current(); ok {
			lines = append(lines, "", sMuted.Render(" songs like this one"), sMuted.Render(" play next (autoplay)"))
		}
	}
	colors := []lipgloss.Color{cRose, cGold, cFoam, cIris}
	for n, t := range next {
		if len(lines)+2 > h-2 {
			break
		}
		color := lipgloss.NewStyle().Foreground(colors[n%len(colors)])
		num := fmt.Sprintf(" %2d ", n+1)
		indent := len(num)
		by := ansi.Truncate(t.Artist, max(inner-indent-len(duration(t.Duration))-3, 1), "…")
		lines = append(lines,
			color.Bold(true).Render(num)+sText.Render(ansi.Truncate(t.Title, inner-indent, "…")),
			strings.Repeat(" ", indent)+color.Render(by)+sMuted.Render(" · "+duration(t.Duration)),
			"")
	}
	return m.panel("Up Next", lines, m.w-queueW, 0, w, h, cFoam, false)
}

// ---------- pages ----------

// pageAccent is each page's colour.
func (m Model) pageAccent() lipgloss.Color {
	switch {
	case m.help:
		return cGold
	case m.pick != nil:
		return cLove
	case m.lyrics:
		return cIris
	}
	switch m.section {
	case secHome:
		return cGold
	case secSearch:
		return cFoam
	case secQueue:
		return cGold
	case secRadio:
		return cIris
	case secHistory:
		return cPine
	case secStats:
		return cRose
	case secLiked:
		return cLove
	case secNow:
		return cRose
	}
	return accents[(m.section-numFixed)%len(accents)]
}

func (m Model) mainTitle() string {
	switch {
	case m.help:
		return "Keys"
	case m.pick != nil:
		return "Add to playlist"
	case m.lyrics:
		if t, ok := m.current(); ok {
			return "Lyrics · " + t.Title
		}
		return "Lyrics"
	}
	n := len(m.list())
	switch m.section {
	case secHome:
		if m.opened != nil {
			return "For You › " + m.opened.Title + fmt.Sprintf(" · %d songs", n)
		}
		return "For You · made by YouTube Music · " + remoteIcon
	case secSearch:
		switch {
		case m.opened != nil && m.query == "":
			return m.opened.Title + fmt.Sprintf(" · %d songs", n)
		case m.opened != nil:
			return "Search · " + m.query + " › " + m.opened.Title + fmt.Sprintf(" · %d songs", n)
		case m.query != "":
			return "Search · " + m.query
		}
		return "Search"
	case secQueue:
		return fmt.Sprintf("Queue · %d songs", n)
	case secRadio:
		if m.radioOf != "" {
			return "Radio · like " + m.radioOf
		}
		return "Radio"
	case secHistory:
		if m.histLists {
			return fmt.Sprintf("History · playlists and albums · %d", n)
		}
		if m.histRemote {
			return fmt.Sprintf("History · every device · %d · %s", n, remoteIcon)
		}
		return "Recently played"
	case secStats:
		return "Your listening"
	case secLiked:
		if m.opt.Account != nil {
			return fmt.Sprintf("Liked Songs · %d · %s", n, remoteIcon)
		}
		return fmt.Sprintf("Liked Songs · %d", n)
	case secNow:
		return "Now Playing"
	}
	if p := m.playlist(); p >= 0 {
		pl := m.pls[p]
		if m.suggesting() {
			return fmt.Sprintf("Suggested for %s · %d", pl.Name, n)
		}
		where := ""
		if pl.Remote {
			where = " · " + remoteIcon
		}
		return fmt.Sprintf("%s · %d songs%s", pl.Name, n, where)
	}
	return ""
}

func (m Model) renderMain(w, h int) string {
	inner, rows := w-2, h-2
	var lines []string
	switch {
	case m.help:
		lines = m.renderHelp(inner)
	case m.pick != nil:
		lines = m.renderPicker(inner)
	case m.lyrics:
		lines = m.renderLyrics(inner, rows)
	case m.rowsPage() && m.opened == nil:
		lines = m.renderResults(inner)
	case m.section == secStats:
		lines = m.renderStats(inner, rows)
	default:
		lines = m.renderTable(inner)
	}
	return m.panel(m.mainTitle(), lines, m.mainX(), 0, w, h, m.pageAccent(), m.focus == focusMain)
}

func hexColor(r, g, b int) string {
	const digits = "0123456789abcdef"
	return string([]byte{'#', digits[r>>4], digits[r&15], digits[g>>4], digits[g&15], digits[b>>4], digits[b&15]})
}

// heart is " ♥" after a liked song's title.
func (m Model) heart(t yt.Track) string {
	if m.isLiked(t.ID) {
		return lipgloss.NewStyle().Foreground(cLove).Render(" ♥")
	}
	return ""
}
