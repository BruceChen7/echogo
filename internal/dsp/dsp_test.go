package dsp

import (
	"bytes"
	"encoding/binary"
	"math"
	"testing"

	"echogo/internal/testaudio"
	"echogo/internal/vad"
)

func sinePCM(seconds int, hz, amplitude float64) []byte {
	n := DefaultRate * seconds
	pcm := make([]byte, n*2)
	for i := range n {
		v := int16(amplitude * math.Sin(2*math.Pi*hz*float64(i)/DefaultRate))
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
	}
	return pcm
}

func rms(pcm []byte) float64 {
	n := len(pcm) / 2
	if n == 0 {
		return 0
	}
	var sum float64
	for i := range n {
		v := float64(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / fullScale
		sum += v * v
	}
	return math.Sqrt(sum / float64(n))
}

func TestHighPassAttenuatesLowFrequency(t *testing.T) {
	hp := NewHighPass(DefaultRate, DefaultHighPassHz)
	inLow := sinePCM(1, 50, 10000)
	outLow := hp.Process(inLow)
	if got, want := rms(outLow[3200:]), rms(inLow[3200:]); got > want*0.5 {
		t.Errorf("50Hz rms %.4f, want much below %.4f", got, want)
	}
	hp2 := NewHighPass(DefaultRate, DefaultHighPassHz)
	inHigh := sinePCM(1, 1000, 10000)
	outHigh := hp2.Process(inHigh)
	if got, want := rms(outHigh[3200:]), rms(inHigh[3200:]); got < want*0.9 {
		t.Errorf("1kHz rms %.4f, want near %.4f", got, want)
	}
}

func TestProcessFileBoostsQuietSpeech(t *testing.T) {
	in := testaudio.QuietSpeechWithRoomNoise(1)
	original := append([]byte(nil), in...)
	rep := ProcessFile(in, DefaultRate, vad.Defaults())
	if !rep.Analysis.Speech {
		t.Fatalf("speech not detected: %+v", rep)
	}
	if len(rep.PCM) != len(in) {
		t.Errorf("len=%d want same-length audio", len(rep.PCM))
	}
	if !bytes.Equal(in, original) {
		t.Errorf("ProcessFile mutated caller input")
	}
	if rms(rep.PCM) <= rms(original) {
		t.Errorf("output rms %.4f did not exceed input %.4f", rms(rep.PCM), rms(original))
	}
}

func TestProcessFileInPlace(t *testing.T) {
	in := testaudio.QuietSpeechWithRoomNoise(1)
	rep := ProcessFileInPlace(in, DefaultRate, vad.Defaults())
	if len(rep.PCM) == 0 || &rep.PCM[0] != &in[0] {
		t.Errorf("ProcessFileInPlace did not reuse input buffer")
	}
}

func TestProcessFileSilence(t *testing.T) {
	in := make([]byte, DefaultRate*2)
	rep := ProcessFile(in, DefaultRate, vad.Defaults())
	if rep.Analysis.Speech {
		t.Errorf("silence detected as speech: %+v", rep.Analysis)
	}
}

func TestProcessFileOddAndEmptyInput(t *testing.T) {
	empty := ProcessFile(nil, DefaultRate, vad.Defaults())
	if len(empty.PCM) != 0 || empty.Analysis.Speech {
		t.Errorf("empty = %+v", empty)
	}
	odd := ProcessFile([]byte{1, 2, 3}, DefaultRate, vad.Defaults())
	if len(odd.PCM) != 2 {
		t.Errorf("odd length pcm = %d", len(odd.PCM))
	}
}

func TestLimiterReleasesGain(t *testing.T) {
	lim := newLimiter(DefaultRate, -1, releaseMS)
	_ = lim.step(40000)
	if lim.g >= 1 {
		t.Fatalf("limiter did not reduce gain: %v", lim.g)
	}
	for range DefaultRate {
		_ = lim.step(0)
	}
	if lim.g < 0.999 {
		t.Errorf("limiter gain did not recover: %v", lim.g)
	}
}

func TestLimiterCeiling(t *testing.T) {
	lim := newLimiter(DefaultRate, -1, 50)
	out := lim.step(40000)
	if math.Abs(out) > lim.ceil+1e-6 {
		t.Errorf("limiter output %.2f exceeds ceiling %.2f", out, lim.ceil)
	}
}
