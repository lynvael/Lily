package file

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"

	"github.com/lynvael/Lily/internal/engines"
	settingsdomain "github.com/lynvael/Lily/internal/settings/domain"
	"github.com/lynvael/Lily/internal/settings/ports"
)

const profilesVersion = 1

// ProfileStore persists the engine profile catalog as a versioned JSON file.
type ProfileStore struct {
	path string
}

func NewProfileStore(path string) *ProfileStore {
	return &ProfileStore{path: path}
}

var _ ports.ProfileStore = (*ProfileStore)(nil)

type profilesDTO struct {
	Version  int               `json:"version"`
	Profiles []engines.Profile `json:"profiles"`
}

// Load reads the profile catalog. A missing file yields an empty catalog
// without creating the file.
func (s *ProfileStore) Load(_ context.Context) (settingsdomain.ProfileCatalog, error) {
	data, err := os.ReadFile(s.path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return settingsdomain.NewProfileCatalog(), nil
		}
		return settingsdomain.ProfileCatalog{}, fmt.Errorf("settings/file: read %s: %w", s.path, err)
	}

	var dto profilesDTO
	if err := json.Unmarshal(data, &dto); err != nil {
		return settingsdomain.ProfileCatalog{}, fmt.Errorf("settings/file: parse %s: %w", s.path, err)
	}
	if dto.Version == 0 {
		return settingsdomain.ProfileCatalog{}, fmt.Errorf(
			"settings/file: parse %s: missing profile schema version",
			s.path,
		)
	}
	if dto.Version != profilesVersion {
		return settingsdomain.ProfileCatalog{}, fmt.Errorf(
			"settings/file: parse %s: unsupported profile schema version %d",
			s.path,
			dto.Version,
		)
	}
	catalog, err := settingsdomain.RestoreProfileCatalog(dto.Profiles)
	if err != nil {
		return settingsdomain.ProfileCatalog{}, fmt.Errorf("settings/file: parse %s: %w", s.path, err)
	}
	return catalog, nil
}

// Save writes the catalog atomically in the versioned format.
func (s *ProfileStore) Save(_ context.Context, catalog settingsdomain.ProfileCatalog) error {
	dto := profilesDTO{
		Version:  profilesVersion,
		Profiles: catalog.Profiles(),
	}
	data, err := json.MarshalIndent(dto, "", "  ")
	if err != nil {
		return fmt.Errorf("settings/file: marshal profiles: %w", err)
	}
	return writeFileAtomic(s.path, data)
}
