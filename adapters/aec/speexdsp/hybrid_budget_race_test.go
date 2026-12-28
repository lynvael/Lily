//go:build cgo && race

package speexdsp

import "time"

const hybridFrameBudget = 100 * time.Millisecond
