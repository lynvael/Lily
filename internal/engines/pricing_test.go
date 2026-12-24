package engines_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

func TestParsePricing(t *testing.T) {
	tests := []struct {
		name    string
		raw     json.RawMessage
		want    engines.Pricing
		wantErr bool
	}{
		{name: "nil", raw: nil, want: engines.Pricing{}},
		{name: "null", raw: json.RawMessage(`null`), want: engines.Pricing{}},
		{name: "empty object", raw: json.RawMessage(`{}`), want: engines.Pricing{}},
		{
			name: "unrelated params ignored",
			raw:  json.RawMessage(`{"context_window":8192,"confidence_threshold":0.5}`),
			want: engines.Pricing{},
		},
		{
			name: "all prices",
			raw: json.RawMessage(`{
				"price_input_per_mtok": 3,
				"price_output_per_mtok": 15.5,
				"price_cached_input_per_mtok": 0.3,
				"price_cache_write_per_mtok": 3.75,
				"price_per_minute": 0.006,
				"price_per_mchar": 15
			}`),
			want: engines.Pricing{
				InputPerMTok:       ptr(3.0),
				OutputPerMTok:      ptr(15.5),
				CachedInputPerMTok: ptr(0.3),
				CacheWritePerMTok:  ptr(3.75),
				PerMinute:          ptr(0.006),
				PerMChar:           ptr(15.0),
			},
		},
		{
			name: "explicit zero is priced-free",
			raw:  json.RawMessage(`{"price_input_per_mtok":0,"price_per_mchar":0}`),
			want: engines.Pricing{
				InputPerMTok: ptr(0.0),
				PerMChar:     ptr(0.0),
			},
		},
		{
			name: "partial prices keep unset fields nil",
			raw:  json.RawMessage(`{"price_output_per_mtok": 1.25}`),
			want: engines.Pricing{OutputPerMTok: ptr(1.25)},
		},
		{name: "negative rejected", raw: json.RawMessage(`{"price_input_per_mtok":-1}`), wantErr: true},
		{name: "wrong type rejected", raw: json.RawMessage(`{"price_input_per_mtok":"3"}`), wantErr: true},
		{name: "malformed json rejected", raw: json.RawMessage(`{`), wantErr: true},
		{name: "non-object rejected", raw: json.RawMessage(`[]`), wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := engines.ParsePricing(tc.raw)
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestPricingIsEmptyAndClone(t *testing.T) {
	require.True(t, engines.Pricing{}.IsEmpty())
	require.False(t, engines.Pricing{InputPerMTok: ptr(0.0)}.IsEmpty())

	original := engines.Pricing{
		InputPerMTok:  ptr(1.0),
		OutputPerMTok: ptr(2.0),
		PerMinute:     ptr(0.0),
	}
	cloned := original.Clone()
	require.Equal(t, original, cloned)
	*cloned.InputPerMTok = 99
	require.Equal(t, 1.0, *original.InputPerMTok)
	require.NotSame(t, original.InputPerMTok, cloned.InputPerMTok)
}

func TestPricingSpecValidation(t *testing.T) {
	specs := append([]engines.ParamSpec{}, engines.TokenPriceSpecs()...)
	specs = append(specs, engines.CachedTokenPriceSpecs()...)
	specs = append(specs, engines.AudioPriceSpecs()...)
	specs = append(specs, engines.TextPriceSpecs()...)

	for _, spec := range specs {
		require.False(t, spec.Required, spec.Key)
		require.Nil(t, spec.Default, spec.Key)
		require.NotNil(t, spec.Min, spec.Key)
		require.Equal(t, 0.0, *spec.Min, spec.Key)
		require.NotEmpty(t, spec.Label, spec.Key)
		require.NotEmpty(t, spec.Help, spec.Key)
	}

	tests := []struct {
		name    string
		raw     string
		wantErr bool
	}{
		{name: "absent prices valid", raw: `{}`, wantErr: false},
		{name: "zero price valid", raw: `{"price_input_per_mtok":0}`, wantErr: false},
		{
			name:    "all prices valid",
			raw:     `{"price_input_per_mtok":1,"price_output_per_mtok":2,"price_cached_input_per_mtok":0.1,"price_cache_write_per_mtok":1.5,"price_per_minute":0.01,"price_per_mchar":10}`,
			wantErr: false,
		},
		{name: "negative input rejected", raw: `{"price_input_per_mtok":-0.01}`, wantErr: true},
		{name: "negative minute rejected", raw: `{"price_per_minute":-1}`, wantErr: true},
		{name: "negative chars rejected", raw: `{"price_per_mchar":-1}`, wantErr: true},
		{name: "string rejected", raw: `{"price_output_per_mtok":"2"}`, wantErr: true},
		{name: "unknown key still rejected", raw: `{"price_unknown":1}`, wantErr: true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := engines.ValidateParams(specs, json.RawMessage(tc.raw))
			if tc.wantErr {
				require.ErrorIs(t, err, engines.ErrInvalidProfileParams)
				return
			}
			require.NoError(t, err)
		})
	}
}

func ptr[T any](v T) *T { return &v }
