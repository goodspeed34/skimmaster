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

## Slice 3 — Embedded monitoring console

Start the daemon with the mock configuration above, then open [Overview](http://127.0.0.1:8080/). The read-only console is built into the executable. Workers shows queue depth, restarts and the latest decoder diagnostics. Noise reports the last 120 readings per decoder in dB. Config masks unrecognized arguments. SNR and WPM appear when supplied by a decoder.

The console retains 200 recent spots in memory. A slow browser can miss updates and receive a replacement snapshot. UI drops are separate from receiver frame drops. Daemon stdout remains NDJSON.

| Setting | Default | Purpose |
| --- | --- | --- |
| `web_addr` | `127.0.0.1:8080` | Literal IPv4 or bracketed IPv6 address and port. Use an empty string to disable HTTP. |
| `web_auth` | `false` | Require HTTP Basic Auth on every page, asset and event stream. |

Use `./skimmasterd --web-addr=127.0.0.1:8090` to override the JSON listener or `./skimmasterd --web-addr=` for headless operation. On Windows use `.\skimmasterd.exe`.

### Remote access

Prefer a loopback listener behind a TLS reverse proxy. Enable `web_auth` and supply nonempty `SKIMMASTER_WEB_USER` and `SKIMMASTER_WEB_PASSWORD` through the service environment. Non-loopback listeners require authentication at startup. Never expose the plain HTTP listener directly to the Internet. Restrict backend access to the proxy, forward the Authorization header, disable buffering on `/events`, and set the proxy read timeout above the 15-second heartbeat interval.

The console displays decoder messages and stderr previews. Keep secrets out of decoder output.
