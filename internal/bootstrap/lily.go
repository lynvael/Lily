package bootstrap

import (
	"log/slog"

	lilyadapter "github.com/lynvael/Lily/internal/bootstrap/internal/lily"
	conversationapp "github.com/lynvael/Lily/internal/conversation/app"
	lilyapp "github.com/lynvael/Lily/internal/lily/app"
	lilydomain "github.com/lynvael/Lily/internal/lily/domain"
	lilyports "github.com/lynvael/Lily/internal/lily/ports"
	settingsapp "github.com/lynvael/Lily/internal/settings/app"
)

// newLilyService creates the one application-wide Lily entity and its bridged
// ports for one application lifetime.
func newLilyService(
	conversations *conversationapp.Service,
	settings *settingsapp.Service,
	decisions lilyports.DecisionModelFactory,
	logger *slog.Logger,
	opts ...lilyapp.Option,
) (*lilyapp.Service[conversationapp.ReplyStream], error) {
	all := []lilyapp.Option{
		lilyapp.WithInterruptionSettings(lilyadapter.NewInterruptionSettings(settings)),
		lilyapp.WithHistory(lilyadapter.NewHistory(conversations)),
		lilyapp.WithDecisionModels(decisions),
		lilyapp.WithSystemInstructions(lilyadapter.NewSystemInstructions(settings)),
		lilyapp.WithLogger(logger),
	}
	all = append(all, opts...)
	return lilyapp.New(lilydomain.NewLily(), lilyadapter.NewGeneration(conversations), all...)
}
