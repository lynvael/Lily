# ADR-0038: Manual Microphone Sensitivity for Speech Start

Status: Accepted (2026-12-30)
Date: 2026-12-30
Deciders: owner
Author: Luno

## Context

Silero can recognize residual playback echo as speech. Users need a way to reject quiet
input without disabling hands-free interruption. The existing smoothed microphone meter
measures input before echo cancellation and cannot show what reaches Silero.

## Decision

- Store one global speech-start threshold in whole dBFS from −80 through 0. Both endpoints
  are literal. Use −50 dBFS for fresh settings and legacy settings missing the field.
  Preserve explicit zero and reject out-of-range values.
- For listening and barge-in, start speech only when Silero indicates speech and the RMS
  of the same 32 ms, 16 kHz mono frame meets or exceeds the threshold. Measure after echo
  cancellation, or on the actual Silero input when cancellation is bypassed. Keep feeding
  Silero continuously. Preserve pre-roll, speech continuation and end detection. Committed
  changes apply to the next start decision without restarting capture.
- In Audio settings, show the threshold and live input on one scale. Extend the existing
  ephemeral meter event with the highest frame RMS since the previous tick and the signal
  source. Keep the existing pre-cancellation level for other consumers. Label standalone
  monitoring as a raw preview rather than opening another stream or enabling voice capture.

## Alternatives considered

Muting quiet frames would alter Silero's input and clip quiet speech within a phrase.
Replacing Silero with a level trigger would admit loud non-speech sounds. Automatic
sensitivity is deferred.

## Consequences

The threshold distinguishes levels, not speakers. Quiet interruptions may be missed,
onsets longer than the pre-roll may be shortened, and loud echo can still trigger speech.
The initial threshold is a starting point for tuning, not a hardware acceptance result.

## References

- [ADR-0026: Voice capabilities, playback, suppression and metering](0026-voice-capabilities-playback-suppression-and-metering.md)
- [Speech segmentation](../architecture/audio-pipeline.md#speech-segmentation)
- [Echo cancellation verification and pending gates](../architecture/echo-cancellation.md#verification-and-pending-gates)
