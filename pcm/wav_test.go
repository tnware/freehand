package pcm

import (
	"encoding/binary"
	"testing"
)

func TestPCM16WAVPreservesPlaybackFormat(t *testing.T) {
	b, err := PCM16WAV([]byte{1, 0, 2, 0, 3, 0, 4, 0}, 24000, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := binary.LittleEndian.Uint16(b[22:]); got != 2 {
		t.Fatalf("channels = %d", got)
	}
	if got := binary.LittleEndian.Uint32(b[24:]); got != 24000 {
		t.Fatalf("sample rate = %d", got)
	}
	if got := binary.LittleEndian.Uint32(b[28:]); got != 96000 {
		t.Fatalf("byte rate = %d", got)
	}
	if got := binary.LittleEndian.Uint16(b[32:]); got != 4 {
		t.Fatalf("block align = %d", got)
	}
}

func TestPCM16WAVRejectsInvalidFormats(t *testing.T) {
	for _, tc := range []struct {
		name           string
		pcm            []byte
		rate, channels uint32
	}{
		{name: "zero rate", rate: 0, channels: 1},
		{name: "unsupported channels", rate: 16000, channels: 3},
		{name: "odd sample", pcm: []byte{1}, rate: 16000, channels: 1},
		{name: "incomplete stereo frame", pcm: []byte{1, 0}, rate: 16000, channels: 2},
		{name: "overflowing byte rate", rate: ^uint32(0), channels: 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := PCM16WAV(tc.pcm, tc.rate, tc.channels); err == nil {
				t.Fatal("invalid format accepted")
			}
		})
	}
}

func TestPCM16WAVOwnsItsBuffer(t *testing.T) {
	input := []byte{1, 0, 2, 0}
	wav, err := PCM16WAV(input, SampleRate, 1)
	if err != nil {
		t.Fatal(err)
	}
	clear(input)
	if len(wav) != 48 || string(wav[:4]) != "RIFF" || wav[44] != 1 || wav[46] != 2 {
		t.Fatal("audio ownership or container lost")
	}
}
