# Skim Master

## Slice 2 — Decoder pipeline

Skim Master routes live Spy Server samples to independently supervised decoder processes.

| Input | Decoder | Sample format |
| --- | --- | --- |
| IQ | CW | Interleaved signed 16-bit IQ |
| AF | FT8 and SSTV concurrently | Mono signed 16-bit PCM |

Each decoder has a bounded queue that drops the oldest waiting samples when full. A slow decoder leaves acquisition and other workers free to continue. If a write to a decoder's stdin blocks for 10 seconds by default, the supervisor restarts that decoder.

**stdout** carries NDJSON events (`spot`, `status`, `noise`). Each event identifies its decoder, connection generation and process session. Spots include the resolved RF frequency in Hz. **stderr** carries service logs and decoder diagnostics.

## Try the mock decoders

Use the sibling EasySpyServ checkout with the shared protocol package described in [AGENTS.md](AGENTS.md). Start its synthetic tone source on `127.0.0.1:5555`. From the Skim Master directory, run

```sh
go build ./cmd/skimmasterd
go build -o ./mockdecoder ./testdata/mockdecoder
./skimmasterd -config config.mock.json
```

On Windows, use `-o mockdecoder.exe` for the second command and run `.\skimmasterd.exe -config config.mock.json`.

The mock decoders emit synthetic events. The default `config.json` runs without decoders. Supply real decoder binaries separately.
