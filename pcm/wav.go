package pcm

// PCM16WAV wraps mono or stereo little-endian PCM16 in a canonical RIFF/WAVE
// container. Supply the rate in Hz and interleave stereo samples. The returned
// buffer owns a copy of the input audio. Incomplete sample frames and values
// that exceed the WAV format's size limits return an error.
//
// Empty input produces a header with no samples. [ValidatePCM16WAV] requires
// at least one complete sample frame.
func PCM16WAV(pcm []byte, sampleRate, channels uint32) ([]byte, error) {
	if uint64(len(pcm)) > uint64(maxWAVData) {
		return nil, errWAVTooLarge
	}
	header, err := PCM16WAVHeader(sampleRate, channels, uint32(len(pcm)))
	if err != nil {
		return nil, err
	}
	b := make([]byte, WAVHeaderBytes+len(pcm))
	copy(b, header[:])
	copy(b[WAVHeaderBytes:], pcm)
	return b, nil
}
