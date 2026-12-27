package compatibility_test

import (
	"fmt"

	"go.tnw.sh/freehand/compatibility"
)

func ExampleResolve() {
	contract, err := compatibility.Resolve(compatibility.WhisperCPP, compatibility.Transcription)
	if err != nil {
		panic(err)
	}
	fmt.Println(contract.Path)
	fmt.Println("Server selects model:", contract.Capabilities.ServerLoadedModel)
	fmt.Println("File streaming:", contract.Capabilities.FileStreaming)
	// Output:
	// inference
	// Server selects model: true
	// File streaming: false
}
