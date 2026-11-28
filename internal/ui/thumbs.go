package ui

import (
	"context"
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
)

// Pictures beside the search results: each visible result's cover (an
// artist's face, round) is fetched once, at the size it's drawn.

func thumbKey(url string, cols, rows int, round bool) string {
	return fmt.Sprintf("thumb:%s@%dx%d:%t", url, cols, rows, round)
}

// searchVisible reports whether the results list is on screen.
func (m Model) searchVisible() bool {
	return m.section == secSearch && m.opened == nil && !m.help && m.pick == nil && !m.lyrics
}

// tableVisible reports whether a song table is on screen.
func (m Model) tableVisible() bool {
	return !m.searchVisible() && m.section != secNow && m.section != secStats && !m.help && m.pick == nil && !m.lyrics
}

// songThumb is the size of a song's cover in a table.
func (m Model) songThumb() (cols, rows int) {
	return int(2*m.opt.CellRatio + 0.5), 2
}

// ensureThumbs fetches the pictures of the results on screen, and of the
// few after them, so scrolling finds them ready.
func (m *Model) ensureThumbs() tea.Cmd {
	if m.opt.Thumb == nil {
		return nil
	}
	if m.tableVisible() {
		return m.ensureTableThumbs()
	}
	if !m.searchVisible() {
		return nil
	}
	from, to := m.visibleRows()
	to = min(to+3, len(m.rows))
	var cmds []tea.Cmd
	for _, r := range m.rows[from:to] {
		url, cols, rows, round := m.thumbOf(r)
		key := thumbKey(url, cols, rows, round)
		if _, ok := m.covers[key]; ok || url == "" || cols <= 0 {
			continue
		}
		m.covers[key] = "" // being fetched
		thumb := m.opt.Thumb
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			text, err := thumb(ctx, url, cols, rows, round)
			if err != nil {
				return nil
			}
			return coverMsg{id: key, text: text}
		})
	}
	return tea.Batch(cmds...)
}

// ensureTableThumbs fetches the covers of the songs shown in a table, and the few after.
func (m *Model) ensureTableThumbs() tea.Cmd {
	l := m.list()
	cols, rows := m.songThumb()
	off := m.offset[m.section]
	var cmds []tea.Cmd
	for i := off; i < len(l) && i < off+m.tableRows()+3; i++ {
		url := l[i].Cover()
		key := thumbKey(url, cols, rows, false)
		if _, ok := m.covers[key]; ok || url == "" {
			continue
		}
		m.covers[key] = "" // being fetched
		thumb := m.opt.Thumb
		cmds = append(cmds, func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			text, err := thumb(ctx, url, cols, rows, false)
			if err != nil {
				return nil
			}
			return coverMsg{id: key, text: text}
		})
	}
	return tea.Batch(cmds...)
}
