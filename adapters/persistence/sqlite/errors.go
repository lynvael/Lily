package sqlite

import "errors"

// ErrCorruptData marks a stored row that cannot be restored into a valid domain value.
var ErrCorruptData = errors.New("corrupt data")

// ErrIncompatibleSchema marks an existing database whose schema is not the
// single-dialogue schema created by 000001_init.sql.
var ErrIncompatibleSchema = errors.New("incompatible database schema")
