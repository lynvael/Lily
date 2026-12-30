# ADR-0018: User-Configurable TTS Phrase Length Limit

Status: Accepted (2026-12-26); implemented (2026-12-26)
Date: 2026-12-26
Deciders: owner

Complements [ADR-0011](0011-streaming-tts.md) (streaming TTS playback) and [ADR-0015](0015-audio-devices-and-mic-monitor.md) (per-reply settings read through `AudioPreferences`). Recorded as product decision 34.

## Context

The voice pipeline splits streamed reply text into TTS phrases with `SentenceSplitter` (`internal/voice/app/sentence.go`). The splitter used a hardcoded soft limit of 40 runes and cut long fragments at commas, spaces or a hard character boundary. That fixed behaviour gave the user no control: short limits start speech sooner but produce choppy delivery, while longer limits give calmer phrases at the cost of a later start. Punctuation cuts inside a sentence also sounded unnatural, and the 40-rune default split ordinary replies into many small phrases.

The owner asked for a user-editable phrase length setting (product decision 34). The owner chose the range 20–1000 runes (inclusive) with a UI step of 10 and a default of 120.

## Decision

**Settings field `ttsPhraseLimitRunes`.** `Settings` gains an integer `ttsPhraseLimitRunes` (runes, default `120`; allowed range `20..1000` inclusive; out of range → `ErrInvalidTTSPhraseLimitRunes`). Domain constants live in `settings/domain`: `DefaultTTSPhraseLimitRunes = 120`, `MinTTSPhraseLimitRunes = 20`, `MaxTTSPhraseLimitRunes = 1000`; the event field is `FieldTTSPhraseLimitRunes = "ttsPhraseLimitRunes"`; `Settings.UpdateTTSPhraseLimitRunes(runes, now)` validates and emits `SettingsUpdated`. `RestoreSettings` takes the value after `noiseSuppressionDb` and validates it. `settings/app.Service.UpdateTTSPhraseLimitRunes(ctx, runes)` persists through the existing save path and is exposed by `SettingsService` (DTO field `ttsPhraseLimitRunes`, method `UpdateTTSPhraseLimitRunes`); generated bindings include it.

**Persistence and legacy files.** `settings.json` stores `ttsPhraseLimitRunes` via a pointer DTO field. An older file without the field loads the default `120`; an explicit stored out-of-range value (for example 19, 0 or 1001) fails settings load with `ErrInvalidTTSPhraseLimitRunes` instead of being silently clamped — the same precedent as `noiseSuppressionDb`. Saving always writes the field.

**UI (Settings → Voice → Speech).** Directly after the TTS voice field there is a `Slider` "Phrase length limit" over 20–1000 with step 10, default 120, a readout `<N> characters` and the hint "Soft limit: Lily waits until at least this many characters of a reply are buffered, then speaks up to the next sentence boundary. Lower speaks sooner in shorter phrases; higher gives longer phrases with more delay. Applies from the next reply." It auto-saves through the existing 300 ms debounce/batch (no Save button). The hint is linked with `aria-describedby`, and the shared Slider primitive forwards `aria-describedby` to its Thumb. The mock backend validates an integer in 20..1000 and `wailsBackend.normalizeSettings` fills a missing field with 120 for stale bindings.

**Runtime resolution per reply.** `voice/ports.AudioPreferences` gains `TTSPhraseLimitRunes(ctx) (int, error)`, implemented in bootstrap over `settings/app` (`settingsAudioProfiles.TTSPhraseLimitRunes`). `voice/app` reads it once per reply in `completeSend`, when creating the turn's `SentenceSplitter` (a 2 s context bounded from the service context), so a settings change applies from the next reply; an in-flight reply keeps its existing splitter. On a read error or a non-positive value the service logs a warning and falls back to `DefaultSentenceSplitterConfig()` (120); the turn never fails because of this setting. `WithSentenceSplitterConfig` remains a static override that skips the preference read (tests and advanced use).

**Sentence splitter: single limit, sentence boundaries only.** `SentenceSplitter` accumulates reply deltas and emits no phrase while the buffered text is below the configured limit, even if sentence boundaries have already arrived. Once the buffered text reaches the limit, a phrase is emitted at the first sentence boundary — `.`, `!`, `?`, `…` with grouped terminators and closing runes, or a newline — whose end position (runes from the start of the buffer, after closers) is at or beyond the limit. The crossing sentence is included whole, so a phrase may slightly exceed the limit. There is no comma/space cut and no hard cut: boundary-less text stays buffered until a boundary appears or the reply ends. After an emission the remainder restarts from length 0 and follows the same rule; `Flush()` at reply end emits all remaining text as one trimmed phrase regardless of length; empty or whitespace-only text is never emitted. For example `Двадцать? Ну ты и льстец! Хотя... приятно, не скрою.` (52 runes) is emitted as one phrase at reply end under the default 120. The default splitter config is now `SoftLimitRunes: 120`.

The trade-off is that a reply shorter than the limit is voiced only after `DialogueDone` (at flush) rather than at its first sentence boundary; the owner accepted this in exchange for fewer, whole-sentence phrases and predictable length.

## Alternatives considered

| Alternative | Verdict |
|---|---|
| Push setting updates to `voice/app` (subscription or Wails event) | Rejected: a per-reply read through `AudioPreferences` needs no new event, no subscription lifecycle and keeps each reply internally consistent; an in-flight reply is not mutated mid-stream. |
| Snapshot the setting once in `NewService` | Rejected: the setting is auto-saved in Settings and must apply from the next reply without restarting the service or the app. |
| Numeric input instead of a slider | Rejected by the owner: the slider over 20–1000 with step 10 gives a bounded, valid value directly and avoids an out-of-range entry path in the UI. |
| Keep the limit a hardcoded constant | Rejected by the owner: reply pacing is user preference (sooner/shorter vs later/longer). |
| Clamp an out-of-range stored value to the nearest bound | Rejected: silent clamping hides a hand-edited or corrupt config; `noiseSuppressionDb` already rejects out-of-range values on load, so the new field follows the same rule. |
| Keep comma/space or hard cuts once the limit is reached | Rejected: cutting inside a sentence makes TTS prosody and phrase boundaries unnatural; waiting for the next sentence boundary keeps phrases whole even if one slightly exceeds the limit. |
| Record the setting without an ADR | Rejected: the feature changes the splitter semantics (single limit, no comma/space cut, flush behavior), adds a persisted setting with a new error, and carries an explicit latency trade-off for short replies. |

## Consequences

- Simpler for users: phrase length is adjustable in Settings → Voice; higher values give longer, calmer phrases, lower values speak sooner; the hint explains the trade-off and that changes apply from the next reply.
- Behaviour change: under the default 120 a short reply is voiced only when the reply ends; long boundary-less text is buffered until a boundary or reply end; a phrase may exceed the limit by the crossing sentence.
- Failure handling: a settings read error or non-positive runtime value logs a warning and uses 120; the reply still plays. An explicit out-of-range stored value fails settings load rather than being clamped.
- More complex: one settings field through domain/app/file store/UI DTO/service/bindings/bootstrap preference port; per-reply preference read with a bounded context; splitter now single-limit; UI slider primitive forwards `aria-describedby` to its Thumb.
- Tests (implemented): `internal/settings/domain/settings_test.go` (default 120, update boundaries 20/120/1000, 19/1001/0/-1 rejected with `ErrInvalidTTSPhraseLimitRunes`, event field, restore); `internal/settings/app/service_test.go` (persist/reload, validation, save error preserves state, cleanup preserves the value); `adapters/settings/file/store_test.go` (round-trip, JSON key, legacy file default 120, explicit 20/1000 kept, 19/1001/0 rejected); `internal/ui/services_test.go` (DTO field, update method, error wrap); `internal/bootstrap/voice_test.go` (`TTSPhraseLimitRunes` mapping, default, error wrap); `internal/voice/app/sentence_test.go` (single-limit table: below-limit buffering, exact-limit boundary, crossing sentence included whole, grouped terminators/closers, newline, unicode rune counting, no comma/space/hard cut, flush remainder, empty/whitespace never emitted, default 120 buffers a 52-rune reply to flush); `internal/voice/app/tts_phrase_limit_test.go` (per-reply limits 20/40/120/1000, next-reply apply, in-flight reply keeps splitter, read error and non-positive fallback with warning, static override skips the preference read).

See [ADR-0011](0011-streaming-tts.md), [ADR-0015](0015-audio-devices-and-mic-monitor.md), [audio-pipeline.md](../architecture/audio-pipeline.md), [domain-model.md](../architecture/domain-model.md), [ports.md](../architecture/ports.md), [persistence.md](../architecture/persistence.md), [frontend.md](../standards/frontend.md), [ui-ux.md](../design/ui-ux.md), [testing.md](../standards/testing.md), [product-decisions.md](../product-decisions.md).
