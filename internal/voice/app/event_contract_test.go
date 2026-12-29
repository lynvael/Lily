package app

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// uiDTOPath is the presentation contract the voice event codec and spool
// replay must match. It is parsed as source because ui imports voice/app, so
// importing ui from an internal app test would create an import cycle.
const uiDTOPath = "../../ui/dto.go"

func TestVoiceEventKindsMatchUIEvents(t *testing.T) {
	consts, _ := parseUIDTO(t)
	tests := []struct {
		name    string
		event   any
		kind    string
		uiConst string
	}{
		{
			name:    "voice state",
			event:   VoiceStateEvent{},
			kind:    eventKindVoiceState,
			uiConst: "EventVoiceState",
		},
		{
			name:    "voice transcript",
			event:   VoiceTranscriptEvent{},
			kind:    eventKindVoiceTranscript,
			uiConst: "EventVoiceTranscript",
		},
		{
			name:    "conversation created",
			event:   VoiceConversationCreatedEvent{},
			kind:    eventKindConversationCreated,
			uiConst: "EventConversationCreated",
		},
		{
			name:    "voice interruption",
			event:   VoiceInterruptionEvent{},
			kind:    eventKindVoiceInterruption,
			uiConst: "EventVoiceInterruption",
		},
		{
			name:    "reply delta",
			event:   VoiceReplyDeltaEvent{},
			kind:    eventKindReplyDelta,
			uiConst: "EventReplyDelta",
		},
		{
			name:    "reply done",
			event:   VoiceReplyDoneEvent{},
			kind:    eventKindReplyDone,
			uiConst: "EventReplyDone",
		},
		{
			name:    "reply failed",
			event:   VoiceReplyFailedEvent{},
			kind:    eventKindReplyFailed,
			uiConst: "EventReplyFailed",
		},
		{
			name:    "reply cancelled",
			event:   VoiceReplyCancelledEvent{},
			kind:    eventKindReplyCancelled,
			uiConst: "EventReplyCancelled",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			uiKind, ok := consts[tc.uiConst]
			require.True(t, ok, "ui const %s not found", tc.uiConst)
			require.Equal(t, uiKind, tc.kind)

			payload, err := encodeVoiceEvent(tc.event)
			require.NoError(t, err)
			var envelope struct {
				Version int             `json:"v"`
				Kind    string          `json:"kind"`
				Data    json.RawMessage `json:"data"`
			}
			require.NoError(t, json.Unmarshal(payload, &envelope))
			require.Equal(t, eventEnvelopeVersion, envelope.Version)
			require.Equal(t, uiKind, envelope.Kind)

			decoded, err := decodeVoiceEvent(payload)
			require.NoError(t, err)
			require.Equal(t, reflect.TypeOf(tc.event), reflect.TypeOf(decoded))
		})
	}
}

func TestVoiceEventPayloadFieldsMatchUIPayloads(t *testing.T) {
	_, uiStructs := parseUIDTO(t)
	tests := []struct {
		name     string
		event    any
		uiStruct string
	}{
		{name: "voice state", event: VoiceStateEvent{}, uiStruct: "VoiceStatePayload"},
		{name: "voice transcript", event: VoiceTranscriptEvent{}, uiStruct: "VoiceTranscriptPayload"},
		{name: "conversation created", event: VoiceConversationCreatedEvent{}, uiStruct: "ConversationCreatedPayload"},
		{name: "voice interruption", event: VoiceInterruptionEvent{}, uiStruct: "VoiceInterruptionPayload"},
		{name: "reply delta", event: VoiceReplyDeltaEvent{}, uiStruct: "ReplyDeltaPayload"},
		{name: "reply done", event: VoiceReplyDoneEvent{}, uiStruct: "ReplyDonePayload"},
		{name: "reply failed", event: VoiceReplyFailedEvent{}, uiStruct: "ReplyFailedPayload"},
		{name: "reply cancelled", event: VoiceReplyCancelledEvent{}, uiStruct: "ReplyCancelledPayload"},
	}
	// Voice payloads omit optional UI-only fields:
	// - ConversationCreatedPayload carries the immutable exchange snapshot
	//   ("messages") for the text path only; voice follows the new owner and
	//   reads stored artifacts instead (ADR-0023 §5/§7).
	// - Conversation reply terminal events carry optional stats; voice reply
	//   events do not.
	uiOnlyOptional := map[string][]string{
		"ConversationCreatedPayload": {"messages"},
		"ReplyDonePayload":           {"stats"},
		"ReplyFailedPayload":         {"stats"},
		"ReplyCancelledPayload":      {"stats"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			uiFields, ok := uiStructs[tc.uiStruct]
			require.True(t, ok, "ui struct %s not found", tc.uiStruct)
			uiFields = slices.Clone(uiFields)
			for _, optional := range uiOnlyOptional[tc.uiStruct] {
				require.Contains(t, uiStructs[tc.uiStruct], optional)
				uiFields = removeString(uiFields, optional)
			}
			require.Equal(t, uiFields, jsonFieldsOf(reflect.TypeOf(tc.event)))
		})
	}
}

func removeString(values []string, target string) []string {
	out := values[:0]
	for _, v := range values {
		if v != target {
			out = append(out, v)
		}
	}
	return out
}

// TestLiveReplyEventsMatchUI covers the out-of-band live reply sink events:
// they mirror the same Wails payload shapes as the text path and never enter
// the voice event buffer or spool codec.
func TestLiveReplyEventsMatchUI(t *testing.T) {
	consts, structs := parseUIDTO(t)
	uiKind, ok := consts["EventReplyActivity"]
	require.True(t, ok)
	require.Equal(t, "reply.activity", uiKind)

	tests := []struct {
		name     string
		event    any
		uiStruct string
	}{
		{name: "reply reasoning", event: VoiceReplyReasoningEvent{}, uiStruct: "ReplyReasoningPayload"},
		{name: "reply tool call", event: VoiceReplyToolCallEvent{}, uiStruct: "ReplyToolCallPayload"},
		{name: "reply activity", event: VoiceReplyActivityEvent{}, uiStruct: "ReplyActivityPayload"},
		{name: "tool call", event: VoiceMessageToolCall{}, uiStruct: "MessageToolCall"},
		{name: "activity entry", event: VoiceActivityEntry{}, uiStruct: "MessageActivityEntry"},
		{name: "activity round", event: VoiceActivityRound{}, uiStruct: "MessageActivityRound"},
		{name: "activity range", event: VoiceActivityRange{}, uiStruct: "MessageActivityRange"},
		{name: "activity timing", event: VoiceActivityTiming{}, uiStruct: "MessageActivityTiming"},
		{name: "activity metadata", event: VoiceActivityMetadata{}, uiStruct: "MessageActivityMetadata"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			uiFields, ok := structs[tc.uiStruct]
			require.True(t, ok, "ui struct %s not found", tc.uiStruct)
			require.Equal(t, uiFields, jsonFieldsOf(reflect.TypeOf(tc.event)))
		})
	}
	for _, event := range []any{
		VoiceReplyReasoningEvent{},
		VoiceReplyToolCallEvent{},
		VoiceReplyActivityEvent{},
	} {
		_, err := encodeVoiceEvent(event)
		require.Error(t, err, "live reply events must not be spoolable")
	}
}

// TestVoiceMicLevelEventMatchesUI covers the ephemeral voice.micLevel event
// separately: it bypasses the event buffer and spool codec, so it is not part
// of the spooled event tables.
func TestVoiceMicLevelEventMatchesUI(t *testing.T) {
	consts, structs := parseUIDTO(t)

	uiKind, ok := consts["EventVoiceMicLevel"]
	require.True(t, ok, "ui const EventVoiceMicLevel not found")
	require.Equal(t, "voice.micLevel", uiKind)

	uiFields, ok := structs["VoiceMicLevelPayload"]
	require.True(t, ok, "ui struct VoiceMicLevelPayload not found")
	require.Equal(t, uiFields, jsonFieldsOf(reflect.TypeOf(VoiceMicLevelEvent{})))
}

func parseUIDTO(t *testing.T) (map[string]string, map[string][]string) {
	t.Helper()
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, uiDTOPath, nil, 0)
	require.NoError(t, err, "parse %s", uiDTOPath)

	consts := map[string]string{}
	structs := map[string][]string{}
	for _, decl := range file.Decls {
		genDecl, ok := decl.(*ast.GenDecl)
		if !ok {
			continue
		}
		switch genDecl.Tok {
		case token.CONST:
			collectStringConsts(t, genDecl, consts)
		case token.TYPE:
			collectJSONStructFields(t, genDecl, structs)
		default:
		}
	}
	return consts, structs
}

func collectStringConsts(t *testing.T, decl *ast.GenDecl, out map[string]string) {
	t.Helper()
	for _, spec := range decl.Specs {
		valueSpec, ok := spec.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, name := range valueSpec.Names {
			if i >= len(valueSpec.Values) {
				continue
			}
			lit, ok := valueSpec.Values[i].(*ast.BasicLit)
			if !ok || lit.Kind != token.STRING {
				continue
			}
			value, err := strconv.Unquote(lit.Value)
			require.NoError(t, err)
			out[name.Name] = value
		}
	}
}

func collectJSONStructFields(t *testing.T, decl *ast.GenDecl, out map[string][]string) {
	t.Helper()
	for _, spec := range decl.Specs {
		typeSpec, ok := spec.(*ast.TypeSpec)
		if !ok {
			continue
		}
		structType, ok := typeSpec.Type.(*ast.StructType)
		if !ok {
			continue
		}
		fields := []string{}
		for _, field := range structType.Fields.List {
			if field.Tag == nil {
				continue
			}
			tag, err := strconv.Unquote(field.Tag.Value)
			require.NoError(t, err)
			name := strings.Split(reflect.StructTag(tag).Get("json"), ",")[0]
			if name == "" || name == "-" {
				continue
			}
			fields = append(fields, name)
		}
		sort.Strings(fields)
		out[typeSpec.Name.Name] = fields
	}
}

func jsonFieldsOf(typ reflect.Type) []string {
	fields := []string{}
	for i := range typ.NumField() {
		field := typ.Field(i)
		name := strings.Split(field.Tag.Get("json"), ",")[0]
		if name == "" || name == "-" {
			continue
		}
		fields = append(fields, name)
	}
	sort.Strings(fields)
	return fields
}
