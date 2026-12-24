package domain

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/lynvael/Lily/internal/engines"
)

// EngineProfile is the shared engine profile value type.
type EngineProfile = engines.Profile

var profileIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)

// NewEngineProfile trims text fields, normalizes params to a JSON object and
// validates the profile invariants.
func NewEngineProfile(p engines.Profile) (EngineProfile, error) {
	normalized, err := normalizeEngineProfile(p)
	if err != nil {
		return EngineProfile{}, err
	}
	if err := ValidateEngineProfile(normalized); err != nil {
		return EngineProfile{}, err
	}
	return normalized, nil
}

// ValidateEngineProfile checks the profile invariants.
func ValidateEngineProfile(p EngineProfile) error {
	id := strings.TrimSpace(string(p.ID))
	if id == "" {
		return fmt.Errorf("%w: empty profile id", ErrInvalidProfile)
	}
	if !profileIDPattern.MatchString(id) {
		return fmt.Errorf("%w: profile id %q is invalid", ErrInvalidProfile, id)
	}
	if err := p.Type.Validate(); err != nil {
		return fmt.Errorf("%w: profile %q: %w", ErrInvalidProfile, p.ID, err)
	}
	if strings.TrimSpace(string(p.Engine)) == "" {
		return fmt.Errorf("%w: profile %q: empty engine", ErrInvalidProfile, p.ID)
	}
	if _, err := normalizeProfileParams(p.Params); err != nil {
		return err
	}
	return nil
}

func normalizeEngineProfile(p engines.Profile) (EngineProfile, error) {
	p.ID = engines.ProfileID(strings.TrimSpace(string(p.ID)))
	p.Type = engines.EngineType(strings.TrimSpace(string(p.Type)))
	p.Engine = engines.EngineID(strings.TrimSpace(string(p.Engine)))
	p.Endpoint = strings.TrimSpace(p.Endpoint)
	p.Model = strings.TrimSpace(p.Model)
	params, err := normalizeProfileParams(p.Params)
	if err != nil {
		return EngineProfile{}, err
	}
	p.Params = params
	return p, nil
}

func normalizeProfileParams(raw json.RawMessage) (json.RawMessage, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return json.RawMessage(`{}`), nil
	}
	if trimmed[0] != '{' {
		return nil, fmt.Errorf("%w: params must be a JSON object", ErrInvalidProfile)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(trimmed, &object); err != nil {
		return nil, fmt.Errorf("%w: params must be a JSON object: %v", ErrInvalidProfile, err)
	}
	return append(json.RawMessage(nil), trimmed...), nil
}

// ProfileCatalog stores engine profiles keyed by (type, id).
type ProfileCatalog struct {
	byType map[engines.EngineType]map[engines.ProfileID]engines.Profile
}

func NewProfileCatalog() ProfileCatalog {
	return ProfileCatalog{
		byType: map[engines.EngineType]map[engines.ProfileID]engines.Profile{},
	}
}

// Clone returns a deep copy of the catalog.
func (c ProfileCatalog) Clone() ProfileCatalog {
	cloned := NewProfileCatalog()
	for kind, group := range c.byType {
		profiles := make(map[engines.ProfileID]engines.Profile, len(group))
		for id, profile := range group {
			profiles[id] = cloneProfile(profile)
		}
		cloned.byType[kind] = profiles
	}
	return cloned
}

// RestoreProfileCatalog rebuilds and validates a catalog from persisted profiles.
func RestoreProfileCatalog(profiles []engines.Profile) (ProfileCatalog, error) {
	catalog := NewProfileCatalog()
	for _, profile := range profiles {
		if _, err := catalog.Add(profile); err != nil {
			return ProfileCatalog{}, err
		}
	}
	return catalog, nil
}

// Profiles returns a copy of all profiles sorted by type then id.
func (c ProfileCatalog) Profiles() []engines.Profile {
	total := 0
	for _, group := range c.byType {
		total += len(group)
	}
	out := make([]engines.Profile, 0, total)
	for _, group := range c.byType {
		for _, profile := range group {
			out = append(out, cloneProfile(profile))
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Type != out[j].Type {
			return out[i].Type < out[j].Type
		}
		return out[i].ID < out[j].ID
	})
	return out
}

// List returns copies of profiles of one type sorted by id.
func (c ProfileCatalog) List(kind engines.EngineType) []engines.Profile {
	group := c.byType[kind]
	out := make([]engines.Profile, 0, len(group))
	for _, profile := range group {
		out = append(out, cloneProfile(profile))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Get returns a copy of the profile with the given type and id.
func (c ProfileCatalog) Get(kind engines.EngineType, id engines.ProfileID) (engines.Profile, bool) {
	profile, ok := c.byType[kind][id]
	if !ok {
		return engines.Profile{}, false
	}
	return cloneProfile(profile), true
}

// Add validates and inserts a new profile; duplicate (type, id) and
// derived-secret-ref collisions are rejected.
func (c *ProfileCatalog) Add(p engines.Profile) (engines.Profile, error) {
	normalized, err := NewEngineProfile(p)
	if err != nil {
		return engines.Profile{}, err
	}
	if group := c.byType[normalized.Type]; group != nil {
		if _, exists := group[normalized.ID]; exists {
			return engines.Profile{}, fmt.Errorf(
				"%w: %s profile %q",
				ErrDuplicateProfile,
				normalized.Type,
				normalized.ID,
			)
		}
	}
	if collision, ok := c.findSecretRefCollision(normalized); ok {
		return engines.Profile{}, collisionError(normalized, collision)
	}
	if c.byType == nil {
		c.byType = map[engines.EngineType]map[engines.ProfileID]engines.Profile{}
	}
	group := c.byType[normalized.Type]
	if group == nil {
		group = map[engines.ProfileID]engines.Profile{}
		c.byType[normalized.Type] = group
	}
	group[normalized.ID] = cloneProfile(normalized)
	return cloneProfile(normalized), nil
}

// Update replaces an existing profile by its (type, id) key; it rejects
// derived-secret-ref collisions with other profiles.
func (c *ProfileCatalog) Update(p engines.Profile) (engines.Profile, error) {
	normalized, err := NewEngineProfile(p)
	if err != nil {
		return engines.Profile{}, err
	}
	group := c.byType[normalized.Type]
	if _, exists := group[normalized.ID]; !exists {
		return engines.Profile{}, fmt.Errorf(
			"%w: %s profile %q",
			ErrProfileNotFound,
			normalized.Type,
			normalized.ID,
		)
	}
	if collision, ok := c.findSecretRefCollision(normalized); ok {
		return engines.Profile{}, collisionError(normalized, collision)
	}
	group[normalized.ID] = cloneProfile(normalized)
	return cloneProfile(normalized), nil
}

func (c ProfileCatalog) findSecretRefCollision(p engines.Profile) (engines.Profile, bool) {
	ref := p.SecretRef()
	for _, group := range c.byType {
		for id, existing := range group {
			if existing.Type == p.Type && id == p.ID {
				continue
			}
			if existing.SecretRef() == ref {
				return existing, true
			}
		}
	}
	return engines.Profile{}, false
}

func collisionError(p, other engines.Profile) error {
	return fmt.Errorf(
		"%w: profile %q derived secret ref %q collides with %s profile %q",
		ErrInvalidProfile,
		p.ID,
		p.SecretRef(),
		other.Type,
		other.ID,
	)
}

// Delete removes and returns the profile with the given type and id.
func (c *ProfileCatalog) Delete(kind engines.EngineType, id engines.ProfileID) (engines.Profile, error) {
	group := c.byType[kind]
	profile, ok := group[id]
	if !ok {
		return engines.Profile{}, fmt.Errorf("%w: %s profile %q", ErrProfileNotFound, kind, id)
	}
	delete(group, id)
	return cloneProfile(profile), nil
}

func cloneProfile(p engines.Profile) engines.Profile {
	if p.Params != nil {
		p.Params = append(json.RawMessage(nil), p.Params...)
	}
	return p
}
