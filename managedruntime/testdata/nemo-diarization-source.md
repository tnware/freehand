# NeMo-Speech.cpp v0.4.0 speaker contracts

The pinned [HTTP server](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/server/http/http_server.cpp#L305-L327)
returns numeric, one-based speaker IDs on words when available. Times are
seconds. The [request parser](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/server/http/http_server.cpp#L681-L720)
requires `verbose_json` with `diarization=true`. The adapter leaves the
deprecated speaker limit unset. The [standalone route](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/server/http/http_server.cpp#L1121-L1182)
accepts a WAV file, defaults to streaming segmentation internally and returns
a completed JSON object with `segments`.

[Startup](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/app/serve.cpp#L470-L504)
attaches `--diar-model` to ordinary ASR. Managed startup passes only a verified
file path, and checks `speaker_diarization` and `word_timestamps` on the
[transcription inventory entry](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/server/http/http_server.cpp#L553-L595).
The [engine registry](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/src/core/engine_registry.cpp#L67-L73)
shares the ASR companion with the standalone route. Readiness also requires
exactly one additional inventory entry with ID and capability both set to
`diarization` when the companion is selected.

The same index [defaults to](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/models/index.json#L1-L6)
and [pins](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/models/index.json#L137-L150)
NVIDIA's [Nemotron 3 Diarization](https://huggingface.co/nvidia/Nemotron-3-Diarization),
which distinguishes up to eight speakers, under the NVIDIA Open Model License
(OpenMDW 1.1). The unmodified Q8_0 GGUF is 107,012,128 bytes at revision
`f667ed73aee57d40cc39428eb768b4fd87a0a29e`. Both diarizers use the same
`--diar-model` argument, readiness checks and routes. Speaker capacity comes
from the loaded model, so requests never set a limit.

The [v0.4.0 index](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/models/index.json#L154-L167)
pins NVIDIA's [Streaming Sortformer four-speaker v2](https://huggingface.co/nvidia/diar_streaming_sortformer_4spk-v2)
under [CC BY 4.0](https://creativecommons.org/licenses/by/4.0/). The unmodified
Q8_0 GGUF is 147,075,776 bytes at revision
`5240a64075176943f677d30fa2171c780229f341`. The SHA-256 pin and file name
are in [nemo_catalog.go](../nemo_catalog.go). No weights are bundled.
