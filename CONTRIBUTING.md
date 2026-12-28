# Contributing

Requires Go 1.27. Remote client work needs only Go. Native process tests run on the relevant OS; race testing requires a supported Go race target and C compiler. macOS runtime ownership and listener checks must be tested on macOS.

## Local checks

Run independently of any application workspace:

```sh
GOWORK=off GOMAXPROCS=2 go test -p=2 -parallel=2 -timeout=5m ./...
GOWORK=off GOMAXPROCS=2 go test -p=2 -race -parallel=2 -timeout=5m ./...
GOWORK=off GOMAXPROCS=2 go vet -p=2 ./...
git diff --check
```

In PowerShell, set `$env:GOWORK = 'off'` and `$env:GOMAXPROCS = '2'`, then use the same Go commands without the prefixes. Format edited Go files with `gofmt`. Examples compile as part of the test suite; do not add live endpoint or model invocations to tests.

The root architecture tests inspect the resolved package/module graph with workspace mode disabled. They reject imports or dependencies on Freehand, Wails, and SQLite, and ensure the portable clients do not depend on managed runtime supervision. A clean library checkout must pass without the Freehand repository, generated bindings, frontend assets, or an application database.

## Ownership

[ARCHITECTURE.md](ARCHITECTURE.md) records package dependencies, state ownership, and the host boundary. Keep it aligned when adding or moving a package.

Keep single-installation workflows in `local`. Keep wire contracts and their fixtures in `inference`/`realtime`, backend capability definitions in `compatibility`, and model-specific restrictions in `modelprofile`. Keep installation, catalog, process lifetime, and bounded output under `managedruntime`; its artifact and process packages stay private. Audio device access, application settings, credential persistence, workflow fallback, and UI belong to consumers.

Follow the testing rules in [AGENTS.md](AGENTS.md#tests). Preserve existing protocol fixtures and move tests with their owner. A new model or backend needs explicit per-role qualification, option and language restrictions, request/response fixtures, cancellation and failure handling, and public documentation. Do not infer behavior from inventory IDs. Generic support does not justify exposing specialized controls.

Binary recipes must use official pinned artifacts, expected sizes and checksums, supported layouts, and host-specific admission. Model catalog changes need immutable provenance and integrity expectations. Catalog and health tests must remain metadata-only. Never iterate through model inventories to execute, preload, or smoke-test them.

Changes to credentials, streaming boundaries, process ownership, installation rollback, or shutdown require tests of the relevant failure paths. Keep output bounded and memory-only. Do not add arbitrary command-line flags, persistent child output, or implicit remote fallback.

## Evidence and releases

Keep deterministic tests, builds, native process execution, and live model acceptance separate in review notes. Windows process tests cannot establish macOS behavior; cross-compilation cannot establish native acceptance. Tests involving an official binary archive are opt-in and metadata-only. Interactive/model acceptance must name one explicitly selected model and its resource limits, and must not become an automatic CI test.

Use a pull request for code changes. **Library checks** looks for whitespace errors in the PR diff, validates the release JSON, and runs actionlint when workflows change. A new push cancels the previous run on that PR.

Changes confined to documentation, workflows, and release metadata skip the Go tests. Other changes, including test fixtures, run tests and vet on Linux and Windows. Changes to `local`, `managedruntime`, packages imported by `managedruntime` or module dependencies also run on macOS. Linux checks formatting and module hygiene. Linux and macOS test with the race detector. Run **Library checks** manually for the full matrix on any revision. Keep local absolute paths and workspace replacements out of the module.

### Releasing the Go module

The library and the desktop app have independent versions. Use a Conventional Commit title for squash merges. A `fix:` requests a patch and a `feat:` requests a minor release. Mark breaking changes with `!` and explain the migration. During v0, breaking changes also bump the minor version. A routine `refactor:` or `chore:` alone does not open a release PR.

1. On pushes to `main`, **Release** runs Release Please directly. It opens or updates a PR with `CHANGELOG.md` and `.release-please-manifest.json` when there are releasable changes. The first proposed version is `v0.1.0`.
2. Leave the PR open to collect more changes. Before merging, review the version and release notes. Never edit `CHANGELOG.md` by hand, here or in any other PR: Release Please writes it from commit titles. Put upgrade instructions in `UPGRADING.md`, in the PR that makes the change. Approve the bot's checks if GitHub asks and wait for them to pass. A version and changelog update relies on the checks run before the code landed on `main`. If code bypassed PR checks, run **Library checks** manually on `main` before publishing.
3. Merge the release PR when ready to publish. Release Please creates the Go module tag and GitHub release without rerunning the test matrix. No desktop binaries are built. Verify the tag from a clean consumer module, for example with `GOWORK=off go list -m go.tnw.sh/freehand@v0.1.0`.

To retry, run **Release** on `main` from GitHub Actions. Running **Library checks** by itself never publishes. Only the Release Please job requests write access. It uses the built-in token and requires GitHub Actions to be allowed to create pull requests.

## Local workflow rehearsal with act

Use a current `act` (0.2.86 or newer), Docker, and an image with Node.js and a C compiler. List jobs first, then select exactly one Linux matrix entry. The workflow bounds Go build/test parallelism; add container resource limits as well:

```sh
act -l -W .github/workflows/ci.yml
act workflow_dispatch -W .github/workflows/ci.yml -j deterministic --matrix os:ubuntu-latest --container-options "--cpus=2 --memory=3g --memory-swap=3g --pids-limit=256" --container-daemon-socket - --no-cache-server --rm
```

For an isolated bridge network, create a task-specific Docker network and select it with `--network NAME`; Docker's built-in `bridge` does not support act's network aliases. Remove that task network after the container exits.

Map `ubuntu-latest` explicitly to your chosen image with `-P ubuntu-latest=IMAGE`. Use `--pull=false` for an image already present locally. The checks require no publication credentials.

`act` does not enforce every GitHub feature, including job timeouts, permissions and concurrency. Monitor the one selected job and stop it if it stalls. A Linux container checks workflow wiring and portable fixtures; it cannot establish native Windows/macOS behavior, GitHub token permissions, branch protection, or release publication. Record the image, act version, selected job, resource limits, and deviations alongside results.

## Performance and fuzz checks

Run these separately from the deterministic suite. The normal test run also executes all fuzz seeds.

```sh
go test -run '^$' -bench . -benchmem -count=5 ./pcm ./inference ./realtime
go test -run '^$' -fuzz FuzzValidatePCM16WAV -fuzztime=30s -parallel=2 ./pcm
go test -run '^$' -fuzz FuzzTranscriptionFinality -fuzztime=30s -parallel=2 ./inference
```

Record Go version, CPU, OS and architecture when comparing results. The frame benchmark reuses the pool. The 8 MiB upload benchmark writes multipart data to a discard sink. Stream benchmarks exercise 512 typed deltas and a single Qwen preview with an existing 512-word prefix. These measure local processing and allocation costs only.

## Qualifying one installed model

Use a dedicated directory and an already installed model. The following example is an explicit Windows x64 whisper.cpp check. Use a short, non-sensitive PCM16 WAV and a reviewed UTF-8 reference transcript. The check accepts at most 8 MiB of audio and 64 KiB of reference text, uses a five-minute context and performs one transcription. It does not download or iterate over models. Run it only on a host with sufficient memory for the selected engine and weights.

```powershell
go run ./examples/integrated -data $data -provider whisper-cpp -model tiny.en -audio fixture.wav -expect-file expected.txt
```

The command compares text after trimming surrounding whitespace. A mismatch exits unsuccessfully without printing either text. Record the library commit, runtime and model revisions, OS, architecture, accelerator, fixture identifier and outcome. Repeat manually for a different explicitly selected combination when its recipe changes. Keep live qualification out of CI. Check installation, model acquisition, cancellation, start, readiness and process exit separately on each target OS. A matching fixture establishes interoperability for that one case, not general accuracy.
