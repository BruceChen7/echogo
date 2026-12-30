package wav

import (
	"bufio"
	"encoding/binary"
	"errors"
	"os"
	"sync"
)

const (
	Rate     = 16000
	Channels = 1
)

type Writer struct {
	mu     sync.Mutex
	f      *os.File
	buf    *bufio.Writer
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
	if _, err := f.Seek(44, 0); err != nil {
		f.Close()
		return nil, err
	}
	w.buf = bufio.NewWriterSize(f, 64<<10)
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
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return errors.New("wav: writer closed")
	}
	if len(pcm)%2 != 0 {
		pcm = pcm[:len(pcm)-1]
	}
	if _, err := w.buf.Write(pcm); err != nil {
		return err
	}
	w.frames += int64(len(pcm) / 2)
	return nil
}

func (w *Writer) Duration() int64 {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.frames * 1000 / Rate
}

func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return nil
	}
	w.closed = true
	if err := w.buf.Flush(); err != nil {
		w.f.Close()
		return err
	}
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

func ReadPCM(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, errors.New("wav: 不是有效的 WAV 文件")
	}
	var (
		fmtOK, dataOK bool
		format        uint16
		channels      uint16
		bits          uint16
		pcm           []byte
	)
	for pos := 12; pos+8 <= len(data); {
		id := string(data[pos : pos+4])
		size := int(binary.LittleEndian.Uint32(data[pos+4 : pos+8]))
		body := pos + 8
		end := body + size
		if size < 0 || end > len(data) {
			end = len(data)
		}
		switch id {
		case "fmt ":
			if end-body >= 16 {
				format = binary.LittleEndian.Uint16(data[body : body+2])
				channels = binary.LittleEndian.Uint16(data[body+2 : body+4])
				bits = binary.LittleEndian.Uint16(data[body+14 : body+16])
				fmtOK = true
			}
		case "data":
			pcm = data[body:end]
			dataOK = true
		}
		if size < 0 {
			break
		}
		pos = end
		if size%2 == 1 && pos < len(data) {
			pos++
		}
	}
	if !fmtOK || !dataOK {
		return nil, errors.New("wav: 缺少 fmt 或 data 块")
	}
	if format != 1 || channels != 1 || bits != 16 {
		return nil, errors.New("wav: 只支持 16-bit 单声道 PCM")
	}
	if len(pcm)%2 == 1 {
		pcm = pcm[:len(pcm)-1]
	}
	return pcm, nil
}
