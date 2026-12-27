package inference

import (
	"io"
	"testing"
)

func TestRequestPayloadClearedAfterLastRelease(t *testing.T) {
	data := []byte("private")
	payload := newRequestPayload(data)
	first, err := payload.open()
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	first.Close() // A transport may close a body more than once.
	replay, err := payload.open()
	if err != nil {
		t.Fatal(err)
	}
	payload.release()
	if got, err := io.ReadAll(replay); err != nil || string(got) != "private" {
		t.Fatalf("replay=%q: %v", got, err)
	}
	replay.Close()
	for _, value := range data {
		if value != 0 {
			t.Fatal("released payload was not cleared")
		}
	}
	if _, err := payload.open(); err == nil {
		t.Fatal("reopened a released payload")
	}
}
