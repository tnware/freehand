package realtime_test

import (
	"fmt"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/realtime"
)

func ExampleOptions_Validate() {
	options := realtime.Options{
		BaseURL:              "https://speech.example/v1",
		AuthenticationMode:   realtime.AuthenticationModeNone,
		CompatibilityProfile: compatibility.VLLM,
		ModelProfile:         modelprofile.Qwen3ASR,
		Model:                "my-deployment",
		Language:             "auto",
	}
	// Check the selection without opening a socket or starting capture.
	fmt.Println("Automatic detection:", options.Validate("") == nil)
	options.Language = "fr"
	fmt.Println("Explicit hint:", options.Validate("") == nil)
	// Output:
	// Automatic detection: true
	// Explicit hint: false
}
