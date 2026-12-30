package omni

import (
	"encoding/binary"
	"time"
)

const (
	chunkSeconds    = 60
	chunkSearchSec  = 5
	chunkWindowMS   = 100
	minChunkSeconds = 1
)

func splitChunks(pcm []byte) [][]byte {
	total := len(pcm) / 2
	minSamples := SampleRate * minChunkSeconds
	chunkSlice := func(from, to int) []byte {
		b := pcm[from*2 : to*2]
		if to-from < minSamples {
			b = append(append([]byte(nil), b...), make([]byte, (minSamples-(to-from))*2)...)
		}
		return b
	}
	maxSamples := SampleRate * chunkSeconds
	if total <= maxSamples {
		return [][]byte{chunkSlice(0, total)}
	}
	search := SampleRate * chunkSearchSec
	window := max(SampleRate*chunkWindowMS/1000, 1)
	var out [][]byte
	for start := 0; start < total; {
		end := min(start+maxSamples, total)
		if end >= total || total-start <= maxSamples+search {
			out = append(out, chunkSlice(start, total))
			break
		}
		from := max(start, end-search)
		to := min(total-search, end+search)
		cut := end
		if to-from > window {
			cut = quietestCut(pcm, from, to, window)
		}
		cut = max(cut, start+SampleRate)
		out = append(out, chunkSlice(start, min(cut, total)))
		start = cut
	}
	return out
}

func quietestCut(pcm []byte, from, to, window int) int {
	window = max(min(window, to-from), 1)
	sample := func(i int) float64 {
		return float64(int16(binary.LittleEndian.Uint16(pcm[i*2:]))) / 32768
	}
	var sum float64
	for i := from; i < from+window; i++ {
		sum += sample(i) * sample(i)
	}
	best, bestOffset := sum, 0
	for off := 1; off <= to-from-window; off++ {
		leaving, entering := sample(from+off-1), sample(from+off+window-1)
		sum += entering*entering - leaving*leaving
		if sum < best {
			best, bestOffset = sum, off
		}
	}
	return from + bestOffset + window/2
}

func finalTimeoutFor(pcm []byte) time.Duration {
	return 60*time.Second + time.Duration(len(pcm)/2)*time.Second/SampleRate
}
