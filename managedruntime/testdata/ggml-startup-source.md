# Pinned startup evidence

These sources qualify startup behavior, not measured native latency.

## llama.cpp b13171

Verified against tag `b13171`, commit `88405c1afe4557e6e90e078650d94d61a3a568aa`.
Later releases have no Intel Mac build.

- [common/common.h](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/common.h#L613) enables warm-up by default.
- [common/common.cpp](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/common.cpp#L1514-L1555) runs a small encoder/decoder pass, synchronizes, and resets memory/counters. It does not exercise every request shape, and that block does not check decode/encode return codes.
- [tools/server/server.cpp](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server.cpp#L825-L834) marks initial readiness only after the model has loaded. The initial owned-process health boundary includes built-in warm-up when enabled.
- GPU startup removes `--no-warmup`; CPU retains its existing policy. Later health responses alone do not prove model residency or all kernels are warmed.

### Normal private process logging

- [Argument handlers](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/arg.cpp#L3954-L4035): `--log-disable` pauses the common logger. `--log-file FNAME` (also `LLAMA_ARG_LOG_FILE`) explicitly opens a file; `--log-prompts-dir PATH` separately enables prompt files. `--log-verbosity 3` selects normal info/warning/error output, below trace (4) and debug (5); `--verbose`/`--log-verbose`/`-v` enable all levels. `--log-colors on` forces colors, unlike terminal-dependent `auto`. `--log-jsonl` (also `LLAMA_ARG_LOG_JSONL`) is off by default and would move the log to stdout.
- [Color selection](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L418-L441) forces the enabled palette even for captured pipes. [Display macros](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.h#L5-L14) use CSI K + CR, SGR 0/1 and foreground 31-37; all qualify under the viewer's bounded display policy. [Warning emission](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L147-L155) always writes SGR 0 before the line ending with colors enabled, even when the prefix (and its foreground color) is disabled.
- [Output routing](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L91-L105): generic output goes to stdout and leveled messages to stderr. There is **no default disk log** in this logger. [Paused capture](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L239-L248) discards incoming messages; [set_file](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L391-L405) is the explicit `fopen(path, "w")` boundary. Do not add a dummy filename or null-device flag to disable a sink that is already absent.
- [Log levels](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.h#L24-L29) and [callback mapping](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L548-L566) qualify the threshold. Low-level GGML info/continuation callbacks map to trace (4), so level 3 is not a promise to show every model-loading detail.
- [Prompt log default](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/common.h#L551) is an empty directory; [the server write](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server-context.cpp#L5337-L5345) is conditional on a nonempty directory. Neither file-logging option is passed by Freehand.
- [Config discovery precedes environment and argv](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/arg.cpp#L744-L832): Windows system config uses `PROGRAMDATA`; [user config](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/common.cpp#L1001-L1015) requires `APPDATA` with no Windows fallback. The unchanged `ggmlEnvironment` excludes both, all `LLAMA_ARG_*` logging overrides, PATH, proxies, and credentials. Merely overriding a file option later in argv would be too late to prevent an environment-triggered file open.
- Non-debug is **not content-safe**: [server warning/error handling](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server.cpp#L75-L112) includes upstream exception text. [Request/response body dumps](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server-http.cpp#L73-L74) are debug-only, but this does not guarantee prompt/transcript redaction from normal output. Capture stays in bounded private memory; viewer consent and the no-events/no-application-logs/no-disk boundary remain unchanged.

CPU and CUDA argv use `--log-verbosity 3 --log-colors on`.
The focused argument regression covers both backends and rejects other logging
options. The environment regression covers logging and config-file overrides.
The opt-in `TestGGMLPinnedRuntimeZIPs/llama` uses the checksum-pinned CPU ZIP in
an isolated temporary installation and the production owned Windows launcher
with its sanitized environment. It repeats the existing `--offline` flag before
`--help`: [duplicate-flag parsing](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/arg.cpp#L1250-L1254)
emits a real `LOG_WRN`, unlike printf-based help. The test requires that warning
in private stderr capture, its SGR reset, and no new files beneath the temporary
installation. It performs no model download, load, inference, or
user-runtime mutation. Deterministic capture tests cover split ANSI/UTF-8,
progress, hostile control strings, chunk eviction and reset; the existing owned
test-child lifecycle test also exercises colors and hostile OSC through pipes.
This model-free probe does not qualify CUDA execution, sustained request output,
native viewer consent/window behavior, or absence of sensitive content. Upstream
[pause](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/log.cpp#L368-L389) flushes the queue only on an orderly exit, so a
killed process can lose its last messages; an empty tail is not health.

### Speech models and several models behind one port

- [Router start](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server.cpp#L118-L121): a server without `-m` starts one child process per model and forwards requests by the `model` field, or the `model` query parameter for a WebSocket. The launch job owns the children. One selected model still uses `-m`.
- [Preset merge](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/preset.cpp#L136-L140): command-line options overwrite a model's preset. Options that differ per model, such as `ctx-size`, must stay off the command line.
- [Preset grammar](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/common/preset.cpp#L184-L222): values have no quoting, and `#` or `;` starts a comment anywhere. Paths are therefore relative to the working directory, which children inherit.
- [Model list](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server-models.cpp#L743-L756): the router also lists models from its download cache. `LLAMA_CACHE`, `HF_HOME` and `HF_HUB_CACHE` point to an empty directory, and readiness requires exactly the selected models.
- [Model status](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server-models.cpp#L2249-L2273): `/health` succeeds before any model is loaded. Readiness needs `status.value` `loaded` for each one. `status.failed` ends startup at once.
- [Realtime transcription](https://github.com/ggml-org/llama.cpp/blob/88405c1afe4557e6e90e078650d94d61a3a568aa/tools/server/server-context.cpp#L6145-L6340) needs a model with a streaming encoder. A commit with `final` ends the input.

GPU starts of a speech model send one second of silence through the normal
request route, because built-in warm-up does not cover it. Vulkan also needs
`LOCALAPPDATA`: drivers keep compiled code there. Without it, the first
transcription and the first cleanup after every start took 4 to 5 seconds on an
NVIDIA RTX 3070 Ti. With it they took about 0.1 seconds from the second start on.

## whisper.cpp b5907

Verified against tag `b5907`, commit `5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec`.
Upstream publishes binaries under these tags. This one is the commit before the
version number changed to 1.9.6.

- [examples/server/server.cpp](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/examples/server/server.cpp#L831-L898) serializes `/inference`, accepts multipart fields, and decodes the upload in memory when FFmpeg conversion is disabled.
- [request parameters](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/examples/server/server.cpp#L485-L642) qualify the explicit synthetic request options. `temperature_inc=0` prevents temperature retries; do not assume the parsed CLI `--no-fallback` reaches the inference parameters.
- [inference and abort handling](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/examples/server/server.cpp#L996-L1018) executes the loaded model; there is no built-in server warm-up. A client deadline requires owned-process termination after failure because cancellation is cooperative.
- [short-input handling](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/src/whisper.cpp#L7042-L7050) and [encoding admission](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/src/whisper.cpp#L7215-L7218) mean a tiny or empty clip can succeed without exercising inference. Use one second of silent mono 16-kHz PCM16 WAV.
- [response](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/examples/server/server.cpp#L1172-L1184) returns JSON text. Each request starts from the default parameters, so nothing carries over. Require that response shape, discard text (silence may hallucinate), and kill the process after any warm-up error instead of publishing readiness.
- [device override](https://github.com/ggml-org/whisper.cpp/blob/5eaee0cc9024eb9e9a99469199920c8b7f5cb9ec/examples/server/server.cpp#L199) reads `WHISPER_ARG_DEVICE`. `ggmlEnvironment` excludes it.

The warm-up is a single request in the existing 120-second post-launch readiness
budget, with a 64-KiB response limit and no retries. It is sent only for the
selected CUDA Whisper startup, not metadata checks or catalog operations. The
fixture tests validate the actual multipart/WAV request, protocol rejection, and
cancellation without real models or user audio.

## NeMo-Speech.cpp v0.4.0

- [app/serve.cpp](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/v0.4.0/app/serve.cpp#L675-L682) runs warm-up before constructing and binding the HTTP server.
- [src/asr/recognizer.cpp](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/v0.4.0/src/asr/recognizer.cpp) exercises the loaded runner with synthetic silence and qualified configured GPU batch shapes. Removing `--no-warmup` for GPU launches restores that provider-owned policy without browsing model inventories.
