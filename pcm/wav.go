package pcm

import (
	"encoding/binary"
	"errors"
)

// PCM16WAV wraps mono or stereo little-endian PCM16 in a canonical RIFF/WAVE
// container. Supply the rate in Hz and interleave stereo samples. The returned
// buffer owns a copy of the input audio. Incomplete sample frames and values
// that exceed the WAV format's size limits return an error.
//
// Empty input produces a header with no samples. [ValidatePCM16WAV] requires
// at least one complete sample frame.
func PCM16WAV(pcm []byte, sampleRate, channels uint32) ([]byte, error) {
	if sampleRate == 0 || (channels != 1 && channels != 2) {
		return nil, errors.New("PCM16 format is invalid")
	}
	if len(pcm)%2 != 0 {
		return nil, errors.New("PCM16 payload has odd length")
	}
	blockAlign := channels * 2
	if sampleRate > ^uint32(0)/blockAlign {
		return nil, errors.New("PCM16 byte rate is too large")
	}
	if len(pcm)%int(blockAlign) != 0 {
		return nil, errors.New("PCM16 payload has an incomplete frame")
	}
	if uint64(len(pcm)) > uint64(^uint32(0))-36 {
		return nil, errors.New("PCM payload too large")
	}
	b := make([]byte, 44+len(pcm))
	copy(b, "RIFF")
	binary.LittleEndian.PutUint32(b[4:], uint32(36+len(pcm)))
	copy(b[8:], "WAVEfmt ")
	binary.LittleEndian.PutUint32(b[16:], 16)
	binary.LittleEndian.PutUint16(b[20:], 1)
	binary.LittleEndian.PutUint16(b[22:], uint16(channels))
	binary.LittleEndian.PutUint32(b[24:], sampleRate)
	binary.LittleEndian.PutUint32(b[28:], sampleRate*blockAlign)
	binary.LittleEndian.PutUint16(b[32:], uint16(blockAlign))
	binary.LittleEndian.PutUint16(b[34:], 16)
	copy(b[36:], "data")
	binary.LittleEndian.PutUint32(b[40:], uint32(len(pcm)))
	copy(b[44:], pcm)
	return b, nil
}
