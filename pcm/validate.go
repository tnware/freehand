package pcm

import (
	"encoding/binary"
	"errors"
)

var errWAV = errors.New("expected a complete PCM16 WAV recording")

// ValidatePCM16WAV checks a complete, nonempty mono or stereo RIFF/WAVE
// recording without allocating or decoding samples. It accepts PCM and
// extensible PCM format headers and skips padded ancillary chunks.
func ValidatePCM16WAV(wav []byte) error {
	le := binary.LittleEndian
	if len(wav) < 12 || string(wav[:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || uint64(le.Uint32(wav[4:])) != uint64(len(wav)-8) {
		return errWAV
	}
	var align uint16
	found := false
	for rest := wav[12:]; len(rest) > 0; {
		if len(rest) < 8 {
			return errWAV
		}
		id := string(rest[:4])
		size := uint64(le.Uint32(rest[4:]))
		rest = rest[8:]
		padded := size + size%2
		if padded > uint64(len(rest)) {
			return errWAV
		}
		chunk := rest[:size]
		rest = rest[padded:]
		switch id {
		case "fmt ":
			if align != 0 {
				return errWAV
			}
			align = pcm16Alignment(chunk)
			if align == 0 {
				return errWAV
			}
		case "data":
			if found || align == 0 || size == 0 || size%uint64(align) != 0 {
				return errWAV
			}
			found = true
		}
	}
	if !found {
		return errWAV
	}
	return nil
}

func pcm16Alignment(format []byte) uint16 {
	if len(format) < 16 {
		return 0
	}
	le := binary.LittleEndian
	switch le.Uint16(format) {
	case 1: // WAVE_FORMAT_PCM
	case 0xfffe: // WAVE_FORMAT_EXTENSIBLE with the PCM subtype GUID.
		const pcmSubtype = "\x01\x00\x00\x00\x00\x00\x10\x00\x80\x00\x00\xaa\x00\x38\x9b\x71"
		if len(format) < 40 || le.Uint16(format[16:]) != 22 || le.Uint16(format[18:]) != 16 || string(format[24:40]) != pcmSubtype {
			return 0
		}
	default:
		return 0
	}
	channels := le.Uint16(format[2:])
	rate := le.Uint32(format[4:])
	byteRate := le.Uint32(format[8:])
	align := le.Uint16(format[12:])
	if channels < 1 || channels > 2 || rate == 0 || le.Uint16(format[14:]) != 16 {
		return 0
	}
	if align != channels*2 || uint64(rate)*uint64(align) != uint64(byteRate) {
		return 0
	}
	return align
}
