# Native adapters

## Build and inspect

Use the repository root and a sibling easyspyserv checkout at 2431b123c1053c0850bb7e407d3a8145aa100130. The daemon uses the Go standard library and the existing sibling module. Only the decoder build needs a C11 compiler, POSIX threads, Meson, Ninja and the single-precision static FFTW library. On Windows use the MSYS2 CLANG64 toolchain with clang, winpthreads, fftw, pkgconf, meson and ninja on PATH. On POSIX use GCC or Clang and the equivalent development packages. Invoke the scripts on the target platform.

```powershell
$env:CC = 'clang'
.\scripts\build-decoders.ps1
go test -tags=realdecoders -count=1 ./internal/worker/...
.\scripts\package-release.ps1
.\dist\windows-amd64\skimmasterd.exe --verify-decoders
```

```sh
sh scripts/build-decoders.sh
go test -tags=realdecoders -count=1 ./internal/worker/...
sh scripts/package-release.sh
```

The build puts binaries and decoders.json in dist/OS-ARCH/decoders. Packaging also needs Git, curl, pkg-config, FFTW 3.3.11 and a clean pinned receiver checkout. The helper fetches the matching [FFTW source](https://www.fftw.org/fftw-3.3.11.tar.gz) if absent and checks SHA-256. For offline packaging put that archive in build8/fftw.tar.gz. Both Go executables are built with CGO_ENABLED=0. The race detector needs a separate CGO-enabled Go environment.

Distribute the entire dist/skimmaster-OS-ARCH.zip with its .sha256 file. The ZIP includes source.zip with matching daemon and adapter sources, the sibling receiver tree and FFTW source. Extract source.zip to preserve the sibling layout. Use FFTW built with single precision and static libraries, for example `./configure --enable-float --enable-static --disable-shared && make && make install` in an appropriate build environment. Run the adapter build above and `CGO_ENABLED=0 go build -o dist/OS-ARCH/ ./cmd/skimmasterd easyspyserv/cmd/easyspyserv` from skimmaster, substituting the actual OS-ARCH. Repackaging with the release script requires Git checkouts.

## Discovery and signal contract

An explicit decoder command and its arguments take precedence and remain operator controlled. For an automatic station decoder omit command and args. The daemon uses the executable's sibling decoders directory, the station directory's bin subdirectory, then PATH. Windows names end in .exe. A present decoders.json must match the binary's SHA-256 and supported version. A mismatch stops automatic resolution. Unmanifested local adapters are reported as unverified. The manifest checks file integrity and is not a signature. Use a trusted distribution and protect both directories against writes.

Use `--list-decoders` for local file inspection and `--verify-decoders` to execute bounded capability probes for all four modes. Include `--dir` to inspect the station bin directory. Each adapter supports `--version` and `--capabilities`.

| Adapter | Input and behavior |
| --- | --- |
| skimmaster-cw | Interleaved little-endian IQ. Use --sample-rate 80000 --bandwidth 70000 --format s16. Standalone f32 is also supported. Tracks stable calls after CQ or DE and emits signed offsets, SNR and WPM when available. |
| skimmaster-ft8 | --mode ft8 or --mode ft4. Standard messages with a transmitting callsign. Uses 15 s or 7.5 s slots. No estimated SNR is substituted for an unavailable measurement. |
| skimmaster-wspr | 120 s WSPR slots, standard audio region around 1500 Hz. Uses the in-memory Fano decoder with no persistent hash files or Fortran OSD. |

Audio adapters require 12000 Hz signed little-endian mono PCM. Automatic AF uses --sample-rate and --bandwidth from the preset, normally 12000 and 3000. Use a passband covering the desired tones. The daemon sends raw samples and never synthesizes timestamps. The live reader estimates UTC from arrival time, skips the initial partial slot, buffers two slots at most, and drops a slot if the previous one is still decoding. Local frame gaps or queue eviction invalidate only the affected native AF session. Large wall-clock phase discrepancies discard the partial slot. EOF discards outstanding live work. Offline --start-utc accepts an initial UTC timestamp ending in Z and decodes complete slots synchronously by sample count.

Each record is flushed immediately. Standard output contains NDJSON status, spot and noise records. Noise is the block's measured mean power relative to full scale, including signals. It is not a calibrated RF measurement. Standard error carries diagnostics.

## Signal checks

Go tests synthesize signed IQ Morse and noisy PCM from fixed symbol sequences. testdata/signals/generate.c records the upstream encoders and test messages used for tones.txt. Each mode must recover the expected call and offset and reject noise-only input. The tagged tests use dist/OS-ARCH/decoders unless SKIM_DECODERS selects another directory.

```powershell
$env:SKIM_TEST_RECORDING = 'C:\recordings\08-Dec-2026 080234.573 21.038MHz.wav'
go test -tags=realdecoders -count=1 -v ./internal/worker/...
go test -tags=realdecoders -count=1 -run '^TestNativeStation$' ./cmd/skimmasterd
```

The optional recording checks expect this specific SDR Console RF64 capture at 21.038400 MHz and 96 kS/s. The offline test reads 96 seconds, combines UTCSeconds with the filename fraction, and translates the two in-band USB windows using a centered test-only FIR. It checks OK2PVF on CW and UA0SR and DL9HK on FT8. The real station test needs the packaged receiver and uses normal EasySpyServ playback and HTTP. The capture cannot verify WSPR or the 21.140 MHz FT4 preset. Known-answer tests cover both.

## Source and licenses

Original adapter and daemon code is GPL-3.0-or-later. Upstream files retain their own notices.

- libmorsedec e2152c80abb715a118733aa772f62beaa15a3f56, GPL-3.0-or-later, including the SIMDe 0.8.2 header subset under MIT.
- [ft8_lib](https://github.com/kgoba/ft8_lib/tree/9fec6ca39886edbf96f4f5e71edc76da5074e871), MIT, with a portable string-copy change in message.c. KISS FFT is BSD-3-Clause.
- [WSJT-X wsprd](https://github.com/WSJTX/wsjtx/tree/967c85a6119110788b0df3782cf796485b2cee14/lib/wsprd), GPL-3.0-or-later. The adapted C entry point takes memory buffers and emits bounded results. The same revision's FrequencyList.cpp supplies the digital dial defaults. Regional or uncommon dials can be entered manually.
- FFTW 3.3.11, GPL-2.0-or-later. Windows builds include the winpthreads notice.
- [EasySpyServ](https://github.com/goodspeed34/easyspyserv/tree/2431b123c1053c0850bb7e407d3a8145aa100130), GPL-3.0-only, runs as a separate executable.

