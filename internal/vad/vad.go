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
	stationaryCeilDB    = -50.0
)

type Params struct {
	FrameMS     int
	OnsetDB     float64
	OffsetDB    float64
	MinLevelDB  float64
	OnsetMS     int
	HangoverMS  int
	InitFloorDB float64
}

func Defaults() Params {
	return Params{
		FrameMS:     20,
		OnsetDB:     10,
		OffsetDB:    6,
		MinLevelDB:  -75,
		OnsetMS:     60,
		HangoverMS:  300,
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
	return p
}

type Segment struct{ Start, End int }

type Analysis struct {
	Segments []Segment
	Speech   bool
	FloorDB  float64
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
	a := Analysis{FloorDB: d.floor}
	a.Segments = append(a.Segments, d.segs...)
	if d.speaking() {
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
	if len(s) >= minFlat && p10 <= stationaryCeilDB && p90-p10 <= stationarySpreadDB && p90 <= stationaryCeilDB {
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

type detectorState uint8

const (
	stateSilence detectorState = iota
	stateOnset
	stateSpeech
	stateHangover
)

type Detector struct {
	p         Params
	rate      int
	frame     int
	onsetN    int
	hangN     int
	riseAlpha float64

	state     detectorState
	floor     float64
	pos       int
	rem       []byte
	recent    []float64
	recentPos int
	recentN   int
	onsetRun  int
	runStart  int
	segStart  int
	lastEnd   int
	hangRuns  int
	segs      []Segment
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
		state:     stateSilence,
		floor:     p.InitFloorDB,
		recent:    make([]float64, frames(stationaryMS)),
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

func (d *Detector) transition(to detectorState) { d.state = to }

func (d *Detector) step(e float64) {
	start, end := d.pos, d.pos+d.frame
	d.pos = end
	if len(d.recent) > 0 {
		d.recent[d.recentPos] = e
		d.recentPos = (d.recentPos + 1) % len(d.recent)
		if d.recentN < len(d.recent) {
			d.recentN++
		}
	}
	switch d.state {
	case stateSilence:
		d.handleSilence(e, start, end)
	case stateOnset:
		d.handleOnset(e, start, end)
	case stateSpeech:
		d.handleSpeech(e, end)
	case stateHangover:
		d.handleHangover(e, end)
	default:
		d.transition(stateSilence)
	}
}

func (d *Detector) handleSilence(e float64, start, end int) {
	if d.aboveOnset(e) {
		d.runStart = start
		d.onsetRun = 1
		if d.onsetRun >= d.onsetN {
			d.beginSpeech(end)
		} else {
			d.transition(stateOnset)
		}
		return
	}
	d.trackSilenceFloor(e)
}

func (d *Detector) handleOnset(e float64, _ int, end int) {
	if d.aboveOnset(e) {
		d.onsetRun++
		if d.onsetRun >= d.onsetN {
			d.beginSpeech(end)
		}
		return
	}
	d.onsetRun = 0
	d.trackSilenceFloor(e)
	d.transition(stateSilence)
}

func (d *Detector) handleSpeech(e float64, end int) {
	if winMin, ok := d.stationaryFloor(); ok && winMin > d.floor {
		d.floor = winMin
	}
	if d.aboveOffset(e) {
		d.lastEnd = end
		return
	}
	d.hangRuns = 1
	if d.hangRuns >= d.hangN {
		d.finishSpeech()
		d.trackSpeechFloor(e)
		d.transition(stateSilence)
		return
	}
	d.trackSpeechFloor(e)
	d.transition(stateHangover)
}

func (d *Detector) handleHangover(e float64, end int) {
	if winMin, ok := d.stationaryFloor(); ok && winMin > d.floor {
		d.floor = winMin
	}
	if d.aboveOffset(e) {
		d.lastEnd = end
		d.hangRuns = 0
		d.transition(stateSpeech)
		return
	}
	d.hangRuns++
	if d.hangRuns >= d.hangN {
		d.finishSpeech()
		d.trackSpeechFloor(e)
		d.transition(stateSilence)
		return
	}
	d.trackSpeechFloor(e)
}

func (d *Detector) aboveOnset(e float64) bool {
	return e > d.floor+d.p.OnsetDB && e > d.p.MinLevelDB
}

func (d *Detector) aboveOffset(e float64) bool {
	return e >= d.floor+d.p.OffsetDB && e > d.p.MinLevelDB
}

func (d *Detector) beginSpeech(end int) {
	d.segStart = d.runStart
	d.lastEnd = end
	d.hangRuns = 0
	d.onsetRun = 0
	d.transition(stateSpeech)
}

func (d *Detector) finishSpeech() {
	d.segs = append(d.segs, Segment{d.segStart, d.lastEnd})
	d.onsetRun = 0
	d.hangRuns = 0
}

func (d *Detector) trackSilenceFloor(e float64) {
	switch {
	case e <= digitalSilenceDB:
	case e < d.floor:
		d.floor += (e - d.floor) * fallRate
	default:
		d.floor += (e - d.floor) * d.riseAlpha
	}
}

func (d *Detector) trackSpeechFloor(e float64) {
	if e < d.floor && e > digitalSilenceDB {
		d.floor += (e - d.floor) * fallRate
	}
}

func (d *Detector) speaking() bool {
	return d.state == stateSpeech || d.state == stateHangover
}

func (d *Detector) Speaking() bool { return d.speaking() }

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
