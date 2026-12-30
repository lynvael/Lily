package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	usageapp "github.com/lynvael/Lily/internal/usage/app"
	"github.com/lynvael/Lily/internal/usage/domain"
	usageports "github.com/lynvael/Lily/internal/usage/ports"
)

// Benchmarks for audit task 15: the application paths the stats panel uses
// (MessageUsageDetails and GlobalSummary). Records are preloaded in memory
// through a no-copy repository fake so the measurement isolates the service
// aggregation itself; SQLite read + detail_json decode is measured in
// adapters/persistence/sqlite/usage_repository_bench_test.go. N=500..5000 and
// the 16 KiB raw response are synthetic sizes (the owner's real longest
// dialogues and ledger rows were not measured), and Wails DTO serialization
// is outside this measurement.

type benchRepo struct {
	records []domain.Record
}

func (r benchRepo) Append(context.Context, []domain.Record) error { return nil }

func (r benchRepo) Summary(context.Context) (domain.Summary, error) {
	return domain.Summarize(r.records), nil
}

func (r benchRepo) ListPage(context.Context, usageports.PageQuery) (usageports.Page, error) {
	return usageports.Page{Records: r.records}, nil
}

func (r benchRepo) ListByMessageIDs(context.Context, []string) ([]domain.Record, error) {
	return r.records, nil
}

func (r benchRepo) ListUnattributed(context.Context) ([]domain.Record, error) {
	return nil, nil
}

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
	return json.RawMessage(head + filler + tail)
}

func benchRecords(t *testing.B, count int, withDetail bool) []domain.Record {
	t.Helper()
	var detail *domain.DecisionDetail
	if withDetail {
		confidence := 0.82
		threshold := 0.5
		detail = &domain.DecisionDetail{
			QuestionKey:   "interruption_decision",
			ModelChoice:   "retort",
			Confidence:    &confidence,
			Threshold:     &threshold,
			Probabilities: map[string]float64{"yield": 0.1, "continue": 0.08, "retort": 0.82},
			ResponseID:    "rai-dec-1",
			Model:         "typesafe/jev-1.16",
			Provider:      "TypeSafe",
			Effective:     "retort",
			Response:      benchRawResponse(16384),
		}
	}
	out := make([]domain.Record, 0, count)
	for i := 0; i < count; i++ {
		turn := i / 6
		msgID := fmt.Sprintf("msg_%06d", turn)
		rec := domain.Record{
			ID:         fmt.Sprintf("use_%09d", i+1),
			OccurredAt: fixedUsageTime().Add(timeStep(i)),
		}
		switch i % 6 {
		case 0:
			rec.MessageID = msgID
			rec.Kind = domain.KindLLM
			rec.ProfileID = "llm-main"
			rec.Model = "gpt-5-mini"
			rec.Outcome = domain.OutcomeOK
			rec.DurationMs = 2400
			ttft := int64(250)
			rec.TTFTMs = &ttft
			rec.TokensKnown = true
			rec.Tokens = domain.TokenUsage{PromptTokens: 1240, CompletionTokens: 180}
			rec.Pricing = &domain.Pricing{
				InputPerMTok:  benchFloat(3),
				OutputPerMTok: benchFloat(15),
			}
		case 1:
			rec.MessageID = msgID
			rec.Kind = domain.KindTool
			rec.Tool = "calculator"
			rec.Outcome = domain.OutcomeOK
			rec.DurationMs = 40
		case 2:
			rec.MessageID = msgID
			rec.Kind = domain.KindDecision
			rec.ProfileID = "dec-main"
			rec.Model = "jev-1.16"
			rec.Outcome = domain.OutcomeOK
			rec.DurationMs = 700
			rec.TokensKnown = true
			rec.Tokens = domain.TokenUsage{PromptTokens: 633, CompletionTokens: 73}
			rec.Pricing = &domain.Pricing{
				InputPerMTok:  benchFloat(1),
				OutputPerMTok: benchFloat(5),
			}
			rec.Detail = detail
		case 3:
			rec.MessageID = fmt.Sprintf("msg_user_%06d", turn)
			rec.Kind = domain.KindSTT
			rec.ProfileID = "stt-local"
			rec.Model = "tinyasr"
			rec.Outcome = domain.OutcomeOK
			rec.DurationMs = 300
			rec.AudioInMs = 2500
		case 4, 5:
			rec.MessageID = msgID
			rec.Kind = domain.KindTTS
			rec.ProfileID = "tts-main"
			rec.Model = "omnivoice"
			rec.Outcome = domain.OutcomeOK
			rec.DurationMs = 1400
			rec.CharsIn = 120
			rec.AudioOutMs = 1400
		}
		validated, err := domain.NewRecord(rec)
		if err != nil {
			t.Fatalf("record %d: %v", i, err)
		}
		out = append(out, validated)
	}
	return out
}

func benchFloat(v float64) *float64 { return &v }

func fixedUsageTime() time.Time {
	return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
}

func timeStep(i int) time.Duration {
	return time.Duration(i) * 250 * time.Millisecond
}

func benchKnownMessageIDs(records []domain.Record) []string {
	seen := map[string]struct{}{}
	out := make([]string, 0)
	for _, rec := range records {
		if rec.MessageID == "" {
			continue
		}
		if _, ok := seen[rec.MessageID]; ok {
			continue
		}
		seen[rec.MessageID] = struct{}{}
		out = append(out, rec.MessageID)
	}
	return out
}

func BenchmarkServiceMessageUsageDetails(b *testing.B) {
	benchmarkUsageService(b, func(b *testing.B, svc *usageapp.Service, known []string) {
		ctx := context.Background()
		for i := 0; i < b.N; i++ {
			details, err := svc.MessageUsageDetails(ctx, known)
			if err != nil {
				b.Fatal(err)
			}
			if len(details.Report.Messages) == 0 {
				b.Fatal("empty report")
			}
		}
	})
}

func BenchmarkServiceGlobalSummary(b *testing.B) {
	benchmarkUsageService(b, func(b *testing.B, svc *usageapp.Service, _ []string) {
		ctx := context.Background()
		for i := 0; i < b.N; i++ {
			summary, err := svc.GlobalSummary(ctx)
			if err != nil {
				b.Fatal(err)
			}
			if summary.Summary.Overall.LLMCalls == 0 {
				b.Fatal("empty summary")
			}
		}
	})
}

func BenchmarkServiceMessageCosts(b *testing.B) {
	benchmarkUsageService(b, func(b *testing.B, svc *usageapp.Service, known []string) {
		ctx := context.Background()
		for i := 0; i < b.N; i++ {
			costs, err := svc.MessageCosts(ctx, known)
			if err != nil {
				b.Fatal(err)
			}
			if len(costs) == 0 {
				b.Fatal("empty costs")
			}
		}
	})
}

func benchmarkUsageService(
	b *testing.B,
	run func(b *testing.B, svc *usageapp.Service, known []string),
) {
	sizes := []int{500, 2000, 5000}
	modes := []struct {
		name       string
		withDetail bool
	}{
		{name: "no_detail"},
		{name: "detail_raw_16KiB", withDetail: true},
	}
	for _, mode := range modes {
		for _, n := range sizes {
			b.Run(fmt.Sprintf("%s/N%d", mode.name, n), func(b *testing.B) {
				records := benchRecords(b, n, mode.withDetail)
				known := benchKnownMessageIDs(records)
				svc := usageapp.NewService(benchRepo{records: records})
				b.ReportAllocs()
				b.ResetTimer()
				run(b, svc, known)
				b.StopTimer()
			})
		}
	}
}
