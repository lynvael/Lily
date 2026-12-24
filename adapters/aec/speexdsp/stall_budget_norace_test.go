//go:build cgo && !race

package speexdsp

import "time"

// calibrationStallCeiling is the production wall-clock ring budget: 500 ms of
// stereo reference at the echo canceller rate.
const calibrationStallCeiling = 500 * time.Millisecond

// enforceRingAbsorption asserts the 48,000-sample reference ring absorbs the
// longest calibration frame.
const enforceRingAbsorption = true
