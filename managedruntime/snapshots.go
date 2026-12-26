package managedruntime

import (
	"slices"

	"go.tnw.sh/freehand/modelprofile"
)

// cloneModels detaches the entire metadata graph before publishing it to a
// host. Keep the outer slice allocated for the existing empty-catalog wire shape.
func cloneModels(models []Model) []Model {
	cloned := make([]Model, len(models))
	for i, model := range models {
		model.Source = cloneModelSource(model.Source)
		model.Contracts = slices.Clone(model.Contracts)
		for j := range model.Contracts {
			model.Contracts[j].Behavior = cloneProfile(model.Contracts[j].Behavior)
		}
		if model.Behavior != nil {
			model.Behavior = new(cloneProfile(*model.Behavior))
		}
		cloned[i] = model
	}
	return cloned
}

func cloneProfile(profile modelprofile.Profile) modelprofile.Profile {
	profile.Voices = slices.Clone(profile.Voices)
	profile.Languages = slices.Clone(profile.Languages)
	return profile
}

func cloneModelSource(source *ModelSource) *ModelSource {
	if source == nil {
		return nil
	}
	cloned := *source
	cloned.Companions = slices.Clone(source.Companions)
	for i, companion := range source.Companions {
		cloned.Companions[i] = cloneModelSource(companion)
	}
	return &cloned
}
