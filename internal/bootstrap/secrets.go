package bootstrap

import (
	"fmt"
	"os"

	"github.com/lynvael/Lily/adapters/secrets/keyring"
	"github.com/lynvael/Lily/internal/platform/config"
	"github.com/lynvael/Lily/internal/platform/secrets"
)

func newSecretStore() (*secrets.Store, error) {
	store, err := secrets.NewStore(config.EnvFilePath(), keyring.New(), os.LookupEnv)
	if err != nil {
		return nil, fmt.Errorf("bootstrap: secrets: %w", err)
	}
	return store, nil
}
