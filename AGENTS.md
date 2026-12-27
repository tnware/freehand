# Agent instructions

This is a Go library for speech-to-text, cleanup, and text-to-speech servers. It also installs and runs local engines. The Freehand desktop app is one user of it, not its owner.

This file holds rules only. See [ARCHITECTURE.md](ARCHITECTURE.md) for package ownership and [CONTRIBUTING.md](CONTRIBUTING.md) for checks and releases.

## Never break these

1. **Never run a model nobody selected.** Listing models and health checks read metadata only. Tests and CI never run a model or contact a live server.
2. **Never depend on Freehand, Wails, or SQLite.** The library must build and pass its tests alone, with `GOWORK=off`.
3. **Never infer a model's behavior from its name or URL.** Use its explicit profile.
4. **Engines are pinned official downloads** with a known size and checksum. They listen on `127.0.0.1` only and stop with their owner. Never fall back from a local server to a remote one.
5. **Never put credentials, transcripts, or raw server or engine output** in errors, logs, or status.
6. **Report system behavior only after running it** on that system. Compiling for a Mac is not a Mac test.

## Tests

- **Test what the library does.** Don't compare the wording of messages, and don't read our own source, workflow, or config files to check they contain certain text. The one exception is a safety, dependency, or release rule nothing else can catch.
- **Never make speed decide a pass.** No short limits and no "finished within N seconds". Wait with `testwait.Limit`, which only stops a hang. A test that needs a timeout to expire uses `testing/synctest`. If it uses a real server or process, so that it can't, it must also pass when the timeout expires early.
- **Don't depend on the machine.** Start another program only to test how the library owns processes or its dependencies.
- **One test per behavior, run once.** Before adding a test, look for one to extend.
- **A test that fails at random is a bug.** Fix or delete it before merging anything else; re-running until it passes is not a fix.

## Pull requests and releases

- Batch small fixes into one pull request. Note any change to the public API, saved IDs, or storage layout.
- Never edit `CHANGELOG.md`. Release Please writes it. Put upgrade notes in `UPGRADING.md`.
- Release PRs that only change the version and changelog rely on the checks run before code landed on main. Wait for the release metadata checks to pass before merging.
- Don't publish a release unless the maintainer asks.
