package pcm

import (
	"encoding/binary"
	"slices"
	"testing"
)

func TestValidatePCM16WAV(t *testing.T) {
	wav, err := PCM16WAV([]byte{0, 1, 2, 3}, 16000, 2)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidatePCM16WAV(wav); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		offset int
	}{
		{"signature", 0}, {"riff length", 4}, {"wave", 8}, {"format", 12}, {"fmt length", 16},
		{"codec", 20}, {"channels", 22}, {"rate", 24}, {"byte rate", 28}, {"alignment", 32},
		{"sample width", 34}, {"data", 36}, {"data length", 40},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := slices.Clone(wav)
			bad[tc.offset] ^= 0xff
			if ValidatePCM16WAV(bad) == nil {
				t.Fatal("accepted invalid WAV")
			}
		})
	}
	extra := slices.Insert(wav, 36, []byte("JUNK\x01\x00\x00\x00x\x00")...)
	binary.LittleEndian.PutUint32(extra[4:], uint32(len(extra)-8))
	if err := ValidatePCM16WAV(extra); err != nil {
		t.Fatal(err)
	}
	extended := slices.Insert(wav, 36, []byte{22, 0, 16, 0, 3, 0, 0, 0, 1, 0, 0, 0, 0, 0, 16, 0, 128, 0, 0, 170, 0, 56, 155, 113}...)
	binary.LittleEndian.PutUint32(extended[4:], uint32(len(extended)-8))
	extended[16] = 40
	extended[20], extended[21] = 254, 255
	if err := ValidatePCM16WAV(extended); err != nil {
		t.Fatal(err)
	}
	extended[44] = 3
	if ValidatePCM16WAV(extended) == nil {
		t.Fatal("accepted float subtype")
	}
}

func FuzzValidatePCM16WAV(f *testing.F) {
	wav, _ := PCM16WAV([]byte{1, 2}, 16000, 1)
	f.Add(wav)
	f.Add([]byte("RIFF"))
	f.Fuzz(func(t *testing.T, b []byte) {
		if ValidatePCM16WAV(b) == nil && len(b) < 46 {
			t.Fatal("accepted an incomplete recording")
		}
	})
}
