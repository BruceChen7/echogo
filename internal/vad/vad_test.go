package vad

import (
	"encoding/binary"
	"math"
	"testing"

	"echogo/internal/testaudio"
)

func TestAnalyzeSilenceAndSpeech(t *testing.T) {
	silence := make([]byte, DefaultRate*2)
	if a := Analyze(silence, DefaultRate, Defaults()); a.Speech || len(a.Segments) != 0 {
		t.Errorf("silence analyzed as speech: %+v", a)
	}
	speech := testaudio.SpeechPCM(1, 9000)
	a := Analyze(speech, DefaultRate, Defaults())
	if !a.Speech || len(a.Segments) == 0 {
		t.Fatalf("speech not detected: %+v", a)
	}
	if a.Segments[0].Start != 0 {
		t.Errorf("first segment starts at %d, want 0", a.Segments[0].Start)
	}
}

func TestAnalyzeQuietAndSteadySpeech(t *testing.T) {
	quiet := quietSpeechWithNoise(2)
	if a := Analyze(quiet, DefaultRate, Defaults()); !a.Speech {
		t.Errorf("quiet speech below -60 dBFS was skipped: %+v", a)
	}
	n := DefaultRate * 2
	steady := make([]byte, n*2)
	for i := range n {
		v := int16(1500 * math.Sin(2*math.Pi*440*float64(i)/DefaultRate))
		binary.LittleEndian.PutUint16(steady[i*2:], uint16(v))
	}
	if a := Analyze(steady, DefaultRate, Defaults()); !a.Speech {
		t.Errorf("steady speech was classified as stationary noise: %+v", a)
	}
}

func quietSpeechWithNoise(seconds int) []byte {
	n := DefaultRate * seconds
	pcm := make([]byte, n*2)
	for i := range n {
		v := 8 * math.Sin(2*math.Pi*137*float64(i)/DefaultRate)
		if i%DefaultRate < DefaultRate*4/5 {
			v += 40 * math.Sin(2*math.Pi*440*float64(i)/DefaultRate)
		}
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(v)))
	}
	return pcm
}

func TestDetectorStreamingSpeaking(t *testing.T) {
	d := NewDetector(DefaultRate, Defaults())
	speech := testaudio.SpeechPCM(1, 9000)
	for off := 0; off < len(speech); off += 3200 {
		d.Write(speech[off:min(off+3200, len(speech))])
	}
	if !d.Speaking() {
		t.Fatal("speech not detected while streaming")
	}
	silence := make([]byte, DefaultRate*2)
	for off := 0; off < len(silence); off += 3200 {
		d.Write(silence[off:min(off+3200, len(silence))])
	}
	if d.Speaking() {
		t.Error("detector still speaking after two seconds of silence")
	}
}
