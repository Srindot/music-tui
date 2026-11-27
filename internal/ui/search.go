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

// resultRow is one line of the results: a section heading, a song or video,
// or an album, artist or playlist.
type resultRow struct {
	header string
	track  *yt.Track
	item   *yt.Item
}

func (r resultRow) selectable() bool { return r.header == "" }

// rowsOf lays results out in sections, the likeliest first.
func rowsOf(r yt.Results) []resultRow {
	var rows []resultRow
	tracks := func(title string, ts []yt.Track) {
		if len(ts) == 0 {
			return
		}
		rows = append(rows, resultRow{header: title})
		for i := range ts {
			rows = append(rows, resultRow{track: &ts[i]})
		}
	}
	items := func(title string, its []yt.Item) {
		if len(its) == 0 {
			return
		}
		rows = append(rows, resultRow{header: title})
		for i := range its {
			rows = append(rows, resultRow{item: &its[i]})
		}
	}
	items("Artists", r.Artists[:min(2, len(r.Artists))])
	tracks("Songs", r.Songs)
	items("Albums", r.Albums)
	tracks("Videos", r.Videos)
	items("Playlists", r.Playlists)
	return rows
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

// activateRow plays the song under the cursor (the other songs and videos
// found follow it) or opens the album, artist or playlist.
func (m Model) activateRow() (tea.Model, tea.Cmd) {
	r, ok := m.row()
	if !ok {
		return m, nil
	}
	if r.item != nil {
		item := *r.item
		m.busy = "opening " + item.Title + "…"
		f := m.opt.Finder
		return m, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 40*time.Second)
			defer cancel()
			tracks, err := f.Open(ctx, item)
			return openedMsg{item: item, tracks: tracks, err: err}
		}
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

// renderResults draws the search page: the box, then the results.
func (m Model) renderResults(w int) []string {
	lines := []string{m.searchBox(w), ""}
	if len(m.rows) == 0 {
		hint := "type a song, an artist, an album… results show as you type"
		if m.asking == promptSearch {
			hint = "↑ ↓ move · enter play / open · tab all, songs, videos, albums, artists, playlists · esc"
		}
		return append(lines, sMuted.Render(" "+hint))
	}
	cols := columns(w)
	gap := "  "
	playingID := ""
	if t, ok := m.current(); ok {
		playingID = t.ID
	}
	off := m.offset[secSearch]
	for i := off; i < len(m.rows) && i < off+m.tableRows()-2; i++ {
		r := m.rows[i]
		if r.header != "" {
			lines = append(lines, lipgloss.NewStyle().Foreground(cIris).Bold(true).Render(" "+r.header))
			continue
		}
		sel := i == m.cursor[secSearch]
		bg, bar := lipgloss.NewStyle(), "  "
		if sel {
			bg = hl(bg, cSelect)
			bar = hl(lipgloss.NewStyle().Foreground(cAccent), cSelect).Render("▌ ")
		}
		titleStyle := bg.Foreground(cText)
		if sel {
			titleStyle = titleStyle.Bold(true)
		}
		g := bg.Render(gap)
		var row string
		if t := r.track; t != nil {
			mark := bg.Foreground(cMuted).Render("  ")
			if t.ID == playingID {
				mark, titleStyle = bg.Foreground(cGold).Render("▶ "), bg.Foreground(cGold).Bold(true)
			}
			row = bar + mark + m.titleCell(*t, cols[1], titleStyle, bg) + g + cell(t.Artist, cols[2], bg.Foreground(cSubtle))
			if cols[3] > 0 {
				row += g + cell(t.Album, cols[3], bg.Foreground(cMuted))
			}
			row += g + cell(duration(t.Duration), cols[4], bg.Foreground(cMuted))
		} else if it := r.item; it != nil {
			icon := map[yt.Kind]string{yt.Albums: "◉ ", yt.Artists: "♪ ", yt.Playlists: "≡ "}[it.Kind]
			row = bar + bg.Foreground(cGold).Render(icon) + cell(it.Title, cols[1], titleStyle) + g +
				cell(it.Subtitle, max(w-cols[1]-8, 1), bg.Foreground(cSubtle))
		}
		lines = append(lines, row+bg.Render(strings.Repeat(" ", max(w-lipgloss.Width(row), 0))))
	}
	return lines
}
