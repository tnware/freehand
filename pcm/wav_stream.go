package pcm

import (
	"encoding/binary"
	"errors"
	"io"
	"os"
)

// WAVHeaderBytes is the length of the canonical header that precedes the
// samples in [PCM16WAV] output and [WAVWriter] files.
const WAVHeaderBytes = 44

// maxWAVData leaves room for the header fields counted by the 32-bit RIFF size.
const maxWAVData = ^uint32(0) - 36

var (
	errWAVHeader    = errors.New("expected a PCM16 WAV file with a canonical header")
	errWAVTooLarge  = errors.New("PCM payload too large")
	errPartialFrame = errors.New("PCM16 payload has an incomplete frame")
)

// PCM16WAVHeader returns the canonical RIFF/WAVE header for dataBytes of mono
// or stereo little-endian PCM16. Supply the rate in Hz. Incomplete sample
// frames and values that exceed the WAV format's size limits return an error.
// The caller must follow the header with dataBytes of samples.
func PCM16WAVHeader(sampleRate, channels, dataBytes uint32) ([WAVHeaderBytes]byte, error) {
	var b [WAVHeaderBytes]byte
	if sampleRate == 0 || (channels != 1 && channels != 2) {
		return b, errors.New("PCM16 format is invalid")
	}
	blockAlign := channels * 2
	if sampleRate > ^uint32(0)/blockAlign {
		return b, errors.New("PCM16 byte rate is too large")
	}
	if dataBytes > maxWAVData {
		return b, errWAVTooLarge
	}
	if dataBytes%blockAlign != 0 {
		return b, errPartialFrame
	}
	le := binary.LittleEndian
	copy(b[:], "RIFF")
	le.PutUint32(b[4:], 36+dataBytes)
	copy(b[8:], "WAVEfmt ")
	le.PutUint32(b[16:], 16)
	le.PutUint16(b[20:], 1)
	le.PutUint16(b[22:], uint16(channels))
	le.PutUint32(b[24:], sampleRate)
	le.PutUint32(b[28:], sampleRate*blockAlign)
	le.PutUint16(b[32:], uint16(blockAlign))
	le.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	le.PutUint32(b[40:], dataBytes)
	return b, nil
}

// WAVWriter appends PCM16 to a WAV file without holding the recording in
// memory. Call [WAVWriter.Checkpoint] periodically so an interrupted file
// stays readable up to that point, and [WAVWriter.Close] to finish it.
// [RepairPCM16WAVFile] recovers audio written after the last checkpoint.
//
// A WAVWriter is not safe for concurrent use. Create it with [NewWAVWriter].
type WAVWriter struct {
	dst                  io.WriteSeeker
	sampleRate, channels uint32
	written              uint32
	// displaced means dst may not be positioned after the last complete frame.
	displaced bool
	closed    bool
	closeErr  error
}

// NewWAVWriter writes an empty header at the start of dst and returns a
// writer for mono or stereo PCM16 at sampleRate Hz. Supply an empty dst that
// was not opened in append mode. After success, the writer owns dst until
// [WAVWriter.Close]. On error, the caller still owns dst.
func NewWAVWriter(dst io.WriteSeeker, sampleRate, channels uint32) (*WAVWriter, error) {
	w := &WAVWriter{dst: dst, sampleRate: sampleRate, channels: channels}
	if err := w.writeHeader(); err != nil {
		return nil, err
	}
	return w, nil
}

// WritePCM appends complete sample frames without retaining pcm. Interleave
// stereo samples. Input with an incomplete frame, or beyond the WAV format's
// size limit, is rejected whole. If dst fails, the result counts only the
// complete frames kept, and a later call continues after them.
func (w *WAVWriter) WritePCM(pcm []byte) (int, error) {
	if w.closed {
		return 0, os.ErrClosed
	}
	blockAlign := int(w.channels * 2)
	if len(pcm)%blockAlign != 0 {
		return 0, errPartialFrame
	}
	if uint64(len(pcm)) > uint64(maxWAVData-w.written) {
		return 0, errWAVTooLarge
	}
	if w.displaced {
		if err := w.seekEnd(); err != nil {
			return 0, err
		}
	}
	n, err := w.dst.Write(pcm)
	if err == nil && n < len(pcm) {
		err = io.ErrShortWrite
	}
	if err != nil {
		w.displaced = true
		n -= n % blockAlign
	}
	w.written += uint32(n)
	return n, err
}

// BytesWritten returns the PCM bytes accepted so far, excluding the header.
func (w *WAVWriter) BytesWritten() int64 { return int64(w.written) }

// DurationMilliseconds returns the length of the audio accepted so far,
// rounded down.
func (w *WAVWriter) DurationMilliseconds() int64 {
	return pcm16Milliseconds(w.written, w.sampleRate, w.channels)
}

// Checkpoint updates the header to cover all audio accepted so far. It then
// calls Sync if dst has that method, as [os.File] does. Writing can continue
// afterward, including after an error.
func (w *WAVWriter) Checkpoint() error {
	if w.closed {
		return os.ErrClosed
	}
	if err := w.writeHeader(); err != nil {
		return err
	}
	if syncer, ok := w.dst.(interface{ Sync() error }); ok {
		return syncer.Sync()
	}
	return nil
}

// Close makes a final [WAVWriter.Checkpoint], then closes dst if it is an
// [io.Closer], even when the checkpoint fails. Later calls return the same
// result without touching dst.
func (w *WAVWriter) Close() error {
	if w.closed {
		return w.closeErr
	}
	err := w.Checkpoint()
	if closer, ok := w.dst.(io.Closer); ok {
		err = errors.Join(err, closer.Close())
	}
	w.closed, w.closeErr = true, err
	return err
}

// writeHeader rewrites the header in place and returns to the end of the audio.
func (w *WAVWriter) writeHeader() error {
	header, err := PCM16WAVHeader(w.sampleRate, w.channels, w.written)
	if err != nil {
		return err
	}
	w.displaced = true
	if _, err := w.dst.Seek(0, io.SeekStart); err != nil {
		return err
	}
	n, err := w.dst.Write(header[:])
	if err != nil {
		return err
	}
	if n < len(header) {
		return io.ErrShortWrite
	}
	return w.seekEnd()
}

func (w *WAVWriter) seekEnd() error {
	_, err := w.dst.Seek(WAVHeaderBytes+int64(w.written), io.SeekStart)
	w.displaced = err != nil
	return err
}

func pcm16Milliseconds(dataBytes, sampleRate, channels uint32) int64 {
	return int64(dataBytes/(channels*2)) * 1000 / int64(sampleRate)
}

// RepairPCM16WAVFile recovers an interrupted [WAVWriter] recording. It counts
// everything after the canonical header as audio, corrects the header's sizes,
// removes an incomplete final sample frame, and syncs the file. It returns the
// recovered duration and format. A file without audio has a zero duration.
//
// Files with any other header layout are rejected and left unchanged, as are
// those whose audio exceeds the WAV format's size limit. A file whose sizes
// are already consistent is accepted without being modified. Bytes after its
// stated audio are kept as they are only if they form complete RIFF chunks;
// otherwise they are audio that an interrupted checkpoint left uncounted.
// Close any writer before calling this function.
func RepairPCM16WAVFile(path string) (durationMilliseconds int64, sampleRate uint32, channels uint16, err error) {
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return 0, 0, 0, err
	}
	defer func() {
		if closeErr := file.Close(); err == nil {
			err = closeErr
		}
	}()
	info, err := file.Stat()
	if err != nil {
		return 0, 0, 0, err
	}
	var header [WAVHeaderBytes]byte
	if info.Size() < WAVHeaderBytes {
		return 0, 0, 0, errWAVHeader
	}
	if _, err := file.ReadAt(header[:], 0); err != nil {
		return 0, 0, 0, err
	}
	le := binary.LittleEndian
	align := pcm16Alignment(header[20:36])
	if string(header[:4]) != "RIFF" || string(header[8:16]) != "WAVEfmt " || le.Uint32(header[16:]) != 16 ||
		align == 0 || string(header[36:40]) != "data" {
		return 0, 0, 0, errWAVHeader
	}
	channels, sampleRate = le.Uint16(header[22:]), le.Uint32(header[24:])
	available := info.Size() - WAVHeaderBytes
	stated := le.Uint32(header[40:])
	if int64(le.Uint32(header[4:]))+8 == info.Size() && int64(stated) <= available && stated%uint32(align) == 0 {
		// The RIFF size alone is not proof: a checkpoint can be interrupted
		// after updating it but before updating the data size.
		complete, err := endsWithRIFFChunks(file, WAVHeaderBytes+int64(stated), info.Size())
		if err != nil {
			return 0, 0, 0, err
		}
		if complete {
			return pcm16Milliseconds(stated, sampleRate, uint32(channels)), sampleRate, channels, nil
		}
	}
	dataBytes := available - available%int64(align)
	if dataBytes > int64(maxWAVData) {
		return 0, 0, 0, errWAVTooLarge
	}
	header, err = PCM16WAVHeader(sampleRate, uint32(channels), uint32(dataBytes))
	if err != nil {
		return 0, 0, 0, err
	}
	if _, err := file.WriteAt(header[:], 0); err != nil {
		return 0, 0, 0, err
	}
	if dataBytes < available {
		if err := file.Truncate(WAVHeaderBytes + dataBytes); err != nil {
			return 0, 0, 0, err
		}
	}
	if err := file.Sync(); err != nil {
		return 0, 0, 0, err
	}
	return pcm16Milliseconds(uint32(dataBytes), sampleRate, uint32(channels)), sampleRate, channels, nil
}

// endsWithRIFFChunks reports whether zero or more complete, padded chunks with
// printable ASCII IDs exactly fill r from offset to size.
func endsWithRIFFChunks(r io.ReaderAt, offset, size int64) (bool, error) {
	for offset < size {
		var header [8]byte
		if size-offset < int64(len(header)) {
			return false, nil
		}
		if _, err := r.ReadAt(header[:], offset); err != nil {
			return false, err
		}
		for _, c := range header[:4] {
			if c < ' ' || c > '~' {
				return false, nil
			}
		}
		length := int64(binary.LittleEndian.Uint32(header[4:]))
		offset += int64(len(header)) + length + length%2
	}
	return offset == size, nil
}
