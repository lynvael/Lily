package engines

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
)

// Price parameter keys shared by the engine descriptors and profile parsing.
const (
	PriceInputPerMTokKey       = "price_input_per_mtok"
	PriceOutputPerMTokKey      = "price_output_per_mtok"
	PriceCachedInputPerMTokKey = "price_cached_input_per_mtok"
	PriceCacheWritePerMTokKey  = "price_cache_write_per_mtok"
	PricePerMinuteKey          = "price_per_minute"
	PricePerMCharKey           = "price_per_mchar"
)

// Pricing is the optional USD price snapshot configured on an engine profile.
// A nil field means "not set" (unpriced), while a pointer to 0 means free.
type Pricing struct {
	InputPerMTok       *float64 `json:"price_input_per_mtok,omitempty"`
	OutputPerMTok      *float64 `json:"price_output_per_mtok,omitempty"`
	CachedInputPerMTok *float64 `json:"price_cached_input_per_mtok,omitempty"`
	CacheWritePerMTok  *float64 `json:"price_cache_write_per_mtok,omitempty"`
	PerMinute          *float64 `json:"price_per_minute,omitempty"`
	PerMChar           *float64 `json:"price_per_mchar,omitempty"`
}

// IsEmpty reports whether no price is configured.
func (p Pricing) IsEmpty() bool {
	return p.InputPerMTok == nil &&
		p.OutputPerMTok == nil &&
		p.CachedInputPerMTok == nil &&
		p.CacheWritePerMTok == nil &&
		p.PerMinute == nil &&
		p.PerMChar == nil
}

// TokenPriceSpecs declares the input/output token price parameters shared by
// LLM and decision profiles (USD per 1M tokens). Both are optional.
func TokenPriceSpecs() []ParamSpec {
	return []ParamSpec{
		{
			Key:   PriceInputPerMTokKey,
			Label: "Input price (USD / 1M tokens)",
			Help:  "Leave empty if you do not know the price; unpriced calls show no cost.",
			Kind:  ParamNumber,
			Min:   priceMin(),
		},
		{
			Key:   PriceOutputPerMTokKey,
			Label: "Output price (USD / 1M tokens)",
			Help:  "Leave empty if you do not know the price; unpriced calls show no cost.",
			Kind:  ParamNumber,
			Min:   priceMin(),
		},
	}
}

// CachedTokenPriceSpecs declares the optional cached-read and cache-write
// token prices for LLM profiles (USD per 1M tokens).
func CachedTokenPriceSpecs() []ParamSpec {
	return []ParamSpec{
		{
			Key:   PriceCachedInputPerMTokKey,
			Label: "Cached input price (USD / 1M tokens)",
			Help:  "Optional; empty = same as input price.",
			Kind:  ParamNumber,
			Min:   priceMin(),
		},
		{
			Key:   PriceCacheWritePerMTokKey,
			Label: "Cache write price (USD / 1M tokens)",
			Help:  "Optional; empty = same as input price.",
			Kind:  ParamNumber,
			Min:   priceMin(),
		},
	}
}

// AudioPriceSpecs declares the optional STT per-audio-minute price parameter.
func AudioPriceSpecs() []ParamSpec {
	return []ParamSpec{
		{
			Key:   PricePerMinuteKey,
			Label: "Price (USD / audio minute)",
			Help:  "Leave empty if you do not know the price; unpriced calls show no cost.",
			Kind:  ParamNumber,
			Min:   priceMin(),
		},
	}
}

// TextPriceSpecs declares the optional TTS per-1M-input-character price parameter.
func TextPriceSpecs() []ParamSpec {
	return []ParamSpec{
		{
			Key:   PricePerMCharKey,
			Label: "Price (USD / 1M input characters)",
			Help:  "Leave empty if you do not know the price; unpriced calls show no cost.",
			Kind:  ParamNumber,
			Min:   priceMin(),
		},
	}
}

func priceMin() *float64 {
	zero := 0.0
	return &zero
}

// ParsePricing reads the optional price parameters from raw profile params.
// Unknown params are ignored; absent, null or empty params yield an empty
// Pricing. Negative or non-finite values are rejected.
func ParsePricing(raw json.RawMessage) (Pricing, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return Pricing{}, nil
	}
	if trimmed[0] != '{' {
		return Pricing{}, fmt.Errorf("%w: pricing params must be a JSON object", ErrInvalidProfileParams)
	}
	var pricing Pricing
	if err := json.Unmarshal(trimmed, &pricing); err != nil {
		return Pricing{}, fmt.Errorf("%w: parse pricing: %v", ErrInvalidProfileParams, err)
	}
	for _, price := range []struct {
		name  string
		value *float64
	}{
		{name: PriceInputPerMTokKey, value: pricing.InputPerMTok},
		{name: PriceOutputPerMTokKey, value: pricing.OutputPerMTok},
		{name: PriceCachedInputPerMTokKey, value: pricing.CachedInputPerMTok},
		{name: PriceCacheWritePerMTokKey, value: pricing.CacheWritePerMTok},
		{name: PricePerMinuteKey, value: pricing.PerMinute},
		{name: PricePerMCharKey, value: pricing.PerMChar},
	} {
		if price.value == nil {
			continue
		}
		if math.IsNaN(*price.value) || math.IsInf(*price.value, 0) || *price.value < 0 {
			return Pricing{}, fmt.Errorf(
				"%w: %s: price %v must be a finite number >= 0",
				ErrInvalidProfileParams,
				price.name,
				*price.value,
			)
		}
	}
	return pricing, nil
}

// Clone returns a deep copy of the pricing snapshot.
func (p Pricing) Clone() Pricing {
	return Pricing{
		InputPerMTok:       cloneFloat(p.InputPerMTok),
		OutputPerMTok:      cloneFloat(p.OutputPerMTok),
		CachedInputPerMTok: cloneFloat(p.CachedInputPerMTok),
		CacheWritePerMTok:  cloneFloat(p.CacheWritePerMTok),
		PerMinute:          cloneFloat(p.PerMinute),
		PerMChar:           cloneFloat(p.PerMChar),
	}
}

func cloneFloat(v *float64) *float64 {
	if v == nil {
		return nil
	}
	cloned := *v
	return &cloned
}
