package ui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/music-tui/internal/yt"
)

// columns are the table's column widths: #, title, artist, album, time.
func columns(w int) [5]int {
	rest := w - 4 - 6 - 8 // number, time and the gaps
	if w < 70 {
		title := rest * 60 / 100
		return [5]int{4, title, rest - title, 0, 6}
	}
	title, artist := rest*42/100, rest*26/100
	return [5]int{4, title, artist, rest - title - artist, 6}
}

func cell(s string, w int, style lipgloss.Style) string {
	if w <= 0 {
		return ""
	}
	s = ansi.Truncate(s, w, "…")
	return style.Render(s + strings.Repeat(" ", max(w-lipgloss.Width(s), 0)))
}

func (m Model) renderTable(w int) []string {
	l := m.list()
	if len(l) == 0 {
		empty := map[int]string{
			secSearch:  "press / to search",
			secQueue:   "nothing queued · a adds a song, A a whole list",
			secRadio:   "r on a song finds songs like it",
			secHistory: "songs you play show up here · v shows what the account played anywhere",
			secLiked:   "f on any song likes it",
		}[m.section]
		if p := m.playlist(); p >= 0 {
			empty = "empty · a on any song adds it here"
			if m.suggesting() {
				empty = "no suggestions yet · esc goes back"
				if !m.pls[p].Suggests {
					empty = "loading suggestions…"
				}
			}
			if m.pls[p].Remote && !m.pls[p].Loaded {
				empty = "loading from YouTube Music…"
			}
		}
		return []string{"", sMuted.Render("  " + empty)}
	}
	if m.opt.Thumb != nil {
		return m.renderCoverTable(l, w)
	}
	cols := columns(w)
	gap := "  "
	head := sIris.Bold(true)
	header := cell(" #", cols[0], head) + gap + cell("Title", cols[1], head) + gap + cell("Artist", cols[2], head)
	if cols[3] > 0 {
		header += gap + cell("Album", cols[3], head)
	}
	header += gap + cell("Time", cols[4], head)
	lines := []string{header}

	playingID := ""
	if t, ok := m.current(); ok {
		playingID = t.ID
	}
	off := m.offset[m.section]
	for i := off; i < len(l) && i < off+m.tableRows(); i++ {
		t := l[i]
		bg := lipgloss.NewStyle()
		sel := i == m.cursor[m.section]
		if sel {
			if m.focus == focusMain {
				bg = hl(bg, cSelect)
			} else {
				bg = hl(bg, cOverlay)
			}
		}
		num, title := fmt.Sprintf("%3d", i+1), bg.Foreground(cText)
		numStyle := bg.Foreground(cMuted)
		if sel { // a bar marks the row, since there's no background to
			num, title = "▌"+num[1:], title.Bold(true)
			numStyle = bg.Foreground(cAccent).Bold(true)
			if m.focus != focusMain {
				numStyle = bg.Foreground(cMuted)
			}
		}
		if t.ID == playingID && (m.section != secQueue || i == m.playing) {
			num, title, numStyle = "  ▶", bg.Foreground(cGold).Bold(true), bg.Foreground(cGold)
			if m.paused {
				num = "  ⏸"
			}
		}
		g := bg.Render(gap)
		row := cell(num, cols[0], numStyle) + g + m.titleCell(t, cols[1], title, bg) + g + cell(t.Artist, cols[2], bg.Foreground(cSubtle))
		if cols[3] > 0 {
			row += g + cell(t.Album, cols[3], bg.Foreground(cMuted))
		}
		row += g + cell(duration(t.Duration), cols[4], bg.Foreground(cMuted))
		lines = append(lines, row+bg.Render(strings.Repeat(" ", max(w-lipgloss.Width(row), 0))))
	}
	return lines
}

func (m Model) renderLyrics(w, rows int) []string {
	t, ok := m.current()
	center := func(s string, style lipgloss.Style) string {
		return lipgloss.PlaceHorizontal(w, lipgloss.Center, style.Render(ansi.Truncate(s, w-2, "…")))
	}
	if !ok {
		return []string{"", center("play a song to see its lyrics", sMuted)}
	}
	st := m.lyr[t.ID]
	switch {
	case st == nil || st.loading:
		return []string{"", center("finding the lyrics…", sMuted)}
	case st.err != nil:
		return []string{"", center("no lyrics found for this song", sMuted)}
	}
	l := st.lyrics
	cur := l.Current(time.Duration(m.lyricClock() * float64(time.Second)))
	start := m.lyrOff
	if l.Synced {
		start = max(cur-rows/2+1, 0) // keep the sung line in the middle
	}
	lines := make([]string, 0, rows)
	if l.Synced && cur < rows/2-1 {
		for range rows/2 - 1 - max(cur, 0) {
			lines = append(lines, "")
		}
	}
	for i := start; i < len(l.Lines) && len(lines) < rows; i++ {
		text, style := l.Lines[i].Text, sSubtle
		switch {
		case !l.Synced:
		case i == cur:
			style = sAccent.Bold(true)
		case i < cur:
			style = sMuted
		}
		if text == "" {
			text = "♪"
		}
		lines = append(lines, center(text, style))
	}
	return lines
}

var helpKeys = [][2]string{
	{"Move", ""},
	{"j k", "down / up"},
	{"h l · tab · ⌫", "sidebar / page (backspace is h)"},
	{"gg G", "top / bottom"},
	{"ctrl+d ctrl+u", "half a page"},
	{"1-8", "Now Playing · For You · Search · Liked · Queue · Radio · History · Stats"},
	{"", ""},
	{"Search", ""},
	{"s · /", "the Search page · type a search (from anywhere)"},
	{"H", "the For You page (again: new recommendations)"},
	{"↑ ↓ · enter", "while typing: pick a result · play it / open it"},
	{"tab", "all, songs, videos, albums, artists, playlists"},
	{"esc · i", "back to the results · type again"},
	{"", ""},
	{"Play", ""},
	{"enter", "play (the list goes on after it)"},
	{"space", "pause / resume"},
	{"n p", "next / previous"},
	{"] [ · } {", "seek 10 s · 1 min"},
	{"m", "play mode: in order · shuffle · repeat this song"},
	{"z · o · O", "shuffle · repeat (off / queue / song) · repeat this song"},
	{"P · b", "shuffle-play a playlist or the list · save a playlist / album to your library"},
	{"+ -", "volume"},
	{"< > · |", "speed down / up · normal"},
	{", .", "lyrics earlier / later (this song)"},
	{"w", "volume levelling: songs play equally loud"},
	{"T", "sleep timer: 15 · 30 · 60 min · after this song · off"},
	{"X", "block the song (it's skipped) · again to unblock"},
	{"r", "songs like this one (radio)"},
	{"L", "lyrics"},
	{"", ""},
	{"Keep", ""},
	{"f · F", "like the song · like the one playing"},
	{"a · S", "add the song / the whole list to a playlist"},
	{"e · A", "queue the song / the whole list"},
	{"P", "shuffle-play the whole list"},
	{"N", "new playlist"},
	{"v", "in History: songs · playlists and albums · everything the account played"},
	{"v · R", "in a YouTube playlist: songs suggested for it (a adds one) · get new ones"},
	{"d · J K", "remove · move (queue, playlist, liked)"},
	{"R · D", "in the sidebar: rename · delete a playlist"},
	{"", ""},
	{"q", "quit"},
}

func (m Model) renderHelp(w int) []string {
	var lines []string
	for _, k := range helpKeys {
		switch {
		case k[0] == "" && k[1] == "":
			lines = append(lines, "")
		case k[1] == "":
			lines = append(lines, " "+sIris.Bold(true).Render(k[0]))
		default:
			lines = append(lines, " "+sAccent.Render(fmt.Sprintf("%-15s", k[0]))+sSubtle.Render(k[1]))
		}
	}
	if half := (len(lines) + 1) / 2; w >= 100 {
		left, right := lines[:half], lines[half:]
		lines = make([]string, half)
		for i := range half {
			l := left[i] + strings.Repeat(" ", max(w/2-lipgloss.Width(left[i]), 0))
			if i < len(right) {
				l += right[i]
			}
			lines[i] = l
		}
	}
	return append(lines, "", sMuted.Render(" When the queue runs out, songs like the last one keep playing. ? or esc closes this."))
}

// ---------- status line ----------

func (m Model) renderStatus() string {
	badge := func(text string, c lipgloss.Color) string {
		if solid {
			return lipgloss.NewStyle().Background(c).Foreground(cBase).Bold(true).Render(" " + text + " ")
		}
		return lipgloss.NewStyle().Foreground(c).Bold(true).Render("▌" + text + " ")
	}
	if m.asking == promptSearch { // the box is on the search page
		return badge("SEARCH", cAccent) + sMuted.Render(" type to search · ↑ ↓ move · enter play / open · tab kind · esc done")
	}
	if m.asking != promptNone {
		label := map[promptKind]string{promptSearch: "SEARCH", promptNewPlaylist: "PLAYLIST",
			promptRename: "RENAME", promptDelete: "DELETE"}[m.asking]
		color := cIris
		if m.asking == promptDelete {
			color = cLove
		}
		view := m.prompt.View()
		if m.asking == promptDelete {
			view = sErr.Render(m.prompt.Prompt)
		}
		return ansi.Truncate(badge(label, color)+view, m.w, "")
	}
	mode := badge("NORMAL", cAccent)
	if m.lyrics {
		mode = badge("LYRICS", cFoam)
	}
	msg := ""
	switch {
	case m.busy != "":
		msg = sGold.Render(" " + m.busy)
	case m.notice != "" && m.isError:
		msg = sErr.Render(" " + m.notice)
	case m.notice != "":
		msg = sFoam.Render(" " + m.notice)
	default:
		msg = m.keyHints()
	}
	right := sMuted.Render("? all keys ")
	left := ansi.Truncate(mode+msg, m.w-lipgloss.Width(right)-1, "…")
	return left + strings.Repeat(" ", max(m.w-lipgloss.Width(left)-lipgloss.Width(right), 0)) + right
}

// ---------- background ----------

// backgroundSeq is the escape that sets Rosé Pine's base as background.
func backgroundSeq() string {
	seq := lipgloss.ColorProfile().Color(string(cBase)).Sequence(true)
	if seq == "" {
		return ""
	}
	return "\x1b[" + seq + "m"
}

// sgrReset matches what resets the background: "\x1b[m", "\x1b[0m", "\x1b[49m".
var sgrReset = regexp.MustCompile(`\x1b\[(0?|49)m`)

// paintBackground gives every cell the theme's background: each line starts
// with it and it comes back after every reset.
func paintBackground(s, bg string) string {
	if bg == "" {
		return s
	}
	s = sgrReset.ReplaceAllStringFunc(s, func(r string) string { return r + bg })
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		lines[i] = bg + l + "\x1b[0m"
	}
	return strings.Join(lines, "\n")
}

func duration(s int) string {
	if s <= 0 {
		return "-:--"
	}
	if s >= 3600 {
		return fmt.Sprintf("%d:%02d:%02d", s/3600, s/60%60, s%60)
	}
	return fmt.Sprintf("%d:%02d", s/60, s%60)
}

// plIcon marks a playlist on your YouTube account apart from one kept here.
func plIcon(remote bool) string {
	if remote {
		return remoteIcon
	}
	return playlistIcon
}

// titleCell is a song's title in a table, a heart before it when liked.
func (m Model) titleCell(t yt.Track, w int, style, bg lipgloss.Style) string {
	if m.isLiked(t.ID) && w > 4 {
		return bg.Foreground(cLove).Render("♥ ") + cell(t.Title, w-2, style)
	}
	return cell(t.Title, w, style)
}

// keyHints are the keys that matter where you are, shown on the status line.
func (m Model) keyHints() string {
	var keys [][2]string
	switch {
	case m.help:
		keys = [][2]string{{"esc", "close"}}
	case m.pick != nil:
		return ""
	case m.lyrics:
		keys = [][2]string{{"space", "pause"}, {"n p", "skip"}, {"f", "like"}, {"L", "back"}}
	case m.focus == focusLibrary:
		keys = [][2]string{{"j k", "move"}, {"enter", "open"}, {"H", "for you"}, {"N", "new playlist"}}
		if m.playlist() >= 0 {
			keys = append(keys, [2]string{"R", "rename"}, [2]string{"D", "delete"})
		}
		keys = append(keys, [2]string{"/", "search"})
	case m.homeShown():
		keys = [][2]string{{"space", "pause"}, {"n p", "skip"}, {"f", "like"}, {"a", "add to playlist"}, {"L", "lyrics"}, {"/", "search"}}
	case m.rowsPage() && m.opened == nil:
		if r, ok := m.row(); ok && r.item != nil {
			keys = [][2]string{{"enter", "open"}, {"P", "shuffle play"}, {"b", "save to library"}, {"/", "search"}}
		} else {
			keys = [][2]string{{"enter", "play"}, {"f", "like"}, {"a", "playlist"}, {"e", "queue"}, {"P", "shuffle all"}, {"/", "search"}}
		}
	case m.suggesting():
		keys = [][2]string{{"a", "add to a playlist"}, {"enter", "play"}, {"e", "queue"}, {"f", "like"}, {"R", "refresh"}, {"v · esc", "back to the playlist"}}
	default:
		keys = [][2]string{{"enter", "play"}, {"f", "like"}, {"a", "playlist"}, {"e", "queue"}, {"r", "radio"}}
		if m.section == secHistory && m.opt.Account != nil {
			keys = append(keys, [2]string{"v", "songs / playlists / account"})
		}
		if p := m.playlist(); p >= 0 && m.pls[p].Remote {
			keys = append(keys, [2]string{"v", "suggestions"})
		}
		if m.editable() || m.section == secLiked {
			keys = append(keys, [2]string{"d", "remove"})
		}
		if m.editable() {
			keys = append(keys, [2]string{"J K", "move"})
		}
		if m.rowsPage() {
			keys = append(keys, [2]string{"esc", "back"})
		}
	}
	var b strings.Builder
	for _, k := range keys {
		b.WriteString("  " + lipgloss.NewStyle().Foreground(cAccent).Render(k[0]) + " " + sMuted.Render(k[1]))
	}
	return b.String()
}

// renderCoverTable draws each song on two lines with its cover beside it:
// the title (and the time) on the first, the artist and album on the second.
func (m Model) renderCoverTable(l []yt.Track, w int) []string {
	head := sIris.Bold(true)
	lines := []string{cell(" #", 4, head) + cell("Song", w-4, head)}
	playingID := ""
	if t, ok := m.current(); ok {
		playingID = t.ID
	}
	pc, pr := m.songThumb()
	off := m.offset[m.section]
	for i := off; i < len(l) && i < off+m.tableRows(); i++ {
		t := l[i]
		sel := i == m.cursor[m.section]
		bg := lipgloss.NewStyle()
		if sel {
			bg = hl(bg, cOverlay)
			if m.focus == focusMain {
				bg = hl(bg, cSelect)
			}
		}
		lead, leadStyle := fmt.Sprintf("%3d", i+1), bg.Foreground(cMuted)
		title := bg.Foreground(cText)
		if sel {
			lead, title = "▌"+lead[1:], title.Bold(true)
			if m.focus == focusMain {
				leadStyle = bg.Foreground(cAccent).Bold(true)
			}
		}
		if t.ID == playingID && (m.section != secQueue || i == m.playing) {
			lead, leadStyle, title = "  ▶", bg.Foreground(cGold), bg.Foreground(cGold).Bold(true)
			if m.paused {
				lead = "  ⏸"
			}
		}
		pic := emptyCover(pc, pr)
		if txt := m.covers[thumbKey(t.Cover(), pc, pr, false)]; txt != "" {
			pic = strings.Split(txt, "\n")
		}
		textW := w - 5 - pc - 1
		dur := bg.Foreground(cMuted).Render(duration(t.Duration))
		heart := ""
		if m.isLiked(t.ID) {
			heart = bg.Foreground(cLove).Render(" ♥")
		}
		first := title.Render(ansi.Truncate(t.Title, max(textW-lipgloss.Width(dur)-lipgloss.Width(heart)-2, 4), "…")) + heart
		first += bg.Render(strings.Repeat(" ", max(textW-lipgloss.Width(first)-lipgloss.Width(dur), 1))) + dur
		sub := []string{}
		if t.Artist != "" {
			sub = append(sub, bg.Foreground(cIris).Render(t.Artist))
		}
		if t.Album != "" {
			sub = append(sub, bg.Foreground(cMuted).Render(t.Album))
		}
		second := ansi.Truncate(strings.Join(sub, bg.Foreground(cMuted).Render("  ·  ")), textW, "…")
		for k, text := range []string{first, second} {
			num := bg.Render("    ")
			if k == 0 {
				num = leadStyle.Render(lead + " ")
			}
			line := num + pic[min(k, len(pic)-1)] + bg.Render(" ") + text
			lines = append(lines, line+bg.Render(strings.Repeat(" ", max(w-lipgloss.Width(line), 0))))
		}
	}
	return lines
}
