// Package compatibility describes the server protocols Freehand implements
// for each operation. It works offline, so applications can check settings
// before they have an endpoint or credentials.
//
// Use [Profiles] to populate a server picker. Entries with [Profile.Available]
// set to false describe planned adapters. Use [Resolve] to check a saved
// selection and obtain its request path relative to the endpoint's API prefix.
// When [Capabilities.ServerLoadedModel] is true, the server has already
// selected the model. A request cannot switch it by passing a different name.
//
// The empty ID selects [Generic] for transcription, chat, and speech.
// [Realtime] requires an explicit protocol. To check whether a particular
// model can use a server feature, resolve the combination through
// [go.tnw.sh/freehand/modelprofile] before offering that feature to a user.
package compatibility
