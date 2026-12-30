// Package dsp prepares microphone PCM for speech recognition: a 4th-order
// high-pass filter, conservative speech gain and a peak limiter.
package dsp

import (
	"encoding/binary"
	"math"

	"echogo/internal/vad"
)

const (
	DefaultRate       = 16000
	DefaultHighPassHz = 80
	minDB             = -120.0
	fullScale         = 32768.0
	minGainDB         = 0.5
	speechPercentile  = 0.99
)

type Params struct {
	HighPassHz                      float64
	TargetDB, MaxGainDB             float64
	LoudDB, MaxCutDB                float64
	NoiseCeilDB, CeilingDB, LimitDB float64
	ReleaseMS                       int
}

func Defaults() Params {
	return Params{
		HighPassHz:  DefaultHighPassHz,
		TargetDB:    -23,
		MaxGainDB:   12,
		LoudDB:      -12,
		MaxCutDB:    6,
		NoiseCeilDB: -50,
		CeilingDB:   -1,
		LimitDB:     6,
		ReleaseMS:   50,
	}
}

func (p Params) Resolved() Params {
	d := Defaults()
	pos := func(v *float64, def, hi float64) {
		if !(*v > 0) || *v > hi {
			*v = def
		}
	}
	neg := func(v *float64, def float64) {
		if !(*v < 0) || *v < minDB {
			*v = def
		}
	}
	pos(&p.HighPassHz, d.HighPassHz, 1000)
	neg(&p.TargetDB, d.TargetDB)
	pos(&p.MaxGainDB, d.MaxGainDB, 40)
	neg(&p.LoudDB, d.LoudDB)
	p.LoudDB = max(p.LoudDB, p.TargetDB)
	pos(&p.MaxCutDB, d.MaxCutDB, 40)
	neg(&p.NoiseCeilDB, d.NoiseCeilDB)
	neg(&p.CeilingDB, d.CeilingDB)
	pos(&p.LimitDB, d.LimitDB, 40)
	if p.ReleaseMS <= 0 {
		p.ReleaseMS = d.ReleaseMS
	}
	return p
}

func (p Params) GainFor(speechDB, floorDB, peakDB float64) float64 {
	var g float64
	switch {
	case speechDB <= minDB || math.IsNaN(speechDB):
		return 0
	case speechDB < p.TargetDB:
		g = min(p.TargetDB-speechDB, p.MaxGainDB, p.NoiseCeilDB-floorDB, p.CeilingDB+p.LimitDB-peakDB)
		g = max(g, 0)
	case speechDB > p.LoudDB:
		g = max(p.LoudDB-speechDB, -p.MaxCutDB)
	}
	if math.Abs(g) < minGainDB {
		return 0
	}
	return g
}

type File struct {
	PCM      []byte
	Analysis vad.Analysis
	Filtered vad.Analysis
	SpeechDB float64
	PeakDB   float64
	FloorDB  float64
	GainDB   float64
	Limited  int
	Clipped  int
}

// ProcessFile filters and levels pcm in place and returns the same slice.
func ProcessFile(pcm []byte, rate int, vp vad.Params) File {
	if rate <= 0 {
		rate = DefaultRate
	}
	p := Defaults().Resolved()
	n := len(pcm) / 2 * 2
	src := pcm[:n]
	hp := NewHighPass(rate, p.HighPassHz)
	out := hp.ProcessInPlace(src)

	resolved := vp.Resolved()
	an := vad.Analyze(out, rate, resolved)
	speechDB, peakDB := measureSpeech(out, rate, an, resolved)

	rep := File{
		Analysis: an,
		Filtered: an,
		FloorDB:  an.FloorDB,
		SpeechDB: speechDB,
		PeakDB:   peakDB,
		PCM:      out,
		Clipped:  hp.Clipped,
	}
	gainDB := p.GainFor(speechDB, an.FloorDB, peakDB)
	rep.GainDB = gainDB
	if gainDB != 0 {
		gain := dbToGain(gainDB)
		lim := newLimiter(rate, p.CeilingDB, p.ReleaseMS)
		for i := range n / 2 {
			v := lim.step(sample(out, i) * gain)
			s, _ := toInt16(v)
			putPCM(out, i, s)
		}
		rep.Limited = lim.n
	}
	return rep
}

func sample(pcm []byte, i int) float64 {
	return float64(int16(binary.LittleEndian.Uint16(pcm[i*2:])))
}

func putPCM(pcm []byte, i int, v int16) {
	binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
}

func toInt16(v float64) (int16, bool) {
	v = math.Round(v)
	switch {
	case v > math.MaxInt16:
		return math.MaxInt16, true
	case v < math.MinInt16:
		return math.MinInt16, true
	case v != v:
		return 0, true
	}
	return int16(v), false
}

func dbToGain(db float64) float64 { return math.Pow(10, db/20) }

func powerDB(p float64) float64 {
	if p <= 0 {
		return minDB
	}
	return max(10*math.Log10(p), minDB)
}

func peakDB(pcm []byte) float64 {
	var m float64
	for i := range len(pcm) / 2 {
		m = max(m, math.Abs(sample(pcm, i)))
	}
	if m == 0 {
		return minDB
	}
	return 20 * math.Log10(m/fullScale)
}

func measureSpeech(pcm []byte, rate int, an vad.Analysis, resolved vad.Params) (speechDB, peak float64) {
	frame := max(rate*resolved.FrameMS/1000, 1)
	n := len(pcm) / 2
	const peakBinDB = 0.5
	const peakBins = int(120 / peakBinDB)
	var bins [peakBins]int
	var sum float64
	count := 0
	for _, s := range an.Segments {
		for at := max(s.Start, 0); at+frame <= min(s.End, n); at += frame {
			f := pcm[at*2 : (at+frame)*2]
			e := vad.LevelDB(f)
			if e < an.FloorDB+resolved.OffsetDB || e <= resolved.MinLevelDB {
				continue
			}
			sum += math.Pow(10, e/10)
			bin := int((peakDB(f) - minDB) / peakBinDB)
			bin = max(0, min(bin, peakBins-1))
			bins[bin]++
			count++
		}
	}
	if count == 0 {
		return minDB, minDB
	}
	target := int(math.Floor(float64(count-1) * speechPercentile))
	acc := 0
	for i, c := range bins {
		acc += c
		if acc > target {
			return powerDB(sum / float64(count)), minDB + (float64(i)+0.5)*peakBinDB
		}
	}
	return powerDB(sum / float64(count)), 0
}

type limiter struct {
	ceil, rel, g float64
	n            int
}

func newLimiter(rate int, ceilDB float64, releaseMS int) limiter {
	return limiter{
		ceil: fullScale * dbToGain(ceilDB),
		rel:  math.Exp(-1000 / (float64(releaseMS) * float64(rate))),
		g:    1,
	}
}

func (l *limiter) step(x float64) float64 {
	l.g = 1 - (1-l.g)*l.rel
	if a := math.Abs(x); a*l.g > l.ceil {
		l.g = l.ceil / a
		l.n++
	}
	return x * l.g
}

var butterworthQ = [2]float64{0.5411961001461970, 1.3065629648763766}

type biquad struct {
	b0, b1, b2, a1, a2 float64
	s1, s2             float64
}

func highPassBiquad(rate, hz, q float64) biquad {
	w := 2 * math.Pi * hz / rate
	cw, alpha := math.Cos(w), math.Sin(w)/(2*q)
	a0 := 1 + alpha
	return biquad{
		b0: (1 + cw) / 2 / a0,
		b1: -(1 + cw) / a0,
		b2: (1 + cw) / 2 / a0,
		a1: -2 * cw / a0,
		a2: (1 - alpha) / a0,
	}
}

func (f *biquad) step(x float64) float64 {
	y := f.b0*x + f.s1
	f.s1 = f.b1*x - f.a1*y + f.s2
	f.s2 = f.b2*x - f.a2*y
	return y
}

func (f *biquad) settle(x0 float64) {
	f.s2 = f.b2 * x0
	f.s1 = f.b1*x0 + f.s2
}

const primeSamples = 320

type HighPass struct {
	rate, hz float64
	s        [2]biquad
	primed   bool
	Clipped  int
}

func NewHighPass(rate int, hz float64) *HighPass {
	if rate <= 0 {
		rate = DefaultRate
	}
	if !(hz > 0) {
		hz = DefaultHighPassHz
	}
	hz = min(hz, float64(rate)/5)
	h := &HighPass{rate: float64(rate), hz: hz}
	for i, q := range butterworthQ {
		h.s[i] = highPassBiquad(h.rate, hz, q)
	}
	return h
}

func (h *HighPass) Process(pcm []byte) []byte {
	out := append([]byte(nil), pcm[:len(pcm)/2*2]...)
	return h.ProcessInPlace(out)
}

func (h *HighPass) ProcessInPlace(pcm []byte) []byte {
	n := len(pcm) / 2
	out := pcm[:n*2]
	if n == 0 {
		return out
	}
	if !h.primed {
		h.primed = true
		k := min(n, primeSamples)
		var sum float64
		for i := range k {
			sum += float64(int16(binary.LittleEndian.Uint16(out[i*2:])))
		}
		h.s[0].settle(sum / float64(k))
	}
	for i := range n {
		x := float64(int16(binary.LittleEndian.Uint16(out[i*2:])))
		y := h.s[1].step(h.s[0].step(x))
		v, clipped := toInt16(y)
		if clipped {
			h.Clipped++
		}
		binary.LittleEndian.PutUint16(out[i*2:], uint16(v))
	}
	return out
}
