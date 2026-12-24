//go:build cgo && race

package speexdsp

import "time"

// calibrationStallCeiling is a generous hang guard for race-instrumented test
// builds: the pure-Go NCC calibration runs several times slower under -race
// and varies with runner load, so the production ring budget is not asserted
// here.
const calibrationStallCeiling = 2 * time.Second

// enforceRingAbsorption is false under -race because instrumentation overhead
// can exceed the 500 ms ring window on slower runners.
const enforceRingAbsorption = false
