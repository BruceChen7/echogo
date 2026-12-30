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

	targetDB    = -23
	maxGainDB   = 12
	loudDB      = -12
	maxCutDB    = 6
	noiseCeilDB = -50
	ceilingDB   = -1
	limitDB     = 6
	releaseMS   = 50
)

type File struct {
	PCM      []byte
	Analysis vad.Analysis
}

func ProcessFile(pcm []byte, rate int, vp vad.Params) File {
	n := len(pcm) / 2 * 2
	buf := append([]byte(nil), pcm[:n]...)
	return ProcessFileInPlace(buf, rate, vp)
}

func ProcessFileInPlace(pcm []byte, rate int, vp vad.Params) File {
	if rate <= 0 {
		rate = DefaultRate
	}
	n := len(pcm) / 2 * 2
	out := pcm[:n]
	hp := NewHighPass(rate, DefaultHighPassHz)
	out = hp.processInPlace(out)

	resolved := vp.Resolved()
	an := vad.Analyze(out, rate, resolved)
	speechDB, peakDB := measureSpeech(out, rate, an, resolved)

	rep := File{Analysis: an, PCM: out}
	gainDB := speechGainDB(speechDB, an.FloorDB, peakDB)
	if gainDB != 0 {
		gain := dbToGain(gainDB)
		lim := newLimiter(rate, ceilingDB, releaseMS)
		for i := range n / 2 {
			putPCM(out, i, toInt16(lim.step(sample(out, i)*gain)))
		}
	}
	return rep
}

func speechGainDB(speechDB, floorDB, peakDB float64) float64 {
	var g float64
	switch {
	case speechDB <= minDB || math.IsNaN(speechDB):
		return 0
	case speechDB < targetDB:
		g = min(targetDB-speechDB, maxGainDB, noiseCeilDB-floorDB, ceilingDB+limitDB-peakDB)
		g = max(g, 0)
	case speechDB > loudDB:
		g = max(loudDB-speechDB, -maxCutDB)
	}
	if math.Abs(g) < minGainDB {
		return 0
	}
	return g
}

func sample(pcm []byte, i int) float64 {
	return float64(int16(binary.LittleEndian.Uint16(pcm[i*2:])))
}

func putPCM(pcm []byte, i int, v int16) {
	binary.LittleEndian.PutUint16(pcm[i*2:], uint16(v))
}

func toInt16(v float64) int16 {
	v = math.Round(v)
	switch {
	case v > math.MaxInt16:
		return math.MaxInt16
	case v < math.MinInt16:
		return math.MinInt16
	case v != v:
		return 0
	}
	return int16(v)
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
	return h.processInPlace(out)
}

func (h *HighPass) processInPlace(pcm []byte) []byte {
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
		binary.LittleEndian.PutUint16(out[i*2:], uint16(toInt16(y)))
	}
	return out
}
