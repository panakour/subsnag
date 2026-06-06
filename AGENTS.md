# AGENTS.md

Repo-specific guidance for coding agents working on `subsnag`, a CLI that finds and downloads subtitles from OpenSubtitles.

`README.md` owns the user-facing overview, install steps, and command reference. This file focuses on behavior, invariants, and change discipline inside the codebase.

## Start Here

- The binary name is `subsnag`.
- Bare `subsnag` prints help.
- Real work happens through the `login`, `logout`, `config`, `search`, and `download` subcommands.
- It talks to the OpenSubtitles **REST API v1** (`https://api.opensubtitles.com/api/v1`), not the legacy XML-RPC service.

Before finishing substantial changes, run:

```bash
go test -race ./...
go vet ./...
golangci-lint run
go build ./...
```

(`make check` runs all four.) Optional release smoke test:

```bash
goreleaser release --snapshot --clean
```

## Architecture

```text
main -> cli -> config, opensubtitles, downloader, hash, fsutil
               downloader -> opensubtitles, media, hash, fsutil
               opensubtitles -> net/http
               config, hash, media, fsutil are leaf packages
```

`internal/cli/`

- Cobra command tree. `Execute()` returns a process exit code (0 ok, 130 on Ctrl-C / SIGTERM, 1 otherwise) and is the single owner of the signal-aware context; subcommands read `cmd.Context()`.
- Credential precedence is resolved here, never in `config`: API key is `--api-key` > `SUBSNAG_API_KEY` > config; User-Agent is `--user-agent` > `SUBSNAG_USER_AGENT` > config > `defaultUserAgent()`.
- Build metadata (`version`, `commit`, `date`) lives in `version.go` and is injected via goreleaser ldflags. Keep the symbol names in sync with `.goreleaser.yml`.
- `withLoginHint` adds "run `subsnag login`" guidance to `ErrNotAuthenticated` and to a server-side 401/403.

`internal/config/`

- Loads/saves JSON config holding the API key, token, user agent, base URL, and default languages.
- Path precedence: `SUBSNAG_CONFIG` > `XDG_CONFIG_HOME` > `~/.config`, at `<base>/subsnag/config.json`. The same `~/.config/subsnag/config.json` is used on Linux and macOS alike (no `os.UserConfigDir`/`Application Support` split).
- `Load()` returns exactly what is on disk. **Never fold env vars into the loaded struct** — that is what let ephemeral env overrides leak into the file on the next `Save()`.
- `Save()` writes `0600` (and `Chmod`s an existing file back to `0600`) because it holds secrets.

`internal/opensubtitles/`

- Thin REST client. `Api-Key`, `User-Agent`, `Accept` on every call; `Authorization: Bearer` when a token is set; `Content-Type` only with a body.
- `send` retries transient failures (429, 5xx, and — for idempotent GETs only — network errors) with exponential backoff honoring `Retry-After`. A non-idempotent `POST /download` is never retried on a network error, so download quota is never double-spent.
- No overall `http.Client` timeout; cancellation is context-driven, with a custom transport bounding the connect/TLS/header phases.
- Downloading is two-step: `RequestDownload` (POST `/download`) returns a time-limited link, then `FetchContent` GETs it sending only the `User-Agent`. An empty link means the daily quota is exhausted.
- `APIError` exposes `IsUnauthorized()` / `IsRateLimited()` for callers.

`internal/downloader/`

- Depends on a small consumer-side `subtitleService` interface (Search/RequestDownload/FetchContent), not the concrete client, so the orchestration is unit-testable with a fake. `*opensubtitles.Client` satisfies it implicitly.
- Orchestrates discover → search (movie hash first, then title/year/episode) → fetch → write.
- Per-file failures are recorded in `Result.Err`; the run only returns an error when *all* paths fail discovery. The command exits non-zero only when *every* result failed.
- `pickBest` ordering: `MovieHashMatch` > `FromTrusted` > `DownloadCount`.
- On quota exhaustion (`errQuotaExhausted`) the batch stops cleanly instead of re-requesting a link for every remaining pair.
- Only context cancellation aborts the whole run mid-batch.

`internal/hash/`

- OpenSubtitles "moviehash": file size plus every little-endian 64-bit word over the first and last 64 KiB. Files under 64 KiB yield `ErrFileTooSmall`.

`internal/media/`

- Filename → title/year/season/episode. Token detection is boundary-aware so resolutions like `1920x1080` are not read as episodes. The title is the text before the earliest detected token (it may be empty by design).

`internal/fsutil/`

- `WriteFileAtomic` writes a temp file in the destination directory then renames it, so an interrupted write never truncates a good file and a pre-existing symlink at the path is replaced, not followed. Use it for every subtitle write.

## Change Style

- Prefer small, direct changes over broad refactors.
- Wrap errors from external packages with short context: `fmt.Errorf("pkg: context: %w", err)`. Errors from this module's own `internal/*` packages need not be re-wrapped (see `.golangci.yml`). Use `errors.New` for static messages (reserve `fmt.Errorf` for formatting or `%w` wrapping); error strings stay lowercase with no trailing punctuation.
- Put user-facing guidance in returned errors; user output goes through the cobra command's writers, not ad-hoc `fmt.Println`.
- Follow the Go Proverbs / Effective Go: define interfaces where they are consumed (small, behavior-named), prefer stdlib generics (`slices`, `cmp.Or`) over hand-rolled helpers, and keep code clear over clever.
- Prefer `httptest` for HTTP-client behavior tests and a fake `subtitleService` for downloader orchestration tests; prefer real temp dirs/files for `config`, `media`, and `fsutil` tests.

## Docs

- Update `README.md` when user-visible behavior, install steps, or commands change.
- Update this file when architectural rules or repository-specific conventions change.
