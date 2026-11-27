// Package termimg renders images in the terminal, either with kitty's
// graphics protocol (Unicode placeholders, so images are ordinary text cells
// that a TUI can lay out and scroll) or with coloured half-block characters.
package termimg

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	_ "image/gif" // register decoders
	_ "image/jpeg"
	"image/png"
	"io"
	"math"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/image/draw"
	"golang.org/x/sys/unix"
)

// Mode selects how images are drawn.
type Mode int

const (
	ModeOff    Mode = iota // no images, text placeholders only
	ModeBlocks             // half-block characters (any true-colour terminal)
	ModeKitty              // kitty graphics protocol with Unicode placeholders
)

func (m Mode) String() string {
	switch m {
	case ModeKitty:
		return "kitty"
	case ModeBlocks:
		return "blocks"
	}
	return "off"
}

// Detect picks a mode from a config value ("auto", "kitty", "blocks", "off")
// and the environment.
func Detect(setting string) Mode {
	switch strings.ToLower(strings.TrimSpace(setting)) {
	case "off", "none", "false":
		return ModeOff
	case "blocks", "halfblocks":
		return ModeBlocks
	case "kitty":
		return ModeKitty
	}
	// Unicode placeholders need direct kitty-protocol support; tmux would
	// need passthrough, so fall back to blocks there.
	if os.Getenv("TMUX") == "" {
		term := os.Getenv("TERM")
		if os.Getenv("KITTY_WINDOW_ID") != "" || term == "xterm-kitty" ||
			os.Getenv("TERM_PROGRAM") == "ghostty" || term == "xterm-ghostty" {
			return ModeKitty
		}
	}
	return ModeBlocks
}

// CellSize returns the terminal cell size in pixels, falling back to a
// typical 1:2 cell when the terminal doesn't report pixel sizes.
func CellSize() (w, h int) {
	ws, err := unix.IoctlGetWinsize(int(os.Stdout.Fd()), unix.TIOCGWINSZ)
	if err == nil && ws.Col > 0 && ws.Row > 0 && ws.Xpixel > 0 && ws.Ypixel > 0 {
		return int(ws.Xpixel) / int(ws.Col), int(ws.Ypixel) / int(ws.Row)
	}
	return 8, 16
}

// FitCells returns the number of columns and rows that show an image of
// imgW×imgH pixels as large as possible within maxCols×maxRows cells, keeping
// its aspect ratio for the given cell size.
func FitCells(imgW, imgH, maxCols, maxRows, cellW, cellH int) (cols, rows int) {
	if imgW <= 0 || imgH <= 0 {
		imgW, imgH = 4, 3
	}
	if cellW <= 0 || cellH <= 0 {
		cellW, cellH = 8, 16
	}
	scale := math.Min(float64(maxCols*cellW)/float64(imgW), float64(maxRows*cellH)/float64(imgH))
	cols = int(math.Round(float64(imgW) * scale / float64(cellW)))
	rows = int(math.Round(float64(imgH) * scale / float64(cellH)))
	return clamp(cols, 1, maxCols), clamp(rows, 1, maxRows)
}

func clamp(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// Decode decodes JPEG, PNG or GIF data.
func Decode(data []byte) (image.Image, error) {
	img, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("decode image: %w", err)
	}
	return img, nil
}

// Scale resizes img to exactly w×h pixels.
func Scale(img image.Image, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	draw.CatmullRom.Scale(dst, dst.Bounds(), img, img.Bounds(), draw.Src, nil)
	return dst
}

// ---------- kitty ----------

// Kitty transmits images and builds placeholder text. Images are written to
// out (the terminal); each escape sequence goes out in a single Write so it
// can't interleave with the TUI's own output on the same *os.File.
type Kitty struct {
	out    io.Writer
	dir    string // temp dir holding PNGs until kitty reads (and deletes) them
	nextID atomic.Uint32

	mu  sync.Mutex
	ids []uint32
}

// NewKitty returns a kitty renderer writing to out. Images are handed to
// kitty as temporary files, so this only works when kitty runs on the same
// machine (not over SSH).
func NewKitty(out io.Writer) (*Kitty, error) {
	// kitty only deletes temp files in a temp dir whose path contains
	// "tty-graphics-protocol".
	dir, err := os.MkdirTemp("", "music-tui-tty-graphics-protocol-")
	if err != nil {
		return nil, fmt.Errorf("create image dir: %w", err)
	}
	k := &Kitty{out: out, dir: dir}
	// Image IDs share one namespace per kitty window; start at a random
	// point so two running instances are unlikely to collide.
	k.nextID.Store(uint32(rand.Intn(1<<22)) + 1<<16)
	return k, nil
}

// Show transmits img, sized to cols×rows cells, and returns the placeholder
// text (rows lines joined by "\n", each exactly cols cells wide).
func (k *Kitty) Show(img image.Image, cols, rows int) (string, error) {
	id := k.nextID.Add(1) & 0xFFFFFF
	path := filepath.Join(k.dir, fmt.Sprintf("%d.png", id))
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("write image: %w", err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return "", fmt.Errorf("encode image: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("write image: %w", err)
	}
	// a=T transmit+place, t=t temp file (kitty deletes it after reading),
	// f=100 PNG, U=1 virtual placement for Unicode placeholders, q=2 quiet.
	seq := fmt.Sprintf("\x1b_Ga=T,t=t,f=100,U=1,q=2,i=%d,c=%d,r=%d;%s\x1b\\", id, cols, rows,
		base64.StdEncoding.EncodeToString([]byte(path)))
	if _, err := io.WriteString(k.out, seq); err != nil {
		return "", fmt.Errorf("send image: %w", err)
	}
	k.mu.Lock()
	k.ids = append(k.ids, id)
	k.mu.Unlock()
	return Placeholder(id, cols, rows), nil
}

// Close deletes all images this renderer transmitted and its temp dir.
func (k *Kitty) Close() {
	defer os.RemoveAll(k.dir)
	k.mu.Lock()
	defer k.mu.Unlock()
	var b strings.Builder
	for _, id := range k.ids {
		fmt.Fprintf(&b, "\x1b_Ga=d,d=I,i=%d,q=2\x1b\\", id)
	}
	if b.Len() > 0 {
		_, _ = io.WriteString(k.out, b.String())
	}
	k.ids = nil
}

// Placeholder returns the Unicode placeholder text for image id: the image ID
// is the 24-bit foreground colour, each row starts with its row and column-0
// diacritics and later cells inherit (column+1) from the cell on their left.
func Placeholder(id uint32, cols, rows int) string {
	fg := fmt.Sprintf("\x1b[38;2;%d;%d;%dm", (id>>16)&0xFF, (id>>8)&0xFF, id&0xFF)
	var b strings.Builder
	for r := 0; r < rows; r++ {
		if r > 0 {
			b.WriteByte('\n')
		}
		b.WriteString(fg)
		b.WriteRune(0x10EEEE)
		b.WriteRune(diacritics[r%len(diacritics)])
		b.WriteRune(diacritics[0])
		for c := 1; c < cols; c++ {
			b.WriteRune(0x10EEEE)
		}
		b.WriteString("\x1b[39m")
	}
	return b.String()
}

// ---------- half blocks ----------

// Blocks renders img into cols×rows cells using "▀" with the top pixel as
// foreground and the bottom pixel as background. Fully transparent pixels
// keep the terminal background.
func Blocks(img image.Image, cols, rows int) string {
	px := Scale(img, cols, rows*2)
	var b strings.Builder
	for r := 0; r < rows; r++ {
		if r > 0 {
			b.WriteByte('\n')
		}
		for c := 0; c < cols; c++ {
			top, bot := px.NRGBAAt(c, 2*r), px.NRGBAAt(c, 2*r+1)
			switch {
			case top.A < 128 && bot.A < 128:
				b.WriteString("\x1b[0m ")
			case bot.A < 128:
				fmt.Fprintf(&b, "\x1b[0;38;2;%d;%d;%dm▀", top.R, top.G, top.B)
			case top.A < 128:
				fmt.Fprintf(&b, "\x1b[0;38;2;%d;%d;%dm▄", bot.R, bot.G, bot.B)
			default:
				fmt.Fprintf(&b, "\x1b[38;2;%d;%d;%d;48;2;%d;%d;%dm▀", top.R, top.G, top.B, bot.R, bot.G, bot.B)
			}
		}
		b.WriteString("\x1b[0m")
	}
	return b.String()
}
