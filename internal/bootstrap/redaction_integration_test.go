//go:build integration

package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	arbiterdecision "github.com/lynvael/Lily/adapters/arbiter/decision"
	"github.com/lynvael/Lily/internal/engines"
	voiceports "github.com/lynvael/Lily/internal/voice/ports"
)

func TestSecretRedactionIntegration(t *testing.T) {
	loadIntegrationConfig(t)

	const dummySecret = "integration-dummy-secret-token-42"
	cfg := &integrationConfig{
		Secrets: map[string]string{"LILY_DECISION_DUMMY": dummySecret},
		path:    "test",
	}

	rawFailure := "decisions: choice \"" + dummySecret + "\" is not an allowed option"
	safeFailure := integrationRedactSecrets(cfg, rawFailure)
	require.NotContains(t, safeFailure, dummySecret)
	require.Contains(t, safeFailure, "[redacted]")

	var logBuf bytes.Buffer
	logger := newIntegrationLogger(&logBuf, integrationSecretValues(cfg))
	logger.Error("provider failure", "error", rawFailure)
	logged := logBuf.String()
	require.NotContains(t, logged, dummySecret)
	require.Contains(t, logged, "[redacted]")

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w,
			`{"id":"resp_1","model":"mock","provider":"Mock","answers":{"interruption_decision":`+
				`{"type":"choice","choice":"`+dummySecret+`","confidence":0.9}}}`,
		)
	}))
	defer server.Close()

	profile := engines.Profile{
		ID:       "dummy",
		Engine:   "decisions",
		Type:     engines.EngineDecision,
		Endpoint: server.URL,
		Model:    "mock",
	}
	var adapterLog bytes.Buffer
	model, err := newIntegrationRegistries(t).decision.Build(context.Background(), profile, engines.BuildDeps{
		HTTPClient: server.Client(),
		Logger:     newIntegrationLogger(&adapterLog, integrationSecretValues(cfg)),
		Secrets:    &integrationSecretResolver{values: cfg.Secrets},
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = model.Close() })

	_, err = model.Decide(context.Background(), voiceports.DecisionRequest{
		State: json.RawMessage(`{"userPhrase":"wait"}`),
		Question: voiceports.DecisionQuestion{
			Key:     arbiterdecision.DecisionKey,
			Prompt:  "Choose one outcome.",
			Options: []string{voiceports.DecisionKeyYield, voiceports.DecisionKeyContinue, voiceports.DecisionKeyRetort},
		},
	})
	require.Error(t, err)
	require.True(t, strings.Contains(err.Error(), dummySecret), "stub must echo the token in the adapter error")
	safeAdapterError := integrationRedactSecrets(cfg, err.Error())
	require.NotContains(t, safeAdapterError, dummySecret)
	require.Contains(t, safeAdapterError, "[redacted]")
	require.NotContains(t, adapterLog.String(), dummySecret)
}
