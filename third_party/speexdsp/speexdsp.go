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

static int spx_neg_abs(int db) {
	return db < 0 ? db : -db;
}

static int spx_preproc_apply(SpeexPreprocessState *pp, int denoise, int noise_suppress_db,
                             int echo_suppress_db, int echo_suppress_active_db) {
	int noise_suppress = spx_neg_abs(noise_suppress_db);
	int echo_suppress = spx_neg_abs(echo_suppress_db);
	int echo_suppress_active = spx_neg_abs(echo_suppress_active_db);
	if (speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_DENOISE, &denoise) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_NOISE_SUPPRESS, &noise_suppress) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_ECHO_SUPPRESS, &echo_suppress) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_ECHO_SUPPRESS_ACTIVE, &echo_suppress_active) != 0) {
		return -1;
	}
	return 0;
}

static int spx_preproc_get(SpeexPreprocessState *pp, int ctl) {
	int value = 0;
	speex_preprocess_ctl(pp, ctl, &value);
	return value < 0 ? -value : value;
}

static SpeexPreprocessState *spx_preproc_init(int frame_size, int rate, SpeexEchoState *echo,
                                              int denoise, int noise_suppress_db, int echo_suppress_db, int echo_suppress_active_db) {
	SpeexPreprocessState *pp = speex_preprocess_state_init(frame_size, rate);
	if (pp == NULL) {
		return NULL;
	}
	int agc = 0;
	if (spx_preproc_apply(pp, denoise, noise_suppress_db, echo_suppress_db, echo_suppress_active_db) != 0 ||
	    speex_preprocess_ctl(pp, SPEEX_PREPROCESS_SET_AGC, &agc) != 0 ||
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
	cfg         Config
	suppression Suppression
	echo        *C.SpeexEchoState
	pre         *C.SpeexPreprocessState
	rec16       []int16
	play16      []int16
	out16       []int16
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
		cfg: cfg,
		suppression: Suppression{
			Denoise:              cfg.Denoise,
			NoiseSuppressDB:      cfg.NoiseSuppressDB,
			EchoSuppressDB:       cfg.EchoSuppressDB,
			EchoSuppressActiveDB: cfg.EchoSuppressActiveDB,
		},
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
	if e.suppression.Denoise {
		denoise = 1
	}
	return C.spx_preproc_init(C.int(e.cfg.FrameSize), C.int(e.cfg.SampleRate), e.echo, denoise,
		dbCtl(e.suppression.NoiseSuppressDB),
		dbCtl(e.suppression.EchoSuppressDB),
		dbCtl(e.suppression.EchoSuppressActiveDB))
}

func dbCtl(db float64) C.int {
	if math.IsNaN(db) {
		return 0
	}
	return C.int(math.Round(math.Abs(db)))
}

// SetSuppression updates the preprocessor's denoise toggle and dB ceilings
// live (no-op when there is no preprocessor) and stores them so Reset rebuilds
// the preprocessor with the latest values.
func (e *Engine) SetSuppression(denoise bool, noiseDB, echoDB, echoActiveDB float64) {
	if e.echo == nil {
		return
	}
	e.suppression = Suppression{
		Denoise:              denoise,
		NoiseSuppressDB:      noiseDB,
		EchoSuppressDB:       echoDB,
		EchoSuppressActiveDB: echoActiveDB,
	}
	if e.pre == nil {
		return
	}
	denoiseCtl := C.int(0)
	if denoise {
		denoiseCtl = 1
	}
	C.spx_preproc_apply(e.pre, denoiseCtl, dbCtl(noiseDB), dbCtl(echoDB), dbCtl(echoActiveDB))
}

// Suppression returns the preprocessor's effective suppression configuration;
// without a live preprocessor it returns the last applied configuration.
func (e *Engine) Suppression() Suppression {
	if e.pre == nil {
		return e.suppression
	}
	get := func(ctl C.int) float64 { return float64(C.spx_preproc_get(e.pre, ctl)) }
	return Suppression{
		Denoise:              get(C.SPEEX_PREPROCESS_GET_DENOISE) != 0,
		NoiseSuppressDB:      get(C.SPEEX_PREPROCESS_GET_NOISE_SUPPRESS),
		EchoSuppressDB:       get(C.SPEEX_PREPROCESS_GET_ECHO_SUPPRESS),
		EchoSuppressActiveDB: get(C.SPEEX_PREPROCESS_GET_ECHO_SUPPRESS_ACTIVE),
	}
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
