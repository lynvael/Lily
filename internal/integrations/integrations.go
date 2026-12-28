// Package integrations declares contracts for external channels. A
// ChannelResponder is an outbound channel; tool integration uses the existing
// tools.Tool separately without importing this package, and the two are not a
// mutually exclusive classification. No implementations, storage, registry or
// wiring exist.
package integrations

import "context"

// ChannelKind identifies an external channel kind.
type ChannelKind string

// ChannelRef identifies an external channel destination.
type ChannelRef struct {
	Kind        ChannelKind
	ExternalRef string
}

// ChannelResponder sends text to an external channel.
type ChannelResponder interface {
	SendText(ctx context.Context, channel ChannelRef, text string) error
}
