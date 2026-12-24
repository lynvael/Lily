//go:build cgo

package speexdsp

/*
#cgo CFLAGS: -I${SRCDIR}/include -I${SRCDIR}/include/speexdsp -DFLOATING_POINT -DUSE_KISS_FFT -DEXPORT= -O2
#cgo linux LDFLAGS: -lm

#include "speex/speex_echo.h"
#include "speex/speex_preprocess.h"

static int spx_echo_set_rate(SpeexEchoState *st, int rate) {
	int r = rate;
	return speex_echo_ctl(st, SPEEX_ECHO_SET_SAMPLING_RATE, &r);
}

static SpeexPreprocessState *spx_preproc_init(int frame_size, int rate, SpeexEchoState *echo,
                                              int denoise, int echo_suppress_db, int echo_suppress_active_db) {
	SpeexPreprocessState *pp = speex_preprocess_state_init(frame_size, rate);
	if (pp == NULL) {
		return NULL;
	}
	int agc = 0;
	if (speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_DENOISE, &denoise) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_AGC, &agc) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_ECHO_SUPPRESS, &echo_suppress_db) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_ECHO_SUPPRESS_ACTIVE, &echo_suppress_active_db) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_ECHO_STATE, echo) != 0) {
		speex_preprocess_state_destroy(pp);
		return NULL;
	}
	return pp;
}
*/
import "C"

import (
	"errors"
	"math"
	"unsafe"
)

// Engine owns the native SpeexDSP MDF echo canceller and its optional
// preprocessor. Process is not safe for concurrent use.
type Engine struct {
	cfg    Config
	echo   *C.SpeexEchoState
	pre    *C.SpeexPreprocessState
	rec16  []int16
	play16 []int16
	out16  []int16
}

// NewEngine allocates the native canceller for cfg.
func NewEngine(cfg Config) (*Engine, error) {
	if err := cfg.validate(); err != nil {
		return nil, err
	}
	filterLen := cfg.FilterMs * cfg.SampleRate / 1000
	filterLen = ((filterLen + cfg.FrameSize - 1) / cfg.FrameSize) * cfg.FrameSize
	if filterLen < cfg.FrameSize {
		filterLen = cfg.FrameSize
	}

	echo := C.speex_echo_state_init(C.int(cfg.FrameSize), C.int(filterLen))
	if echo == nil {
		return nil, errors.New("speexdsp: speex_echo_state_init failed")
	}
	if C.spx_echo_set_rate(echo, C.int(cfg.SampleRate)) != 0 {
		C.speex_echo_state_destroy(echo)
		return nil, errors.New("speexdsp: failed to set sampling rate")
	}

	e := &Engine{
		cfg:    cfg,
		echo:   echo,
		rec16:  make([]int16, cfg.FrameSize),
		play16: make([]int16, cfg.FrameSize),
		out16:  make([]int16, cfg.FrameSize),
	}
	if cfg.Preprocess {
		if e.pre = e.newPreprocess(); e.pre == nil {
			C.speex_echo_state_destroy(echo)
			return nil, errors.New("speexdsp: speex_preprocess_state_init failed")
		}
	}
	return e, nil
}

func (e *Engine) newPreprocess() *C.SpeexPreprocessState {
	denoise := C.int(0)
	if e.cfg.Denoise {
		denoise = 1
	}
	return C.spx_preproc_init(C.int(e.cfg.FrameSize), C.int(e.cfg.SampleRate), e.echo, denoise,
		C.int(math.Round(e.cfg.EchoSuppressDB)), C.int(math.Round(e.cfg.EchoSuppressActiveDB)))
}

// Process cancels echo from mic in place using the far-end frame ref. Both
// slices must be FrameSize samples; the residual aligns at lag 0.
func (e *Engine) Process(mic, ref []float32) {
	if e.echo == nil {
		panic("speexdsp: Process after Close")
	}
	if len(mic) != e.cfg.FrameSize || len(ref) != e.cfg.FrameSize {
		panic("speexdsp: Process frame length mismatch")
	}
	for i, v := range mic {
		e.rec16[i] = floatToInt16(v)
	}
	for i, v := range ref {
		e.play16[i] = floatToInt16(v)
	}
	C.speex_echo_cancellation(e.echo,
		(*C.spx_int16_t)(unsafe.Pointer(&e.rec16[0])),
		(*C.spx_int16_t)(unsafe.Pointer(&e.play16[0])),
		(*C.spx_int16_t)(unsafe.Pointer(&e.out16[0])))
	if e.pre != nil {
		C.speex_preprocess_run(e.pre, (*C.spx_int16_t)(unsafe.Pointer(&e.out16[0])))
	}
	for i, v := range e.out16 {
		mic[i] = float32(v) / 32768
	}
}

// Reset clears the adaptive filter and replaces the preprocessor so its
// residual-echo and noise estimates start over. The replacement is built
// before the old preprocessor is destroyed; on allocation failure the old one
// is kept.
func (e *Engine) Reset() {
	if e.echo == nil {
		return
	}
	C.speex_echo_state_reset(e.echo)
	if !e.cfg.Preprocess {
		if e.pre != nil {
			C.speex_preprocess_state_destroy(e.pre)
			e.pre = nil
		}
		return
	}
	newPre := e.newPreprocess()
	if newPre == nil {
		return
	}
	if e.pre != nil {
		C.speex_preprocess_state_destroy(e.pre)
	}
	e.pre = newPre
}

// Close releases the native state; idempotent.
func (e *Engine) Close() {
	if e.pre != nil {
		C.speex_preprocess_state_destroy(e.pre)
		e.pre = nil
	}
	if e.echo != nil {
		C.speex_echo_state_destroy(e.echo)
		e.echo = nil
	}
}

func floatToInt16(v float32) int16 {
	s := float64(v) * 32768
	if math.IsNaN(s) {
		return 0
	}
	if s > 32767 {
		return 32767
	}
	if s < -32768 {
		return -32768
	}
	return int16(math.Round(s))
}
