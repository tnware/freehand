package managedruntime

import (
	"reflect"
	"testing"

	"go.tnw.sh/freehand/modelprofile"
	"go.tnw.sh/freehand/speechlanguage"
)

func detachedModelFixture() Model {
	profile := modelprofile.Profile{
		Voices:    []string{"original voice"},
		Languages: []speechlanguage.Option{{Code: "en", Label: "English"}},
	}
	return Model{
		ID: "fixture",
		Source: &ModelSource{Repository: "original source", Companions: []*ModelSource{
			{Repository: "companion", Companions: []*ModelSource{{Repository: "nested companion"}}}, nil,
		}},
		Contracts: []Contract{{Behavior: profile}},
		Behavior:  &profile,
	}
}

func TestPublishedModelsAreDetachedSnapshots(t *testing.T) {
	for _, path := range []string{"GetInstances", "Changed"} {
		t.Run(path, func(t *testing.T) {
			instance := Instance{ID: "snapshot", Name: "Snapshot", Provider: NeMoSpeechCPP, Model: "nemotron-3.5"}
			var changed InstanceStatus
			manager := NewManager(ManagerOptions{
				Instances: []Instance{instance},
				Changed:   func(status InstanceStatus) { changed = status },
			})
			worker := manager.workers[instance.ID]
			worker.status.Models = []Model{detachedModelFixture()}
			read := func() Model {
				if path == "Changed" {
					worker.notify()
					return changed.Status.Models[0]
				}
				return manager.GetInstances()[0].Status.Models[0]
			}
			snapshot := read()
			snapshot.Source.Repository = "changed"
			snapshot.Source.Companions[0].Repository = "changed"
			snapshot.Source.Companions[0].Companions[0].Repository = "changed"
			snapshot.Source.Companions[1] = &ModelSource{Repository: "changed"}
			snapshot.Contracts[0].ModelProfile = "changed"
			snapshot.Contracts[0].Behavior.Voices[0] = "changed"
			snapshot.Contracts[0].Behavior.Languages[0].Code = "changed"
			snapshot.Behavior.Name = "changed"
			snapshot.Behavior.Voices[0] = "changed"
			snapshot.Behavior.Languages[0].Label = "changed"
			if got, want := read(), detachedModelFixture(); !reflect.DeepEqual(got, want) {
				t.Fatalf("published metadata aliases worker state: got %+v, want %+v", got, want)
			}
		})
	}
}

func TestPublishedModelsPreserveOptionalMetadata(t *testing.T) {
	worker := &worker{status: Status{Models: []Model{{ID: "minimal"}}}}
	got := worker.GetStatus().Models[0]
	if got.Source != nil || got.Contracts != nil || got.Behavior != nil {
		t.Fatalf("snapshot populated absent metadata: %+v", got)
	}
	worker.status.Models = nil
	if got := worker.GetStatus().Models; got == nil || len(got) != 0 {
		t.Fatalf("empty status models must remain an allocated empty slice: %#v", got)
	}
}
