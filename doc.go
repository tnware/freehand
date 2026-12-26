// Package freehand documents independently usable speech-inference libraries.
//
// Package inference supplies completed and file transcription, text completion,
// speech synthesis, and metadata clients. Package realtime implements qualified
// realtime sessions. Package managedruntime optionally owns installation and
// child-process lifetime; client-only consumers do not need it.
//
// Applications own credentials, configuration snapshots, device capture and
// playback, persistence, user interaction, and result delivery. Hosts using
// managed runtimes must call managedruntime.RunSupervisor at the start of main,
// then bind a Manager to their lifecycle with Initialize and Close.
package freehand
