package app

import (
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestVoiceDraftEventMatchesUIAndIsNotSpoolable(t *testing.T) {
	consts, structs := parseUIDTO(t)
	require.Equal(t, "voice.draft", consts["EventVoiceDraft"])
	fields, ok := structs["VoiceDraft"]
	require.True(t, ok)
	require.Equal(t, fields, jsonFieldsOf(reflect.TypeFor[VoiceDraftEvent]()))
	_, err := encodeVoiceEvent(VoiceDraftEvent{})
	require.Error(t, err, "draft text must never enter the event spool")
}
