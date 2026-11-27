package ui

import "github.com/charmbracelet/lipgloss"

// Rosé Pine, the dark main variant (https://rosepinetheme.com).
var (
	cSurface = lipgloss.Color("#1f1d2e")
	cHighHi  = lipgloss.Color("#524f67")
	cText    = lipgloss.Color("#e0def4")
	cSubtle  = lipgloss.Color("#908caa")
	cMuted   = lipgloss.Color("#6e6a86")
	cOverlay = lipgloss.Color("#26233a")
	cHigh    = lipgloss.Color("#403d52")
	cBase    = lipgloss.Color("#191724")
	cLove    = lipgloss.Color("#eb6f92")
	cGold    = lipgloss.Color("#f6c177")
	cRose    = lipgloss.Color("#ebbcba")
	cPine    = lipgloss.Color("#31748f")
	cFoam    = lipgloss.Color("#9ccfd8")
	cIris    = lipgloss.Color("#c4a7e7")

	sText   = lipgloss.NewStyle().Foreground(cText)
	sSubtle = lipgloss.NewStyle().Foreground(cSubtle)
	sMuted  = lipgloss.NewStyle().Foreground(cMuted)
	sAccent = lipgloss.NewStyle().Foreground(cRose)
	sGold   = lipgloss.NewStyle().Foreground(cGold)
	sFoam   = lipgloss.NewStyle().Foreground(cFoam)
	sIris   = lipgloss.NewStyle().Foreground(cIris)
	sErr    = lipgloss.NewStyle().Foreground(cLove)
	sTitle  = lipgloss.NewStyle().Foreground(cText).Bold(true)
)

// solid is set by --solid: only then does anything get a background colour.
// Otherwise highlights are drawn with colour, bold and bars alone, so the
// terminal's own (see-through) background shows everywhere.
var solid bool

// hl gives s the background c in solid mode and leaves it clear otherwise.
func hl(s lipgloss.Style, c lipgloss.Color) lipgloss.Style {
	if solid {
		return s.Background(c)
	}
	return s
}

// The strong accent marks what has focus: the active panel, the selected
// row, the search box.
var (
	cAccent = cLove
	cSelect = lipgloss.Color("#472a3c") // love sunk into the base, behind a selected row
)
