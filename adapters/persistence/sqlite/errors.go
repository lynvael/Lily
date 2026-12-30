package sqlite

import "errors"

// ErrCorruptData marks a stored row that cannot be restored into a valid domain value.
var ErrCorruptData = errors.New("corrupt data")

// ErrIncompatibleSchema marks an existing database whose schema does not match
// one of the exact embedded schema versions.
var ErrIncompatibleSchema = errors.New("incompatible database schema")

// Background receipt errors.
var (
	// ErrReceiptNotFound marks a lookup or transition for an unknown receipt id.
	ErrReceiptNotFound = errors.New("receipt not found")
	// ErrReceiptConflict marks a uniqueness conflict: another outstanding
	// receipt for the instance and session, a reused prompt id within the
	// identity, or an already linked report reply.
	ErrReceiptConflict = errors.New("receipt conflict")
	// ErrReceiptInvalid marks malformed receipt input or arguments.
	ErrReceiptInvalid = errors.New("invalid receipt")
	// ErrReceiptInvalidTransition marks a lifecycle transition not allowed from
	// the current receipt state.
	ErrReceiptInvalidTransition = errors.New("invalid receipt transition")
	// ErrReceiptNotReportable marks a report link attempt for a receipt that is
	// not completed, including one already linked.
	ErrReceiptNotReportable = errors.New("receipt not reportable")
	// ErrReceiptReplyInvalid marks a report link target that is missing or not
	// a pending or streaming assistant reply.
	ErrReceiptReplyInvalid = errors.New("invalid receipt report reply")
)
