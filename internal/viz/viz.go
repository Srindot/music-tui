// Package viz turns a program's sound into cava-style bars: it records
// that program's audio stream with parec and splits it into frequencies.
package viz

import (
	"encoding/binary"
	"io"
	"math"
	"math/cmplx"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	rate   = 44100
	window = 2048 // samples per analysis (~46 ms)
	minHz  = 40
	maxHz  = 12000
)

// Visualizer listens to one program's sound (mpv's), not the whole system's.
type Visualizer struct {
	pid  func() int // the program's process id
	stop chan struct{}

	mu      sync.Mutex
	samples [window]float64 // ring buffer of the latest samples
	pos     int
	rec     *exec.Cmd // parec recording the program's stream
	stream  string    // its sink input

	bars []float64 // smoothed heights, 0–1
	sens float64   // automatic gain
}

// Start follows the sound of the process pid returns; nil without parec.
func Start(pid func() int) *Visualizer {
	if _, err := exec.LookPath("parec"); err != nil {
		return nil
	}
	if _, err := exec.LookPath("pactl"); err != nil {
		return nil
	}
	v := &Visualizer{pid: pid, stop: make(chan struct{}), sens: 1}
	go v.follow()
	return v
}

// follow records the program's stream, switching when it opens a new one
// (it does between songs, sometimes).
func (v *Visualizer) follow() {
	tick := time.NewTicker(1500 * time.Millisecond)
	defer tick.Stop()
	for {
		v.retarget(streamOf(v.pid()))
		select {
		case <-v.stop:
			v.retarget("")
			return
		case <-tick.C:
		}
	}
}

func (v *Visualizer) retarget(stream string) {
	v.mu.Lock()
	if stream == v.stream && (stream == "" || v.rec != nil) {
		v.mu.Unlock()
		return
	}
	old := v.rec
	v.rec, v.stream = nil, stream
	v.samples = [window]float64{}
	v.mu.Unlock()

	// starting and stopping processes happens outside the lock, so drawing
	// the bars never waits for it
	if old != nil {
		_ = old.Process.Kill()
		_ = old.Wait()
	}
	if stream == "" {
		return
	}
	cmd := exec.Command("parec", "--monitor-stream="+stream, "--format=s16le",
		"--rate=44100", "--channels=1", "--raw", "--latency-msec=20")
	out, err := cmd.StdoutPipe()
	if err != nil || cmd.Start() != nil {
		return
	}
	v.mu.Lock()
	v.rec = cmd
	v.mu.Unlock()
	go v.read(out)
}

var sinkInput = regexp.MustCompile(`^Sink Input #(\d+)`)
var processID = regexp.MustCompile(`application\.process\.id = "(\d+)"`)

// streamOf finds the sink input playing pid's sound, or "".
func streamOf(pid int) string {
	if pid <= 0 {
		return ""
	}
	out, err := exec.Command("pactl", "list", "sink-inputs").Output()
	if err != nil {
		return ""
	}
	return findStream(string(out), pid)
}

func findStream(pactl string, pid int) string {
	current := ""
	for _, line := range strings.Split(pactl, "\n") {
		if m := sinkInput.FindStringSubmatch(line); m != nil {
			current = m[1]
		} else if m := processID.FindStringSubmatch(line); m != nil && m[1] == strconv.Itoa(pid) {
			return current
		}
	}
	return ""
}

func (v *Visualizer) read(r io.Reader) {
	buf := make([]byte, 1024)
	for {
		n, err := io.ReadFull(r, buf)
		if err != nil || n != len(buf) {
			return
		}
		v.mu.Lock()
		for i := 0; i+1 < n; i += 2 {
			v.samples[v.pos] = float64(int16(binary.LittleEndian.Uint16(buf[i:]))) / 32768
			v.pos = (v.pos + 1) % window
		}
		v.mu.Unlock()
	}
}

// Bars returns n bar heights between 0 and 1, low notes first. Call it
// once per frame: it also makes the bars fall smoothly.
func (v *Visualizer) Bars(n int) []float64 {
	if v == nil || n <= 0 {
		return make([]float64, max(n, 0))
	}
	v.mu.Lock()
	x := make([]complex128, window)
	for i := range window {
		s := v.samples[(v.pos+i)%window]
		hann := 0.5 - 0.5*math.Cos(2*math.Pi*float64(i)/float64(window-1))
		x[i] = complex(s*hann, 0)
	}
	if len(v.bars) != n {
		v.bars = make([]float64, n)
	}
	v.mu.Unlock()

	fft(x)
	raw := bands(x, n)
	peak := 0.0
	for i := range raw {
		raw[i] *= v.sens
		peak = max(peak, raw[i])
	}
	// automatic gain, as cava does: loud songs don't max out, quiet ones still move
	switch {
	case peak > 1:
		v.sens *= 0.96
	case peak > 0.001 && peak < 0.7:
		v.sens = min(v.sens*1.01, 400)
	}
	for i, r := range raw {
		r = min(r, 1)
		if r >= v.bars[i] {
			v.bars[i] = r // rise at once
		} else {
			v.bars[i] = max(r, v.bars[i]*0.88-0.008) // fall with gravity
		}
	}
	return append([]float64(nil), v.bars...)
}

// bands groups the spectrum into n bars spaced like hearing (logarithmic).
func bands(x []complex128, n int) []float64 {
	out := make([]float64, n)
	binHz := float64(rate) / float64(len(x))
	for b := range n {
		lo := minHz * math.Pow(maxHz/minHz, float64(b)/float64(n))
		hi := minHz * math.Pow(maxHz/minHz, float64(b+1)/float64(n))
		from, to := int(lo/binHz), max(int(hi/binHz), int(lo/binHz)+1)
		sum := 0.0
		for k := from; k < to && k < len(x)/2; k++ {
			sum += cmplx.Abs(x[k])
		}
		// music is quieter the higher it goes; lift the highs to even it out
		out[b] = sum / float64(to-from) * math.Sqrt(lo/minHz) / 40
	}
	return out
}

// fft transforms x in place (len(x) must be a power of two).
func fft(x []complex128) {
	n := len(x)
	for i, j := 1, 0; i < n; i++ { // bit-reversal order
		bit := n >> 1
		for ; j&bit != 0; bit >>= 1 {
			j ^= bit
		}
		j ^= bit
		if i < j {
			x[i], x[j] = x[j], x[i]
		}
	}
	for size := 2; size <= n; size <<= 1 {
		w := cmplx.Exp(complex(0, -2*math.Pi/float64(size)))
		for start := 0; start < n; start += size {
			wk := complex(1, 0)
			for k := range size / 2 {
				a, b := x[start+k], x[start+k+size/2]*wk
				x[start+k], x[start+k+size/2] = a+b, a-b
				wk *= w
			}
		}
	}
}

// Close stops recording.
func (v *Visualizer) Close() {
	if v != nil {
		close(v.stop)
		v.retarget("")
	}
}
