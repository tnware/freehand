# Realtime transcription

`realtime` implements the distinct qualified NeMo-Speech.cpp, llama.cpp and vLLM WebSocket protocols. The host supplies a selected endpoint, explicit backend and model profiles, transient credentials, and PCM16 mono audio at 16 kHz. No model discovery, download, device capture, or automatic fallback happens when opening a session.

```go
options := realtime.Options{
    BaseURL: "https://speech.example/v1",
    AuthenticationMode: realtime.AuthenticationModeAPIKey,
    CompatibilityProfile: compatibility.NeMoSpeechV1,
    ModelProfile: modelprofile.Nemotron35,
    Model: selectedModel,
    Language: "auto",
}
session, err := realtime.Open(ctx, options, credential, onUpdate)
```

`Open` validates the exact contract and completes server configuration before returning. `NewWithHTTPClient(client).Open` accepts an application-owned transport, including TLS and proxy configuration. Redirects remain disabled even when the supplied client allows them. HTTP requires explicit `AllowInsecureHTTP`.

Pass only the active realtime controls. vLLM and llama.cpp detect the language automatically. The client rejects language hints, prompts and temperature overrides for them. For NeMo, pass live vocabulary through `Options.Nemotron` and punctuation, normalization, profanity filtering and endpointing through `Options.TranscriptionOptions.NeMo`. Empty language uses automatic detection. Saved completed-transcription settings must be separated before calling `Open`.

After opening, the host feeds `session.Input().WritePCM` from one producer. Input is copied into a preallocated pool of 128 frames. On a false return, stop capture, close the producer and join with `Wait`. Never retry the buffer because a prefix may already be queued. Pool exhaustion fails the session with `ErrAudioOverflow` and prevents committing the prefix. The session consumes and zeroes each frame. The host stops its producer before calling `session.Input().Close`; closing pads a partial frame with silence and requests finalization. `session.Wait()` joins the workers and returns the authoritative result.

Observe `session.Failed()` to stop capture promptly after a transport or response failure. Cancel the parent context to stop network work, then stop the producer and close the input. Canceled sessions continue draining queued audio until the producer closes. If capture never starts, `AbortBeforeCapture` performs that cleanup directly. `Done()` and `Failed()` expose receive-only notifications.

Update callbacks run synchronously in the response reader and must return promptly. Partial text is provisional. Use a successful `Result` for the complete transcript. NeMo requires a transcript string on every completed turn. An explicitly empty string is valid for silence. Missing or null values fail the session. Only NeMo emits `Finalized` updates during capture. Each carries the cumulative final text. A nonempty `EventID` identifies the new turn. Duplicate IDs with identical content are ignored, and conflicting reuse fails the session. If you deliver text during capture, act only on finalized updates with an `EventID`. Older NeMo servers can omit it, and vLLM and llama.cpp never send one, so wait for the final `Result` in those cases.

A llama.cpp server ends the session when its context is full, even while audio is still arriving. That fails the session because the rest of the recording is missing. Stop capture after the model profile's `MaxRealtimeSeconds`, and load the model with a context of at least 13.3 tokens for each of those seconds.

Hosts that queue work from finalized turns can set `Options.OnFailure` to invalidate pending work before `Failed()` closes. It runs once on a session failure, may overlap an update callback, and must return promptly. The host remains responsible for delivery safety and cancellation.

Credentials are request-scoped and never persisted or exposed through results. Failures from `Open` and `Session.Wait` are `*realtime.Error`, whose `Kind` separates a rejected request from an unreachable server, a timeout or a cancellation. `Status` holds the HTTP status when the server refused the connection. `ErrAudioOverflow` is the one exception. The host retains credential storage, endpoint ownership policy, recording limits, UI state, cleanup decisions, and safe delivery.

See the [paced PCM reader example](../examples/realtime) for the complete producer lifecycle, including cancellation and read failure.
