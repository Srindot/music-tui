package ui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// The playlist picker (s on a song, S on a list): type to narrow your
// playlists, ↑ ↓ to choose, enter to add. Typing a name that doesn't exist
// and pressing enter makes that playlist with the song in it.

// choices are the playlists the picker offers, as indexes into m.pls, after
// the "new playlist" line.
func (m Model) choices() []int {
	var out []int
	f := strings.ToLower(strings.TrimSpace(m.pick.filter))
	for i, p := range m.pls {
		if f == "" || strings.Contains(strings.ToLower(p.Name), f) {
			out = append(out, i)
		}
	}
	return out
}

// lastPick puts the cursor on the playlist used last, if there is one.
// pickStart is where the picker's cursor starts: the playlist whose
// suggestions are shown (the song most likely belongs there), else the last used.
func (m Model) pickStart() int {
	if m.suggesting() {
		return m.playlist() + 1
	}
	return m.lastPick()
}

func (m Model) lastPick() int {
	for i, p := range m.pls {
		if p.Name == m.lastPl {
			return i + 1
		}
	}
	if len(m.pls) > 0 {
		return 1
	}
	return 0
}

func (m Model) handlePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	p := m.pick
	choices := m.choices()
	switch key := msg.String(); key {
	case "esc", "ctrl+c":
		m.pick = nil
		return m, nil
	case "down", "ctrl+n", "ctrl+j", "tab":
		p.cursor = min(p.cursor+1, len(choices))
		return m, nil
	case "up", "ctrl+p", "ctrl+k", "shift+tab":
		p.cursor = max(p.cursor-1, 0)
		return m, nil
	case "enter":
		m.pick = nil
		name := strings.TrimSpace(p.filter)
		if p.cursor == 0 {
			if name == "" {
				m.adding = p.tracks
				return m, m.ask(promptNewPlaylist, "")
			}
			for i, pl := range m.pls { // a playlist by that name already: add to it
				if strings.EqualFold(pl.Name, name) {
					m.lastPl = pl.Name
					return m, m.addToPlaylist(i, p.tracks)
				}
			}
			m.lastPl = name
			return m, m.newPlaylist(name, p.tracks)
		}
		i := choices[p.cursor-1]
		m.lastPl = m.pls[i].Name
		return m, m.addToPlaylist(i, p.tracks)
	case "backspace":
		if r := []rune(p.filter); len(r) > 0 {
			p.filter = string(r[:len(r)-1])
		}
	default:
		switch msg.Type {
		case tea.KeySpace:
			p.filter += " "
		case tea.KeyRunes:
			p.filter += string(msg.Runes)
		}
	}
	// typing: the best match, or "new playlist" when nothing matches
	p.cursor = 0
	if c := m.choices(); len(c) > 0 && strings.TrimSpace(p.filter) != "" {
		p.cursor = 1
	}
	return m, nil
}

func (m Model) renderPicker(w int) []string {
	p := m.pick
	what := "this song"
	if len(p.tracks) > 1 {
		what = fmt.Sprintf("these %d songs", len(p.tracks))
	}
	box := lipgloss.NewStyle().Foreground(cAccent).Bold(true).Render(" ⌕ ") + sText.Render(p.filter) +
		lipgloss.NewStyle().Foreground(cAccent).Render("▏")
	if p.filter == "" {
		box += sMuted.Render("type to find a playlist, or a new name")
	}
	lines := []string{sSubtle.Render(" add " + what + " to:"), box, ""}
	row := func(i int, text string, style lipgloss.Style) string {
		bar := "  "
		if i == p.cursor {
			style = hl(style, cSelect).Bold(true)
			bar = hl(lipgloss.NewStyle().Foreground(cAccent), cSelect).Render("▌ ")
		}
		return bar + style.Render(text+strings.Repeat(" ", max(w-2-lipgloss.Width(text), 0)))
	}
	newLine := "+ New playlist"
	if name := strings.TrimSpace(p.filter); name != "" {
		newLine = fmt.Sprintf("+ New playlist %q", name)
	}
	lines = append(lines, row(0, newLine, sFoam))
	for n, i := range m.choices() {
		pl := m.pls[i]
		mark := ""
		if len(p.tracks) == 1 && pl.Has(p.tracks[0].ID) {
			mark = "  ✓ already in it"
		}
		lines = append(lines, row(n+1, fmt.Sprintf("%s  %s%s", plIcon(pl.Remote), pl.Name, mark), sText))
	}
	return append(lines, "", sMuted.Render(" ↑ ↓ choose · enter add · esc cancel"))
}
