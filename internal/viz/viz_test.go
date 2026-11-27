package viz

import (
	"math"
	"testing"
)

// A pure tone lights up the bar for its pitch, and the bars fall after it stops.
func TestToneLightsItsBar(t *testing.T) {
	v := &Visualizer{sens: 1}
	for i := range window {
		v.samples[i] = 0.5 * math.Sin(2*math.Pi*440*float64(i)/rate)
	}
	var bars []float64
	for range 60 { // let the gain settle
		bars = v.Bars(32)
	}
	loudest := 0
	for i, b := range bars {
		if b > bars[loudest] {
			loudest = i
		}
	}
	// 440 Hz on a 40 Hz–12 kHz log scale of 32 bars
	want := int(32 * math.Log(440.0/minHz) / math.Log(maxHz/minHz))
	if loudest < want-1 || loudest > want+1 {
		t.Fatalf("loudest bar %d, want about %d: %v", loudest, want, bars)
	}
	if bars[loudest] < 0.5 || bars[0] > 0.2 {
		t.Fatalf("tone not standing out: %v", bars)
	}

	v.samples = [window]float64{}
	before := v.bars[loudest]
	after := v.Bars(32)[loudest]
	if after >= before || after == 0 {
		t.Fatalf("after silence the bar went %v -> %v; want a smooth fall", before, after)
	}
}

func TestNilVisualizer(t *testing.T) {
	var v *Visualizer
	if len(v.Bars(5)) != 5 {
		t.Fatal("a missing visualizer should give flat bars")
	}
	v.Close()
}

func TestFindStream(t *testing.T) {
	out := `Sink Input #124
	Driver: protocol-native.c
	Properties:
		application.name = "mpv Media Player"
		application.process.id = "81315"
Sink Input #126
	Properties:
		application.name = "Vivaldi"
		application.process.id = "49248"
`
	if got := findStream(out, 49248); got != "126" {
		t.Errorf("browser: %q", got)
	}
	if got := findStream(out, 81315); got != "124" {
		t.Errorf("mpv: %q", got)
	}
	if got := findStream(out, 1); got != "" {
		t.Errorf("not playing: %q", got)
	}
}
