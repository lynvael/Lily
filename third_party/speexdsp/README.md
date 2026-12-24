# SpeexDSP 1.2.1 (vendored upstream + cgo binding)

Upstream: <https://github.com/xiph/speexdsp> release `SpeexDSP-1.2.1`
(tarball `speexdsp-1.2.1.tar.gz` from `downloads.xiph.org`, same bytes as the
GitHub tag; tarball SHA-256
`8c777343e4a6399569c72abc38a95b24db56882c83dbdb6c6424a5f4aeb54d3d`).
License: BSD-3-Clause, see [COPYING](COPYING) (Copyright Xiph.Org Foundation
and contributors). No upstream C source or header content was modified.

Only the 48 kHz mono echo canceller path is vendored:

- `mdf.c` — MDF/AUMDF two-path adaptive echo canceller (`speex_echo.h`)
- `preprocess.c` — preprocessor: residual echo suppression + noise suppression (`speex_preprocess.h`)
- `fftwrap.c`, `kiss_fft.c`, `kiss_fftr.c` — FFT wrapper and KISS FFT backend
- `filterbank.c` — preprocessor filterbank
- `include/speex/speex_echo.h`, `speex_preprocess.h`, `speexdsp_types.h` — public headers (upstream `include/speex/`)
- `include/speexdsp/` — internal headers from upstream `libspeexdsp/` (`fftwrap.h`, `kiss_fft.h`, `_kiss_fft_guts.h`, `kiss_fftr.h`, `filterbank.h`, `arch.h`, `os_support.h`, `math_approx.h`, `pseudofloat.h`)

Not vendored: resampler, jitter buffer, `buffer.c`, `scal.c`, `smallft.c`, tests, autotools files.

Layout note: cgo compiles only `.c` files found in the Go package directory, so
the six `.c` files live at the package root while headers stay in `include/`
(upstream paths under `include/speex/`, internal headers under `include/speexdsp/`).
Compile defines (in `speexdsp.go`): `-DFLOATING_POINT -DUSE_KISS_FFT -DEXPORT= -O2`
with `-I include -I include/speexdsp`.

`include/speex/speexdsp_config_types.h` is not in the tarball as a file: upstream
ships `speexdsp_config_types.h.in` (autoconf template) and generates it at
configure time. The vendored copy is the standard generated output for a
platform with `<stdint.h>` (int16_t/uint16_t/int32_t/uint32_t typedefs). On
Windows MinGW `speexdsp_types.h` does not include it, on other platforms it does.

## Go binding

`speexdsp.go` (`//go:build cgo`) is a thin binding: `Config`, `NewEngine`,
`(*Engine).Process(mic, ref []float32)` (in place, `FrameSize` frames),
`Reset`, `Close`. SpeexDSP 1.2.1 exposes only `spx_int16_t`
entry points for echo cancellation and preprocessing, so the binding converts
float32 <-> int16 (1/32768) per frame. The preprocessor is attached with
`SPEEX_PREPROCESS_SET_ECHO_STATE`; AGC is off. `nocgo.go` (`//go:build !cgo`)
provides the same API with `NewEngine` returning `ErrUnavailable`.

No prebuilt library, build script or DLL is needed: `go build ./...` compiles
the `.c` files through cgo when `CGO_ENABLED=1`, and the `!cgo` stub when
`CGO_ENABLED=0`. The app adapter lives in `adapters/aec/speexdsp` and owns
alignment, tuning defaults and the `voice/ports` contract.
