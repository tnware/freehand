package managedruntime_test

import (
	"fmt"

	"go.tnw.sh/freehand/compatibility"
	"go.tnw.sh/freehand/managedruntime"
)

// A host can check supported roles before installing anything.
func ExampleQualify() {
	instance := managedruntime.Instance{
		ID:               "voice",
		Name:             "Local speech",
		Provider:         managedruntime.NeMoSpeechCPP,
		Model:            "nemotron-3.5",
		SpeechModel:      "magpie-tts",
		DiarizationModel: "nemotron-3-diarization",
	}
	for _, role := range []compatibility.Role{compatibility.Realtime, compatibility.Speech, compatibility.Diarization} {
		id := instance.ModelForRole(role)
		contract, err := managedruntime.Qualify(instance.Provider, id, role)
		if err != nil {
			fmt.Println(err)
			return
		}
		fmt.Println(id, contract.ModelProfile)
	}
	// Output:
	// nemotron-3.5 nemotron-3.5-streaming
	// magpie-tts magpie-tts-multilingual-357m
	// nemotron-3-diarization nemotron-3-diarization
}

// A settings editor can stage changes without starting any processes.
func ExampleReserveInstances() {
	saved := []managedruntime.Instance{{
		ID:       "voice",
		Name:     "Local speech",
		Provider: managedruntime.NeMoSpeechCPP,
		Model:    "nemotron-3.5",
	}}
	manager := managedruntime.NewManager(managedruntime.ManagerOptions{Instances: saved})
	defer manager.Close()

	edited := saved[0]
	edited.Model = "parakeet-tdt"
	reservation, err := managedruntime.ReserveInstances(manager, []managedruntime.Instance{edited})
	if err != nil {
		fmt.Println(err)
		return
	}
	defer reservation.Finish(false)
	fmt.Println(manager.GetInstances()[0].Instance.Model)

	// This example stores settings in memory. A durable store would commit
	// here and return on failure, letting the deferred call abort the change.
	saved[0] = edited
	reservation.Finish(true)
	fmt.Println(manager.GetInstances()[0].Instance.Model)
	// Output:
	// nemotron-3.5
	// parakeet-tdt
}
