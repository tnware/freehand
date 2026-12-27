# Qualified NeMo combined speech bundle

The optional `magpie-tts` selection uses the **v2607** checkpoint in the
[NeMo-Speech.cpp v0.4.0 model index](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/v0.4.0/models/index.json).
The v0.4.0 runtime rejects v2602 bundles from v0.1.0, so those only stay usable
with an existing v0.1.0 runtime. Their pins are in `nemo_releases.go`.

- Magpie: `nvidia/magpie_tts_multilingual_357m`, revision
  `19806879b16d3f2ccf28fb112b1bcd16a3c7923e`.
- Main GGUF: `magpie_tts_multilingual_357m.v2607.f16.gguf`, 568,663,328 bytes.
- Tokenizer: two ranges of `magpie_tts_multilingual_357m.nemo`, 31,076,864 bytes
  in total, extracted by the pinned model manager into `tokenizer/`. Its ten
  members have individual size/SHA-256 pins in `nemo_bundle.go`.
- Codec: `nvidia/nemo-nano-codec-22khz-1.89kbps-21.5fps`, revision
  `fc00890b604aa2de298d2641ffc6c5f6caf8c4d7`, 78,823,104 bytes.

The user-requested `model pull` acquires all artifacts and companions.
The [pinned model store](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/v0.4.0/app/model_store.cpp)
verifies the joined tokenizer ranges, extracts only indexed members, and deletes
the archive after successful extraction. Freehand verifies the main model,
codec, and every final tokenizer member before marking the bundle installed
or starting it; an additional tokenizer input is rejected. Removal deletes
only the exact Magpie and codec revision directories, preserving ASR assets.

[Server startup](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/v0.4.0/app/serve.cpp#L640-L700)
loads enabled engines and warms them before binding HTTP. Freehand supplies
one verified ASR path plus optional verified TTS, codec, and tokenizer paths.
Readiness expects exactly the selected capabilities, then publishes their
distinct reported model identities on one process and endpoint generation.

`--access-log --log-format json` enables bounded private request records while
retaining the normal startup text. Global `--json` is omitted because pinned
`serve.cpp` disables ASR status text in that mode. No request body or headers
are enabled by these switches.

The deterministic bundle tests replace artifact bytes and the child boundary.
They do not execute a runtime binary, download weights, or establish native
Windows/macOS inference acceptance.
