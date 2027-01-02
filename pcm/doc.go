// Package pcm frames live PCM16 audio and wraps recorded samples in WAV files.
// The caller handles device access, resampling, and channel conversion.
//
// For a recording, [PCM16WAV] copies mono or stereo samples into a WAV
// container at the supplied sample rate. Use [ValidatePCM16WAV] to check
// that a received WAV contains a complete, nonempty PCM16 recording.
//
// For a recording too long to hold in memory, [NewWAVWriter] appends samples
// to a file. [RepairPCM16WAVFile] recovers one that was interrupted.
//
// For live audio, [NewFramePipe] allocates a pool of 20 ms frames for
// 16 kHz mono PCM16. One producer writes capture buffers while one consumer
// reads and releases frames. Stop the producer before closing the pipe.
// Drain and release all remaining frames even if capture failed.
package pcm
