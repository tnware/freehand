package pcm

import "testing"

func BenchmarkFramePipe(b *testing.B) {
	p := NewFramePipe()
	defer p.Close()
	frame := make([]byte, FrameBytes)
	b.SetBytes(FrameBytes)
	b.ReportAllocs()
	for b.Loop() {
		if !p.WritePCM(frame) {
			b.Fatal("unexpected overflow")
		}
		p.Release(<-p.Frames())
	}
}
