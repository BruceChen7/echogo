// Package vad is a conservative energy voice activity detector for PCM16 mono
// audio, adapted from Voxt's pure-DSP detector.
package vad

import (
	"math"
	"slices"
)

const DefaultRate = 16000

const (
	minDB               = -120.0
	digitalSilenceDB    = -96.0
	riseTauMS           = 750.0
	fallRate            = 0.5
	floorPercentile     = 0.10
	stationaryOfflineMS = 500
	stationaryMS        = 2500
	stationarySpreadDB  = 4.0
	stationaryCeilDB    = -24.0
)

type Params struct {
	FrameMS     int
	OnsetDB     float64
	OffsetDB    float64
	MinLevelDB  float64
	OnsetMS     int
	HangoverMS  int
	LeadMS      int
	TailMS      int
	LongGapMS   int
	GapKeepMS   int
	MinSavingMS int
	PreRollMS   int
	MaxHoldMS   int
	InitFloorDB float64
}

func Defaults() Params {
	return Params{
		FrameMS:     20,
		OnsetDB:     10,
		OffsetDB:    6,
		MinLevelDB:  -60,
		OnsetMS:     60,
		HangoverMS:  300,
		LeadMS:      300,
		TailMS:      300,
		LongGapMS:   1000,
		GapKeepMS:   400,
		MinSavingMS: 500,
		PreRollMS:   300,
		MaxHoldMS:   5000,
		InitFloorDB: -50,
	}
}

func (p Params) Resolved() Params {
	d := Defaults()
	pos := func(v *int, def int) {
		if *v <= 0 {
			*v = def
		}
	}
	posF := func(v *float64, def float64) {
		if !(*v > 0) {
			*v = def
		}
	}
	negF := func(v *float64, def float64) {
		if !(*v < 0) {
			*v = def
		}
		*v = max(*v, minDB)
	}
	pos(&p.FrameMS, d.FrameMS)
	p.FrameMS = min(max(p.FrameMS, 5), 100)
	posF(&p.OnsetDB, d.OnsetDB)
	posF(&p.OffsetDB, d.OffsetDB)
	p.OnsetDB = min(p.OnsetDB, 60)
	p.OffsetDB = min(p.OffsetDB, p.OnsetDB)
	negF(&p.MinLevelDB, d.MinLevelDB)
	negF(&p.InitFloorDB, d.InitFloorDB)
	pos(&p.OnsetMS, d.OnsetMS)
	pos(&p.HangoverMS, d.HangoverMS)
	pos(&p.LeadMS, d.LeadMS)
	pos(&p.TailMS, d.TailMS)
	pos(&p.LongGapMS, d.LongGapMS)
	pos(&p.GapKeepMS, d.GapKeepMS)
	p.GapKeepMS = min(p.GapKeepMS, p.LongGapMS)
	pos(&p.MinSavingMS, d.MinSavingMS)
	pos(&p.PreRollMS, d.PreRollMS)
	pos(&p.MaxHoldMS, d.MaxHoldMS)
	return p
}

type Segment struct{ Start, End int }

type Analysis struct {
	Segments []Segment
	Speech   bool
	FloorDB  float64
	PeakDB   float64
	Samples  int
}

func Analyze(pcm []byte, rate int, p Params) Analysis {
	d := NewDetector(rate, p)
	n := len(pcm) / 2
	levels := make([]float64, 0, n/d.frame)
	for off := 0; off+d.frame*2 <= len(pcm); off += d.frame * 2 {
		levels = append(levels, frameDB(pcm[off:off+d.frame*2]))
	}
	minFlat := max((stationaryOfflineMS+d.p.FrameMS/2)/d.p.FrameMS, 1)
	d.floor = initialFloor(levels, d.p.InitFloorDB, minFlat)
	for _, e := range levels {
		d.step(e)
	}
	a := Analysis{FloorDB: d.floor, PeakDB: d.peak, Samples: n}
	a.Segments = append(a.Segments, d.segs...)
	if d.speaking {
		a.Segments = append(a.Segments, Segment{d.segStart, n})
	}
	a.Speech = len(a.Segments) > 0
	return a
}

func initialFloor(levels []float64, init float64, minFlat int) float64 {
	var s []float64
	for _, e := range levels {
		if e > digitalSilenceDB {
			s = append(s, e)
		}
	}
	if len(s) == 0 {
		return init
	}
	slices.Sort(s)
	p10 := s[int(float64(len(s)-1)*floorPercentile)]
	p90 := s[int(float64(len(s)-1)*0.90)]
	if len(s) >= minFlat && p90-p10 <= stationarySpreadDB && p90 <= stationaryCeilDB {
		return p10
	}
	return min(p10, init)
}

func frameDB(b []byte) float64 {
	n := len(b) / 2
	if n == 0 {
		return minDB
	}
	var sum int64
	for i := 0; i+1 < len(b); i += 2 {
		v := int64(int16(uint16(b[i]) | uint16(b[i+1])<<8))
		sum += v * v
	}
	if sum == 0 {
		return minDB
	}
	ms := float64(sum) / float64(n) / (32768.0 * 32768.0)
	return max(10*math.Log10(ms), minDB)
}

type Detector struct {
	p         Params
	rate      int
	frame     int
	onsetN    int
	hangN     int
	riseAlpha float64

	floor     float64
	peak      float64
	pos       int
	rem       []byte
	recent    []float64
	recentPos int
	recentN   int
	speaking  bool
	run       int
	runStart  int
	segStart  int
	lastEnd   int
	hang      int
	segs      []Segment
	first     int
}

func NewDetector(rate int, p Params) *Detector {
	if rate <= 0 {
		rate = DefaultRate
	}
	p = p.Resolved()
	frame := max(rate*p.FrameMS/1000, 1)
	frames := func(ms int) int { return max((ms+p.FrameMS/2)/p.FrameMS, 1) }
	return &Detector{
		p:         p,
		rate:      rate,
		frame:     frame,
		onsetN:    frames(p.OnsetMS),
		hangN:     frames(p.HangoverMS),
		riseAlpha: 1 - math.Exp(-float64(p.FrameMS)/riseTauMS),
		floor:     p.InitFloorDB,
		peak:      minDB,
		recent:    make([]float64, frames(stationaryMS)),
		first:     -1,
	}
}

func (d *Detector) Write(pcm []byte) {
	fb := d.frame * 2
	if len(d.rem) > 0 {
		k := min(fb-len(d.rem), len(pcm))
		d.rem = append(d.rem, pcm[:k]...)
		pcm = pcm[k:]
		if len(d.rem) < fb {
			return
		}
		d.step(frameDB(d.rem))
		d.rem = d.rem[:0]
	}
	for len(pcm) >= fb {
		d.step(frameDB(pcm[:fb]))
		pcm = pcm[fb:]
	}
	d.rem = append(d.rem, pcm...)
}

func (d *Detector) step(e float64) {
	start, end := d.pos, d.pos+d.frame
	d.pos = end
	d.peak = max(d.peak, e)
	if len(d.recent) > 0 {
		d.recent[d.recentPos] = e
		d.recentPos = (d.recentPos + 1) % len(d.recent)
		if d.recentN < len(d.recent) {
			d.recentN++
		}
	}
	if d.speaking {
		if winMin, ok := d.stationaryFloor(); ok && winMin > d.floor {
			d.floor = winMin
		}
		if e >= d.floor+d.p.OffsetDB && e > d.p.MinLevelDB {
			d.lastEnd, d.hang = end, 0
		} else if d.hang++; d.hang >= d.hangN {
			d.segs = append(d.segs, Segment{d.segStart, d.lastEnd})
			d.speaking, d.run = false, 0
		}
		if e < d.floor && e > digitalSilenceDB {
			d.floor += (e - d.floor) * fallRate
		}
		return
	}
	if e > d.floor+d.p.OnsetDB && e > d.p.MinLevelDB {
		if d.run == 0 {
			d.runStart = start
		}
		if d.run++; d.run >= d.onsetN {
			d.speaking = true
			d.segStart, d.lastEnd, d.hang = d.runStart, end, 0
			if d.first < 0 {
				d.first = d.runStart
			}
		}
		return
	}
	d.run = 0
	switch {
	case e <= digitalSilenceDB:
	case e < d.floor:
		d.floor += (e - d.floor) * fallRate
	default:
		d.floor += (e - d.floor) * d.riseAlpha
	}
}

func (d *Detector) Speaking() bool { return d.speaking }
func (d *Detector) Heard() bool    { return d.first >= 0 }

func (d *Detector) Segments() []Segment {
	s := slices.Clone(d.segs)
	if d.speaking {
		s = append(s, Segment{d.segStart, d.pos})
	}
	return s
}

func (d *Detector) FloorDB() float64 { return d.floor }

func (d *Detector) stationaryFloor() (float64, bool) {
	if len(d.recent) == 0 || d.recentN < len(d.recent) {
		return 0, false
	}
	lo, hi := d.recent[0], d.recent[0]
	for _, v := range d.recent[1:] {
		if v < lo {
			lo = v
		}
		if v > hi {
			hi = v
		}
	}
	if lo <= digitalSilenceDB || hi > stationaryCeilDB || hi-lo > stationarySpreadDB {
		return 0, false
	}
	return lo, true
}

func LevelDB(pcm []byte) float64 { return frameDB(pcm) }

func Merge(a, b Analysis) Analysis {
	m := Analysis{FloorDB: a.FloorDB, PeakDB: max(a.PeakDB, b.PeakDB), Samples: max(a.Samples, b.Samples)}
	all := append(slices.Clone(a.Segments), b.Segments...)
	slices.SortFunc(all, func(x, y Segment) int { return x.Start - y.Start })
	for _, s := range all {
		if s.End <= s.Start {
			continue
		}
		if n := len(m.Segments); n > 0 && s.Start <= m.Segments[n-1].End {
			m.Segments[n-1].End = max(m.Segments[n-1].End, s.End)
			continue
		}
		m.Segments = append(m.Segments, s)
	}
	m.Speech = len(m.Segments) > 0
	return m
}
