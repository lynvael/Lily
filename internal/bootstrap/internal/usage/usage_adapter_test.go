package usage

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	usageports "github.com/lynvael/Lily/internal/usage/ports"

	"github.com/stretchr/testify/require"

	convdomain "github.com/lynvael/Lily/internal/conversation/domain"
	convports "github.com/lynvael/Lily/internal/conversation/ports"
	"github.com/lynvael/Lily/internal/engines"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	settingsports "github.com/lynvael/Lily/internal/settings/ports"
	usageapp "github.com/lynvael/Lily/internal/usage/app"
	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

type fakeSettingsStore struct {
	settings settingsdomain.Settings
}

func (f *fakeSettingsStore) Load(context.Context) (settingsdomain.Settings, error) {
	return f.settings, nil
}

func (f *fakeSettingsStore) Save(context.Context, settingsdomain.Settings) error { return nil }

type fakeProfileStore struct {
	catalog settingsdomain.ProfileCatalog
}

func (f *fakeProfileStore) Load(context.Context) (settingsdomain.ProfileCatalog, error) {
	return f.catalog, nil
}

func (f *fakeProfileStore) Save(_ context.Context, catalog settingsdomain.ProfileCatalog) error {
	f.catalog = catalog
	return nil
}

type fakeEngineCatalog struct{}

func (fakeEngineCatalog) List(context.Context, engines.EngineType) ([]engines.Descriptor, error) {
	return nil, nil
}

func (fakeEngineCatalog) ValidateProfile(context.Context, engines.Profile) error { return nil }

type fakeSecretStore struct{}

func (fakeSecretStore) Status(context.Context, string) (settingsports.SecretStatus, error) {
	return settingsports.SecretStatus{Source: settingsports.SecretSourceNone}, nil
}

func (fakeSecretStore) KeyringAvailable(context.Context) bool     { return false }
func (fakeSecretStore) Set(context.Context, string, string) error { return nil }
func (fakeSecretStore) Delete(context.Context, string) error      { return nil }

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

type recordingUsageRepo struct {
	records   []usagedomain.Record
	appendErr error
}

func (r *recordingUsageRepo) Append(_ context.Context, records []usagedomain.Record) error {
	if r.appendErr != nil {
		return r.appendErr
	}
	r.records = append(r.records, records...)
	return nil
}

func (r *recordingUsageRepo) Summary(context.Context) (usagedomain.Summary, error) {
	return usagedomain.Summarize(r.records), nil
}

func (r *recordingUsageRepo) ListPage(_ context.Context, query usageports.PageQuery) (usageports.Page, error) {
	return usageports.Page{Records: append([]usagedomain.Record(nil), r.records...)}, nil
}

func (r *recordingUsageRepo) ListByMessageIDs(_ context.Context, messageIDs []string) ([]usagedomain.Record, error) {
	want := make(map[string]struct{}, len(messageIDs))
	for _, id := range messageIDs {
		want[id] = struct{}{}
	}
	out := make([]usagedomain.Record, 0)
	for _, rec := range r.records {
		if _, ok := want[rec.MessageID]; ok {
			out = append(out, rec)
		}
	}
	return out, nil
}

func (r *recordingUsageRepo) ListUnattributed(_ context.Context) ([]usagedomain.Record, error) {
	out := make([]usagedomain.Record, 0)
	for _, rec := range r.records {
		if rec.MessageID == "" {
			out = append(out, rec)
		}
	}
	return out, nil
}

func pricedCatalog() settingsdomain.ProfileCatalog {
	catalog := settingsdomain.NewProfileCatalog()
	profiles := []engines.Profile{
		{
			ID: "llm-1", Engine: "openai", Type: engines.EngineLLM,
			Endpoint: "http://llm", Model: "gpt-priced",
			Params: json.RawMessage(`{
				"price_input_per_mtok":3,
				"price_output_per_mtok":15,
				"price_cached_input_per_mtok":0.3,
				"price_cache_write_per_mtok":3.75
			}`),
		},
		{
			ID: "stt-1", Engine: "openai", Type: engines.EngineSTT,
			Endpoint: "http://stt", Model: "whisper-priced",
			Params: json.RawMessage(`{"price_per_minute":0.006}`),
		},
		{
			ID: "tts-1", Engine: "openai", Type: engines.EngineTTS,
			Endpoint: "http://tts", Model: "voice-priced",
			Params: json.RawMessage(`{"price_per_mchar":15}`),
		},
		{
			ID: "dec-1", Engine: "decisions", Type: engines.EngineDecision,
			Endpoint: "http://dec", Model: "jev-priced",
			Params: json.RawMessage(`{"price_input_per_mtok":1,"price_output_per_mtok":5}`),
		},
	}
	for _, profile := range profiles {
		if _, err := catalog.Add(profile); err != nil {
			panic(err)
		}
	}
	return catalog
}

func newUsageAdapterFixture(t *testing.T, repo *recordingUsageRepo) (*Adapter, *settingsapp.Service) {
	t.Helper()
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	settings, err := settingsdomain.RestoreSettings(settingsdomain.RestoreSettingsParams{
		DefaultModel: convdomain.ModelProfile{
			LLMProfile: "llm-1",
			Params:     convdomain.DefaultGenerationParams(),
		},
		STTProfile:          "stt-1",
		TTSProfile:          "tts-1",
		ArbiterProfileID:    "dec-1",
		PlaybackVolume:      1,
		BargeIn:             false,
		MicrophoneEnabled:   true,
		LilyVoiceEnabled:    true,
		NoiseSuppression:    true,
		NoiseSuppressionDb:  15,
		MicSensitivityDb:    -50,
		FragmentSilenceMs:   settingsdomain.DefaultFragmentSilenceMs,
		SendSilenceMs:       settingsdomain.DefaultSendSilenceMs,
		TTSPhraseLimitRunes: 120,
		PreserveThinking:    true,
		UpdatedAt:           now,
	})
	require.NoError(t, err)
	settingsSvc := settingsapp.New(
		&fakeSettingsStore{settings: settings},
		&fakeProfileStore{catalog: pricedCatalog()},
		&fakeEngineCatalog{},
		&fakeSecretStore{},
		settingsapp.WithLogger(discardLogger()),
	)
	require.NoError(t, settingsSvc.Load(context.Background()))
	usageSvc := usageapp.NewService(repo, usageapp.WithClock(func() time.Time { return now }))
	adapter := New(usageSvc, settingsSvc, discardLogger())
	adapter.now = func() time.Time { return now }
	return adapter, settingsSvc
}

func TestUsageAdapterRecordUsageMapsPricingAndTool(t *testing.T) {
	ctx := context.Background()
	repo := &recordingUsageRepo{}
	adapter, settingsSvc := newUsageAdapterFixture(t, repo)

	messageID := convdomain.MessageID("msg_test")
	entries := []convports.UsageEntry{
		{
			Kind:     convdomain.UsageKindLLM,
			Outcome:  convdomain.UsageOutcomeOK,
			Duration: 1200 * time.Millisecond,
			TTFT:     200 * time.Millisecond,
			Tokens: convports.TokenUsage{
				PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 9999,
				CachedPromptTokens: 100, CacheWriteTokens: 50, ReasoningTokens: 20,
			},
			TokensKnown: true,
		},
		{
			Kind: convdomain.UsageKindTool, Tool: "create_conversation",
			Outcome: convdomain.UsageOutcomeFailed, Duration: 40 * time.Millisecond,
		},
	}
	require.NoError(t, adapter.RecordUsage(ctx, messageID, entries))
	require.Len(t, repo.records, 2)

	llm := repo.records[0]
	require.Regexp(t, `^use_`, llm.ID)
	require.Equal(t, "msg_test", llm.MessageID)
	require.Equal(t, usagedomain.KindLLM, llm.Kind)
	require.Equal(t, "llm-1", llm.ProfileID)
	require.Equal(t, "gpt-priced", llm.Model)
	require.Equal(t, usagedomain.OutcomeOK, llm.Outcome)
	require.Equal(t, int64(1200), llm.DurationMs)
	require.NotNil(t, llm.TTFTMs)
	require.Equal(t, int64(200), *llm.TTFTMs)
	require.True(t, llm.TokensKnown)
	require.Equal(t, usagedomain.TokenUsage{
		PromptTokens: 1000, CompletionTokens: 200, TotalTokens: 1200,
		CachedPromptTokens: 100, CacheWriteTokens: 50, ReasoningTokens: 20,
	}, llm.Tokens)
	require.NotNil(t, llm.Pricing)
	require.Equal(t, 3.0, *llm.Pricing.InputPerMTok)
	require.NotNil(t, llm.CostMicros)
	require.Equal(t, int64(5768), *llm.CostMicros)

	tool := repo.records[1]
	require.Equal(t, usagedomain.KindTool, tool.Kind)
	require.Equal(t, "create_conversation", tool.Tool)
	require.Equal(t, "msg_test", tool.MessageID)
	require.Empty(t, tool.ProfileID, "profile metadata is only attached to LLM entries")
	require.Empty(t, tool.Model)
	require.Nil(t, tool.Pricing)
	require.Nil(t, tool.CostMicros)
	require.False(t, tool.TokensKnown)
	require.Equal(t, int64(40), tool.DurationMs)
	require.Equal(t, usagedomain.OutcomeFailed, tool.Outcome)

	// Snapshot immutability: editing the profile changes only later records.
	updated := engines.Profile{
		ID: "llm-1", Engine: "openai", Type: engines.EngineLLM,
		Endpoint: "http://llm", Model: "gpt-priced",
		Params: json.RawMessage(`{"price_input_per_mtok":99,"price_output_per_mtok":15}`),
	}
	_, err := settingsSvc.UpdateProfile(ctx, updated)
	require.NoError(t, err)
	require.NoError(t, adapter.RecordUsage(ctx, messageID, entries[:1]))
	require.Len(t, repo.records, 3)
	second := repo.records[2]
	require.NotNil(t, second.Pricing)
	require.Equal(t, 99.0, *second.Pricing.InputPerMTok)
	require.NotEqual(t, *llm.CostMicros, *second.CostMicros)
	require.Equal(t, 3.0, *llm.Pricing.InputPerMTok)
}

func TestUsageAdapterSpeechAndDecision(t *testing.T) {
	ctx := context.Background()
	repo := &recordingUsageRepo{}
	adapter, _ := newUsageAdapterFixture(t, repo)

	require.NoError(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{
		Kind:      voiceports.UsageKindSTT,
		SessionID: "vs_1",
		ProfileID: "stt-1",
		Outcome:   voiceports.UsageOutcomeOK,
		Duration:  400 * time.Millisecond,
		AudioIn:   60 * time.Second,
	}))
	require.NoError(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{
		Kind:      voiceports.UsageKindTTS,
		SessionID: "vs_1",
		ProfileID: "tts-1",
		Outcome:   voiceports.UsageOutcomeCancelled,
		TTFT:      250 * time.Millisecond,
		TTFTKnown: true,
		CharsIn:   100,
		AudioOut:  500 * time.Millisecond,
	}))
	require.NoError(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{
		Kind:      voiceports.UsageKindTTS,
		SessionID: "vs_1",
		ProfileID: "tts-missing",
		Outcome:   voiceports.UsageOutcomeFailed,
		CharsIn:   10,
	}))
	require.NoError(t, adapter.RecordDecisionUsage(ctx, voiceports.DecisionUsageEntry{
		Kind:      voiceports.UsageKindDecision,
		SessionID: "vs_1",
		ProfileID: "dec-1",
		Outcome:   voiceports.UsageOutcomeOK,
		Duration:  700 * time.Millisecond,
		Tokens: voiceports.DecisionTokenUsage{
			PromptTokens: 100, CompletionTokens: 20, TotalTokens: 120,
			CachedPromptTokens: 10, ReasoningTokens: 5,
		},
		TokensKnown: true,
	}))
	require.NoError(t, adapter.RecordDecisionUsage(ctx, voiceports.DecisionUsageEntry{
		Kind:        voiceports.UsageKindDecision,
		SessionID:   "vs_1",
		ProfileID:   "dec-1",
		Outcome:     voiceports.UsageOutcomeFailed,
		TokensKnown: false,
	}))
	require.Len(t, repo.records, 5)

	stt := repo.records[0]
	require.Equal(t, usagedomain.KindSTT, stt.Kind)
	require.Equal(t, "whisper-priced", stt.Model)
	require.Equal(t, int64(60_000), stt.AudioInMs)
	require.Equal(t, int64(400), stt.DurationMs)
	require.Nil(t, stt.TTFTMs)
	require.NotNil(t, stt.CostMicros)
	require.Equal(t, int64(6000), *stt.CostMicros)
	require.NotNil(t, stt.Pricing)
	require.Equal(t, 0.006, *stt.Pricing.PerMinute)

	tts := repo.records[1]
	require.Equal(t, usagedomain.KindTTS, tts.Kind)
	require.Equal(t, "voice-priced", tts.Model)
	require.Equal(t, 100, tts.CharsIn)
	require.Equal(t, int64(500), tts.AudioOutMs)
	require.NotNil(t, tts.TTFTMs)
	require.Equal(t, int64(250), *tts.TTFTMs)
	require.Equal(t, usagedomain.OutcomeCancelled, tts.Outcome)
	require.Equal(t, int64(1500), *tts.CostMicros)

	unpricedTTS := repo.records[2]
	require.Equal(t, "tts-missing", unpricedTTS.ProfileID)
	require.Empty(t, unpricedTTS.Model)
	require.Nil(t, unpricedTTS.Pricing)
	require.Nil(t, unpricedTTS.CostMicros)
	require.Nil(t, unpricedTTS.TTFTMs)

	decision := repo.records[3]
	require.Equal(t, usagedomain.KindDecision, decision.Kind)
	require.Equal(t, "jev-priced", decision.Model)
	require.Equal(t, int64(700), decision.DurationMs)
	require.True(t, decision.TokensKnown)
	require.Equal(t, 120, decision.Tokens.TotalTokens)
	require.Equal(t, int64(200), *decision.CostMicros)

	unpricedDecision := repo.records[4]
	require.False(t, unpricedDecision.TokensKnown)
	require.Nil(t, unpricedDecision.CostMicros)
}

func TestUsageAdapterVoiceAttributionAndDecisionDetail(t *testing.T) {
	ctx := context.Background()
	repo := &recordingUsageRepo{}
	adapter, _ := newUsageAdapterFixture(t, repo)

	require.NoError(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{
		Kind:      voiceports.UsageKindSTT,
		MessageID: "msg_user_1",
		SessionID: "vs_1",
		ProfileID: "stt-1",
		Outcome:   voiceports.UsageOutcomeOK,
		Duration:  400 * time.Millisecond,
		AudioIn:   60 * time.Second,
	}))
	require.NoError(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{
		Kind:      voiceports.UsageKindTTS,
		MessageID: "msg_reply_1",
		SessionID: "vs_1",
		ProfileID: "tts-1",
		Outcome:   voiceports.UsageOutcomeOK,
		TTFT:      100 * time.Millisecond,
		TTFTKnown: true,
		CharsIn:   10,
		AudioOut:  500 * time.Millisecond,
	}))

	confidence := 0.82
	threshold := 0.5
	rawResponse := json.RawMessage(`{"id":"resp_1","answers":{"interruption_decision":{"choice":"retort"}}}`)
	detail := &voiceports.DecisionDetail{
		QuestionKey:   "interruption_decision",
		ModelChoice:   "retort",
		Confidence:    &confidence,
		Threshold:     &threshold,
		Probabilities: map[string]float64{"yield": 0.18, "retort": 0.82},
		ResponseID:    "resp_1",
		Model:         "typesafe/jev-1.16",
		Provider:      "TypeSafe",
		Effective:     "retort",
		Fallback:      "",
		Response:      rawResponse,
	}
	require.NoError(t, adapter.RecordDecisionUsage(ctx, voiceports.DecisionUsageEntry{
		Kind:        voiceports.UsageKindDecision,
		MessageID:   "msg_reply_1",
		SessionID:   "vs_1",
		ProfileID:   "dec-1",
		Outcome:     voiceports.UsageOutcomeOK,
		Duration:    700 * time.Millisecond,
		Tokens:      voiceports.DecisionTokenUsage{PromptTokens: 10, CompletionTokens: 2},
		TokensKnown: true,
		Detail:      detail,
	}))
	require.NoError(t, adapter.RecordDecisionUsage(ctx, voiceports.DecisionUsageEntry{
		Kind:      voiceports.UsageKindDecision,
		SessionID: "vs_1",
		ProfileID: "dec-1",
		Outcome:   voiceports.UsageOutcomeFailed,
		Detail: &voiceports.DecisionDetail{
			QuestionKey: "interruption_decision",
			Effective:   "yield",
			Fallback:    "low_confidence",
		},
	}))
	require.Len(t, repo.records, 4)

	stt := repo.records[0]
	require.Equal(t, "msg_user_1", stt.MessageID)
	require.Equal(t, usagedomain.KindSTT, stt.Kind)
	require.Equal(t, int64(60_000), stt.AudioInMs)
	require.Nil(t, stt.Detail)

	tts := repo.records[1]
	require.Equal(t, "msg_reply_1", tts.MessageID)
	require.Equal(t, usagedomain.KindTTS, tts.Kind)
	require.Equal(t, 10, tts.CharsIn)
	require.Nil(t, tts.Detail)

	decision := repo.records[2]
	require.Equal(t, "msg_reply_1", decision.MessageID)
	require.Equal(t, usagedomain.KindDecision, decision.Kind)
	require.NotNil(t, decision.Detail)
	require.Equal(t, "interruption_decision", decision.Detail.QuestionKey)
	require.Equal(t, "retort", decision.Detail.ModelChoice)
	require.NotNil(t, decision.Detail.Confidence)
	require.Equal(t, 0.82, *decision.Detail.Confidence)
	require.NotNil(t, decision.Detail.Threshold)
	require.Equal(t, 0.5, *decision.Detail.Threshold)
	require.Equal(t, map[string]float64{"yield": 0.18, "retort": 0.82}, decision.Detail.Probabilities)
	require.Empty(t, decision.Detail.Refusal)
	require.Equal(t, "resp_1", decision.Detail.ResponseID)
	require.Equal(t, "typesafe/jev-1.16", decision.Detail.Model)
	require.Equal(t, "TypeSafe", decision.Detail.Provider)
	require.Equal(t, "retort", decision.Detail.Effective)
	require.Empty(t, decision.Detail.Fallback)
	require.JSONEq(t, string(rawResponse), string(decision.Detail.Response))

	// The adapter snapshots the detail instead of aliasing caller values.
	*detail.Confidence = 0.1
	detail.Probabilities["yield"] = 0.9
	detail.Response[0] = '['
	require.Equal(t, 0.82, *decision.Detail.Confidence)
	require.Equal(t, 0.18, decision.Detail.Probabilities["yield"])
	require.Equal(t, byte('{'), decision.Detail.Response[0])

	unattributed := repo.records[3]
	require.Empty(t, unattributed.MessageID)
	require.NotNil(t, unattributed.Detail)
	require.Equal(t, "yield", unattributed.Detail.Effective)
	require.Equal(t, "low_confidence", unattributed.Detail.Fallback)
	require.Nil(t, unattributed.Detail.Response)
}

func TestUsageAdapterMappingErrorsAndRepoFailure(t *testing.T) {
	ctx := context.Background()
	repo := &recordingUsageRepo{}
	adapter, _ := newUsageAdapterFixture(t, repo)

	require.Error(t, adapter.RecordUsage(ctx, "msg_1", []convports.UsageEntry{{Kind: "bogus", Outcome: convdomain.UsageOutcomeOK}}))
	require.Error(t, adapter.RecordUsage(ctx, "msg_1", []convports.UsageEntry{{Kind: convdomain.UsageKindLLM, Outcome: "bogus"}}))
	require.Error(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{Kind: "bogus"}))
	require.Error(t, adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{Kind: voiceports.UsageKindSTT, Outcome: "bogus"}))
	require.Error(t, adapter.RecordDecisionUsage(ctx, voiceports.DecisionUsageEntry{Kind: voiceports.UsageKindTTS, Outcome: voiceports.UsageOutcomeOK}))
	require.Error(t, adapter.RecordDecisionUsage(ctx, voiceports.DecisionUsageEntry{Outcome: "bogus"}))

	require.NoError(t, adapter.RecordUsage(ctx, "msg_1", nil))

	repo.appendErr = errors.New("disk full")
	err := adapter.RecordSpeechUsage(ctx, voiceports.SpeechUsageEntry{
		Kind: voiceports.UsageKindSTT, SessionID: "vs_1",
		ProfileID: "stt-1", Outcome: voiceports.UsageOutcomeOK,
	})
	require.ErrorIs(t, err, repo.appendErr)
}
