package testaudio

import (
	"encoding/binary"
	"math"
)

const SampleRate = 16000

func SpeechPCM(seconds int, amplitude float64) []byte {
	n := SampleRate * seconds
	pcm := make([]byte, n*2)
	for i := range n {
		if i%SampleRate >= SampleRate*4/5 {
			continue
		}
		v := amplitude * math.Sin(2*math.Pi*440*float64(i)/SampleRate)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(v)))
	}
	return pcm
}

func QuietSpeechWithRoomNoise(seconds int) []byte {
	n := SampleRate * seconds
	pcm := make([]byte, n*2)
	for i := range n {
		var v float64
		phase := i % (SampleRate / 2)
		if phase < SampleRate/10 || phase >= SampleRate/5 && phase < SampleRate*3/10 {
			v = 1500 * math.Sin(2*math.Pi*440*float64(i)/SampleRate)
		}
		v += 20 * math.Sin(2*math.Pi*137*float64(i)/SampleRate)
		binary.LittleEndian.PutUint16(pcm[i*2:], uint16(int16(v)))
	}
	return pcm
}
