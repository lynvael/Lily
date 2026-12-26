package sqlite

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/require"

	usagedomain "github.com/lynvael/Lily/internal/usage/domain"
)

// Benchmarks for audit task 15: cost of reading the usage ledger and decoding
// detail_json on long dialogues. Synthetic scale; result reported per 1000
// records (ms/op * 1000 / N). Not run without -bench.
//
// Assumptions: N=500..5000 records, one decision per six records and 16 KiB
// raw decision responses are synthetic stress sizes — the owner's longest
// real dialogues and ledger rows were not measured. Go-side ledger read and
// decode only; serializing the UI DTOs over Wails is outside this benchmark
// and can only add time.
//
// Detail-free reads are DialogueSummary and MessageCosts only.
// MessageUsageDetails (built via usagedomain.MessageUsagesForConversation)
// carries DecisionCall.Detail and still needs detail_json.

func benchFloatPtr(v float64) *float64 { return &v }
func benchInt64Ptr(v int64) *int64     { return &v }

var benchBaseTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func newBenchDB(b *testing.B) *DB {
	b.Helper()
	path := filepath.Join(b.TempDir(), "lily.db")
	db, err := Open(context.Background(), path)
	require.NoError(b, err)
	b.Cleanup(func() { require.NoError(b, db.Close()) })
	require.NoError(b, db.Migrate(context.Background()))
	return db
}

func seedBenchConversation(b *testing.B, db *DB, conversationID string) {
	b.Helper()
	_, err := db.sql.ExecContext(context.Background(),
		`INSERT INTO conversations (id, title, created_at, updated_at) VALUES (?, 'Bench', 1, 1)`,
		conversationID,
	)
	require.NoError(b, err)
}

// benchRawResponse builds a provider response JSON of approximately size bytes
// (filler is unquoted ASCII letters/spaces so the result stays valid JSON).
func benchRawResponse(size int) json.RawMessage {
	head := `{"id":"rai-dec-1","model":"typesafe/jev-1.16","provider":"TypeSafe",` +
		`"answers":{"interruption_decision":{"type":"choice","choice":"retort",` +
		`"confidence":0.82,"rationale":"`
	tail := `","summary":"user interrupted the reply while Lily was still speaking",` +
		`"usage":{"input_tokens":633,"output_tokens":73}}}}`
	padLen := size - len(head) - len(tail)
	if padLen < 0 {
		padLen = 0
	}
	const fillerUnit = "reasoning about the interruption decision and the current reply "
	filler := strings.Repeat(fillerUnit, padLen/len(fillerUnit)+1)[:padLen]
	raw := head + filler + tail
	if !json.Valid([]byte(raw)) {
		panic("bench raw response is not valid JSON")
	}
	return json.RawMessage(raw)
}

// benchDecisionDetail returns a realistic decision detail carrying a provider
// raw response of rawSize bytes; rawSize 0 omits the raw response.
func benchDecisionDetail(rawSize int) *usagedomain.DecisionDetail {
	detail := &usagedomain.DecisionDetail{
		QuestionKey:   "interruption_decision",
		ModelChoice:   "retort",
		Confidence:    benchFloatPtr(0.82),
		Threshold:     benchFloatPtr(0.5),
		Probabilities: map[string]float64{"yield": 0.1, "continue": 0.08, "retort": 0.82},
		ResponseID:    "rai-dec-1",
		Model:         "typesafe/jev-1.16",
		Provider:      "TypeSafe",
		Effective:     "retort",
	}
	if rawSize > 0 {
		detail.Response = benchRawResponse(rawSize)
	}
	return detail
}

// benchRecords builds count valid ledger records in a mixed 6-record turn
// cycle: llm, tool, decision, stt, tts, tts (~17% decisions).
func benchRecords(count int, detail *usagedomain.DecisionDetail) ([]usagedomain.Record, error) {
	out := make([]usagedomain.Record, 0, count)
	for i := 0; i < count; i++ {
		turn := i / 6
		msgID := fmt.Sprintf("msg_%06d", turn)
		userMsgID := fmt.Sprintf("msg_user_%06d", turn)
		sessionID := "vs_bench"
		occ := benchBaseTime.Add(time.Duration(i) * 250 * time.Millisecond)
		rec := usagedomain.Record{
			ID:             fmt.Sprintf("use_%09d", i+1),
			ConversationID: "conv_bench",
			OccurredAt:     occ,
		}
		switch i % 6 {
		case 0:
			rec.MessageID = msgID
			rec.Kind = usagedomain.KindLLM
			rec.ProfileID = "llm-main"
			rec.Model = "gpt-5-mini"
			rec.Outcome = usagedomain.OutcomeOK
			rec.DurationMs = 2400
			rec.TTFTMs = benchInt64Ptr(250)
			rec.TokensKnown = true
			rec.Tokens = usagedomain.TokenUsage{
				PromptTokens: 1240, CompletionTokens: 180,
				CachedPromptTokens: 900, ReasoningTokens: 40,
			}
			rec.Pricing = &usagedomain.Pricing{
				InputPerMTok:  benchFloatPtr(3),
				OutputPerMTok: benchFloatPtr(15),
			}
		case 1:
			rec.MessageID = msgID
			rec.Kind = usagedomain.KindTool
			rec.Tool = "create_conversation"
			rec.Outcome = usagedomain.OutcomeOK
			rec.DurationMs = 40
		case 2:
			rec.MessageID = msgID
			rec.SessionID = sessionID
			rec.Kind = usagedomain.KindDecision
			rec.ProfileID = "dec-main"
			rec.Model = "jev-1.16"
			rec.Outcome = usagedomain.OutcomeOK
			rec.DurationMs = 700
			rec.TokensKnown = true
			rec.Tokens = usagedomain.TokenUsage{PromptTokens: 633, CompletionTokens: 73}
			rec.Pricing = &usagedomain.Pricing{
				InputPerMTok:  benchFloatPtr(1),
				OutputPerMTok: benchFloatPtr(5),
			}
			rec.Detail = detail
		case 3:
			rec.MessageID = userMsgID
			rec.SessionID = sessionID
			rec.Kind = usagedomain.KindSTT
			rec.ProfileID = "stt-local"
			rec.Model = "tinyasr"
			rec.Outcome = usagedomain.OutcomeOK
			rec.DurationMs = 300
			rec.AudioInMs = 2500
			rec.Pricing = &usagedomain.Pricing{PerMinute: benchFloatPtr(0.006)}
		case 4, 5:
			rec.MessageID = msgID
			rec.SessionID = sessionID
			rec.Kind = usagedomain.KindTTS
			rec.ProfileID = "tts-main"
			rec.Model = "omnivoice"
			rec.Outcome = usagedomain.OutcomeOK
			rec.DurationMs = 1400
			rec.TTFTMs = benchInt64Ptr(300)
			rec.CharsIn = 120
			rec.AudioOutMs = 1400
			rec.Pricing = &usagedomain.Pricing{PerMChar: benchFloatPtr(15)}
		}
		validated, err := usagedomain.NewRecord(rec)
		if err != nil {
			return nil, err
		}
		out = append(out, validated)
	}
	return out, nil
}

func seedBenchUsage(b *testing.B, repo *UsageRepository, records []usagedomain.Record) {
	b.Helper()
	const batch = 500
	for start := 0; start < len(records); start += batch {
		end := min(start+batch, len(records))
		require.NoError(b, repo.Append(context.Background(), records[start:end]))
	}
}

// benchLightProjectionProxyQuery shadows ListByConversation's column list with
// NULL for detail_json. It is a benchmark-only proxy for a future lighter
// projection that does not read or decode detail_json; production SQL is
// unchanged.
const benchLightProjectionProxyQuery = `SELECT id, conversation_id, message_id, session_id, kind, profile_id, model, tool,
        outcome, occurred_at, duration_ms, ttft_ms, tokens_known,
        prompt_tokens, completion_tokens, total_tokens,
        cached_prompt_tokens, cache_write_tokens, reasoning_tokens,
        audio_in_ms, chars_in, audio_out_ms, pricing_json, cost_micros, NULL AS detail_json
   FROM usage_records
  WHERE conversation_id = ?
  ORDER BY occurred_at, id`

func listLightProjectionProxy(ctx context.Context, db *DB, conversationID string) ([]usagedomain.Record, error) {
	tx, err := db.sql.BeginTxx(ctx, &sql.TxOptions{ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()

	var rows []usageRow
	if err := sqlx.SelectContext(ctx, tx, &rows, benchLightProjectionProxyQuery, conversationID); err != nil {
		return nil, err
	}
	records := make([]usagedomain.Record, 0, len(rows))
	for _, row := range rows {
		rec, err := fromUsageRow(row)
		if err != nil {
			return nil, err
		}
		records = append(records, rec)
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return records, nil
}

type benchListScenario struct {
	name    string
	partial *benchDetailSpec
	light   bool
}

type benchDetailSpec struct {
	noDetail bool
	rawSize  int
}

func BenchmarkUsageListByConversation(b *testing.B) {
	sizes := []int{500, 2000, 5000}
	scenarios := []benchListScenario{
		{name: "no_detail", partial: &benchDetailSpec{noDetail: true}},
		{name: "detail_fields_only", partial: &benchDetailSpec{rawSize: 0}},
		{name: "detail_raw_4KiB", partial: &benchDetailSpec{rawSize: 4096}},
		{name: "detail_raw_16KiB", partial: &benchDetailSpec{rawSize: 16384}},
		{name: "light_projection_proxy_raw_16KiB", partial: &benchDetailSpec{rawSize: 16384}, light: true},
	}
	for _, scenario := range scenarios {
		for _, n := range sizes {
			b.Run(fmt.Sprintf("%s/N%d", scenario.name, n), func(b *testing.B) {
				ctx := context.Background()
				db := newBenchDB(b)
				seedBenchConversation(b, db, "conv_bench")
				var detail *usagedomain.DecisionDetail
				if !scenario.partial.noDetail {
					detail = benchDecisionDetail(scenario.partial.rawSize)
				}
				records, err := benchRecords(n, detail)
				require.NoError(b, err)
				repo := NewUsageRepository(db)
				seedBenchUsage(b, repo, records)

				b.ReportAllocs()
				b.ResetTimer()
				for i := 0; i < b.N; i++ {
					var got []usagedomain.Record
					if scenario.light {
						got, err = listLightProjectionProxy(ctx, db, "conv_bench")
					} else {
						got, err = repo.ListByConversation(ctx, "conv_bench")
					}
					if err != nil {
						b.Fatal(err)
					}
					if len(got) != n {
						b.Fatalf("got %d records, want %d", len(got), n)
					}
				}
				b.StopTimer()
			})
		}
	}
}

// BenchmarkDecisionDetailDecode isolates the detail_json decode cost as done
// by fromUsageRow: json.Unmarshal plus the json.Valid check in validation.
func BenchmarkDecisionDetailDecode(b *testing.B) {
	for _, rawSize := range []int{0, 4096, 16384} {
		raw, err := json.Marshal(benchDecisionDetail(rawSize))
		require.NoError(b, err)
		b.Run(fmt.Sprintf("raw=%d", rawSize), func(b *testing.B) {
			b.ReportAllocs()
			for i := 0; i < b.N; i++ {
				var detail usagedomain.DecisionDetail
				if err := json.Unmarshal(raw, &detail); err != nil {
					b.Fatal(err)
				}
				if len(detail.Response) > 0 && !json.Valid(detail.Response) {
					b.Fatal("decoded response is not valid JSON")
				}
			}
		})
	}
}
