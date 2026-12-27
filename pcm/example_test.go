package pcm_test

import (
	"fmt"

	"go.tnw.sh/freehand/pcm"
)

func ExamplePCM16WAV() {
	// Wrap one second of mono silence at 16 kHz.
	samples := make([]byte, pcm.SampleRate*2)
	wav, err := pcm.PCM16WAV(samples, pcm.SampleRate, 1)
	if err != nil {
		panic(err)
	}
	fmt.Println(len(wav), pcm.ValidatePCM16WAV(wav))
	// Output: 32044 <nil>
}

func ExampleFramePipe() {
	pipe := pcm.NewFramePipe()
	// This short recording fits in the pool. During live capture, drain
	// frames concurrently with the producer.
	accepted := pipe.WritePCM(make([]byte, pcm.FrameBytes+2))
	// Close pads the last sample to a full frame.
	pipe.Close()
	for frame := range pipe.Frames() {
		if accepted {
			fmt.Println(len(frame))
		}
		pipe.Release(frame)
	}
	// Output:
	// 640
	// 640
}
