# Realtime transcription

`realtime` implements the distinct qualified NeMo-Speech.cpp and vLLM WebSocket protocols. The host supplies a selected endpoint, explicit backend and model profiles, transient credentials, and PCM16 mono audio at 16 kHz. No model discovery, download, device capture, or automatic fallback happens when opening a session.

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

After opening, the host feeds `session.Input().WritePCM` from one producer. Input is copied into a preallocated pool of 128 frames. A false return means capture must stop: a prefix may already be queued, so retrying the input can duplicate audio. The session consumes and zeroes each frame. The host stops its producer before calling `session.Input().Close`; closing pads a partial frame with silence and requests finalization. `session.Wait()` joins the workers and returns the authoritative result.

Observe `session.Failed()` to stop capture promptly after a transport or response failure. Cancel the parent context to stop network work, then stop the producer and close the pipe; canceled sessions continue draining queued audio until the producer closes. If capture never starts, `AbortBeforeCapture` performs that cleanup directly. `Done()` and `Failed()` expose receive-only notifications.

Update callbacks run synchronously in the response reader and must return promptly. Partial text is provisional. Use a successful `Result` for the complete transcript. Only NeMo emits `Finalized` updates during capture. Each carries the cumulative final text. A nonempty `EventID` identifies the new turn. Duplicate IDs with identical content are ignored, conflicting reuse fails the session, and legacy finals without IDs cannot authorize live delivery. vLLM previews never authorize early delivery.

Hosts that queue work from finalized turns can set `Options.OnFailure` to invalidate pending work before `Failed()` closes. It runs once on a session failure, may overlap an update callback, and must return promptly. The host remains responsible for delivery safety and cancellation.

Credentials are request-scoped and never persisted or exposed through results. Errors may implement `interface { error; DiagnosticKind() string }` for a bounded diagnostic classification. The host retains credential storage, endpoint ownership policy, recording limits, UI state, cleanup decisions, and safe delivery.
