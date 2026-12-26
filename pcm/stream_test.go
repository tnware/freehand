package pcm

import "testing"

func TestFramePipeReframesAndZeroesBuffers(t *testing.T) {
	pipe := NewFramePipe()
	input := make([]byte, FrameBytes+17)
	for i := range input {
		input[i] = 9
	}
	if !pipe.WritePCM(input[:101]) || !pipe.WritePCM(input[101:]) {
		t.Fatal("pipe rejected available capacity")
	}
	pipe.Close()

	first := <-pipe.Frames()
	second := <-pipe.Frames()
	if len(first) != FrameBytes || len(second) != FrameBytes {
		t.Fatalf("frame lengths = %d, %d", len(first), len(second))
	}
	for _, value := range second[:17] {
		if value != 9 {
			t.Fatal("partial frame data was not preserved")
		}
	}
	for _, value := range second[17:] {
		if value != 0 {
			t.Fatal("partial frame was not padded with silence")
		}
	}
	pipe.Release(first)
	pipe.Release(second)
	if _, ok := <-pipe.Frames(); ok {
		t.Fatal("frame channel remained open")
	}
}

func TestFramePipeBoundsAndReusesOwnedStorage(t *testing.T) {
	pipe := NewFramePipe()
	input := make([]byte, FrameBytes)
	for i := range input {
		input[i] = 7
	}
	for range streamFrameCapacity {
		if !pipe.WritePCM(input) {
			t.Fatal("available pool capacity rejected")
		}
	}
	if pipe.WritePCM(input) {
		t.Fatal("unbounded audio accepted")
	}
	frame := <-pipe.Frames()
	if &frame[0] == &input[0] {
		t.Fatal("producer buffer retained")
	}
	pipe.Release(frame)
	for _, value := range frame {
		if value != 0 {
			t.Fatal("released audio not zeroed")
		}
	}
	if !pipe.WritePCM(input) {
		t.Fatal("released capacity not reusable")
	}
	pipe.Close()
	count := 0
	for frame := range pipe.Frames() {
		count++
		pipe.Release(frame)
	}
	if count != streamFrameCapacity {
		t.Fatalf("buffered frames = %d", count)
	}
	if pipe.WritePCM(input) {
		t.Fatal("closed pipe accepted audio")
	}
	pipe.Close()
}
