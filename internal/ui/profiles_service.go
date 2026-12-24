package ui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/lynvael/Lily/internal/engines"
	"github.com/lynvael/Lily/internal/settings/ports"
)

const keyringProbeTimeout = 2 * time.Second

// ErrInvalidProfileKey reports an empty profile kind or id.
var ErrInvalidProfileKey = errors.New("ui: invalid profile key")

var profileKinds = []engines.EngineType{
	engines.EngineLLM,
	engines.EngineSTT,
	engines.EngineTTS,
	engines.EngineDecision,
}

// ProfilesBackend is the settings app API consumed by ProfilesService.
type ProfilesBackend interface {
	ListProfiles(ctx context.Context) ([]engines.Profile, error)
	GetProfile(ctx context.Context, kind engines.EngineType, id engines.ProfileID) (engines.Profile, error)
	ListEngines(ctx context.Context, kind engines.EngineType) ([]engines.Descriptor, error)
	CreateProfile(ctx context.Context, p engines.Profile) (engines.Profile, error)
	UpdateProfile(ctx context.Context, p engines.Profile) (engines.Profile, error)
	DeleteProfile(ctx context.Context, kind engines.EngineType, id engines.ProfileID) error
	KeyringAvailable(ctx context.Context) bool
	SecretStatus(ctx context.Context, ref string) (ports.SecretStatus, error)
	SetSecret(ctx context.Context, ref, value string) (ports.SecretStatus, error)
	ClearSecret(ctx context.Context, ref string) (ports.SecretStatus, error)
}

// ProfilesService binds the engine profile catalog and secret status to the
// frontend. Secret values are write-only and never returned.
type ProfilesService struct {
	backend ProfilesBackend
}

func NewProfilesService(backend ProfilesBackend) *ProfilesService {
	return &ProfilesService{backend: backend}
}

// GetProfiles returns all profiles with secret status and all engine schemas.
// A secret status failure only degrades that profile's secret metadata; the
// snapshot itself still succeeds.
func (s *ProfilesService) GetProfiles() (ProfilesSnapshot, error) {
	ctx := context.Background()
	profiles, err := s.backend.ListProfiles(ctx)
	if err != nil {
		return ProfilesSnapshot{}, fmt.Errorf("ui: list profiles: %w", err)
	}
	descriptors := make([]EngineDescriptor, 0)
	for _, kind := range profileKinds {
		listed, listErr := s.backend.ListEngines(ctx, kind)
		if listErr != nil {
			return ProfilesSnapshot{}, fmt.Errorf("ui: list %s engines: %w", kind, listErr)
		}
		for _, descriptor := range listed {
			descriptors = append(descriptors, toEngineDescriptorDTO(descriptor))
		}
	}
	statusCache := make(map[string]ports.SecretStatus)
	profileDTOs := make([]EngineProfile, 0, len(profiles))
	for _, profile := range profiles {
		status, statusErr := s.secretStatusCached(ctx, profile.SecretRef(), statusCache)
		if statusErr != nil {
			status = degradedSecretStatus(profile.SecretRef())
		}
		dto, dtoErr := toEngineProfileDTO(profile, status)
		if dtoErr != nil {
			return ProfilesSnapshot{}, dtoErr
		}
		profileDTOs = append(profileDTOs, dto)
	}
	return ProfilesSnapshot{
		Profiles:         profileDTOs,
		Engines:          descriptors,
		KeyringAvailable: s.keyringAvailable(ctx),
	}, nil
}

func (s *ProfilesService) keyringAvailable(ctx context.Context) bool {
	probeCtx, cancel := context.WithTimeout(ctx, keyringProbeTimeout)
	defer cancel()
	return s.backend.KeyringAvailable(probeCtx)
}

func degradedSecretStatus(ref string) ports.SecretStatus {
	return ports.SecretStatus{Ref: ref, Source: ports.SecretSourceNone}
}

// CreateProfile validates and stores a new profile, returning it with its
// derived secret status.
func (s *ProfilesService) CreateProfile(input ProfileInput) (EngineProfile, error) {
	ctx := context.Background()
	profile, err := profileFromInput(input)
	if err != nil {
		return EngineProfile{}, err
	}
	created, err := s.backend.CreateProfile(ctx, profile)
	if err != nil {
		return EngineProfile{}, fmt.Errorf("ui: create profile: %w", err)
	}
	return s.profileWithStatus(ctx, created)
}

// UpdateProfile validates and stores an existing profile, returning it with
// its derived secret status.
func (s *ProfilesService) UpdateProfile(input ProfileInput) (EngineProfile, error) {
	ctx := context.Background()
	profile, err := profileFromInput(input)
	if err != nil {
		return EngineProfile{}, err
	}
	updated, err := s.backend.UpdateProfile(ctx, profile)
	if err != nil {
		return EngineProfile{}, fmt.Errorf("ui: update profile: %w", err)
	}
	return s.profileWithStatus(ctx, updated)
}

// DeleteProfile removes a profile; kind and id must be non-empty.
func (s *ProfilesService) DeleteProfile(kind string, id string) error {
	if strings.TrimSpace(kind) == "" || strings.TrimSpace(id) == "" {
		return fmt.Errorf("%w: kind and id are required", ErrInvalidProfileKey)
	}
	if err := s.backend.DeleteProfile(
		context.Background(),
		engines.EngineType(kind),
		engines.ProfileID(id),
	); err != nil {
		return fmt.Errorf("ui: delete profile: %w", err)
	}
	return nil
}

// SetSecret stores a secret value in the keyring and returns its fresh status.
func (s *ProfilesService) SetSecret(ref string, value string) (SecretStatus, error) {
	status, err := s.backend.SetSecret(context.Background(), ref, value)
	if err != nil {
		return SecretStatus{}, fmt.Errorf("ui: set secret: %w", err)
	}
	return toSecretStatusDTO(status), nil
}

// ClearSecret deletes a stored secret value and returns its fresh status.
func (s *ProfilesService) ClearSecret(ref string) (SecretStatus, error) {
	status, err := s.backend.ClearSecret(context.Background(), ref)
	if err != nil {
		return SecretStatus{}, fmt.Errorf("ui: clear secret: %w", err)
	}
	return toSecretStatusDTO(status), nil
}

func (s *ProfilesService) profileWithStatus(
	ctx context.Context,
	profile engines.Profile,
) (EngineProfile, error) {
	status, err := s.secretStatusCached(ctx, profile.SecretRef(), map[string]ports.SecretStatus{})
	if err != nil {
		status = degradedSecretStatus(profile.SecretRef())
	}
	return toEngineProfileDTO(profile, status)
}

func (s *ProfilesService) secretStatusCached(
	ctx context.Context,
	ref string,
	cache map[string]ports.SecretStatus,
) (ports.SecretStatus, error) {
	if status, ok := cache[ref]; ok {
		return status, nil
	}
	status, err := s.backend.SecretStatus(ctx, ref)
	if err != nil {
		return ports.SecretStatus{}, fmt.Errorf("ui: secret status %q: %w", ref, err)
	}
	cache[ref] = status
	return status, nil
}

func profileFromInput(input ProfileInput) (engines.Profile, error) {
	var raw json.RawMessage
	if input.Params != nil {
		data, err := json.Marshal(input.Params)
		if err != nil {
			return engines.Profile{}, fmt.Errorf("ui: encode profile params: %w", err)
		}
		raw = data
	}
	return engines.Profile{
		ID:       engines.ProfileID(input.ID),
		Type:     engines.EngineType(input.Type),
		Engine:   engines.EngineID(input.Engine),
		Endpoint: input.Endpoint,
		Model:    input.Model,
		Params:   raw,
	}, nil
}

func toEngineProfileDTO(profile engines.Profile, status ports.SecretStatus) (EngineProfile, error) {
	params, err := decodeProfileParams(profile.Params)
	if err != nil {
		return EngineProfile{}, err
	}
	source := string(status.Source)
	if source == "" {
		source = string(ports.SecretSourceNone)
	}
	return EngineProfile{
		ID:               string(profile.ID),
		Type:             string(profile.Type),
		Engine:           string(profile.Engine),
		Endpoint:         profile.Endpoint,
		Model:            profile.Model,
		SecretRef:        profile.SecretRef(),
		HasSecret:        status.HasSecret,
		SecretSource:     source,
		KeyringStored:    status.KeyringStored,
		KeyringAvailable: status.KeyringAvailable,
		Params:           params,
	}, nil
}

func decodeProfileParams(raw json.RawMessage) (map[string]any, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return map[string]any{}, nil
	}
	var params map[string]any
	if err := json.Unmarshal(trimmed, &params); err != nil {
		return nil, fmt.Errorf("ui: decode profile params: %w", err)
	}
	if params == nil {
		params = map[string]any{}
	}
	return params, nil
}

func toEngineDescriptorDTO(descriptor engines.Descriptor) EngineDescriptor {
	paramSpecs := make([]ParamSpec, 0, len(descriptor.Params))
	for _, spec := range descriptor.Params {
		paramSpecs = append(paramSpecs, toParamSpecDTO(spec))
	}
	return EngineDescriptor{
		ID:           string(descriptor.EngineID),
		Type:         string(descriptor.Type),
		DisplayName:  descriptor.DisplayName,
		Description:  descriptor.Description,
		Capabilities: toEngineCapabilitiesDTO(descriptor.Capabilities),
		Params:       paramSpecs,
	}
}

func toEngineCapabilitiesDTO(capabilities engines.Capabilities) EngineCapabilities {
	return EngineCapabilities{
		Streaming:        capabilities.Streaming,
		Languages:        copyStrings(capabilities.Languages),
		Voices:           copyStrings(capabilities.Voices),
		SampleRates:      copyInts(capabilities.SampleRates),
		Formats:          copyStrings(capabilities.Formats),
		SoundTags:        copyStrings(capabilities.SoundTags),
		MaxContextTokens: capabilities.MaxContextTokens,
	}
}

func copyStrings(values []string) []string {
	copied := make([]string, len(values))
	copy(copied, values)
	return copied
}

func copyInts(values []int) []int {
	copied := make([]int, len(values))
	copy(copied, values)
	return copied
}

func toParamSpecDTO(spec engines.ParamSpec) ParamSpec {
	dto := ParamSpec{
		Key:      spec.Key,
		Label:    spec.Label,
		Help:     spec.Help,
		Kind:     string(spec.Kind),
		Required: spec.Required,
		Default:  spec.Default,
	}
	if len(spec.Enum) > 0 {
		dto.Enum = make([]ParamOption, 0, len(spec.Enum))
		for _, option := range spec.Enum {
			dto.Enum = append(dto.Enum, ParamOption{Value: option.Value, Label: option.Label})
		}
	}
	dto.Min = copyFloatPtr(spec.Min)
	dto.Max = copyFloatPtr(spec.Max)
	dto.Step = copyFloatPtr(spec.Step)
	return dto
}

func copyFloatPtr(v *float64) *float64 {
	if v == nil {
		return nil
	}
	copied := *v
	return &copied
}

func toSecretStatusDTO(status ports.SecretStatus) SecretStatus {
	source := string(status.Source)
	if source == "" {
		source = string(ports.SecretSourceNone)
	}
	return SecretStatus{
		Ref:              status.Ref,
		HasSecret:        status.HasSecret,
		Source:           source,
		KeyringStored:    status.KeyringStored,
		KeyringAvailable: status.KeyringAvailable,
	}
}
