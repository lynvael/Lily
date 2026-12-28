// Package permissions declares future permission contracts. It contains only
// interfaces and value types; no enforcement, storage, UI or wiring exists.
package permissions

import "context"

// Scope identifies the interface requesting permission, such as a channel or an
// integration tool.
type Scope string

// Action identifies the protected operation being requested.
type Action string

// Decision is the outcome of a permission request.
type Decision string

const (
	DecisionAllow Decision = "allow"
	DecisionDeny  Decision = "deny"
)

// Request describes one permission question for an interface action.
type Request struct {
	Scope    Scope
	Action   Action
	Resource string
}

// Authorizer answers permission requests for a protected interface.
type Authorizer interface {
	Authorize(ctx context.Context, request Request) (Decision, error)
}
