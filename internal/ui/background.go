package ui

import (
	"fmt"
	"math"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

// The background is asciify-engine's "Swell" (asciify.org/backgrounds?bg=swell),
// ported from its shader: a fine dot grid that swells in slow rolling waves,
// three crossing swells with crests rolling diagonally. It's drawn only
// where nothing else is.

// Swell's settings, as the preset sets them.
const (
	swellContrast   = 0.62
	swellBrightness = -0.19
)

// mix blends colour a towards b by f (0: a, 1: b).
func mix(a, b lipgloss.Color, f float64) lipgloss.Color {
	return gradient([]lipgloss.Color{a, b}, f)
}

func smoothstep(e0, e1, x float64) float64 {
	t := min(max((x-e0)/(e1-e0), 0), 1)
	return t * t * (3 - 2*t)
}

// swellPoint is a cell's position in the shader's space: centred, the
// height running -0.5 to 0.5 and the width scaled by the screen's aspect.
func (m Model) swellPoint(x, y int) (px, py float64) {
	w, h := float64(max(m.w, 1)), float64(max(m.h, 1))
	aspect := w / (h * m.opt.CellRatio) // cells are taller than wide
	return ((float64(x)+0.5)/w - 0.5) * aspect, 0.5 - (float64(y)+0.5)/h
}

// swellTone is Swell's tone at a point, 0 to about 0.62 at the crests.
func swellTone(px, py, t float64) float64 {
	const tau = 2 * math.Pi
	s := math.Sin((((px*0.94 + py*0.33) / 0.95) - t/9) * tau)
	c := math.Sin((((px*0.6-py*0.8)/0.58)-t/13)*tau + s*0.9)
	k := math.Sin((((-px*0.29 + py*0.96) / 0.36) + t/17) * tau)
	v := smoothstep(0.3, 0.9, 0.5+0.5*(s*0.5+c*0.35+k*0.15))
	return min(max((v-0.5)*swellContrast+0.5+swellBrightness, 0), 1)
}

// swellDots are the dot sizes, smallest first.
var swellDots = []rune{'·', '•'}

// The background's colours as numbers: it mixes them for every cell.
var (
	bgBase = rgb(cBase)
	// the inks drift slowly across the screen: pine, foam, iris, rose and back
	bgInks   = [][3]int{rgb(cPine), rgb(cFoam), rgb(cIris), rgb(cRose), rgb(cPine)}
	noColour = [3]int{-1}
)

func mixRGB(a, b [3]int, f float64) [3]int {
	f = min(max(f, 0), 1)
	return [3]int{
		a[0] + int(float64(b[0]-a[0])*f+0.5),
		a[1] + int(float64(b[1]-a[1])*f+0.5),
		a[2] + int(float64(b[2]-a[2])*f+0.5),
	}
}

// bgCell is what the background shows at screen cell (x, y): a dot sized by
// the swell's tone and its colour, or ok false for nothing.
func (m Model) bgCell(x, y int) (r rune, c [3]int, ok bool) {
	t := m.now.Sub(m.start).Seconds() + 40 // starts a way in, already composed
	px, py := m.swellPoint(x, y)
	tone := swellTone(px, py, t) * (1 + 0.6*m.energy) // the music lifts the swell a little
	var dot rune
	switch {
	case tone < 0.06:
		return ' ', noColour, false
	case tone < 0.3:
		dot = swellDots[0]
	default: // the crests
		dot = swellDots[1]
	}
	// a Rosé Pine colour that drifts slowly across the screen, kept dim (sunk
	// into the base colour) and a little brighter on the crests
	return dot, mixRGB(bgBase, bgInk(px, py, t), 0.22+min(tone, 1)*0.6), true
}

// bgRun draws the background for w cells from (x, y).
func (m Model) bgRun(x, y, w int) string {
	if w <= 0 {
		return ""
	}
	if !m.opt.Background {
		return strings.Repeat(" ", w)
	}
	var b strings.Builder
	color := noColour
	for i := range w {
		r, c, ok := m.bgCell(x+i, y)
		if !ok {
			r, c = ' ', noColour
		}
		if c != color {
			if color != noColour {
				b.WriteString("\x1b[39m")
			}
			if c != noColour {
				fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%dm", c[0], c[1], c[2])
			}
			color = c
		}
		b.WriteRune(r)
	}
	if color != noColour {
		b.WriteString("\x1b[39m")
	}
	return b.String()
}

// withBackground fills a panel line's empty edges (inner wide, starting at
// screen cell x, y) with the background.
func (m Model) withBackground(line string, x, y, inner int) string {
	lead := len(line) - len(strings.TrimLeft(line, " "))
	body := strings.TrimRight(line[lead:], " ")
	bodyW := lipgloss.Width(body)
	if lead+bodyW > inner {
		return line
	}
	return m.bgRun(x, y, lead) + body + m.bgRun(x+lead+bodyW, y, inner-lead-bodyW)
}

// bgInk is the background's colour at a point: Rosé Pine's hues in broad,
// slow bands.
func bgInk(px, py, t float64) [3]int {
	pos := math.Mod(px*0.35+py*0.25+t/45, 1)
	if pos < 0 {
		pos++
	}
	scaled := pos * float64(len(bgInks)-1)
	i := min(int(scaled), len(bgInks)-2)
	return mixRGB(bgInks[i], bgInks[i+1], scaled-float64(i))
}
