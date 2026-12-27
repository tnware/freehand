# NeMo acquisition fixture provenance

Qualified source: NVIDIA/NeMo-Speech.cpp tag `v0.4.0`, commit
`0ebf18b708e45a699177cb90814f81217eb0e598`.

Only Magpie uses NeMo's model manager. Nemotron and Parakeet are single files, so
Freehand downloads them from their pinned Hugging Face revisions.

- [app/model_store.cpp:745-830](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/app/model_store.cpp#L745-L830):
  curl writes the supplied output file. It uses `--silent --stderr <diagnostic>`
  in JSON mode, in quiet mode, or when stderr is not a terminal. Freehand always
  redirects stderr, so there is no byte progress to parse. Tokenizer ranges
  download to `.partial.range-N` segments, then join in the `.partial` file.
- [app/model_store.cpp:1205-1290](https://github.com/NVIDIA/NeMo-Speech.cpp/blob/0ebf18b708e45a699177cb90814f81217eb0e598/app/model_store.cpp#L1205-L1290):
  `materialize()` writes `directory / (artifact.filename + ".partial")`, verifies
  size and SHA-256 and renames the partial to the destination. Diagnostic cleanup
  remains Freehand's job after cancellation.

`nemo_acquisition_test.go` replaces only the OS process boundary and payload bytes:
its controlled child writes a short partial, blocks until measured progress is
observed, then either renames a complete fixture, returns an error, is cancelled,
or publishes corrupt bytes. The real adapter, polling, integrity verification,
worker state and status notifications execute. These are deterministic boundary
tests, **not** native NeMo download or inference acceptance.

Production observes exact file lengths at most five times per second while the
owned CLI is active. Counters include resumed bytes and may decrease when curl
restarts. They are acquisition progress, never verification or success evidence.
The explicit `verifying` phase describes Freehand's own checksum verification
following successful CLI exit; upstream's silent checksum phase cannot itself be
observed. No raw child output, diagnostic text, paths or URLs cross the wire.
