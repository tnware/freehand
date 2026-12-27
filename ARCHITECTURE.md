# Package ownership

freehand is one Go module. Public packages expose independently useful capabilities; private packages contain mechanics shared by their owners. The root package documents the module and performs no initialization.

## Dependency direction

| Package | Owns | Allowed module dependencies |
| --- | --- | --- |
| `speechlanguage` | Language values, normalization, bounded detection metadata | None |
| `pcm` | Bounded PCM framing, producer/consumer buffering, WAV construction | None |
| `compatibility` | Explicit server wire contracts and request option bounds | `speechlanguage` |
| `modelprofile` | Model behavior, qualified controls, and capability intersection | `compatibility`, `speechlanguage` |
| `inference` | Completed requests, file upload/response streaming, chat, speech, metadata | Contracts, language, PCM, private HTTP admission |
| `realtime` | NeMo and vLLM session protocols and authoritative finalization | Contracts, language, PCM, private HTTP admission |
| `managedruntime` | Inventory, asynchronous operations, runtime state, endpoint generations, publication | Contracts, language, PCM, private artifact/process mechanics |
| `internal/httptransport` | Endpoint/header admission and redirect-denying HTTP client snapshots | None |
| `managedruntime/internal/artifact` | Verified acquisition, safe archive extraction, atomic installation | None |
| `managedruntime/internal/process` | Platform process ownership, listener checks, bounded output | None |

The contracts never import clients or runtime management. Clients never import runtime management, and runtime management does not select a client's workflow. Examples are composition roots and may combine packages. The root architecture tests check every production Go file, including files for other operating systems, as well as the independent resolved module graph.

## Files and state owners

Keep related methods in the same package when they share one mutable owner. Split large files by responsibility rather than exporting locks or mutable implementation state to manufacture subpackages.

- Runtime manager files separate inventory transactions, operation admission, and lifecycle. Worker files separate snapshots/state, asynchronous operation execution, artifacts, process lifetime, and shutdown. The manager and each worker remain their respective synchronization owners.
- The private model definition table pairs each role with its backend restriction and a fresh profile builder. Catalog enumeration and request validation share these rows. Model-specific behavior stays in named model files. Server contracts and model restrictions remain distinct.
- Inference files separate operation orchestration from multipart upload and response decoding. Realtime files separate session ownership and handshake from the distinct NeMo/vLLM wire implementations.
- Keep platform variants beside the capability they implement. Keep tests beside their owner; use the root suite only for module-wide boundaries.

Do not add a public/plugin provider registry, universal execution interface, per-provider module, or exported internal state merely to accommodate a hypothetical backend. A new package should own a cohesive capability with a demonstrable independent consumer or a private mechanism whose dependency direction is clear.

## Public API ownership

Clients own reusable transport configuration. Request values capture endpoint, credentials, headers, selected server/model contracts, and task options together. They do not read application preferences or credential stores. A host must keep request data immutable until an operation finishes. Transport admission copies headers and prevents custom headers from replacing protocol-owned authentication or redirecting a credential-bearing request.

A realtime session owns its frame consumer and completion signals. The host receives a narrow audio producer and receive-only notifications. The host stops capture before closing its producer. Partial text remains provisional until a protocol produces an authoritative final.

Runtime snapshots are detached values, including nested model sources, companion files, contracts, and behavior metadata. Admission success means an operation was accepted. Snapshots and a per-operation completion channel carry the terminal result. A waiter captures the completion record under the worker mutex and releases the lock before blocking. A later operation cannot overwrite that waiter's result. Runtime callbacks may run on caller or background goroutines and must obey the documented reentrancy restrictions; hosts marshal presentation work onto their UI thread. Saved IDs, installation paths, and provenance values remain compatibility contracts even when private Go identifiers change.

## Host boundary

The host owns capture/playback devices, settings and persistence, credential storage, model selection UI, consent, cleanup orchestration and raw-text fallback, transcript retention, cancellation policy, and safe text delivery. A settings screen may aggregate profiles by workflow; the library enumerates profiles for one explicit backend and role. Retaining preferences across a saved model change is host policy; request admission validates the active executable contract.

S1-mini prompt formatting and trained controls are model behavior. Deciding whether to run cleanup, recovering raw text, and delivering either result are application behavior. Managed execution currently uses owned child processes; no in-process inference implementation is implied by the package layout.
