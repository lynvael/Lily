//go:build cgo

package speexdsp

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestEngineSuppressionControls(t *testing.T) {
	engine, err := NewEngine(Config{
		SampleRate:           48000,
		FrameSize:            480,
		FilterMs:             60,
		Preprocess:           true,
		Denoise:              true,
		NoiseSuppressDB:      15,
		EchoSuppressDB:       40,
		EchoSuppressActiveDB: 15,
	})
	require.NoError(t, err)
	defer engine.Close()

	require.Equal(t, Suppression{
		Denoise:              true,
		NoiseSuppressDB:      15,
		EchoSuppressDB:       40,
		EchoSuppressActiveDB: 15,
	}, engine.Suppression())

	engine.SetSuppression(false, 0, 25, 0)
	require.Equal(t, Suppression{
		Denoise:              false,
		NoiseSuppressDB:      0,
		EchoSuppressDB:       25,
		EchoSuppressActiveDB: 0,
	}, engine.Suppression())

	engine.SetSuppression(true, 40, 65, 40)
	require.Equal(t, Suppression{
		Denoise:              true,
		NoiseSuppressDB:      40,
		EchoSuppressDB:       65,
		EchoSuppressActiveDB: 40,
	}, engine.Suppression())

	// Reset rebuilds the preprocessor with the latest suppression.
	engine.Reset()
	require.Equal(t, Suppression{
		Denoise:              true,
		NoiseSuppressDB:      40,
		EchoSuppressDB:       65,
		EchoSuppressActiveDB: 40,
	}, engine.Suppression())
}

func TestEngineSetSuppressionWithoutPreprocessor(t *testing.T) {
	engine, err := NewEngine(Config{
		SampleRate:      48000,
		FrameSize:       480,
		FilterMs:        60,
		Preprocess:      false,
		NoiseSuppressDB: 15,
	})
	require.NoError(t, err)
	defer engine.Close()
	require.NotPanics(t, func() { engine.SetSuppression(true, 20, 45, 20) })
	engine.Reset()
}
