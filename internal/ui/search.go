package ui

import (
	"context"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/Srindot/music-tui/internal/yt"
)

// Search works as you type: results show while you're still typing, ↑ ↓
// move through them, enter plays a song or opens an album, artist or
// playlist. "all" searches every kind at once, in sections; tab narrows it.

var searchKinds = []string{"all", "songs", "videos", "albums", "artists", "playlists"}

// searchKindOf is the yt.Kind of searchKinds[i] (i > 0).
var searchKindOf = []yt.Kind{0, yt.Songs, yt.Videos, yt.Albums, yt.Artists, yt.Playlists}

// searchDelay is the pause in typing after which a search runs.
var searchDelay = 250 * time.Millisecond

// resultRow is one entry of the results: a section heading, a song or video,
// or an album, artist or playlist. top marks the best match, drawn larger.
type resultRow struct {
	header string
	track  *yt.Track
	item   *yt.Item
	top    bool
}

func (r resultRow) selectable() bool { return r.header == "" }

// rowsOf lays results out in sections, the likeliest first: the best match,
// then songs (official and popular ones lead), then the rest.
func rowsOf(r yt.Results) []resultRow {
	var rows []resultRow
	section := func(title string, n int, add func()) {
		if n == 0 {
			return
		}
		rows = append(rows, resultRow{header: title})
		add()
	}
	topTrack, topItem := "", ""
	if r.Top != nil {
		switch {
		case r.Top.Track != nil:
			topTrack = r.Top.Track.ID
		case r.Top.Item != nil:
			topItem = r.Top.Item.BrowseID
		}
		section("Top result", 1, func() { rows = append(rows, resultRow{track: r.Top.Track, item: r.Top.Item, top: true}) })
	}
	tracks := func(ts []yt.Track) {
		for i := range ts {
			if ts[i].ID != topTrack {
				rows = append(rows, resultRow{track: &ts[i]})
			}
		}
	}
	items := func(its []yt.Item) {
		for i := range its {
			if its[i].BrowseID != topItem {
				rows = append(rows, resultRow{item: &its[i]})
			}
		}
	}
	section("Songs", len(r.Songs), func() { tracks(r.Songs) })
	section("Artists", len(r.Artists), func() { items(r.Artists[:min(3, len(r.Artists))]) })
	section("Albums", len(r.Albums), func() { items(r.Albums) })
	section("Videos", len(r.Videos), func() { tracks(r.Videos) })
	section("Playlists", len(r.Playlists), func() { items(r.Playlists) })
	// a section that held only the top result has nothing under its heading
	out := rows[:0]
	for i, row := range rows {
		if row.header != "" && (i+1 == len(rows) || rows[i+1].header != "") {
			continue
		}
		out = append(out, row)
	}
	return out
}

func (m Model) row() (resultRow, bool) {
	if c := m.cursor[secSearch]; c < len(m.rows) {
		return m.rows[c], true
	}
	return resultRow{}, false
}

// rowTracks are the songs and videos among the results, in order.
func (m Model) rowTracks() []yt.Track {
	var out []yt.Track
	for _, r := range m.rows {
		if r.track != nil {
			out = append(out, *r.track)
		}
	}
	return out
}

// moveRow moves the results cursor by, over headings.
func (m *Model) moveRow(by int) {
	if len(m.rows) == 0 {
		return
	}
	c := min(max(m.cursor[secSearch]+by, 0), len(m.rows)-1)
	step := 1
	if by < 0 {
		step = -1
	}
	for c >= 0 && c < len(m.rows) && !m.rows[c].selectable() {
		c += step
	}
	if c < 0 || c >= len(m.rows) { // ran off an end: the nearest row the other way
		c = min(max(c, 0), len(m.rows)-1)
		for c >= 0 && c < len(m.rows) && !m.rows[c].selectable() {
			c -= step
		}
	}
	m.cursor[secSearch] = min(max(c, 0), len(m.rows)-1)
	m.fixScroll()
}

// openSearch shows the search page with the box ready to type in.
func (m Model) openSearch() (tea.Model, tea.Cmd) {
	m.section, m.focus, m.lyrics, m.help, m.pick = secSearch, focusMain, false, false, nil
	m.opened = nil
	return m, m.ask(promptSearch, m.query)
}

func (m Model) handleSearchKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.closePrompt()
		return m, nil
	case "backspace":
		if m.prompt.Value() == "" { // nothing to delete: back to the sidebar, like h
			m.closePrompt()
			m.focus = focusLibrary
			return m, nil
		}
	case "tab", "shift+tab":
		step := 1
		if msg.String() == "shift+tab" {
			step = len(searchKinds) - 1
		}
		m.kind = (m.kind + step) % len(searchKinds)
		return m, m.searchNow()
	case "down", "ctrl+n", "ctrl+j":
		m.moveRow(1)
		m.picked = true
		return m, nil
	case "up", "ctrl+p", "ctrl+k":
		m.moveRow(-1)
		m.picked = true
		return m, nil
	case "enter":
		m.closePrompt()
		if strings.TrimSpace(m.prompt.Value()) != m.query || len(m.rows) == 0 {
			return m, m.searchNow() // not searched yet: do it now
		}
		if m.picked { // chosen with the arrows while typing
			return m.activateRow()
		}
		// into the results, to choose with j k; the first songs get ready
		tracks := m.rowTracks()
		return m, m.prefetch(tracks[:min(2, len(tracks))]...)
	}
	before := m.prompt.Value()
	var cmd tea.Cmd
	m.prompt, cmd = m.prompt.Update(msg)
	if m.prompt.Value() != before {
		m.searchSeq++
		seq := m.searchSeq
		cmd = tea.Batch(cmd, tea.Tick(searchDelay, func(time.Time) tea.Msg { return searchTick{seq: seq} }))
	}
	return m, cmd
}

// searchNow searches for what's in the box, without waiting.
func (m *Model) searchNow() tea.Cmd {
	m.searchSeq++
	return m.runSearch(strings.TrimSpace(m.prompt.Value()))
}

func (m *Model) runSearch(q string) tea.Cmd {
	if q == "" {
		return nil
	}
	m.busy = "searching…"
	f, n, kind, seq := m.opt.Finder, m.opt.Results, m.kind, m.searchSeq
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if kind == 0 {
			r, err := f.FindAll(ctx, q)
			return searchMsg{seq: seq, query: q, rows: rowsOf(r), err: err}
		}
		k := searchKindOf[kind]
		tracks, items, err := f.Find(ctx, q, k, n)
		if k == yt.Songs || k == yt.Videos {
			tracks = yt.Rank(tracks, nil, q, "")
		}
		title := strings.ToUpper(searchKinds[kind][:1]) + searchKinds[kind][1:]
		var r yt.Results
		switch k {
		case yt.Songs:
			r.Songs = tracks
		case yt.Videos:
			r.Videos = tracks
		case yt.Albums:
			r.Albums = items
		case yt.Artists:
			r.Artists = items
		case yt.Playlists:
			r.Playlists = items
		}
		rows := rowsOf(r)
		if k == yt.Artists { // rowsOf keeps two artists for "all"
			rows = append([]resultRow{{header: title}}, itemRows(items)...)
		}
		return searchMsg{seq: seq, query: q, rows: rows, err: err}
	}
}

func itemRows(items []yt.Item) []resultRow {
	rows := make([]resultRow, len(items))
	for i := range items {
		rows[i] = resultRow{item: &items[i]}
	}
	return rows
}

func (m Model) gotResults(msg searchMsg) (tea.Model, tea.Cmd) {
	if msg.seq != m.searchSeq {
		return m, nil // an older search, overtaken by typing
	}
	m.busy = ""
	if msg.err != nil {
		m.setError(msg.err.Error())
		return m, nil
	}
	m.rows, m.query, m.opened, m.picked = msg.rows, msg.query, nil, false
	m.cursor[secSearch], m.offset[secSearch] = 0, 0
	m.moveRow(1) // the first result, past its heading
	m.moveRow(-1)
	if len(msg.rows) == 0 {
		m.setNotice("nothing found for " + msg.query)
	}
	if m.asking == promptSearch {
		return m, nil // still typing: the results will change; nothing to look up yet
	}
	tracks := m.rowTracks()
	return m, m.prefetch(tracks[:min(2, len(tracks))]...)
}

// openItem lists the songs of an album, artist or playlist.
func (m *Model) openItem(item yt.Item) tea.Cmd {
	m.busy = "opening " + item.Title + "…"
	f := m.opt.Finder
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
		defer cancel()
		tracks, err := f.Open(ctx, item)
		return openedMsg{item: item, tracks: tracks, err: err}
	}
}

// activateRow plays the song under the cursor (the other songs and videos
// found follow it) or opens the album, artist or playlist.
func (m Model) activateRow() (tea.Model, tea.Cmd) {
	r, ok := m.row()
	if !ok {
		return m, nil
	}
	if r.item != nil {
		return m, m.openItem(*r.item)
	}
	if r.track == nil {
		return m, nil
	}
	m.queue = m.rowTracks()
	for i, t := range m.queue {
		if t.ID == r.track.ID {
			return m.play(i)
		}
	}
	return m, nil
}

// ---------- drawing ----------

// searchBox is the search page's first line: the box and the kinds.
func (m Model) searchBox(w int) string {
	icon := lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render(" ⌕ ")
	text := m.prompt.View()
	if m.asking != promptSearch {
		text = sSubtle.Render(m.query)
		if m.query == "" {
			text = sMuted.Render("press / to search")
		}
	}
	var tabs []string
	for i, k := range searchKinds {
		if i == m.kind {
			tabs = append(tabs, hl(lipgloss.NewStyle().Foreground(cAccent).Bold(true).Underline(!solid), cAccent).Render(" "+k+" "))
		} else {
			tabs = append(tabs, sMuted.Render(" "+k+" "))
		}
	}
	right := strings.Join(tabs, "")
	left := ansi.Truncate(icon+text, max(w-lipgloss.Width(right)-1, 10), "…")
	if lipgloss.Width(left)+lipgloss.Width(right)+1 > w {
		return left
	}
	return left + strings.Repeat(" ", w-lipgloss.Width(left)-lipgloss.Width(right)) + right
}

// ---------- results: two lines each, a picture beside them ----------

// rowH is the height of rows[i] in lines: a heading (with a blank line above
// it, except the first), the top result, or a song or collection.
func (m Model) rowH(i int) int {
	switch r := m.rows[i]; {
	case r.header != "" && i > 0:
		return 2
	case r.header != "":
		return 1
	case r.top:
		return 3
	}
	return 2
}

// resultsBudget is the lines the results have under the search box.
func (m Model) resultsBudget() int { return max(m.pageH()-4, 2) }

// visibleRows is the range of rows on screen.
func (m Model) visibleRows() (from, to int) {
	from = min(m.offset[secSearch], len(m.rows))
	used := 0
	for to = from; to < len(m.rows); to++ {
		if used += m.rowH(to); used > m.resultsBudget() {
			break
		}
	}
	return from, to
}

// fixSearchScroll keeps the results cursor on screen.
func (m *Model) fixSearchScroll() {
	if len(m.rows) == 0 {
		m.offset[secSearch] = 0
		return
	}
	c := min(m.cursor[secSearch], len(m.rows)-1)
	off := min(m.offset[secSearch], len(m.rows)-1)
	if c < off {
		off = c
		if off > 0 && m.rows[off-1].header != "" {
			off-- // show the heading above it
		}
	}
	for off < c {
		h := 0
		for i := off; i <= c; i++ {
			h += m.rowH(i)
		}
		if h <= m.resultsBudget() {
			break
		}
		off++
	}
	m.offset[secSearch] = off
}

// kindTag names what a result is.
func kindTag(r resultRow) string {
	switch {
	case r.item != nil:
		return map[yt.Kind]string{yt.Albums: "album", yt.Artists: "artist", yt.Playlists: "playlist"}[r.item.Kind]
	case r.track != nil && r.track.Official:
		return "official"
	}
	return ""
}

// thumbOf is the picture for a result row and its size: artists are round.
func (m Model) thumbOf(r resultRow) (url string, cols, rows int, round bool) {
	rows = 2
	if r.top {
		rows = 3
	}
	cols = int(float64(rows)*m.opt.CellRatio + 0.5)
	switch {
	case r.item != nil:
		return r.item.Thumb, cols, rows, r.item.Kind == yt.Artists
	case r.track != nil:
		return r.track.Cover(), cols, rows, false
	}
	return "", 0, 0, false
}

// apart puts right at the end of a line w wide, after left.
func apart(left, right string, w int) string {
	gap := w - lipgloss.Width(left) - lipgloss.Width(right)
	if gap < 1 {
		return ansi.Truncate(left, max(w-lipgloss.Width(right)-1, 1), "…") + " " + right
	}
	return left + strings.Repeat(" ", gap) + right
}

// resultLines draws one result: its lines, a picture on the left.
func (m Model) resultLines(i, w int, playingID string) []string {
	r := m.rows[i]
	if r.header != "" {
		head := lipgloss.NewStyle().Foreground(cIris).Bold(true).Render(" " + strings.ToUpper(r.header))
		rule := lipgloss.NewStyle().Foreground(cHigh).Render(" " + strings.Repeat("─", max(w-lipgloss.Width(head)-2, 0)))
		if i > 0 {
			return []string{"", head + rule}
		}
		return []string{head + rule}
	}
	sel := i == m.cursor[secSearch]
	bar := "  "
	if sel {
		bar = hl(lipgloss.NewStyle().Foreground(cAccent), cSelect).Render("▌ ")
	}
	// the picture
	var pic []string
	url, cols, rows, round := m.thumbOf(r)
	if m.opt.Thumb != nil && cols > 0 {
		if t := m.covers[thumbKey(url, cols, rows, round)]; t != "" {
			pic = strings.Split(t, "\n")
		} else {
			pic = emptyCover(cols, rows)
		}
	}
	textW := w - lipgloss.Width(bar)
	if len(pic) > 0 {
		textW -= cols + 1
	}
	title, sub, extra := "", "", ""
	titleStyle, tag := lipgloss.NewStyle().Foreground(cText), kindTag(r)
	switch {
	case r.track != nil:
		t := *r.track
		title = t.Title
		parts := []string{}
		if t.Artist != "" {
			parts = append(parts, sIris.Render(t.Artist))
		}
		if t.Album != "" {
			parts = append(parts, sMuted.Render(t.Album))
		}
		sub = strings.Join(parts, sMuted.Render("  ·  "))
		extra = duration(t.Duration)
		if t.ID == playingID {
			titleStyle = lipgloss.NewStyle().Foreground(cGold)
			title = "▶ " + title
		}
		title += m.heart(t)
	case r.item != nil:
		title, sub = r.item.Title, sSubtle.Render(r.item.Subtitle)
	}
	if sel || r.top {
		titleStyle = titleStyle.Bold(true)
	}
	if r.top {
		titleStyle = titleStyle.Foreground(cRose)
	}
	right := sMuted.Render(extra)
	if tag != "" {
		color := cFoam
		if tag == "official" {
			tag = "✓ official"
		}
		right = lipgloss.NewStyle().Foreground(color).Render(tag) + sMuted.Render("  "+extra)
		if extra == "" {
			right = lipgloss.NewStyle().Foreground(color).Render(tag)
		}
	}
	first := apart(titleStyle.Render(ansi.Truncate(title, max(textW-lipgloss.Width(right)-2, 4), "…")), right, textW)
	second := ansi.Truncate(sub, textW, "…")
	text := []string{first, second}
	if r.top {
		hint := "enter plays it, with the songs below after it"
		if r.item != nil {
			hint = map[yt.Kind]string{yt.Artists: "enter opens their songs", yt.Albums: "enter opens the album",
				yt.Playlists: "enter opens the playlist"}[r.item.Kind]
		}
		text = append(text, sMuted.Render(hint))
	}
	n := 2
	if r.top {
		n = 3
	}
	lines := make([]string, n)
	for l := range n {
		line := bar // the bar runs the whole height of the row
		if len(pic) > 0 {
			line += pic[min(l, len(pic)-1)] + " "
		}
		if l < len(text) {
			line += text[l]
		}
		lines[l] = line
	}
	return lines
}

// renderResults draws the search page: the box, then the results.
func (m Model) renderResults(w int) []string {
	lines := []string{m.searchBox(w), ""}
	if m.section == secHome {
		lines[0] = lipgloss.NewStyle().Foreground(cGold).Bold(true).Render(" ✦ ") + sSubtle.Render("picked for you from your listening · H for new ones")
		if len(m.rows) == 0 {
			hint := "finding recommendations…"
			if m.opt.Account == nil {
				hint = "log in to see them: run  music-tui login"
			}
			return append(lines, sMuted.Render(" "+hint))
		}
	}
	if len(m.rows) == 0 {
		hint := "press / to type a song, an artist, an album… results show as you type"
		if m.asking == promptSearch {
			hint = "↑ ↓ move · enter play / open · tab all, songs, videos, albums, artists, playlists · esc"
		}
		return append(lines, sMuted.Render(" "+hint))
	}
	playingID := ""
	if t, ok := m.current(); ok {
		playingID = t.ID
	}
	from, to := m.visibleRows()
	for i := from; i < to; i++ {
		lines = append(lines, m.resultLines(i, w, playingID)...)
	}
	return lines
}
