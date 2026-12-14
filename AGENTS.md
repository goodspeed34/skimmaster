# Skim Master - AGENTS.md

## Commands (run before finishing any task)
- Build: `go build ./cmd/skimmasterd`
- Test with race detector: `go test -race ./...`
- Vet: `go vet ./...`

## Architecture
- Language: Go (single static binary). Reuse Spy Server wire types from `../easyspyserv/pkg/spyproto`. Do NOT duplicate protocol codecs.
- Data flow: `easyspyserv` handles SDR + DSP + USB/LSB demod.
  - IQ stream -> CW decoder subprocesses (`libmorsedec` wrapper).
  - AF stream -> audio-mode decoder subprocesses (FT8, SSTV).
- Decoders are external OS binaries managed via `os/exec`:
  - `stdin`: raw sample stream (IQ or AF) fed via bounded channel (drop oldest on backpressure, never block Spy Server reader).
  - `stdout`: strict NDJSON (one JSON event per line: `spot`, `status`, `noise`).
  - `stderr`: unstructured logs only, forwarded to service logger.
- RF frequency conversion lives in one place (`internal/router/freq.go`).

## Frontend Constraints (I2P Router Console / 2010s Industrial UI)
- Pure Go `net/http` + `html/template` + `//go:embed` in `internal/web/ui/`.
- Zero frontend build chain: NO Node.js, npm, Vite, React, Vue, Tailwind, or SPA routers.
- SSR for layout, navigation, and POST-Redirect-GET config forms.
- Single SSE endpoint (`/events`) for incremental spot `prepend` (capped row count) and throttled 2D Canvas spectrum (pause on `document.visibilitychange`).
- Visual style: classic 3-column/left-sidebar router console, 1px crisp borders, 0-2px radius, compact 12-13px Tahoma/Microsoft YaHei + monospace tabular numbers. NO modern SaaS cards or drop shadows.

## Guardrails
- Never allocate unbounded queues or unbounded spot histories.
- Never modify existing regression tests to make failing code pass.
- Update this file whenever a convention changes.

## Test fixtures
- For a fresh sibling checkout of easyspyserv at 9044ae2, run `git -C ../easyspyserv apply "$PWD/testdata/easyspyserv.patch"` once to add pkg/spyproto. The local checkout already includes this change.
- Use newFakeServer(t) in spyclient tests. Connect to s.addr and call s.disconnect() to force a reconnect.
- Build ./testdata/mockdecoder explicitly. Flags are -chunk (bytes), -delay (Go duration before each read), and -stall-after (chunks before indefinite stall). Kill stalled children with a context deadline. The fixture cycles spot/status/noise and reports the first byte of each chunk for drop tests.

## Slice 1 ownership and configuration
- Start skimmasterd with -config config.json. Durations use Go duration strings. Each queue accepts 1 to 256 frames.
- Run each spyclient.Client once. One consumer per stream owns every received *Frame until it calls Release exactly once. Do not access a released frame or its payload. Copy bytes before retaining them independently.
- Each stream preallocates queue capacity plus two frame descriptors for the reader and consumer. Payload buffers grow on demand. A full queue drops its oldest frame. When every descriptor is held, the reader discards the incoming payload and counts the drop.
- Generation increases after each successful handshake. Disconnect flushes queued frames. Only final shutdown closes the streams.
- The patch in testdata targets EasySpyServ 9044ae2. For the earlier local 501dc8f checkout, remove the original patch with git apply -R using the patch from Skim Master 9a38851 before applying the current version, or start from 9044ae2.
