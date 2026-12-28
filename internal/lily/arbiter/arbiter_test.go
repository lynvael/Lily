package arbiter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	arbiter "github.com/lynvael/Lily/internal/lily/arbiter"
	domain "github.com/lynvael/Lily/internal/lily/domain"
)

func TestNewValidation(t *testing.T) {
	_, err := arbiter.New(
		domain.NewLily(),
		arbiter.WithInterruptionSettings(&fakeSettings{}),
		arbiter.WithHistory(&fakeHistory{}),
	)
	require.ErrorIs(t, err, arbiter.ErrInvalidConfig)

	factory := &fakeDecisionFactory{model: &fakeDecisionModel{}}
	_, err = arbiter.New(
		domain.NewLily(),
		arbiter.WithInterruptionSettings(&fakeSettings{}),
		arbiter.WithHistory(&fakeHistory{}),
		arbiter.WithDecisionModels(factory),
		arbiter.WithDecisionTimeout(0),
	)
	require.ErrorIs(t, err, arbiter.ErrInvalidConfig)

	_, err = arbiter.New(
		domain.NewLily(),
		arbiter.WithInterruptionSettings(&fakeSettings{}),
		arbiter.WithHistory(&fakeHistory{}),
		arbiter.WithDecisionModels(factory),
		arbiter.WithDecisionTimeout(-time.Second),
	)
	require.ErrorIs(t, err, arbiter.ErrInvalidConfig)

	_, err = arbiter.New(
		nil,
		arbiter.WithInterruptionSettings(&fakeSettings{}),
		arbiter.WithHistory(&fakeHistory{}),
		arbiter.WithDecisionModels(factory),
	)
	require.ErrorIs(t, err, arbiter.ErrInvalidConfig)

	svc, err := arbiter.New(
		domain.NewLily(),
		arbiter.WithInterruptionSettings(&fakeSettings{}),
		arbiter.WithHistory(&fakeHistory{}),
		arbiter.WithDecisionModels(factory),
	)
	require.NoError(t, err)
	require.NotNil(t, svc)
}
