//go:build cgo && !race

package speexdsp

import "time"

const hybridFrameBudget = 10 * time.Millisecond
