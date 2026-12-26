package engines_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/lynvael/Lily/internal/engines"
)

func cloneFixtureDescriptor(id engines.EngineID) engines.Descriptor {
	return engines.Descriptor{
		EngineID:    id,
		Type:        engines.EngineLLM,
		DisplayName: "Fixture",
		Description: "Deep clone fixture",
		Capabilities: engines.Capabilities{
			Streaming:        true,
			Languages:        []string{"en", "ru"},
			Voices:           []string{"voice-a"},
			SampleRates:      []int{16000, 24000},
			Formats:          []string{"pcm", "wav"},
			SoundTags:        []string{"[laughter]"},
			MaxContextTokens: 32768,
		},
		Params: []engines.ParamSpec{
			{
				Key:      "mode",
				Label:    "Mode",
				Help:     "Mode help",
				Kind:     engines.ParamEnum,
				Required: true,
				Default:  "fast",
				Enum: []engines.ParamOption{
					{Value: "fast", Label: "Fast"},
					{Value: "slow", Label: "Slow"},
				},
			},
			{
				Key:     "ratio",
				Label:   "Ratio",
				Help:    "Ratio help",
				Kind:    engines.ParamNumber,
				Default: 0.5,
				Min:     float64Ptr(0),
				Max:     float64Ptr(10),
				Step:    float64Ptr(0.5),
			},
			{
				Key:     "count",
				Label:   "Count",
				Kind:    engines.ParamInteger,
				Default: 16384,
				Min:     float64Ptr(1),
				Max:     float64Ptr(131072),
				Step:    float64Ptr(1),
			},
			{
				Key:     "flag",
				Label:   "Flag",
				Kind:    engines.ParamBoolean,
				Default: true,
			},
			{
				Key:     "text",
				Label:   "Text",
				Kind:    engines.ParamString,
				Default: "hello",
			},
		},
	}
}

func mutateDescriptorDeep(desc *engines.Descriptor) {
	desc.DisplayName = "mutated"
	desc.Description = "mutated"
	desc.Capabilities.Streaming = false
	desc.Capabilities.Languages[0] = "xx"
	desc.Capabilities.Voices[0] = "xx"
	desc.Capabilities.SampleRates[0] = 1
	desc.Capabilities.Formats[0] = "xx"
	desc.Capabilities.SoundTags[0] = "xx"
	desc.Capabilities.MaxContextTokens = 1

	mode := &desc.Params[0]
	mode.Key = "mutated"
	mode.Required = false
	mode.Default = "slow"
	mode.Enum[0] = engines.ParamOption{Value: "xx", Label: "XX"}

	ratio := &desc.Params[1]
	*ratio.Min = 5
	*ratio.Max = 6
	*ratio.Step = 7
	ratio.Default = 1.5

	desc.Params[2].Default = "mutated"
	desc.Params[3].Default = false
	desc.Params[4].Default = "mutated"
}

func TestDescriptorCloneIndependence(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*engines.Descriptor)
	}{
		{
			name: "capability slices",
			mutate: func(desc *engines.Descriptor) {
				desc.Capabilities.Languages[0] = "xx"
				desc.Capabilities.Voices[0] = "xx"
				desc.Capabilities.SampleRates[0] = 1
				desc.Capabilities.Formats[0] = "xx"
				desc.Capabilities.SoundTags[0] = "xx"
			},
		},
		{
			name: "params elements",
			mutate: func(desc *engines.Descriptor) {
				desc.Params[0].Key = "mutated"
				desc.Params[0].Required = false
				desc.Params[4].Label = "mutated"
			},
		},
		{
			name: "nested enum options",
			mutate: func(desc *engines.Descriptor) {
				desc.Params[0].Enum[0] = engines.ParamOption{Value: "xx", Label: "XX"}
				desc.Params[0].Enum[1].Value = "yy"
			},
		},
		{
			name: "numeric pointers",
			mutate: func(desc *engines.Descriptor) {
				*desc.Params[1].Min = 5
				*desc.Params[1].Max = 6
				*desc.Params[1].Step = 7
			},
		},
		{
			name: "defaults",
			mutate: func(desc *engines.Descriptor) {
				desc.Params[0].Default = "slow"
				desc.Params[2].Default = "mutated"
				desc.Params[3].Default = false
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name+" clone mutation", func(t *testing.T) {
			original := cloneFixtureDescriptor("fixture")
			cloned := original.Clone()
			require.NotSame(t, original.Params[1].Min, cloned.Params[1].Min)
			require.NotSame(t, original.Params[1].Max, cloned.Params[1].Max)
			require.NotSame(t, original.Params[1].Step, cloned.Params[1].Step)

			tc.mutate(&cloned)
			require.Equal(t, cloneFixtureDescriptor("fixture"), original)
		})
		t.Run(tc.name+" original mutation", func(t *testing.T) {
			original := cloneFixtureDescriptor("fixture")
			cloned := original.Clone()

			tc.mutate(&original)
			require.Equal(t, cloneFixtureDescriptor("fixture"), cloned)
		})
	}
}

func TestRegistryRegisterClonesDescriptor(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*engines.Descriptor)
	}{
		{
			name: "capability slices",
			mutate: func(desc *engines.Descriptor) {
				desc.Capabilities.Languages[0] = "xx"
				desc.Capabilities.Voices[0] = "xx"
				desc.Capabilities.SampleRates[0] = 1
				desc.Capabilities.Formats[0] = "xx"
				desc.Capabilities.SoundTags[0] = "xx"
				desc.Capabilities.MaxContextTokens = 1
			},
		},
		{
			name: "params elements",
			mutate: func(desc *engines.Descriptor) {
				desc.Params[0].Key = "mutated"
				desc.Params[0].Required = false
				desc.Params[4].Label = "mutated"
			},
		},
		{
			name: "nested enum options",
			mutate: func(desc *engines.Descriptor) {
				desc.Params[0].Enum[0] = engines.ParamOption{Value: "xx", Label: "XX"}
				desc.Params[0].Enum[1].Value = "yy"
			},
		},
		{
			name: "numeric pointers",
			mutate: func(desc *engines.Descriptor) {
				*desc.Params[1].Min = 5
				*desc.Params[1].Max = 6
				*desc.Params[1].Step = 7
			},
		},
		{
			name: "defaults",
			mutate: func(desc *engines.Descriptor) {
				desc.Params[0].Default = "slow"
				desc.Params[2].Default = "mutated"
				desc.Params[3].Default = false
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			desc := cloneFixtureDescriptor("fixture")
			require.NoError(t, registry.Register(desc, fakeFactory("fixture", nil)))
			tc.mutate(&desc)

			require.Equal(t, []engines.Descriptor{cloneFixtureDescriptor("fixture")}, registry.List())
			require.NoError(t, registry.ValidateProfile(engines.Profile{
				ID:     "profile-1",
				Engine: "fixture",
				Type:   engines.EngineLLM,
				Params: json.RawMessage(`{"mode":"fast","ratio":10,"count":131072}`),
			}))
		})
	}

	t.Run("stored descriptor does not alias input pointers", func(t *testing.T) {
		registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
		desc := cloneFixtureDescriptor("fixture")
		require.NoError(t, registry.Register(desc, fakeFactory("fixture", nil)))

		listed := registry.List()
		require.Len(t, listed, 1)
		require.NotSame(t, desc.Params[1].Min, listed[0].Params[1].Min)
		require.NotSame(t, desc.Params[1].Max, listed[0].Params[1].Max)
		require.NotSame(t, desc.Params[1].Step, listed[0].Params[1].Step)
	})
}

func TestRegistryListClonesDescriptors(t *testing.T) {
	registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
	require.NoError(t, registry.Register(
		cloneFixtureDescriptor("fixture"),
		fakeFactory("fixture", nil),
	))
	want := []engines.Descriptor{cloneFixtureDescriptor("fixture")}

	first := registry.List()
	require.Equal(t, want, first)
	mutateDescriptorDeep(&first[0])

	second := registry.List()
	require.Equal(t, want, second)
	require.NotSame(t, first[0].Params[1].Min, second[0].Params[1].Min)
	require.NotSame(t, first[0].Params[1].Max, second[0].Params[1].Max)
	require.NotSame(t, first[0].Params[1].Step, second[0].Params[1].Step)

	t.Run("list results do not share nested storage", func(t *testing.T) {
		a := registry.List()
		b := registry.List()
		require.NotSame(t, a[0].Params[1].Min, b[0].Params[1].Min)
		require.NotSame(t, a[0].Params[1].Max, b[0].Params[1].Max)
		require.NotSame(t, a[0].Params[1].Step, b[0].Params[1].Step)

		mutateDescriptorDeep(&a[0])
		require.Equal(t, want, b)
	})

	t.Run("list mutation does not change validation schema", func(t *testing.T) {
		listed := registry.List()
		mutateDescriptorDeep(&listed[0])

		require.NoError(t, registry.ValidateProfile(engines.Profile{
			ID:     "profile-1",
			Engine: "fixture",
			Type:   engines.EngineLLM,
			Params: json.RawMessage(`{"mode":"fast","ratio":0}`),
		}))
		require.ErrorIs(t, registry.ValidateProfile(engines.Profile{
			ID:     "profile-2",
			Engine: "fixture",
			Type:   engines.EngineLLM,
			Params: json.RawMessage(`{"mode":"bogus"}`),
		}), engines.ErrInvalidProfileParams)
	})
}

func TestDescriptorClonePreservesNilAndEmpty(t *testing.T) {
	tests := []struct {
		name  string
		desc  engines.Descriptor
		check func(t *testing.T, got engines.Descriptor)
	}{
		{
			name: "nil slices stay nil",
			desc: engines.Descriptor{
				EngineID: "fixture",
				Type:     engines.EngineLLM,
			},
			check: func(t *testing.T, got engines.Descriptor) {
				require.Nil(t, got.Capabilities.Languages)
				require.Nil(t, got.Capabilities.Voices)
				require.Nil(t, got.Capabilities.SampleRates)
				require.Nil(t, got.Capabilities.Formats)
				require.Nil(t, got.Capabilities.SoundTags)
				require.Nil(t, got.Params)
			},
		},
		{
			name: "empty slices stay non-nil",
			desc: engines.Descriptor{
				EngineID: "fixture",
				Type:     engines.EngineLLM,
				Capabilities: engines.Capabilities{
					Languages:   []string{},
					Voices:      []string{},
					SampleRates: []int{},
					Formats:     []string{},
					SoundTags:   []string{},
				},
				Params: []engines.ParamSpec{},
			},
			check: func(t *testing.T, got engines.Descriptor) {
				require.NotNil(t, got.Capabilities.Languages)
				require.Empty(t, got.Capabilities.Languages)
				require.NotNil(t, got.Capabilities.Voices)
				require.Empty(t, got.Capabilities.Voices)
				require.NotNil(t, got.Capabilities.SampleRates)
				require.Empty(t, got.Capabilities.SampleRates)
				require.NotNil(t, got.Capabilities.Formats)
				require.Empty(t, got.Capabilities.Formats)
				require.NotNil(t, got.Capabilities.SoundTags)
				require.Empty(t, got.Capabilities.SoundTags)
				require.NotNil(t, got.Params)
				require.Empty(t, got.Params)
			},
		},
		{
			name: "nil enum, pointers and default stay nil",
			desc: engines.Descriptor{
				EngineID: "fixture",
				Type:     engines.EngineLLM,
				Params: []engines.ParamSpec{
					{Key: "mode", Kind: engines.ParamEnum},
					{Key: "ratio", Kind: engines.ParamNumber},
				},
			},
			check: func(t *testing.T, got engines.Descriptor) {
				require.Len(t, got.Params, 2)
				require.Nil(t, got.Params[0].Enum)
				require.Nil(t, got.Params[0].Default)
				require.Nil(t, got.Params[1].Min)
				require.Nil(t, got.Params[1].Max)
				require.Nil(t, got.Params[1].Step)
			},
		},
		{
			name: "empty enum stays non-nil",
			desc: engines.Descriptor{
				EngineID: "fixture",
				Type:     engines.EngineLLM,
				Params: []engines.ParamSpec{
					{Key: "mode", Kind: engines.ParamEnum, Enum: []engines.ParamOption{}},
				},
			},
			check: func(t *testing.T, got engines.Descriptor) {
				require.Len(t, got.Params, 1)
				require.NotNil(t, got.Params[0].Enum)
				require.Empty(t, got.Params[0].Enum)
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			cloned := tc.desc.Clone()
			require.Equal(t, tc.desc, cloned)
			tc.check(t, cloned)

			registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			require.NoError(t, registry.Register(tc.desc, fakeFactory("fixture", nil)))

			listed := registry.List()
			require.Len(t, listed, 1)
			require.Equal(t, tc.desc, listed[0])
			tc.check(t, listed[0])
		})
	}
}

func TestDescriptorCloneDefaultValues(t *testing.T) {
	tests := []struct {
		name  string
		value any
	}{
		{name: "nil", value: nil},
		{name: "string", value: "alloy"},
		{name: "bool", value: false},
		{name: "int", value: 16384},
		{name: "int64", value: int64(42)},
		{name: "float64", value: 0.5},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			desc := engines.Descriptor{
				EngineID: "fixture",
				Type:     engines.EngineLLM,
				Params: []engines.ParamSpec{
					{Key: "value", Kind: engines.ParamString, Default: tc.value},
				},
			}

			cloned := desc.Clone()
			require.Len(t, cloned.Params, 1)
			if tc.value == nil {
				require.Nil(t, cloned.Params[0].Default)
			} else {
				require.IsType(t, tc.value, cloned.Params[0].Default)
				require.Equal(t, tc.value, cloned.Params[0].Default)
			}

			registry := engines.NewRegistry[*fakeEngine](engines.EngineLLM)
			require.NoError(t, registry.Register(desc, fakeFactory("fixture", nil)))
			listed := registry.List()
			require.Len(t, listed, 1)
			if tc.value == nil {
				require.Nil(t, listed[0].Params[0].Default)
				return
			}
			require.IsType(t, tc.value, listed[0].Params[0].Default)
			require.Equal(t, tc.value, listed[0].Params[0].Default)
		})
	}
}
