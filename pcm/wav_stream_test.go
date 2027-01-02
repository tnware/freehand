package pcm

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// memoryFile is an in-memory destination whose next writes can be cut short.
type memoryFile struct {
	data          []byte
	offset        int
	failAfter     int // Bytes the next write accepts before failing; -1 never fails.
	syncs, closes int
}

var errDisk = errors.New("disk failure")

func (f *memoryFile) Write(p []byte) (int, error) {
	var err error
	if f.failAfter >= 0 && f.failAfter < len(p) {
		p, err = p[:f.failAfter], errDisk
		f.failAfter = -1
	}
	if missing := f.offset + len(p) - len(f.data); missing > 0 {
		f.data = append(f.data, make([]byte, missing)...)
	}
	copy(f.data[f.offset:], p)
	f.offset += len(p)
	return len(p), err
}

func (f *memoryFile) Seek(offset int64, whence int) (int64, error) {
	if whence != io.SeekStart {
		return 0, errors.New("unexpected seek origin")
	}
	f.offset = int(offset)
	return offset, nil
}

func (f *memoryFile) Sync() error  { f.syncs++; return nil }
func (f *memoryFile) Close() error { f.closes++; return nil }

func mustWAV(t *testing.T, pcm []byte, rate, channels uint32) []byte {
	t.Helper()
	wav, err := PCM16WAV(pcm, rate, channels)
	if err != nil {
		t.Fatal(err)
	}
	return wav
}

func TestPCM16WAVHeaderDataSize(t *testing.T) {
	const largest = maxWAVData - maxWAVData%2
	for _, tc := range []struct {
		channels, dataBytes uint32
		valid               bool
	}{
		{1, largest, true}, {1, largest + 2, false},
		{1, 2, true}, {1, 3, false},
		{2, 4, true}, {2, 6, false},
	} {
		if _, err := PCM16WAVHeader(SampleRate, tc.channels, tc.dataBytes); (err == nil) != tc.valid {
			t.Errorf("channels=%d bytes=%d: %v", tc.channels, tc.dataBytes, err)
		}
	}
}

func TestWAVWriterMatchesBufferedWAV(t *testing.T) {
	file := &memoryFile{failAfter: -1}
	w, err := NewWAVWriter(file, 1000, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file.data, mustWAV(t, nil, 1000, 2)) {
		t.Fatal("initial header is not an empty recording")
	}
	audio := make([]byte, 4*1500)
	for i := range audio {
		audio[i] = byte(i)
	}
	for part := range slices.Chunk(audio, 4*400) {
		if n, err := w.WritePCM(part); n != len(part) || err != nil {
			t.Fatalf("wrote %d: %v", n, err)
		}
		if err := w.Checkpoint(); err != nil {
			t.Fatal(err)
		}
		if err := ValidatePCM16WAV(file.data); err != nil {
			t.Fatal("checkpoint left an unreadable file", err)
		}
	}
	if n, err := w.WritePCM([]byte{1, 2}); n != 0 || err == nil {
		t.Fatal("accepted an incomplete stereo frame")
	}
	if w.BytesWritten() != int64(len(audio)) || w.DurationMilliseconds() != 1500 {
		t.Fatalf("bytes=%d duration=%d", w.BytesWritten(), w.DurationMilliseconds())
	}
	if err := errors.Join(w.Close(), w.Close()); err != nil {
		t.Fatal(err)
	}
	if file.closes != 1 || file.syncs != 5 {
		t.Fatalf("closes=%d syncs=%d", file.closes, file.syncs)
	}
	if !bytes.Equal(file.data, mustWAV(t, audio, 1000, 2)) {
		t.Fatal("streamed file differs from the buffered recording")
	}
	if _, err := w.WritePCM(audio[:4]); err == nil || w.Checkpoint() == nil {
		t.Fatal("closed writer accepted work")
	}
}

func TestWAVWriterRejectsInvalidFormatAndOversizedData(t *testing.T) {
	file := &memoryFile{failAfter: -1}
	if _, err := NewWAVWriter(file, SampleRate, 3); err == nil || len(file.data) != 0 {
		t.Fatal("wrote a header for an invalid format")
	}
	w, err := NewWAVWriter(file, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	w.written = maxWAVData - 1
	if n, err := w.WritePCM([]byte{1, 2}); n != 0 || err == nil || len(file.data) != WAVHeaderBytes {
		t.Fatal("accepted audio beyond the WAV size limit")
	}
}

func TestWAVWriterContinuesAfterFailedWrites(t *testing.T) {
	file := &memoryFile{failAfter: -1}
	w, err := NewWAVWriter(file, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	// A failed append keeps only its complete frames.
	file.failAfter = 3
	n, err := w.WritePCM([]byte{1, 2, 3, 4})
	if n != 2 || !errors.Is(err, errDisk) || w.BytesWritten() != 2 {
		t.Fatalf("n=%d bytes=%d: %v", n, w.BytesWritten(), err)
	}
	if _, err := w.WritePCM([]byte{3, 4}); err != nil {
		t.Fatal(err)
	}
	// A failed header update must not redirect later audio over the header.
	file.failAfter = 10
	if err := w.Checkpoint(); !errors.Is(err, errDisk) {
		t.Fatal(err)
	}
	if _, err := w.WritePCM([]byte{5, 6}); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(file.data, mustWAV(t, []byte{1, 2, 3, 4, 5, 6}, SampleRate, 1)) {
		t.Fatalf("recording damaged: %v", file.data)
	}
}

func TestWAVWriterCloseReleasesFileAfterFailedCheckpoint(t *testing.T) {
	file := &memoryFile{failAfter: -1}
	w, err := NewWAVWriter(file, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	file.failAfter = 0
	if !errors.Is(w.Close(), errDisk) || !errors.Is(w.Close(), errDisk) || file.closes != 1 {
		t.Fatalf("closes=%d", file.closes)
	}
}

func TestRepairPCM16WAVFile(t *testing.T) {
	audio := make([]byte, 4*250)
	for i := range audio {
		audio[i] = byte(i)
	}
	complete := mustWAV(t, audio, 1000, 2)
	unfinished := append(mustWAV(t, nil, 1000, 2), audio...)
	checkpointed := append(mustWAV(t, audio[:400], 1000, 2), audio[400:]...)
	// A finished file with metadata after the audio is already readable.
	tagged := append(slices.Clone(complete), "LIST\x04\x00\x00\x00INFO"...)
	tagged[4] += 12
	if err := ValidatePCM16WAV(tagged); err != nil {
		t.Fatal(err)
	}
	shortened := slices.Clone(complete[:WAVHeaderBytes+400])
	// Checkpoints interrupted between the two sizes leave one of them stale.
	riffOnly, dataOnly := slices.Clone(checkpointed), slices.Clone(checkpointed)
	copy(riffOnly[4:8], complete[4:8])
	copy(dataOnly[40:44], complete[40:44])
	firstRIFFOnly := slices.Clone(unfinished)
	copy(firstRIFFOnly[4:8], complete[4:8])
	// Uncounted audio can start like a chunk without forming a complete one.
	chunkLike := slices.Clone(riffOnly)
	copy(chunkLike[WAVHeaderBytes+400:], "LIST\x04\x00\x00\x00INFO")
	chunkOverrun := slices.Clone(riffOnly)
	copy(chunkOverrun[WAVHeaderBytes+400:], "LIST\xff\xff\xff\xff")
	withSizes := func(wav []byte) []byte { return mustWAV(t, wav[WAVHeaderBytes:], 1000, 2) }
	for _, tc := range []struct {
		name      string
		in, want  []byte
		wantMilli int64
	}{
		{"never checkpointed", unfinished, complete, 250},
		{"audio after checkpoint", checkpointed, complete, 250},
		{"incomplete final frame", append(slices.Clone(unfinished), 1, 2, 3), complete, 250},
		{"only RIFF size checkpointed", riffOnly, complete, 250},
		{"only data size checkpointed", dataOnly, complete, 250},
		{"only RIFF size checkpointed first", firstRIFFOnly, complete, 250},
		{"uncounted audio resembling a chunk", chunkLike, withSizes(chunkLike), 250},
		{"uncounted audio resembling a long chunk", chunkOverrun, withSizes(chunkOverrun), 250},
		{"audio shorter than header", shortened, mustWAV(t, audio[:400], 1000, 2), 100},
		{"complete", complete, complete, 250},
		{"trailing metadata", tagged, tagged, 250},
		{"no audio", complete[:WAVHeaderBytes], mustWAV(t, nil, 1000, 2), 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "recording.wav")
			if err := os.WriteFile(path, tc.in, 0o600); err != nil {
				t.Fatal(err)
			}
			milli, rate, channels, err := RepairPCM16WAVFile(path)
			if err != nil || milli != tc.wantMilli || rate != 1000 || channels != 2 {
				t.Fatalf("duration=%d rate=%d channels=%d: %v", milli, rate, channels, err)
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, tc.want) {
				t.Fatalf("unexpected repaired file (%d bytes): %v", len(got), err)
			}
		})
	}
}

func TestRepairPCM16WAVFileLeavesOtherFilesUnchanged(t *testing.T) {
	wav := append(mustWAV(t, nil, SampleRate, 1), 1, 2)
	inputs := map[string][]byte{"empty": nil, "short": wav[:WAVHeaderBytes-1]}
	for name, offset := range map[string]int{"signature": 0, "wave": 8, "format": 12, "format length": 16, "codec": 20, "channels": 22, "data": 36} {
		bad := slices.Clone(wav)
		bad[offset] ^= 0xff
		inputs[name] = bad
	}
	for name, input := range inputs {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "other.bin")
			if err := os.WriteFile(path, input, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, _, _, err := RepairPCM16WAVFile(path); err == nil {
				t.Fatal("accepted an unsupported file")
			}
			if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, input) {
				t.Fatal("changed an unsupported file", err)
			}
		})
	}
	if _, _, _, err := RepairPCM16WAVFile(filepath.Join(t.TempDir(), "missing.wav")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
}
