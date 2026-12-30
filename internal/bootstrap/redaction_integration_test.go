//go:build integration

package bootstrap

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/audio"
	"github.com/lynvael/Lily/internal/engines"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
)

type integrationSecretLogValuer string

func (v integrationSecretLogValuer) LogValue() slog.Value {
	return slog.StringValue(string(v))
}

func TestSecretRedactionIntegration(t *testing.T) {
	loadIntegrationConfig(t)

	const dummySecret = "integration-dummy-secret-token-42"
	cfg := &integrationConfig{
		Secrets: map[string]string{"LILY_DECISION_DUMMY": dummySecret},
		path:    "test",
	}

	rawFailure := "decisions: choice \"" + dummySecret + "\" is not an allowed option"
	safeFailure := integrationRedactSecrets(cfg, rawFailure)
	requireIntegrationTextNotContains(t, safeFailure, dummySecret, "safe failure leaked the secret token")
	requireIntegrationTextContains(t, safeFailure, "[redacted]", "safe failure was not redacted")

	var logBuf bytes.Buffer
	logger := newIntegrationLogger(&logBuf, integrationSecretValues(cfg))
	logger.Error("provider failure", "error", rawFailure)
	logged := logBuf.String()
	requireIntegrationTextNotContains(t, logged, dummySecret, "log output leaked the secret token")
	requireIntegrationTextContains(t, logged, "[redacted]", "log output was not redacted")

	t.Run("malformed profile parameter diagnostic redacts secrets", func(t *testing.T) {
		malformed := &integrationConfig{
			path: "malformed.json",
			Profiles: []engines.Profile{{
				ID:       "dummy",
				Engine:   "openai",
				Type:     engines.EngineLLM,
				Endpoint: "https://example.invalid/v1",
				Model:    "mock",
				Params:   json.RawMessage(fmt.Sprintf(`{%q:true}`, dummySecret)),
			}},
			Secrets: map[string]string{"LILY_LLM_DUMMY": dummySecret},
		}
		validationErr := malformed.validateProfiles(context.Background(), t.TempDir())
		require.Error(t, validationErr)
		requireIntegrationTextContains(t, validationErr.Error(), dummySecret, "raw diagnostic did not include the secret token")
		requireIntegrationTextContains(t, validationErr.Error(), "unknown parameter", "unexpected validation error")
		failure := integrationConfigFailure(malformed, validationErr)
		requireIntegrationTextNotContains(t, failure, dummySecret, "formatted diagnostic leaked the secret token")
		requireIntegrationTextContains(t, failure, "[redacted]", "formatted diagnostic was not redacted")
	})

	t.Run("config path containing secret is redacted", func(t *testing.T) {
		malformed := &integrationConfig{
			path: filepath.Join("scratch", dummySecret, "integration.json"),
			Profiles: []engines.Profile{{
				ID:     "dummy",
				Engine: "openai",
				Type:   engines.EngineLLM,
				Model:  "mock",
			}},
			Secrets: map[string]string{"LILY_LLM_DUMMY": dummySecret},
		}
		validationErr := malformed.validateProfiles(context.Background(), t.TempDir())
		require.Error(t, validationErr)
		requireIntegrationTextNotContains(t, validationErr.Error(), dummySecret, "validation error leaked the secret token")
		failure := integrationConfigFailure(malformed, validationErr)
		requireIntegrationTextNotContains(t, failure, dummySecret, "formatted path diagnostic leaked the secret token")
		requireIntegrationTextContains(t, failure, "[redacted]", "formatted path diagnostic was not redacted")
	})

	t.Run("digit-only secret in version diagnostic is redacted", func(t *testing.T) {
		malformed := &integrationConfig{
			path:    "integration.json",
			Version: 7,
			Secrets: map[string]string{"LILY_DECISION_DUMMY": "7"},
		}
		versionErr := malformed.validateVersion()
		require.Error(t, versionErr)
		requireIntegrationTextContains(t, versionErr.Error(), "got 7", "unexpected version diagnostic")
		failure := integrationConfigFailure(malformed, versionErr)
		requireIntegrationTextNotContains(t, failure, "7", "formatted version diagnostic leaked the secret")
		requireIntegrationTextContains(t, failure, "got [redacted]", "formatted version diagnostic was not redacted")
	})

	t.Run("backslash secret is redacted before slog escaping", func(t *testing.T) {
		const backslashSecret = `dummy\token\42`
		escapedOnce := strings.ReplaceAll(backslashSecret, `\`, `\\`)
		escapedTwice := strings.ReplaceAll(escapedOnce, `\`, `\\`)
		secretCfg := &integrationConfig{
			Secrets: map[string]string{"LILY_DECISION_DUMMY": backslashSecret},
			path:    "test",
		}
		response, marshalErr := json.Marshal(map[string]any{
			"id":       "resp_2",
			"model":    "mock",
			"provider": "Mock",
			"answers": map[string]any{
				"interruption_decision": map[string]any{
					"type":       "choice",
					"choice":     backslashSecret,
					"confidence": 0.9,
				},
			},
		})
		requireIntegrationNoError(t, secretCfg, marshalErr, "encode backslash stub response")
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write(response)
		}))
		defer server.Close()

		profile := engines.Profile{
			ID:       "dummy",
			Engine:   "decisions",
			Type:     engines.EngineDecision,
			Endpoint: server.URL,
			Model:    "mock",
		}
		var outputBuf bytes.Buffer
		capturingLogger := newIntegrationLogger(&outputBuf, integrationSecretValues(secretCfg))
		model, buildErr := newIntegrationRegistries(t).decision.Build(
			context.Background(),
			profile,
			engines.BuildDeps{
				HTTPClient: server.Client(),
				Logger:     capturingLogger,
				Secrets:    &integrationSecretResolver{values: secretCfg.Secrets},
			},
		)
		if buildErr != nil {
			t.Fatalf("build backslash stub decision model: %s", integrationSafeError(secretCfg, buildErr))
		}
		t.Cleanup(func() { _ = model.Close() })

		_, decideErr := model.Decide(context.Background(), lilyports.DecisionRequest{
			State: json.RawMessage(`{"userPhrase":"wait"}`),
			Question: lilyports.DecisionQuestion{
				Key:    lilyports.DecisionKey,
				Prompt: "Choose one outcome.",
				Options: []string{
					lilyports.DecisionKeyYield,
					lilyports.DecisionKeyContinue,
					lilyports.DecisionKeyRetort,
					lilyports.DecisionKeySilence,
				},
			},
		})
		require.Error(t, decideErr)
		requireIntegrationTextContains(
			t,
			decideErr.Error(),
			escapedOnce,
			"adapter error did not contain the escaped backslash credential",
		)

		capturingLogger.Warn(
			"voice: arbiter failed, yielding",
			"error",
			decideErr,
		)
		structured := capturingLogger.
			With("stored_key", backslashSecret).
			With(backslashSecret, backslashSecret).
			WithGroup("wrapper")
		structured.Warn(
			"message "+backslashSecret,
			"error", decideErr,
			"string_attr", backslashSecret,
			slog.Any("error_attr", decideErr),
			"valuer", integrationSecretLogValuer(backslashSecret),
			slog.Group("nested", slog.String("inner", backslashSecret)),
		)

		rendered := outputBuf.String()
		requireIntegrationTextNotContains(t, rendered, backslashSecret, "rendered log leaked the raw credential")
		requireIntegrationTextNotContains(t, rendered, escapedOnce, "rendered log leaked the escaped credential")
		requireIntegrationTextNotContains(t, rendered, escapedTwice, "rendered log leaked the double-escaped credential")
		requireIntegrationTextNotContains(t, rendered, strconv.Quote(backslashSecret), "rendered log leaked the quoted credential")
		requireIntegrationTextNotContains(t, rendered, strconv.Quote(escapedOnce), "rendered log leaked the double-quoted credential")
		requireIntegrationTextContains(t, rendered, "[redacted]", "rendered log was not redacted")
	})

	t.Run("handler redacts byte slices and any values", func(t *testing.T) {
		bytePayload := []byte(dummySecret)
		var outputBuf bytes.Buffer
		logger := newIntegrationLogger(&outputBuf, []string{dummySecret}).
			With("payload", bytePayload)
		logger.Warn(
			"bytes and any values",
			"bytes_attr", bytePayload,
			slog.Any("any_bytes", bytePayload),
			"map_attr", map[string]string{"token": dummySecret},
			slog.Any("any_struct", struct{ Value string }{Value: dummySecret}),
		)
		rendered := outputBuf.String()
		requireIntegrationTextNotContains(t, rendered, dummySecret, "rendered log leaked the raw credential")
		requireIntegrationTextNotContains(t, rendered, fmt.Sprintf("%v", bytePayload), "rendered log leaked the decimal byte rendering")
		requireIntegrationTextNotContains(t, rendered, strconv.Quote(dummySecret), "rendered log leaked the quoted credential")
		requireIntegrationTextContains(t, rendered, "[redacted]", "rendered log was not redacted")
	})

	t.Run("provider http 400 unicode escaped body is classified", func(t *testing.T) {
		var escapedBuilder strings.Builder
		for _, r := range dummySecret {
			fmt.Fprintf(&escapedBuilder, `\u%04x`, r)
		}
		escapedSecret := escapedBuilder.String()
		doubleEscapedSecret := strings.ReplaceAll(escapedSecret, `\`, `\\`)
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"`+escapedSecret+`"}`)
		}))
		defer server.Close()

		dir := t.TempDir()
		configPath := filepath.Join(dir, "integration.json")
		childConfig := map[string]any{
			"version": 1,
			"profiles": []map[string]any{{
				"id":       "dummy",
				"engine":   "decisions",
				"type":     "decision",
				"endpoint": server.URL,
				"model":    "mock",
				"params":   map[string]any{},
			}},
			"secrets": map[string]string{"LILY_DECISION_DUMMY": dummySecret},
		}
		encoded, marshalErr := json.Marshal(childConfig)
		requireIntegrationNoError(t, cfg, marshalErr, "encode unicode 400 integration config")
		requireIntegrationNoError(
			t,
			cfg,
			os.WriteFile(configPath, encoded, 0o600),
			"write unicode 400 integration config",
		)

		outputText, runErr := runIntegrationChildTest(configPath, "^TestDecisionSmokeIntegration$")
		if runErr == nil {
			t.Fatal("expected child decision smoke to fail for the HTTP 400 provider response")
		}
		requireIntegrationTextContains(
			t,
			outputText,
			"decision smoke: decision model call failed: invalid request",
			"child output did not report the allowlisted failure category",
		)
		requireIntegrationTextNotContains(t, outputText, dummySecret, "child output leaked the decoded credential")
		requireIntegrationTextNotContains(t, outputText, escapedSecret, "child output leaked the JSON-unicode-escaped credential")
		requireIntegrationTextNotContains(t, outputText, doubleEscapedSecret, "child output leaked the double-escaped credential")
	})

	t.Run("unknown secret key diagnostic redacts secrets", func(t *testing.T) {
		malformed := &integrationConfig{
			path:    "malformed.json",
			Secrets: map[string]string{dummySecret: dummySecret},
		}
		validationErr := malformed.validateSecrets()
		require.Error(t, validationErr)
		requireIntegrationTextContains(t, validationErr.Error(), dummySecret, "raw secret-key diagnostic did not include the secret token")
		failure := integrationConfigFailure(malformed, validationErr)
		requireIntegrationTextNotContains(t, failure, dummySecret, "formatted secret-key diagnostic leaked the secret token")
		requireIntegrationTextContains(t, failure, "[redacted]", "formatted secret-key diagnostic was not redacted")
	})

	t.Run("profile id equal to secret is not emitted", func(t *testing.T) {
		speech, encodeErr := audio.EncodeWAVPCM16(make([]float32, 1600), 16000)
		requireIntegrationNoError(t, cfg, encodeErr, "encode speech fixture")
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/v1/audio/transcriptions":
				w.Header().Set("Content-Type", "application/json")
				_, _ = io.WriteString(w, `{"text":"hello"}`)
			case "/v1/audio/speech":
				w.Header().Set("Content-Type", "audio/wav")
				_, _ = w.Write(speech)
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		defer server.Close()

		dir := t.TempDir()
		configPath := filepath.Join(dir, "integration.json")
		requireIntegrationNoError(
			t,
			cfg,
			os.WriteFile(filepath.Join(dir, "speech.wav"), speech, 0o600),
			"write child speech fixture",
		)
		childConfig := map[string]any{
			"version": 1,
			"profiles": []map[string]any{
				{
					"id":       dummySecret,
					"engine":   "openai",
					"type":     "stt",
					"endpoint": server.URL + "/v1",
					"model":    "mock-stt",
					"params":   map[string]any{},
				},
				{
					"id":       dummySecret,
					"engine":   "openai",
					"type":     "tts",
					"endpoint": server.URL + "/v1",
					"model":    "mock-tts",
					"params":   map[string]any{"voice": "alloy"},
				},
			},
			"secrets": map[string]string{
				engines.SecretRefFor(engines.EngineSTT, engines.ProfileID(dummySecret)): dummySecret,
				engines.SecretRefFor(engines.EngineTTS, engines.ProfileID(dummySecret)): dummySecret,
			},
			"speechWav": "speech.wav",
		}
		encoded, marshalErr := json.Marshal(childConfig)
		requireIntegrationNoError(t, cfg, marshalErr, "encode child integration config")
		requireIntegrationNoError(
			t,
			cfg,
			os.WriteFile(configPath, encoded, 0o600),
			"write child integration config",
		)

		outputText, runErr := runIntegrationChildTest(
			configPath,
			"^(TestSTTSmokeIntegration|TestTTSSmokeIntegration)$",
		)
		if runErr != nil {
			t.Fatalf(
				"child smoke run failed: %v\n%s",
				runErr,
				redactIntegrationSecrets(outputText, []string{dummySecret}),
			)
		}
		requireIntegrationTextNotContains(
			t,
			outputText,
			dummySecret,
			"child smoke output contained the configured secret token",
		)
		requireIntegrationTextContains(
			t,
			outputText,
			"TestSTTSmokeIntegration/profile-1",
			"child smoke output did not use the ordinal STT subtest name",
		)
		requireIntegrationTextContains(
			t,
			outputText,
			"TestTTSSmokeIntegration/profile-1",
			"child smoke output did not use the ordinal TTS subtest name",
		)
	})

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
	if err != nil {
		t.Fatalf("build redaction stub decision model: %s", integrationSafeError(cfg, err))
	}
	t.Cleanup(func() { _ = model.Close() })

	_, err = model.Decide(context.Background(), lilyports.DecisionRequest{
		State: json.RawMessage(`{"userPhrase":"wait"}`),
		Question: lilyports.DecisionQuestion{
			Key:    lilyports.DecisionKey,
			Prompt: "Choose one outcome.",
			Options: []string{
				lilyports.DecisionKeyYield,
				lilyports.DecisionKeyContinue,
				lilyports.DecisionKeyRetort,
				lilyports.DecisionKeySilence,
			},
		},
	})
	require.Error(t, err)
	requireIntegrationTextContains(t, err.Error(), dummySecret, "stub did not echo the token in the adapter error")
	safeAdapterError := integrationRedactSecrets(cfg, err.Error())
	requireIntegrationTextNotContains(t, safeAdapterError, dummySecret, "safe adapter error leaked the secret token")
	requireIntegrationTextContains(t, safeAdapterError, "[redacted]", "safe adapter error was not redacted")
	requireIntegrationTextNotContains(t, adapterLog.String(), dummySecret, "adapter log leaked the secret token")
}

func runIntegrationChildTest(configPath, runPattern string) (string, error) {
	cmd := exec.CommandContext(
		context.Background(),
		os.Args[0],
		"-test.run="+runPattern,
		"-test.v",
		"-test.timeout=30s",
	)
	env := make([]string, 0, len(os.Environ())+1)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, integrationConfigEnv+"=") {
			continue
		}
		env = append(env, entry)
	}
	env = append(env, integrationConfigEnv+"="+configPath)
	cmd.Env = env
	output, err := cmd.CombinedOutput()
	return string(output), err
}

func requireIntegrationTextContains(t *testing.T, text, substr, message string) {
	t.Helper()
	if !strings.Contains(text, substr) {
		t.Fatal(message)
	}
}

func requireIntegrationTextNotContains(t *testing.T, text, substr, message string) {
	t.Helper()
	if strings.Contains(text, substr) {
		t.Fatal(message)
	}
}
