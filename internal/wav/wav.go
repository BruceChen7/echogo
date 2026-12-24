package wav

import (
	"encoding/binary"
	"os"
)

const (
	Rate     = 16000
	Channels = 1
)

type Writer struct {
	f      *os.File
	frames int64
	closed bool
}

func Create(path string) (*Writer, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	w := &Writer{f: f}
	if err := w.writeHeader(0); err != nil {
		f.Close()
		return nil, err
	}
	return w, nil
}

func (w *Writer) writeHeader(dataBytes uint32) error {
	var h [44]byte
	copy(h[0:4], "RIFF")
	binary.LittleEndian.PutUint32(h[4:8], 36+dataBytes)
	copy(h[8:12], "WAVE")
	copy(h[12:16], "fmt ")
	binary.LittleEndian.PutUint32(h[16:20], 16)
	binary.LittleEndian.PutUint16(h[20:22], 1)
	binary.LittleEndian.PutUint16(h[22:24], Channels)
	binary.LittleEndian.PutUint32(h[24:28], Rate)
	binary.LittleEndian.PutUint32(h[28:32], Rate*Channels*2)
	binary.LittleEndian.PutUint16(h[32:34], Channels*2)
	binary.LittleEndian.PutUint16(h[34:36], 16)
	copy(h[36:40], "data")
	binary.LittleEndian.PutUint32(h[40:44], dataBytes)
	_, err := w.f.WriteAt(h[:], 0)
	return err
}

func (w *Writer) WritePCM(pcm []byte) error {
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	if _, err := w.f.Write(pcm); err != nil {
		return err
	}
	w.frames += int64(len(pcm) / 2)
	return nil
}

func (w *Writer) Duration() int64 {
	return w.frames * 1000 / Rate
}

func (w *Writer) Close() error {
	if w.closed {
		return nil
	}
	w.closed = true
	dataBytes := uint32(w.frames * 2)
	if err := w.writeHeader(dataBytes); err != nil {
		w.f.Close()
		return err
	}
	if err := w.f.Sync(); err != nil {
		w.f.Close()
		return err
	}
	return w.f.Close()
}
