package vad

import (
	"encoding/binary"
	"math"
	"testing"
)

func syntheticSpeech(seconds int, amplitude float64) []byte {
	n := DefaultRate * seconds
	pcm := make([]byte, n*2)
	for i := range n {
		if i%DefaultRate >= DefaultRate*4/5 {
			continue
		}
		v := int16(amplitude * math.Sin(2*math.Pi*440*float64(i)/DefaultRate))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	return pcm
}

func TestAnalyzeSilenceAndSpeech(t *testing.T) {
	silence := make([]byte, DefaultRate*2)
	if a := Analyze(silence, DefaultRate, Defaults()); a.Speech || len(a.Segments) != 0 {
		t.Errorf("silence analyzed as speech: %+v", a)
	}
	speech := syntheticSpeech(1, 9000)
	a := Analyze(speech, DefaultRate, Defaults())
	if !a.Speech || len(a.Segments) == 0 {
		t.Fatalf("speech not detected: %+v", a)
	}
	if a.Segments[0].Start != 0 {
		t.Errorf("first segment starts at %d, want 0", a.Segments[0].Start)
	}
}

func TestDetectorStreamingSpeaking(t *testing.T) {
	d := NewDetector(DefaultRate, Defaults())
	speech := syntheticSpeech(1, 9000)
	for off := 0; off < len(speech); off += 3200 {
		d.Write(speech[off:min(off+3200, len(speech))])
	}
	if !d.Speaking() || !d.Heard() {
		t.Fatalf("speech not detected while streaming: speaking=%v heard=%v floor=%.1f", d.Speaking(), d.Heard(), d.FloorDB())
	}
	silence := make([]byte, DefaultRate*2)
	for off := 0; off < len(silence); off += 3200 {
		d.Write(silence[off:min(off+3200, len(silence))])
	}
	if d.Speaking() {
		t.Error("detector still speaking after two seconds of silence")
	}
}
