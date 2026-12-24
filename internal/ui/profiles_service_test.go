package ui_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/settings/ports"
	"github.com/lynvael/Lily/internal/ui"
)

type fakeProfilesBackend struct {
	profiles         []engines.Profile
	enginesByKind    map[engines.EngineType][]engines.Descriptor
	statuses         map[string]ports.SecretStatus
	keyringAvailable bool

	listProfilesErr error
	listEnginesErr  map[engines.EngineType]error
	statusErr       error
	statusErrs      map[string]error
	createErr       error
	updateErr       error
	deleteErr       error
	setErr          error
	clearErr        error

	createFn func(engines.Profile) (engines.Profile, error)
	updateFn func(engines.Profile) (engines.Profile, error)
	setRes   ports.SecretStatus
	clearRes ports.SecretStatus

	created []engines.Profile
	updated []engines.Profile
	deletes []struct {
		kind engines.EngineType
		id   engines.ProfileID
	}
	sets      []struct{ ref, value string }
	clears    []string
	statusLog map[string]int
}

func newFakeProfilesBackend() *fakeProfilesBackend {
	return &fakeProfilesBackend{
		enginesByKind:  map[engines.EngineType][]engines.Descriptor{},
		statuses:       map[string]ports.SecretStatus{},
		statusErrs:     map[string]error{},
		listEnginesErr: map[engines.EngineType]error{},
		statusLog:      map[string]int{},
	}
}

func (f *fakeProfilesBackend) ListProfiles(context.Context) ([]engines.Profile, error) {
	if f.listProfilesErr != nil {
		return nil, f.listProfilesErr
	}
	return f.profiles, nil
}

func (f *fakeProfilesBackend) GetProfile(
	_ context.Context,
	_ engines.EngineType,
	_ engines.ProfileID,
) (engines.Profile, error) {
	return engines.Profile{}, settingsdomain.ErrProfileNotFound
}

func (f *fakeProfilesBackend) ListEngines(
	_ context.Context,
	kind engines.EngineType,
) ([]engines.Descriptor, error) {
	if err := f.listEnginesErr[kind]; err != nil {
		return nil, err
	}
	return f.enginesByKind[kind], nil
}

func (f *fakeProfilesBackend) CreateProfile(
	_ context.Context,
	p engines.Profile,
) (engines.Profile, error) {
	f.created = append(f.created, p)
	if f.createErr != nil {
		return engines.Profile{}, f.createErr
	}
	if f.createFn != nil {
		return f.createFn(p)
	}
	return p, nil
}

func (f *fakeProfilesBackend) UpdateProfile(
	_ context.Context,
	p engines.Profile,
) (engines.Profile, error) {
	f.updated = append(f.updated, p)
	if f.updateErr != nil {
		return engines.Profile{}, f.updateErr
	}
	if f.updateFn != nil {
		return f.updateFn(p)
	}
	return p, nil
}

func (f *fakeProfilesBackend) DeleteProfile(
	_ context.Context,
	kind engines.EngineType,
	id engines.ProfileID,
) error {
	f.deletes = append(f.deletes, struct {
		kind engines.EngineType
		id   engines.ProfileID
	}{kind: kind, id: id})
	return f.deleteErr
}

func (f *fakeProfilesBackend) KeyringAvailable(context.Context) bool {
	return f.keyringAvailable
}

func (f *fakeProfilesBackend) SecretStatus(
	_ context.Context,
	ref string,
) (ports.SecretStatus, error) {
	f.statusLog[ref]++
	if f.statusErr != nil {
		return ports.SecretStatus{}, f.statusErr
	}
	if err, ok := f.statusErrs[ref]; ok {
		return ports.SecretStatus{}, err
	}
	if status, ok := f.statuses[ref]; ok {
		return status, nil
	}
	return ports.SecretStatus{Ref: ref, Source: ports.SecretSourceNone}, nil
}

func (f *fakeProfilesBackend) SetSecret(
	_ context.Context,
	ref, value string,
) (ports.SecretStatus, error) {
	f.sets = append(f.sets, struct{ ref, value string }{ref: ref, value: value})
	if f.setErr != nil {
		return ports.SecretStatus{}, f.setErr
	}
	return f.setRes, nil
}

func (f *fakeProfilesBackend) ClearSecret(
	_ context.Context,
	ref string,
) (ports.SecretStatus, error) {
	f.clears = append(f.clears, ref)
	if f.clearErr != nil {
		return ports.SecretStatus{}, f.clearErr
	}
	return f.clearRes, nil
}

func floatPtr(v float64) *float64 { return &v }

func TestProfilesServiceGetProfiles(t *testing.T) {
	backend := newFakeProfilesBackend()
	backend.profiles = []engines.Profile{
		{
			ID:       "main",
			Type:     engines.EngineLLM,
			Engine:   "openai",
			Endpoint: "https://api.example.com/v1",
			Model:    "gpt-x",
			Params:   json.RawMessage(`{"temperature":0.5}`),
		},
		{
			ID:       "stt",
			Type:     engines.EngineSTT,
			Engine:   "openai",
			Endpoint: "https://stt.example.com/v1",
			Model:    "whisper",
			Params:   json.RawMessage(`{}`),
		},
		{
			ID:       "tts",
			Type:     engines.EngineTTS,
			Engine:   "omnivoice",
			Endpoint: "http://127.0.0.1:8080",
		},
		{
			ID:       "dec",
			Type:     engines.EngineDecision,
			Engine:   "decisions",
			Endpoint: "https://router.example.com/v1",
			Model:    "jev-1",
			Params:   json.RawMessage(`{"confidence_threshold":0.7}`),
		},
	}
	backend.statuses["LILY_LLM_MAIN"] = ports.SecretStatus{
		Ref:              "LILY_LLM_MAIN",
		HasSecret:        true,
		Source:           ports.SecretSourceKeyring,
		KeyringStored:    true,
		KeyringAvailable: true,
	}
	backend.statuses["LILY_STT_STT"] = ports.SecretStatus{
		Ref:              "LILY_STT_STT",
		HasSecret:        true,
		Source:           ports.SecretSourceKeyring,
		KeyringStored:    true,
		KeyringAvailable: true,
	}
	backend.statuses["LILY_TTS_TTS"] = ports.SecretStatus{
		Ref:              "LILY_TTS_TTS",
		HasSecret:        false,
		Source:           ports.SecretSourceNone,
		KeyringAvailable: true,
	}
	backend.statuses["LILY_DECISION_DEC"] = ports.SecretStatus{
		Ref:              "LILY_DECISION_DEC",
		HasSecret:        true,
		Source:           ports.SecretSourceEnv,
		KeyringAvailable: true,
	}
	backend.keyringAvailable = true
	backend.enginesByKind[engines.EngineLLM] = []engines.Descriptor{{
		EngineID:     "openai",
		Type:         engines.EngineLLM,
		DisplayName:  "OpenAI-compatible",
		Description:  "Chat Completions",
		Capabilities: engines.Capabilities{Streaming: true},
		Params:       []engines.ParamSpec{},
	}}
	backend.enginesByKind[engines.EngineSTT] = []engines.Descriptor{{
		EngineID:    "openai",
		Type:        engines.EngineSTT,
		DisplayName: "OpenAI STT",
		Description: "Transcriptions",
		Params: []engines.ParamSpec{{
			Key:     "language",
			Label:   "Language",
			Help:    "Language hint",
			Kind:    engines.ParamString,
			Default: "",
		}},
	}}
	backend.enginesByKind[engines.EngineTTS] = []engines.Descriptor{{
		EngineID:    "omnivoice",
		Type:        engines.EngineTTS,
		DisplayName: "OmniVoice",
		Description: "Local TTS",
		Capabilities: engines.Capabilities{
			Streaming:        true,
			Languages:        []string{"ru"},
			SampleRates:      []int{24000},
			Formats:          []string{"pcm", "wav"},
			SoundTags:        []string{"[laughter]", "[sigh]"},
			MaxContextTokens: 4096,
		},
		Params: []engines.ParamSpec{{
			Key:      "response_format",
			Label:    "Response format",
			Help:     "Only WAV",
			Kind:     engines.ParamEnum,
			Required: true,
			Default:  "wav",
			Enum:     []engines.ParamOption{{Value: "wav", Label: "WAV"}},
			Min:      floatPtr(0),
			Max:      floatPtr(1),
			Step:     floatPtr(0.05),
		}},
	}}
	backend.enginesByKind[engines.EngineDecision] = []engines.Descriptor{{
		EngineID:    "decisions",
		Type:        engines.EngineDecision,
		DisplayName: "Decisions API",
		Description: "Choice API",
		Params: []engines.ParamSpec{{
			Key:     "confidence_threshold",
			Label:   "Confidence threshold",
			Help:    "Below falls back to yield",
			Kind:    engines.ParamNumber,
			Default: 0.5,
			Min:     floatPtr(0),
			Max:     floatPtr(1),
			Step:    floatPtr(0.05),
		}},
	}}

	svc := ui.NewProfilesService(backend)
	snapshot, err := svc.GetProfiles()
	require.NoError(t, err)
	require.Len(t, snapshot.Profiles, 4)
	require.Len(t, snapshot.Engines, 4)
	require.True(t, snapshot.KeyringAvailable)

	main := snapshot.Profiles[0]
	require.Equal(t, "main", main.ID)
	require.Equal(t, "llm", main.Type)
	require.Equal(t, "openai", main.Engine)
	require.Equal(t, "https://api.example.com/v1", main.Endpoint)
	require.Equal(t, "gpt-x", main.Model)
	require.Equal(t, "LILY_LLM_MAIN", main.SecretRef)
	require.True(t, main.HasSecret)
	require.Equal(t, "keyring", main.SecretSource)
	require.True(t, main.KeyringStored)
	require.True(t, main.KeyringAvailable)
	require.Equal(t, map[string]any{"temperature": 0.5}, main.Params)

	stt := snapshot.Profiles[1]
	require.Equal(t, "LILY_STT_STT", stt.SecretRef)
	require.True(t, stt.HasSecret)
	require.Equal(t, map[string]any{}, stt.Params)

	tts := snapshot.Profiles[2]
	require.Equal(t, "LILY_TTS_TTS", tts.SecretRef)
	require.False(t, tts.HasSecret)
	require.Equal(t, "none", tts.SecretSource)
	require.False(t, tts.KeyringStored)
	require.True(t, tts.KeyringAvailable)
	require.NotNil(t, tts.Params)
	require.Empty(t, tts.Params)

	dec := snapshot.Profiles[3]
	require.Equal(t, "decision", dec.Type)
	require.True(t, dec.HasSecret)
	require.Equal(t, "env", dec.SecretSource)
	require.False(t, dec.KeyringStored)
	require.Equal(t, map[string]any{"confidence_threshold": 0.7}, dec.Params)

	require.Equal(t, 1, backend.statusLog["LILY_LLM_MAIN"])
	require.Equal(t, 1, backend.statusLog["LILY_STT_STT"])
	require.Equal(t, 1, backend.statusLog["LILY_TTS_TTS"])
	require.Equal(t, 1, backend.statusLog["LILY_DECISION_DEC"])
	require.Zero(t, backend.statusLog[""])

	require.Equal(t, ui.EngineDescriptor{
		ID:          "openai",
		Type:        "llm",
		DisplayName: "OpenAI-compatible",
		Description: "Chat Completions",
		Capabilities: ui.EngineCapabilities{
			Streaming:   true,
			Languages:   []string{},
			Voices:      []string{},
			SampleRates: []int{},
			Formats:     []string{},
			SoundTags:   []string{},
		},
		Params: []ui.ParamSpec{},
	}, snapshot.Engines[0])
	require.Equal(t, ui.EngineCapabilities{
		Streaming:        true,
		Languages:        []string{"ru"},
		Voices:           []string{},
		SampleRates:      []int{24000},
		Formats:          []string{"pcm", "wav"},
		SoundTags:        []string{"[laughter]", "[sigh]"},
		MaxContextTokens: 4096,
	}, snapshot.Engines[2].Capabilities)
	require.Equal(t, ui.EngineCapabilities{
		Languages:   []string{},
		Voices:      []string{},
		SampleRates: []int{},
		Formats:     []string{},
		SoundTags:   []string{},
	}, snapshot.Engines[3].Capabilities)
	require.Equal(t, []ui.ParamSpec{{
		Key:     "confidence_threshold",
		Label:   "Confidence threshold",
		Help:    "Below falls back to yield",
		Kind:    "number",
		Default: 0.5,
		Min:     floatPtr(0),
		Max:     floatPtr(1),
		Step:    floatPtr(0.05),
	}}, snapshot.Engines[3].Params)
	require.Equal(t, []ui.ParamOption{{Value: "wav", Label: "WAV"}}, snapshot.Engines[2].Params[0].Enum)
	require.Equal(t, 0.0, *snapshot.Engines[2].Params[0].Min)

	payload, err := json.Marshal(snapshot)
	require.NoError(t, err)
	var decoded map[string]any
	require.NoError(t, json.Unmarshal(payload, &decoded))
	profilesJSON, ok := decoded["profiles"].([]any)
	require.True(t, ok)
	require.Len(t, profilesJSON, 4)
	firstProfile, ok := profilesJSON[0].(map[string]any)
	require.True(t, ok)
	require.Contains(t, firstProfile, "secretRef")
	require.Contains(t, firstProfile, "hasSecret")
	require.Contains(t, firstProfile, "secretSource")
	require.Contains(t, firstProfile, "keyringStored")
	require.Contains(t, firstProfile, "keyringAvailable")
	require.NotContains(t, firstProfile, "secret_value")
	require.Equal(t, true, decoded["keyringAvailable"])
	enginesJSON, ok := decoded["engines"].([]any)
	require.True(t, ok)
	decisionEngine, ok := enginesJSON[3].(map[string]any)
	require.True(t, ok)
	require.Contains(t, decisionEngine, "displayName")
	require.Contains(t, decisionEngine, "description")
	require.Contains(t, decisionEngine, "capabilities")
	decisionCaps, ok := decisionEngine["capabilities"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, []any{}, decisionCaps["languages"])
	require.Equal(t, []any{}, decisionCaps["voices"])
	require.Equal(t, []any{}, decisionCaps["sampleRates"])
	require.Equal(t, []any{}, decisionCaps["formats"])
	require.Equal(t, []any{}, decisionCaps["soundTags"])
	ttsEngine, ok := enginesJSON[2].(map[string]any)
	require.True(t, ok)
	ttsCaps, ok := ttsEngine["capabilities"].(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, ttsCaps["streaming"])
	require.Equal(t, []any{"ru"}, ttsCaps["languages"])
	require.Equal(t, []any{}, ttsCaps["voices"])
	require.Equal(t, []any{float64(24000)}, ttsCaps["sampleRates"])
	require.Equal(t, []any{"pcm", "wav"}, ttsCaps["formats"])
	require.Equal(t, []any{"[laughter]", "[sigh]"}, ttsCaps["soundTags"])
	require.Equal(t, float64(4096), ttsCaps["maxContextTokens"])
	paramJSON, ok := decisionEngine["params"].([]any)[0].(map[string]any)
	require.True(t, ok)
	for _, key := range []string{"key", "label", "help", "kind", "required", "default", "min", "max", "step"} {
		require.Contains(t, paramJSON, key)
	}
}

func TestProfilesServiceGetProfilesErrors(t *testing.T) {
	boom := errors.New("boom")
	tests := []struct {
		name    string
		prepare func(backend *fakeProfilesBackend)
		wantErr error
		wantMsg string
	}{
		{
			name: "list profiles error",
			prepare: func(backend *fakeProfilesBackend) {
				backend.listProfilesErr = boom
			},
			wantErr: boom,
			wantMsg: "ui: list profiles",
		},
		{
			name: "list engines error",
			prepare: func(backend *fakeProfilesBackend) {
				backend.listEnginesErr[engines.EngineTTS] = boom
			},
			wantErr: boom,
			wantMsg: "ui: list tts engines",
		},
		{
			name: "corrupt profile params",
			prepare: func(backend *fakeProfilesBackend) {
				backend.profiles = []engines.Profile{{
					ID:     "p",
					Type:   engines.EngineLLM,
					Engine: "openai",
					Params: json.RawMessage(`{`),
				}}
			},
			wantMsg: "ui: decode profile params",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			backend := newFakeProfilesBackend()
			tc.prepare(backend)
			svc := ui.NewProfilesService(backend)
			_, err := svc.GetProfiles()
			require.Error(t, err)
			require.Contains(t, err.Error(), tc.wantMsg)
			if tc.wantErr != nil {
				require.ErrorIs(t, err, tc.wantErr)
			}
		})
	}
}

func TestProfilesServiceGetProfilesDegradesFailedSecretStatus(t *testing.T) {
	backend := newFakeProfilesBackend()
	backend.keyringAvailable = true
	backend.profiles = []engines.Profile{
		{
			ID:     "main",
			Type:   engines.EngineLLM,
			Engine: "openai",
		},
		{
			ID:     "stt",
			Type:   engines.EngineSTT,
			Engine: "openai",
		},
	}
	backend.statusErrs["LILY_LLM_MAIN"] = ports.ErrSecretStoreUnavailable
	backend.statuses["LILY_STT_STT"] = ports.SecretStatus{
		Ref:              "LILY_STT_STT",
		HasSecret:        true,
		Source:           ports.SecretSourceKeyring,
		KeyringStored:    true,
		KeyringAvailable: true,
	}
	backend.enginesByKind[engines.EngineLLM] = []engines.Descriptor{{
		EngineID: "openai",
		Type:     engines.EngineLLM,
	}}

	svc := ui.NewProfilesService(backend)
	snapshot, err := svc.GetProfiles()
	require.NoError(t, err)
	require.True(t, snapshot.KeyringAvailable)
	require.Len(t, snapshot.Profiles, 2)
	require.Len(t, snapshot.Engines, 1)

	degraded := snapshot.Profiles[0]
	require.Equal(t, "main", degraded.ID)
	require.Equal(t, "LILY_LLM_MAIN", degraded.SecretRef)
	require.False(t, degraded.HasSecret)
	require.Equal(t, "none", degraded.SecretSource)
	require.False(t, degraded.KeyringStored)
	require.False(t, degraded.KeyringAvailable)

	intact := snapshot.Profiles[1]
	require.Equal(t, "LILY_STT_STT", intact.SecretRef)
	require.True(t, intact.HasSecret)
	require.Equal(t, "keyring", intact.SecretSource)
	require.True(t, intact.KeyringStored)
	require.True(t, intact.KeyringAvailable)

	require.Equal(t, 1, backend.statusLog["LILY_LLM_MAIN"])
	require.Equal(t, 1, backend.statusLog["LILY_STT_STT"])
}

func TestProfilesServiceCreateProfile(t *testing.T) {
	backend := newFakeProfilesBackend()
	backend.statuses["LILY_DECISION_NEW_PROFILE"] = ports.SecretStatus{
		Ref:              "LILY_DECISION_NEW_PROFILE",
		HasSecret:        true,
		Source:           ports.SecretSourceKeyring,
		KeyringStored:    true,
		KeyringAvailable: true,
	}
	backend.createFn = func(p engines.Profile) (engines.Profile, error) {
		p.Params = json.RawMessage(`{"confidence_threshold":0.5}`)
		return p, nil
	}
	svc := ui.NewProfilesService(backend)

	created, err := svc.CreateProfile(ui.ProfileInput{
		ID:       "new-profile",
		Type:     "decision",
		Engine:   "decisions",
		Endpoint: "https://router.example.com/v1",
		Model:    "jev-1",
		Params:   map[string]any{"confidence_threshold": 0.5},
	})
	require.NoError(t, err)
	require.Equal(t, "new-profile", created.ID)
	require.Equal(t, "decision", created.Type)
	require.Equal(t, "decisions", created.Engine)
	require.Equal(t, "LILY_DECISION_NEW_PROFILE", created.SecretRef)
	require.True(t, created.HasSecret)
	require.Equal(t, "keyring", created.SecretSource)
	require.True(t, created.KeyringStored)
	require.True(t, created.KeyringAvailable)
	require.Equal(t, map[string]any{"confidence_threshold": 0.5}, created.Params)

	require.Len(t, backend.created, 1)
	received := backend.created[0]
	require.Equal(t, engines.ProfileID("new-profile"), received.ID)
	require.Equal(t, engines.EngineDecision, received.Type)
	require.Equal(t, engines.EngineID("decisions"), received.Engine)
	require.JSONEq(t, `{"confidence_threshold":0.5}`, string(received.Params))
	require.Equal(t, 1, backend.statusLog["LILY_DECISION_NEW_PROFILE"])
}

func TestProfilesServiceCreateProfileKeylessDerivedStatus(t *testing.T) {
	backend := newFakeProfilesBackend()
	backend.statuses["LILY_STT_LOCAL"] = ports.SecretStatus{
		Ref:              "LILY_STT_LOCAL",
		HasSecret:        false,
		Source:           ports.SecretSourceNone,
		KeyringAvailable: true,
	}
	svc := ui.NewProfilesService(backend)

	created, err := svc.CreateProfile(ui.ProfileInput{
		ID:     "local",
		Type:   "stt",
		Engine: "openai",
	})
	require.NoError(t, err)
	require.Equal(t, "LILY_STT_LOCAL", created.SecretRef)
	require.False(t, created.HasSecret)
	require.Equal(t, "none", created.SecretSource)
	require.True(t, created.KeyringAvailable)
	require.NotNil(t, created.Params)
	require.Empty(t, created.Params)
	require.Equal(t, 1, backend.statusLog["LILY_STT_LOCAL"])
	require.Zero(t, backend.statusLog[""])
	require.Empty(t, backend.created[0].Params)
}

func TestProfilesServiceCreateProfileErrors(t *testing.T) {
	t.Run("encode params error", func(t *testing.T) {
		backend := newFakeProfilesBackend()
		svc := ui.NewProfilesService(backend)
		_, err := svc.CreateProfile(ui.ProfileInput{
			ID:     "bad",
			Type:   "llm",
			Engine: "openai",
			Params: map[string]any{"bad": func() {}},
		})
		require.ErrorContains(t, err, "ui: encode profile params")
		require.Empty(t, backend.created)
	})

	t.Run("backend validation error", func(t *testing.T) {
		backend := newFakeProfilesBackend()
		backend.createErr = engines.ErrInvalidProfileParams
		svc := ui.NewProfilesService(backend)
		_, err := svc.CreateProfile(ui.ProfileInput{ID: "p", Type: "llm", Engine: "openai"})
		require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
		require.Contains(t, err.Error(), "ui: create profile")
	})

	t.Run("secret status error degrades metadata", func(t *testing.T) {
		backend := newFakeProfilesBackend()
		backend.statusErr = ports.ErrSecretStoreUnavailable
		svc := ui.NewProfilesService(backend)
		created, err := svc.CreateProfile(ui.ProfileInput{
			ID:     "p",
			Type:   "llm",
			Engine: "openai",
		})
		require.NoError(t, err)
		require.Equal(t, "p", created.ID)
		require.Equal(t, "LILY_LLM_P", created.SecretRef)
		require.False(t, created.HasSecret)
		require.Equal(t, "none", created.SecretSource)
		require.False(t, created.KeyringStored)
		require.False(t, created.KeyringAvailable)
		require.NotNil(t, created.Params)
		require.Len(t, backend.created, 1)
	})
}

func TestProfilesServiceUpdateProfile(t *testing.T) {
	backend := newFakeProfilesBackend()
	backend.statuses["LILY_LLM_P"] = ports.SecretStatus{
		Ref:              "LILY_LLM_P",
		HasSecret:        true,
		Source:           ports.SecretSourceDotEnv,
		KeyringAvailable: true,
	}
	svc := ui.NewProfilesService(backend)

	updated, err := svc.UpdateProfile(ui.ProfileInput{
		ID:       "p",
		Type:     "llm",
		Engine:   "openai",
		Endpoint: "https://updated/v1",
		Model:    "m2",
		Params:   map[string]any{"language": "en"},
	})
	require.NoError(t, err)
	require.Equal(t, "p", updated.ID)
	require.Equal(t, "https://updated/v1", updated.Endpoint)
	require.Equal(t, "m2", updated.Model)
	require.Equal(t, "LILY_LLM_P", updated.SecretRef)
	require.Equal(t, "dotenv", updated.SecretSource)
	require.Equal(t, map[string]any{"language": "en"}, updated.Params)
	require.Len(t, backend.updated, 1)
	require.JSONEq(t, `{"language":"en"}`, string(backend.updated[0].Params))

	backend.updateErr = settingsdomain.ErrProfileNotFound
	_, err = svc.UpdateProfile(ui.ProfileInput{ID: "missing", Type: "llm", Engine: "openai"})
	require.ErrorIs(t, err, settingsdomain.ErrProfileNotFound)
	require.Contains(t, err.Error(), "ui: update profile")
}

func TestProfilesServiceUpdateProfileDegradesSecretStatusError(t *testing.T) {
	backend := newFakeProfilesBackend()
	backend.statusErr = ports.ErrSecretStoreUnavailable
	svc := ui.NewProfilesService(backend)

	updated, err := svc.UpdateProfile(ui.ProfileInput{
		ID:       "p",
		Type:     "llm",
		Engine:   "openai",
		Endpoint: "https://updated/v1",
		Model:    "m2",
	})
	require.NoError(t, err)
	require.Equal(t, "p", updated.ID)
	require.Equal(t, "https://updated/v1", updated.Endpoint)
	require.Equal(t, "LILY_LLM_P", updated.SecretRef)
	require.False(t, updated.HasSecret)
	require.Equal(t, "none", updated.SecretSource)
	require.False(t, updated.KeyringStored)
	require.False(t, updated.KeyringAvailable)
	require.Len(t, backend.updated, 1)
}

func TestProfilesServiceDeleteProfile(t *testing.T) {
	backend := newFakeProfilesBackend()
	svc := ui.NewProfilesService(backend)

	require.NoError(t, svc.DeleteProfile("llm", "p"))
	require.Len(t, backend.deletes, 1)
	require.Equal(t, engines.EngineLLM, backend.deletes[0].kind)
	require.Equal(t, engines.ProfileID("p"), backend.deletes[0].id)

	tests := []struct {
		kind string
		id   string
	}{
		{kind: "", id: "p"},
		{kind: "llm", id: ""},
		{kind: "  ", id: "p"},
		{kind: "llm", id: "   "},
	}
	for _, tc := range tests {
		err := svc.DeleteProfile(tc.kind, tc.id)
		require.ErrorIs(t, err, ui.ErrInvalidProfileKey)
	}
	require.Len(t, backend.deletes, 1)

	backend.deleteErr = settingsapp.ErrProfileInUse
	err := svc.DeleteProfile("llm", "used")
	require.ErrorIs(t, err, settingsapp.ErrProfileInUse)
	require.Contains(t, err.Error(), "ui: delete profile")
}

func TestProfilesServiceSecrets(t *testing.T) {
	t.Run("set secret maps status", func(t *testing.T) {
		backend := newFakeProfilesBackend()
		backend.setRes = ports.SecretStatus{
			Ref:              "KEY",
			HasSecret:        true,
			Source:           ports.SecretSourceKeyring,
			KeyringStored:    true,
			KeyringAvailable: true,
		}
		svc := ui.NewProfilesService(backend)
		status, err := svc.SetSecret("KEY", "super-secret-value")
		require.NoError(t, err)
		require.Equal(t, ui.SecretStatus{
			Ref:              "KEY",
			HasSecret:        true,
			Source:           "keyring",
			KeyringStored:    true,
			KeyringAvailable: true,
		}, status)
		require.Len(t, backend.sets, 1)
		require.Equal(t, "super-secret-value", backend.sets[0].value)
		payload, err := json.Marshal(status)
		require.NoError(t, err)
		require.NotContains(t, string(payload), "super-secret-value")
		require.JSONEq(t, `{
			"ref":"KEY",
			"hasSecret":true,
			"source":"keyring",
			"keyringStored":true,
			"keyringAvailable":true
		}`, string(payload))
	})

	t.Run("clear secret maps status and normalizes source", func(t *testing.T) {
		backend := newFakeProfilesBackend()
		backend.clearRes = ports.SecretStatus{Ref: "KEY"}
		svc := ui.NewProfilesService(backend)
		status, err := svc.ClearSecret("KEY")
		require.NoError(t, err)
		require.Equal(t, "KEY", status.Ref)
		require.False(t, status.HasSecret)
		require.Equal(t, "none", status.Source)
		require.Equal(t, []string{"KEY"}, backend.clears)
	})

	t.Run("errors propagate", func(t *testing.T) {
		backend := newFakeProfilesBackend()
		backend.setErr = ports.ErrSecretTooLarge
		svc := ui.NewProfilesService(backend)
		_, err := svc.SetSecret("KEY", "value")
		require.ErrorIs(t, err, ports.ErrSecretTooLarge)
		require.Contains(t, err.Error(), "ui: set secret")

		backend.clearErr = ports.ErrSecretStoreUnavailable
		_, err = svc.ClearSecret("KEY")
		require.ErrorIs(t, err, ports.ErrSecretStoreUnavailable)
		require.Contains(t, err.Error(), "ui: clear secret")
	})
}
