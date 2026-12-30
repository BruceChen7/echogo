package dsp

import (
	"encoding/binary"
	"math"
	"testing"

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

func quietSpeechWithRoomNoise(seconds int) []byte {
	n := DefaultRate * seconds
	pcm := make([]byte, n*2)
	for i := range n {
		var v float64
		phase := i % (DefaultRate / 2)
		if phase < DefaultRate/10 || phase >= DefaultRate/5 && phase < DefaultRate*3/10 {
			v = 1500 * math.Sin(2*math.Pi*440*float64(i)/DefaultRate)
		}
		v += 20 * math.Sin(2*math.Pi*137*float64(i)/DefaultRate)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(v)))
	}
	return pcm
}

func TestProcessFileBoostsQuietSpeech(t *testing.T) {
	in := quietSpeechWithRoomNoise(1)
	inRMS := rms(in)
	rep := ProcessFile(in, DefaultRate, vad.Defaults())
	if !rep.Analysis.Speech {
		t.Fatalf("speech not detected: %+v", rep)
	}
	if rep.GainDB <= 0 || len(rep.PCM) != len(in) {
		t.Errorf("gain=%.1f len=%d want boosted same-length audio", rep.GainDB, len(rep.PCM))
	}
	if rms(rep.PCM) <= inRMS {
		t.Errorf("output rms %.4f did not exceed input %.4f", rms(rep.PCM), inRMS)
	}
}

func TestProcessFileInPlace(t *testing.T) {
	in := quietSpeechWithRoomNoise(1)
	rep := ProcessFile(in, DefaultRate, vad.Defaults())
	if len(rep.PCM) == 0 || &rep.PCM[0] != &in[0] {
		t.Errorf("ProcessFile allocated instead of processing in place")
	}
}

func TestProcessFileSilence(t *testing.T) {
	in := make([]byte, DefaultRate*2)
	rep := ProcessFile(in, DefaultRate, vad.Defaults())
	if rep.Analysis.Speech {
		t.Errorf("silence detected as speech: %+v", rep.Analysis)
	}
	if rep.GainDB != 0 {
		t.Errorf("silence gain = %.1f", rep.GainDB)
	}
}

func TestLimiterCeiling(t *testing.T) {
	lim := newLimiter(DefaultRate, -1, 50)
	out := lim.step(40000)
	if math.Abs(out) > lim.ceil+1e-6 {
		t.Errorf("limiter output %.2f exceeds ceiling %.2f", out, lim.ceil)
	}
}
