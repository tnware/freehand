package modelprofile_test

import (
	"fmt"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/modelprofile"
)

func ExampleResolve() {
	for _, role := range []compatibility.Role{compatibility.Transcription, compatibility.Realtime} {
		contract, err := modelprofile.Resolve(modelprofile.Qwen3ASR, compatibility.VLLM, role)
		if err != nil {
			panic(err)
		}
		fmt.Println(contract.Backend.Path, "language hint:", contract.Capabilities.LanguageHint)
	}
	// Output:
	// audio/transcriptions language hint: true
	// realtime language hint: false
}

func ExampleBuildS1MiniPrompts() {
	_, user, err := modelprofile.BuildS1MiniPrompts("please send the slides", modelprofile.S1MiniOptions{
		Styling: "formal", Structure: "prose", Context: "email",
	})
	if err != nil {
		panic(err)
	}
	fmt.Println(user)
	// Output:
	// [Styling: formal] [Structure: prose] [Context: email]
	// please send the slides
}
