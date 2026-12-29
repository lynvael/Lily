package domain

import "errors"

var (
	ErrInvalidTitle            = errors.New("domain: invalid title")
	ErrEmptyMessage            = errors.New("domain: empty message")
	ErrGenerationInProgress    = errors.New("domain: generation in progress")
	ErrMessageNotFound         = errors.New("domain: message not found")
	ErrInvalidMessageState     = errors.New("domain: invalid message state")
	ErrInvalidGenerationParams = errors.New("domain: invalid generation params")
	ErrInvalidModelProfile     = errors.New("domain: invalid model profile")
	ErrContextBudgetExhausted  = errors.New("conversation: context budget exhausted")
	ErrInvalidReplyStats       = errors.New("conversation: invalid reply stats")
	ErrInvalidToolCall         = errors.New("conversation: invalid tool call")
	ErrInvalidMessageArtifacts = errors.New("conversation: invalid message artifacts")
	ErrInvalidReplyActivity    = errors.New("conversation: invalid reply activity")
	ErrInvalidExchange         = errors.New("conversation: invalid exchange")
)
