// Package domain holds the append-only metering ledger value objects, cost
// estimation and pure dialogue aggregation.
package domain

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/lynvael/Lily/internal/engines"
)

// ErrInvalidRecord wraps every ledger record validation failure.
var ErrInvalidRecord = errors.New("usage: invalid record")

// Kind classifies a metered engine or tool call.
type Kind string

const (
	KindLLM      Kind = "llm"
	KindTool     Kind = "tool"
	KindDecision Kind = "decision"
	KindSTT      Kind = "stt"
	KindTTS      Kind = "tts"
)

// Validate reports whether the kind is known.
func (k Kind) Validate() error {
	switch k {
	case KindLLM, KindTool, KindDecision, KindSTT, KindTTS:
		return nil
	default:
		return fmt.Errorf("%w: unknown kind %q", ErrInvalidRecord, k)
	}
}

// Outcome is the result of a metered call.
type Outcome string

const (
	OutcomeOK        Outcome = "ok"
	OutcomeFailed    Outcome = "failed"
	OutcomeCancelled Outcome = "cancelled"
)

// Validate reports whether the outcome is known.
func (o Outcome) Validate() error {
	switch o {
	case OutcomeOK, OutcomeFailed, OutcomeCancelled:
		return nil
	default:
		return fmt.Errorf("%w: unknown outcome %q", ErrInvalidRecord, o)
	}
}

// Pricing is the USD price snapshot used for cost estimation (nil = unpriced).
type Pricing = engines.Pricing

// TokenUsage holds provider-reported token counts.
type TokenUsage struct {
	PromptTokens       int
	CompletionTokens   int
	TotalTokens        int
	CachedPromptTokens int // subset of prompt; 0 = not reported
	CacheWriteTokens   int // 0 = not reported
	ReasoningTokens    int // subset of completion; 0 = not reported
}

// Validate checks token counts are non-negative.
func (u TokenUsage) Validate() error {
	if u.PromptTokens < 0 || u.CompletionTokens < 0 || u.TotalTokens < 0 ||
		u.CachedPromptTokens < 0 || u.CacheWriteTokens < 0 || u.ReasoningTokens < 0 {
		return fmt.Errorf("%w: token counts must be >= 0", ErrInvalidRecord)
	}
	return nil
}

// DecisionDetail is the recorded decision-model answer snapshot for one
// arbiter call (only valid on KindDecision records).
type DecisionDetail struct {
	QuestionKey   string             `json:"questionKey,omitempty"`
	ModelChoice   string             `json:"modelChoice,omitempty"`
	Confidence    *float64           `json:"confidence,omitempty"`
	Threshold     *float64           `json:"threshold,omitempty"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Refusal       string             `json:"refusal,omitempty"`
	ResponseID    string             `json:"responseId,omitempty"`
	Model         string             `json:"model,omitempty"`
	Provider      string             `json:"provider,omitempty"`
	Effective     string             `json:"effective"`
	Fallback      string             `json:"fallback,omitempty"`
	Response      json.RawMessage    `json:"response,omitempty"`
}

// Record is one immutable metered call. CostMicros is USD micros estimated
// from Pricing and the recorded quantities; nil means unpriced.
type Record struct {
	ID          string
	MessageID   string // llm / tool / decision / stt / tts; "" = unattributed
	SessionID   string // stt / tts / decision
	Kind        Kind
	ProfileID   string
	Model       string
	Tool        string
	Outcome     Outcome
	OccurredAt  time.Time
	DurationMs  int64
	TTFTMs      *int64
	Tokens      TokenUsage
	TokensKnown bool
	AudioInMs   int64
	CharsIn     int
	AudioOutMs  int64
	Pricing     *Pricing
	CostMicros  *int64
	Detail      *DecisionDetail // decision only
}

// NewRecord validates a record and computes its cost snapshot from pricing.
func NewRecord(rec Record) (Record, error) {
	if rec.Pricing != nil {
		pricing := rec.Pricing.Clone()
		rec.Pricing = &pricing
		if err := validatePricing(pricing); err != nil {
			return Record{}, err
		}
	}
	rec.Tokens.TotalTokens = rec.Tokens.PromptTokens + rec.Tokens.CompletionTokens
	cost := estimateCost(rec)
	rec.CostMicros = cost
	if cost == nil {
		rec.Pricing = nil
	}
	if err := ValidateRecord(rec); err != nil {
		return Record{}, err
	}
	return rec, nil
}

// ValidateRecord checks the record invariants without recomputing cost.
func ValidateRecord(rec Record) error {
	if rec.ID == "" {
		return fmt.Errorf("%w: empty id", ErrInvalidRecord)
	}
	if err := rec.Kind.Validate(); err != nil {
		return err
	}
	if err := rec.Outcome.Validate(); err != nil {
		return err
	}
	if rec.OccurredAt.IsZero() {
		return fmt.Errorf("%w: occurred_at is required", ErrInvalidRecord)
	}
	if rec.DurationMs < 0 {
		return fmt.Errorf("%w: duration must be >= 0", ErrInvalidRecord)
	}
	if rec.TTFTMs != nil && *rec.TTFTMs < 0 {
		return fmt.Errorf("%w: ttft must be >= 0", ErrInvalidRecord)
	}
	if err := rec.Tokens.Validate(); err != nil {
		return err
	}
	if rec.AudioInMs < 0 || rec.CharsIn < 0 || rec.AudioOutMs < 0 {
		return fmt.Errorf("%w: quantities must be >= 0", ErrInvalidRecord)
	}
	if rec.Kind == KindTool && rec.Tool == "" {
		return fmt.Errorf("%w: tool record requires a tool name", ErrInvalidRecord)
	}
	if rec.Pricing != nil {
		if err := validatePricing(*rec.Pricing); err != nil {
			return err
		}
	}
	if rec.CostMicros != nil && *rec.CostMicros < 0 {
		return fmt.Errorf("%w: cost must be >= 0", ErrInvalidRecord)
	}
	if rec.Detail != nil {
		if rec.Kind != KindDecision {
			return fmt.Errorf("%w: decision detail is only valid for decision records", ErrInvalidRecord)
		}
		if err := validateDecisionDetail(*rec.Detail); err != nil {
			return err
		}
	}
	return nil
}

func validateDecisionDetail(detail DecisionDetail) error {
	switch detail.Effective {
	case "yield", "continue", "retort", "silence":
	default:
		return fmt.Errorf("%w: decision effective %q is invalid", ErrInvalidRecord, detail.Effective)
	}
	switch detail.Fallback {
	case "",
		"low_confidence",
		"refused",
		"invalid_response",
		"provider_error",
		"rate_limited",
		"unauthorized",
		"invalid_request",
		"timeout",
		"cancelled":
	default:
		return fmt.Errorf("%w: decision fallback %q is invalid", ErrInvalidRecord, detail.Fallback)
	}
	if detail.Confidence != nil && !isFinite(*detail.Confidence) {
		return fmt.Errorf("%w: decision confidence must be finite", ErrInvalidRecord)
	}
	if detail.Threshold != nil && !isFinite(*detail.Threshold) {
		return fmt.Errorf("%w: decision threshold must be finite", ErrInvalidRecord)
	}
	for key, probability := range detail.Probabilities {
		if !isFinite(probability) {
			return fmt.Errorf(
				"%w: decision probability %q must be finite",
				ErrInvalidRecord,
				key,
			)
		}
	}
	if len(detail.Response) > 0 && !json.Valid(detail.Response) {
		return fmt.Errorf("%w: decision response must be valid JSON", ErrInvalidRecord)
	}
	return nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func validatePricing(p Pricing) error {
	for _, price := range []struct {
		name  string
		value *float64
	}{
		{name: engines.PriceInputPerMTokKey, value: p.InputPerMTok},
		{name: engines.PriceOutputPerMTokKey, value: p.OutputPerMTok},
		{name: engines.PriceCachedInputPerMTokKey, value: p.CachedInputPerMTok},
		{name: engines.PriceCacheWritePerMTokKey, value: p.CacheWritePerMTok},
		{name: engines.PricePerMinuteKey, value: p.PerMinute},
		{name: engines.PricePerMCharKey, value: p.PerMChar},
	} {
		if price.value == nil {
			continue
		}
		if math.IsNaN(*price.value) || math.IsInf(*price.value, 0) || *price.value < 0 {
			return fmt.Errorf(
				"%w: %s must be a finite number >= 0",
				ErrInvalidRecord,
				price.name,
			)
		}
	}
	return nil
}

func estimateCost(rec Record) *int64 {
	pricing := rec.Pricing
	if pricing == nil || pricing.IsEmpty() {
		return nil
	}
	switch rec.Kind {
	case KindLLM, KindDecision:
		if !rec.TokensKnown {
			return nil
		}
		uncached := rec.Tokens.PromptTokens - rec.Tokens.CachedPromptTokens - rec.Tokens.CacheWriteTokens
		if uncached < 0 {
			uncached = 0
		}
		completion := rec.Tokens.CompletionTokens
		cached := rec.Tokens.CachedPromptTokens
		cacheWrite := rec.Tokens.CacheWriteTokens
		var total float64
		if uncached > 0 {
			if pricing.InputPerMTok == nil {
				return nil
			}
			total += float64(uncached) * *pricing.InputPerMTok
		}
		if completion > 0 {
			if pricing.OutputPerMTok == nil {
				return nil
			}
			total += float64(completion) * *pricing.OutputPerMTok
		}
		if cached > 0 {
			price := pricing.CachedInputPerMTok
			if price == nil {
				price = pricing.InputPerMTok
			}
			if price == nil {
				return nil
			}
			total += float64(cached) * *price
		}
		if cacheWrite > 0 {
			price := pricing.CacheWritePerMTok
			if price == nil {
				price = pricing.InputPerMTok
			}
			if price == nil {
				return nil
			}
			total += float64(cacheWrite) * *price
		}
		return roundedMicros(total)
	case KindSTT:
		if rec.AudioInMs <= 0 || pricing.PerMinute == nil {
			return nil
		}
		return roundedMicros(float64(rec.AudioInMs) * *pricing.PerMinute * 1000 / 60)
	case KindTTS:
		if rec.CharsIn <= 0 || pricing.PerMChar == nil {
			return nil
		}
		return roundedMicros(float64(rec.CharsIn) * *pricing.PerMChar)
	default:
		return nil
	}
}

func roundedMicros(micros float64) *int64 {
	if math.IsNaN(micros) || math.IsInf(micros, 0) || micros < 0 || micros >= float64(math.MaxInt64) {
		return nil
	}
	rounded := int64(math.Round(micros))
	return &rounded
}

// ModelRef identifies one metered model snapshot.
type ModelRef struct {
	Kind      Kind
	ProfileID string
	Model     string
}

// CostSummary aggregates estimated cost over billable records.
type CostSummary struct {
	CostMicros    *int64 // nil when no billable call was priced
	PricedCalls   int
	UnpricedCalls int
}

// OverallTotals is the dialogue-wide aggregation. Tokens, audio and characters
// are kept per kind and never summed across incompatible units.
type OverallTotals struct {
	Models                []ModelRef
	LLMTokens             TokenUsage
	LLMTokensKnown        bool
	LLMCalls              int
	DecodeTokensPerSecond *float64
	AvgTTFTMs             *float64
	LLMMs                 int64
	DecisionCalls         int
	DecisionTokens        TokenUsage
	DecisionTokensKnown   bool
	DecisionMs            int64
	ToolCalls             int
	ToolFailed            int
	ToolMs                int64
	STTRequests           int
	STTFailed             int
	STTMs                 int64
	AudioInMs             int64
	TTSPhrases            int
	TTSFailed             int
	TTSMs                 int64
	CharsIn               int
	AudioOutMs            int64
	TTFTTtsMs             *float64
	FailedCalls           int
	CancelledCalls        int
	Cost                  CostSummary
}

// ProfileTotals aggregates one (kind, profile, model) snapshot.
type ProfileTotals struct {
	Kind                  Kind
	ProfileID             string
	Model                 string
	Calls                 int
	FailedCalls           int
	CancelledCalls        int
	Tokens                TokenUsage
	TokensKnown           bool
	DecodeTokensPerSecond *float64
	AvgTTFTMs             *float64
	TimeMs                int64
	AudioInMs             int64
	CharsIn               int
	AudioOutMs            int64
	Cost                  CostSummary
}

// Summary is the precomputed Overall and per-profile view of the global
// usage ledger.
type Summary struct {
	Overall  OverallTotals
	Profiles []ProfileTotals
}

type costAccum struct {
	priced   int
	unpriced int
	total    int64
}

func (c *costAccum) add(rec Record) {
	if rec.Kind == KindTool {
		return
	}
	if rec.CostMicros != nil {
		c.priced++
		c.total += *rec.CostMicros
		return
	}
	c.unpriced++
}

func (c costAccum) summary() CostSummary {
	var cost *int64
	if c.priced > 0 {
		total := c.total
		cost = &total
	}
	return CostSummary{
		CostMicros:    cost,
		PricedCalls:   c.priced,
		UnpricedCalls: c.unpriced,
	}
}

type ttftAccum struct {
	sum   int64
	count int
}

func (a *ttftAccum) add(rec Record) {
	if rec.TTFTMs == nil {
		return
	}
	a.sum += *rec.TTFTMs
	a.count++
}

func (a ttftAccum) average() *float64 {
	if a.count == 0 {
		return nil
	}
	avg := float64(a.sum) / float64(a.count)
	return &avg
}

type decodeAccum struct {
	tokens   int
	decodeMs int64
}

func (a *decodeAccum) add(rec Record) {
	if !rec.TokensKnown || rec.Tokens.CompletionTokens <= 0 || rec.TTFTMs == nil {
		return
	}
	decodeMs := rec.DurationMs - *rec.TTFTMs
	if decodeMs <= 0 {
		return
	}
	a.tokens += rec.Tokens.CompletionTokens
	a.decodeMs += decodeMs
}

func (a decodeAccum) rate() *float64 {
	if a.tokens <= 0 || a.decodeMs <= 0 {
		return nil
	}
	rate := float64(a.tokens) * 1000 / float64(a.decodeMs)
	return &rate
}

type profileAccum struct {
	ref         ModelRef
	calls       int
	failed      int
	cancelled   int
	tokens      TokenUsage
	tokensKnown bool
	timeMs      int64
	audioInMs   int64
	charsIn     int
	audioOutMs  int64
	ttft        ttftAccum
	decode      decodeAccum
	cost        costAccum
}

func (a *profileAccum) add(rec Record) {
	a.calls++
	if rec.Outcome == OutcomeFailed {
		a.failed++
	}
	if rec.Outcome == OutcomeCancelled {
		a.cancelled++
	}
	a.timeMs += rec.DurationMs
	a.cost.add(rec)
	if rec.TokensKnown {
		addTokens(&a.tokens, rec.Tokens)
		a.tokensKnown = true
	}
	a.ttft.add(rec)
	a.decode.add(rec)
	if rec.Kind == KindSTT {
		a.audioInMs += rec.AudioInMs
	}
	if rec.Kind == KindTTS {
		a.charsIn += rec.CharsIn
		a.audioOutMs += rec.AudioOutMs
	}
}

func (a *profileAccum) totalTokens() TokenUsage {
	tokens := a.tokens
	tokens.TotalTokens = tokens.PromptTokens + tokens.CompletionTokens
	return tokens
}

// Summarize computes the global Overall and per-profile totals for ledger
// records. Tool records contribute to Overall tools/time only and are not
// treated as billable or as a profile.
func Summarize(records []Record) Summary {
	summary := Summary{
		Overall: OverallTotals{
			Models: []ModelRef{},
			Cost:   CostSummary{},
		},
		Profiles: []ProfileTotals{},
	}
	models := map[ModelRef]struct{}{}
	profiles := map[ModelRef]*profileAccum{}
	var (
		overallTTFT   ttftAccum
		overallDecode decodeAccum
		overallCost   costAccum
		ttsTTFT       ttftAccum
	)

	profileFor := func(rec Record) *profileAccum {
		ref := ModelRef{Kind: rec.Kind, ProfileID: rec.ProfileID, Model: rec.Model}
		acc, ok := profiles[ref]
		if !ok {
			acc = &profileAccum{ref: ref}
			profiles[ref] = acc
		}
		return acc
	}

	for _, rec := range records {
		overall := &summary.Overall
		if rec.Outcome == OutcomeFailed {
			overall.FailedCalls++
		}
		if rec.Outcome == OutcomeCancelled {
			overall.CancelledCalls++
		}
		overallCost.add(rec)

		if rec.Kind != KindTool {
			ref := ModelRef{Kind: rec.Kind, ProfileID: rec.ProfileID, Model: rec.Model}
			models[ref] = struct{}{}
		}

		switch rec.Kind {
		case KindLLM:
			overall.LLMCalls++
			overall.LLMMs += rec.DurationMs
			if rec.TokensKnown {
				addTokens(&overall.LLMTokens, rec.Tokens)
				overall.LLMTokensKnown = true
			}
			overallTTFT.add(rec)
			overallDecode.add(rec)
		case KindDecision:
			overall.DecisionCalls++
			overall.DecisionMs += rec.DurationMs
			if rec.TokensKnown {
				addTokens(&overall.DecisionTokens, rec.Tokens)
				overall.DecisionTokensKnown = true
			}
		case KindTool:
			overall.ToolCalls++
			overall.ToolMs += rec.DurationMs
			if rec.Outcome == OutcomeFailed {
				overall.ToolFailed++
			}
		case KindSTT:
			overall.STTRequests++
			overall.STTMs += rec.DurationMs
			overall.AudioInMs += rec.AudioInMs
			if rec.Outcome == OutcomeFailed {
				overall.STTFailed++
			}
		case KindTTS:
			overall.TTSPhrases++
			overall.CharsIn += rec.CharsIn
			overall.AudioOutMs += rec.AudioOutMs
			if rec.TTFTMs != nil {
				overall.TTSMs += *rec.TTFTMs
			}
			ttsTTFT.add(rec)
			if rec.Outcome == OutcomeFailed {
				overall.TTSFailed++
			}
		}

		if rec.Kind == KindTool {
			continue
		}
		acc := profileFor(rec)
		acc.add(rec)
	}

	summary.Overall.LLMTokens.TotalTokens = summary.Overall.LLMTokens.PromptTokens +
		summary.Overall.LLMTokens.CompletionTokens
	summary.Overall.DecisionTokens.TotalTokens = summary.Overall.DecisionTokens.PromptTokens +
		summary.Overall.DecisionTokens.CompletionTokens
	summary.Overall.AvgTTFTMs = overallTTFT.average()
	summary.Overall.DecodeTokensPerSecond = overallDecode.rate()
	summary.Overall.TTFTTtsMs = ttsTTFT.average()
	summary.Overall.Cost = overallCost.summary()

	summary.Overall.Models = make([]ModelRef, 0, len(models))
	for ref := range models {
		summary.Overall.Models = append(summary.Overall.Models, ref)
	}
	sort.Slice(summary.Overall.Models, func(i, j int) bool {
		return modelRefLess(summary.Overall.Models[i], summary.Overall.Models[j])
	})

	summary.Profiles = make([]ProfileTotals, 0, len(profiles))
	for _, acc := range profiles {
		summary.Profiles = append(summary.Profiles, ProfileTotals{
			Kind:                  acc.ref.Kind,
			ProfileID:             acc.ref.ProfileID,
			Model:                 acc.ref.Model,
			Calls:                 acc.calls,
			FailedCalls:           acc.failed,
			CancelledCalls:        acc.cancelled,
			Tokens:                acc.totalTokens(),
			TokensKnown:           acc.tokensKnown,
			DecodeTokensPerSecond: acc.decode.rate(),
			AvgTTFTMs:             acc.ttft.average(),
			TimeMs:                acc.timeMs,
			AudioInMs:             acc.audioInMs,
			CharsIn:               acc.charsIn,
			AudioOutMs:            acc.audioOutMs,
			Cost:                  acc.cost.summary(),
		})
	}
	sort.Slice(summary.Profiles, func(i, j int) bool {
		left := ModelRef{Kind: summary.Profiles[i].Kind, ProfileID: summary.Profiles[i].ProfileID, Model: summary.Profiles[i].Model}
		right := ModelRef{Kind: summary.Profiles[j].Kind, ProfileID: summary.Profiles[j].ProfileID, Model: summary.Profiles[j].Model}
		return modelRefLess(left, right)
	})
	return summary
}

func addTokens(dst *TokenUsage, src TokenUsage) {
	dst.PromptTokens += src.PromptTokens
	dst.CompletionTokens += src.CompletionTokens
	dst.CachedPromptTokens += src.CachedPromptTokens
	dst.CacheWriteTokens += src.CacheWriteTokens
	dst.ReasoningTokens += src.ReasoningTokens
}

func modelRefLess(a, b ModelRef) bool {
	if a.Kind != b.Kind {
		return a.Kind < b.Kind
	}
	if a.ProfileID != b.ProfileID {
		return a.ProfileID < b.ProfileID
	}
	return a.Model < b.Model
}

// DecisionCall is one decision-model call inside a per-message decision group.
type DecisionCall struct {
	RecordID    string
	OccurredAt  time.Time
	Outcome     Outcome
	DurationMs  int64
	Tokens      TokenUsage
	TokensKnown bool
	CostMicros  *int64
	Detail      *DecisionDetail
}

// MessageKindUsage aggregates one (kind, profile, model) group within one
// message (or the unattributed bucket).
type MessageKindUsage struct {
	Kind           Kind
	ProfileID      string
	Model          string
	Calls          int
	FailedCalls    int
	CancelledCalls int
	Tokens         TokenUsage
	TokensKnown    bool
	TimeMs         int64
	AudioInMs      int64
	CharsIn        int
	AudioOutMs     int64
	AvgTTFTMs      *float64
	Cost           CostSummary
	Decisions      []DecisionCall
}

// MessageUsage is the per-kind breakdown of one attributed message.
type MessageUsage struct {
	MessageID string
	Groups    []MessageKindUsage
}

// MessageUsageReport is the per-message view of usage records. Messages are
// ordered by message id; Unattributed aggregates records without a message id.
// MessageUsages keeps any non-empty message id in Messages;
// MessageUsagesForKnown moves ids not in knownMessageIDs into Unattributed.
type MessageUsageReport struct {
	Messages     []MessageUsage
	Unattributed []MessageKindUsage
}

type groupKey struct {
	kind      Kind
	profileID string
	model     string
}

type messageGroupAccum struct {
	ref       ModelRef
	acc       profileAccum
	decisions []DecisionCall
}

func (g *messageGroupAccum) add(rec Record) {
	g.acc.add(rec)
	if rec.Kind != KindDecision {
		return
	}
	call := DecisionCall{
		RecordID:    rec.ID,
		OccurredAt:  rec.OccurredAt,
		Outcome:     rec.Outcome,
		DurationMs:  rec.DurationMs,
		Tokens:      rec.Tokens,
		TokensKnown: rec.TokensKnown,
		Detail:      rec.Detail,
	}
	if rec.CostMicros != nil {
		cost := *rec.CostMicros
		call.CostMicros = &cost
	}
	g.decisions = append(g.decisions, call)
}

func (g *messageGroupAccum) usage() MessageKindUsage {
	decisions := g.decisions
	if decisions == nil {
		decisions = []DecisionCall{}
	}
	sort.Slice(decisions, func(i, j int) bool {
		if !decisions[i].OccurredAt.Equal(decisions[j].OccurredAt) {
			return decisions[i].OccurredAt.Before(decisions[j].OccurredAt)
		}
		return decisions[i].RecordID < decisions[j].RecordID
	})
	return MessageKindUsage{
		Kind:           g.ref.Kind,
		ProfileID:      g.ref.ProfileID,
		Model:          g.ref.Model,
		Calls:          g.acc.calls,
		FailedCalls:    g.acc.failed,
		CancelledCalls: g.acc.cancelled,
		Tokens:         g.acc.totalTokens(),
		TokensKnown:    g.acc.tokensKnown,
		TimeMs:         g.acc.timeMs,
		AudioInMs:      g.acc.audioInMs,
		CharsIn:        g.acc.charsIn,
		AudioOutMs:     g.acc.audioOutMs,
		AvgTTFTMs:      g.acc.ttft.average(),
		Cost:           g.acc.cost.summary(),
		Decisions:      decisions,
	}
}

func addMessageGroup(groups map[groupKey]*messageGroupAccum, rec Record) {
	key := groupKey{kind: rec.Kind, profileID: rec.ProfileID, model: rec.Model}
	group, ok := groups[key]
	if !ok {
		group = &messageGroupAccum{ref: ModelRef{Kind: rec.Kind, ProfileID: rec.ProfileID, Model: rec.Model}}
		groups[key] = group
	}
	group.add(rec)
}

func messageGroups(groups map[groupKey]*messageGroupAccum) []MessageKindUsage {
	out := make([]MessageKindUsage, 0, len(groups))
	for _, group := range groups {
		out = append(out, group.usage())
	}
	sort.Slice(out, func(i, j int) bool {
		left := ModelRef{Kind: out[i].Kind, ProfileID: out[i].ProfileID, Model: out[i].Model}
		right := ModelRef{Kind: out[j].Kind, ProfileID: out[j].ProfileID, Model: out[j].Model}
		return modelRefLess(left, right)
	})
	return out
}

// MessageUsages aggregates records per non-empty message id and per (kind,
// profile, model) group using the same units and cost rules as Summarize.
// Records without a message id go to Unattributed. Tool records are excluded
// like Summarize profiles.
func MessageUsages(records []Record) MessageUsageReport {
	return messageUsages(records, nil)
}

// MessageUsagesForKnown aggregates records per message id, moving records
// whose message id is empty or not in knownMessageIDs into the unattributed
// bucket before grouping. Since grouping happens after filtering, merged
// totals, averages and decisions keep the same Summarize math and ordering.
func MessageUsagesForKnown(records []Record, knownMessageIDs []string) MessageUsageReport {
	known := make(map[string]struct{}, len(knownMessageIDs))
	for _, id := range knownMessageIDs {
		if id != "" {
			known[id] = struct{}{}
		}
	}
	return messageUsages(records, known)
}

// UnattributedMessageUsages groups every non-tool record into the
// unattributed bucket regardless of message id; callers pass records selected
// by the repository's unattributed query.
func UnattributedMessageUsages(records []Record) []MessageKindUsage {
	unattributed := map[groupKey]*messageGroupAccum{}
	for _, rec := range records {
		if rec.Kind == KindTool {
			continue
		}
		addMessageGroup(unattributed, rec)
	}
	return messageGroups(unattributed)
}

func messageUsages(records []Record, known map[string]struct{}) MessageUsageReport {
	report := MessageUsageReport{
		Messages:     []MessageUsage{},
		Unattributed: []MessageKindUsage{},
	}
	byMessage := map[string]map[groupKey]*messageGroupAccum{}
	unattributed := map[groupKey]*messageGroupAccum{}
	for _, rec := range records {
		if rec.Kind == KindTool {
			continue
		}
		attributed := rec.MessageID != ""
		if attributed && known != nil {
			_, attributed = known[rec.MessageID]
		}
		if !attributed {
			addMessageGroup(unattributed, rec)
			continue
		}
		groups, ok := byMessage[rec.MessageID]
		if !ok {
			groups = map[groupKey]*messageGroupAccum{}
			byMessage[rec.MessageID] = groups
		}
		addMessageGroup(groups, rec)
	}
	messageIDs := make([]string, 0, len(byMessage))
	for messageID := range byMessage {
		messageIDs = append(messageIDs, messageID)
	}
	sort.Strings(messageIDs)
	for _, messageID := range messageIDs {
		report.Messages = append(report.Messages, MessageUsage{
			MessageID: messageID,
			Groups:    messageGroups(byMessage[messageID]),
		})
	}
	report.Unattributed = messageGroups(unattributed)
	return report
}

// CostBreakdown splits a priced message's cost into micro-USD components.
type CostBreakdown struct {
	InputMicros      int64 // uncached input tokens
	CachedMicros     int64 // cached-read input tokens
	CacheWriteMicros int64 // cache-write input tokens
	OutputMicros     int64 // completion tokens (including reasoning)
}

// MessageCost is the estimated cost of one assistant reply and its component
// breakdown, both in micro-USD.
type MessageCost struct {
	Micros    int64
	Breakdown CostBreakdown
}

// MessageCosts sums priced LLM step costs per message id with a component
// breakdown. A message gets a cost only when every LLM step of that message
// was priced.
func MessageCosts(records []Record) map[string]MessageCost {
	type accum struct {
		total     int64
		breakdown CostBreakdown
		allPriced bool
	}
	byMessage := map[string]*accum{}
	for _, rec := range records {
		if rec.Kind != KindLLM || rec.MessageID == "" {
			continue
		}
		acc, ok := byMessage[rec.MessageID]
		if !ok {
			acc = &accum{allPriced: true}
			byMessage[rec.MessageID] = acc
		}
		if rec.CostMicros == nil {
			acc.allPriced = false
			continue
		}
		acc.total += *rec.CostMicros
		parts := recordCostBreakdown(rec, *rec.CostMicros)
		acc.breakdown.InputMicros += parts.InputMicros
		acc.breakdown.CachedMicros += parts.CachedMicros
		acc.breakdown.CacheWriteMicros += parts.CacheWriteMicros
		acc.breakdown.OutputMicros += parts.OutputMicros
	}
	out := make(map[string]MessageCost, len(byMessage))
	for messageID, acc := range byMessage {
		if !acc.allPriced {
			continue
		}
		out[messageID] = MessageCost{Micros: acc.total, Breakdown: acc.breakdown}
	}
	return out
}

func recordCostBreakdown(rec Record, total int64) CostBreakdown {
	if rec.Pricing == nil || !rec.TokensKnown {
		return CostBreakdown{InputMicros: total}
	}
	pricing := rec.Pricing
	uncached := rec.Tokens.PromptTokens - rec.Tokens.CachedPromptTokens - rec.Tokens.CacheWriteTokens
	if uncached < 0 {
		uncached = 0
	}
	var raw [4]float64
	if uncached > 0 && pricing.InputPerMTok != nil {
		raw[0] = float64(uncached) * *pricing.InputPerMTok
	}
	if cached := rec.Tokens.CachedPromptTokens; cached > 0 {
		price := pricing.CachedInputPerMTok
		if price == nil {
			price = pricing.InputPerMTok
		}
		if price != nil {
			raw[1] = float64(cached) * *price
		}
	}
	if write := rec.Tokens.CacheWriteTokens; write > 0 {
		price := pricing.CacheWritePerMTok
		if price == nil {
			price = pricing.InputPerMTok
		}
		if price != nil {
			raw[2] = float64(write) * *price
		}
	}
	if completion := rec.Tokens.CompletionTokens; completion > 0 && pricing.OutputPerMTok != nil {
		raw[3] = float64(completion) * *pricing.OutputPerMTok
	}
	return allocateCostBreakdown(total, raw)
}

func allocateCostBreakdown(total int64, raw [4]float64) CostBreakdown {
	var parts [4]int64
	var sum int64
	for i, value := range raw {
		if math.IsNaN(value) || math.IsInf(value, 0) || value <= 0 {
			continue
		}
		part := int64(math.Round(value))
		if part < 0 {
			part = 0
		}
		parts[i] = part
		sum += part
	}
	need := total - sum
	if need > 0 {
		idx := 0
		for i := 1; i < len(raw); i++ {
			if raw[i] > raw[idx] {
				idx = i
			}
		}
		parts[idx] += need
	} else if need < 0 {
		need = -need
		for need > 0 {
			idx := -1
			for i := range parts {
				if parts[i] <= 0 {
					continue
				}
				if idx == -1 || parts[i] > parts[idx] {
					idx = i
				}
			}
			if idx == -1 {
				break
			}
			take := parts[idx]
			if take > need {
				take = need
			}
			parts[idx] -= take
			need -= take
		}
	}
	return CostBreakdown{
		InputMicros:      parts[0],
		CachedMicros:     parts[1],
		CacheWriteMicros: parts[2],
		OutputMicros:     parts[3],
	}
}
