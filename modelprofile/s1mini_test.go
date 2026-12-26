package modelprofile

import "testing"

func TestS1MiniTrainedPrompt(t *testing.T) {
	system, user, err := BuildS1MiniPrompts("raw 日本語", S1MiniOptions{Styling: "formal", Structure: "lists", Context: "email"})
	if err != nil || system != S1MiniSystemInstruction || user != "[Styling: formal] [Structure: lists] [Context: email]\nraw 日本語" {
		t.Fatalf("prompt mismatch: %v", err)
	}
	for _, options := range []S1MiniOptions{{Styling: "invented", Structure: "lists", Context: "email"}, {Styling: "formal", Structure: "invented", Context: "email"}, {Styling: "formal", Structure: "lists", Context: "invented"}} {
		if _, _, err := BuildS1MiniPrompts("raw", options); err == nil {
			t.Fatal("accepted untrained control")
		}
	}
}
