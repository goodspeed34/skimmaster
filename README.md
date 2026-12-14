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

## Slice 4 — Operator setup

Build both commands with Go 1.27.5 or later. Put the adapter and selected decoder executables in the daemon service PATH. The daemon itself has no new Go module requirements.

    go build -o skimmasterd ./cmd/skimmasterd
    go build -o skimadapter ./cmd/skimadapter
    ./skimmasterd -config configs/skimmaster.example.json

The example selects one 14.074 MHz USB receiver with 12 kHz signed PCM and FT8 enabled. Change the receiver frequency and enable the matching profile for the signal being monitored. All AF workers share that carrier. Each wrapper runs its decoder directly. On Windows use .exe filenames.

| Profile | Required external program | Input and behavior |
| --- | --- | --- |
| CW | [libmorsedec](https://github.com/goodspeed34/libmorsedec) morsedec-iqlive | Set -iq-rate to the actual receiver IQ rate. Runs -F s16 -r RATE -a -j. Extracts calls following CQ or DE, signed frequency, SNR and WPM. For timestamped reports the candidate must remain stable across at least 2.5 seconds of channel updates. Short calls may be missed. |
| FT8 | [WSJT-X](https://wsjtx.sourceforge.io/) jt9 | Invokes jt9 -8 on 15-second UTC-aligned WAV files. Parses standard tilde-marked free text with a transmitting callsign. |
| WSPR | WSJT-X wsprd | Invokes wsprd -f 0 on two-minute UTC WAV files. Zero dial yields an audio offset in MHz for conversion to Hz. Use USB. |
| SSTV | [colaclanth/sstv](https://github.com/colaclanth/sstv) | Runs sstv -d INPUT.wav -o OUTPUT.png on five-minute blocks. Use -images to select a writable directory. Emits a status with the saved path and a completion spot at the nominal 1900 Hz tone with UNKNOWN identity. |

For example, select CW with adapter arguments `["-mode","CW","-iq-rate","192000"]`. For the other profiles use `["-mode","FT8"]`, `["-mode","WSPR"]` or `["-mode","SSTV","-images","images"]`. Programs must resolve in PATH, including libmorsedec runtime DLLs on Windows. Use a synchronized system clock. The AF adapter requires exactly 12000 samples/s. It aligns the first weak-signal block using wall time and relies on uninterrupted PCM thereafter. Restart after sample loss or retuning. Noise values are input RMS in dBFS, including signals. They are not calibrated receiver noise estimates.

These profiles need on-air validation before deployment. Unusual callsigns and nonstandard decoder output can be skipped. SSTV transmissions crossing block boundaries can be missed. The wrapper checks the PNG header and does not identify the sender. Monitor image directory growth. Keep credentials out of decoder diagnostics.

### Spot outputs

Both outputs are optional. Add this object to the top-level JSON configuration and replace the example station with your own callsign.

```json
"sinks": {
  "file": "spots/received",
  "format": "ndjson",
  "max_bytes": 10485760,
  "telnet": "127.0.0.1:7300",
  "station": "BI1XJT"
}
```

Empty file or telnet strings disable those outputs independently. File is a prefix. Records append to a UTC day file such as received-20261214.ndjson. At the size limit the previous file receives a timestamp suffix. Select adif for ADIF records. These represent received spots, not confirmed contacts. Set an external retention policy for old files. Give each daemon its own prefix.

Connect a local logging client to the configured TCP port for a read-only CRLF DX feed. The feed accepts up to 32 loopback clients, ignores commands, and excludes UNKNOWN SSTV spots. There is no login prompt, history replay or upstream reporting. UI sink drops include queue evictions and output failures. File health reflects the last attempted write. Check directory permissions and free space if it reports an error.

### Linux service and TLS

Install skimmasterd and skimadapter under /usr/local/bin. Install the desired decoder binaries in the system PATH. Copy the example to /etc/skimmaster/config.json and adjust it. Install deploy/skimmasterd.service in /etc/systemd/system. The dynamic service user writes relative paths under /var/lib/skimmaster.

    sudo systemctl daemon-reload
    sudo systemctl enable --now skimmasterd
    sudo journalctl -u skimmasterd -f

For remote monitoring, set web_auth to true. Set SKIMMASTER_WEB_USER and SKIMMASTER_WEB_PASSWORD in /etc/skimmaster/skimmaster.env with root-only permissions. Keep the listener on loopback and use deploy/Caddyfile with your TLS hostname. Restart the daemon after changes.

### Windows notification area

    go build -ldflags="-H=windowsgui" -o skimmasterd-tray.exe ./cmd/skimmasterd
    go build -o skimadapter.exe ./cmd/skimadapter
    .\skimmasterd-tray.exe --tray -config configs\skimmaster.example.json

Use the icon menu for Open Web Console, Status Summary and Quit. Double-click opens a local console. Open is disabled for headless or non-loopback listeners. Use the console build for interactive stdout diagnostics. Enable a file sink when running without stdout.

### Release checks

The parity workflow recreates the sibling EasySpyServ checkout from the pinned upstream commit and shared patch. Run go vet ./..., go build ./cmd/skimmasterd and go test -race -count=5 ./... on Linux and Windows. Verify all four CGO-disabled builds and process-tree teardown before tagging v0.1.0.
