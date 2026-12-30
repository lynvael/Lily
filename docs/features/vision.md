# Vision: screen and webcam as the primary LLM's "eyes"

Status: Planned (future/backlog; not in MVP; code and dependencies not chosen)
Scope: future visual input — scope, scenarios, privacy, failure behavior, testing and technologies.

## Goal and scope

The feature is future scope, not MVP: implementation and dependency selection do not start. It
lets the primary text-to-text model understand the screen and webcam: a separate vision-language
model (VLLM) takes a frame and returns text for the primary LLM's context. A VLLM is needed only
for a text-only primary model; a vision-capable primary model needs no external viewer (future
setting, outside this feature). Target OS: Windows desktop, then Linux desktop; capture exists
only in the desktop app (server/headless mode dropped 2026-12-24). VLLM decision:
[product-decisions.md](../product-decisions.md) item 1; context:
[overview.md](../architecture/overview.md).

In scope (future): one-off snapshot of a monitor or webcam by explicit action; periodic mode with
a visible indicator; frame compression; OpenAI-compatible vision endpoint; description in the
conversation dialogue turn; device, limit and consent settings.

Out of scope: video/frame stream, recording, hidden capture, frame storage, biometrics, window
masking (future), wake-word/voice triggers (future), native multimodality of the primary model,
Linux capture.

## User scenarios

| Scenario | Behavior |
|---|---|
| "What's on the screen?" | Explicit trigger (button/hotkey; voice command — future) → indicator → snapshot of active/selected monitor → description → question in the dialogue with context |
| Webcam | User selects a camera, sees indicator/preview; the snapshot goes to the vision model, video is not recorded |
| Periodic snapshots | Only when explicitly enabled: configured interval and frame limit, permanent visible indicator, one-button off |
| Settings | Source and device (monitor/camera), period, frame size, consent, local/remote VLLM endpoint, global switch |

Without explicit action or consent no capture occurs; the indicator is mandatory and cannot be
hidden by settings; capture can be cancelled before sending and the description previewed before
transfer to the dialogue.

## Proposed architecture

Supporting context `vision` (`internal/vision`: `domain`, `app`, `ports`) — not core, never in
`conversation/domain` or `voice`; imports only `engines` (ID/types) and the standard library, not
`conversation` or `settings`. Ports are consumer-declared in `internal/vision/ports`; adapters in
`adapters/vision/*` ([contexts.md](../architecture/contexts.md)). Vision is a separate later
decision after ADR-0028; the single dialogue stays the only conversation context.

Single-shot ports (no streaming): `ScreenSource`/`WebcamSource.Snapshot(ctx, SnapshotRequest)` →
`ImageFrame` (`DeviceID == ""` = default; zero `MaxWidth`/`MaxHeight` from settings);
`VisionDescriber.Describe(ctx, frame)` → `Description` plus `Close()`;
`VisionDescriberFactory.Build(ctx, profileID)`; `ActiveVisionProfile.ActiveVisionProfileID(ctx)`
is an adapter over `settings/app` ([settings-contracts.md](../architecture/settings-contracts.md))
in the composition root.

`vision/domain`: `ImageSource` (`screen`/`webcam`), `ImageFrame{Bytes, MIME, Width, Height,
CapturedAt, Source}` (non-empty bytes/MIME, dimensions > 0, known source), `Description{Text}`
(non-empty after trim), sentinel errors; only the compressed frame (JPEG/WebP) crosses ports, never
raw RGBA. `vision/app.Service` uses trigger and consent to select the source, get the frame,
resolve `ProfileID` via `ActiveVisionProfile`, build the describer, call `Describe`, close the
engine and return `Description`; the frame is not stored.

**Engine.** `EngineType("vision")` + registry of `VisionDescriber`, registered explicitly in the
composition root. Adapter `adapters/vision/openai` (`EngineID("openai")`, type `vision`); profile
`endpoint` (local VLLM or OpenAI-compatible), `model`, `params` (prompt, limits, timeout); secret
via derived `LILY_<TYPE>_<ID>` ref, not stored. Request: `POST {endpoint}/chat/completions` with
`{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,..."}}`. `ChatModel` is not
overloaded (text, streaming, tied to the dialogue context); vision stays single-shot; a
vision-capable primary model does not use the adapter (future setting "off/native"). See
[engines.md](../architecture/engines.md), [providers.md](../architecture/providers.md).

**Transfer to the primary LLM.** The UI-bound service calls `vision/app.CaptureAndDescribe`, then
the single-dialogue send use case (`conversation/app.SendMessage`) with an ephemeral context
(future extension): `ContextNote{Source, Text}` (`Source` `"vision:screen"`/`"vision:webcam"`) in
`SendMessageCommand.Context []ContextNote` (or the equivalent field on the turn's send command).
Conversation adds `Context` to the current turn's `ChatRequest` as a system block next to the
system prompt; notes are not stored in history; a future voice trigger uses the same chain via
the app API. See [conversation-contracts.md](../architecture/conversation-contracts.md).

## Data flow

1. Trigger → `vision/app`: consent/mode, rate and size limit checks; device selection.
2. `Snapshot` → downscale (reference ≤1280–1568 px on the longer side) → encode JPEG (stdlib
   `image/jpeg`; WebP after verification) within a byte limit.
3. `Describe`: `POST /chat/completions` to the profile; timeout, `ctx` cancellation, limited
   retries for transient errors (not 4xx/cancellation); the frame goes only to this endpoint.
4. Validate `Description` (non-empty, trim to the context limit) → return to `vision/app`.
5. UI passes question + `Description` to `SendMessage` → system context in the primary `ChatRequest`
   → `ReplyStream` → reply.

## Privacy and security

- Explicit consent and trigger only; indicator always visible, including periodic mode; no
  background capture without indicator. Global switch; cancel before sending; preview frame and
  description where possible.
- Local VLLM (loopback) by default; remote endpoint only after explicit configuration and warning,
  HTTPS only (except loopback). Frames are not sent separately to the primary LLM.
- No disk writes (in memory until the reply, then freed); temporary files prohibited by default.
  Logs: metadata only (source, dimensions, bytes, duration, status) — no bytes, base64 or
  description text.
- Secrets only via derived `Profile.SecretRef()`/`SecretResolver` (`LILY_<TYPE>_<ID>`).
- Limits: rate, frame size and bytes, timeout, at most one frame in flight; cancellation frees
  resources.
- Window masking/exclusion (passwords, banks), pause on screen lock, blurring are future; now risk
  reduction is conscious start, preview/confirmation, no storage.
- Capture only in the desktop build; no headless capture path.

## Failure, degradation and cancellation

- Sentinels: `ErrNoActiveVisionProfile`, `ErrCaptureUnavailable`/`ErrPermissionDenied`,
  `ErrFrameTooLarge`, `ErrUnsupportedFormat`, `ErrVisionUnavailable`, `ErrVisionTimeout`,
  `ErrRateLimited`, `ErrInvalidResponse`. Adapter maps HTTP/network failures to port errors
  (`ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`, `ErrInvalidRequest`; see
  [ports.md](../architecture/ports.md)).
- VLLM unavailable, timeout or invalid response → clear error; a fabricated description does
  **not** reach the primary LLM. User may retry or ask without vision ("I can't see the screen,
  I'll answer from text"); periodic mode skips the cycle, backs off, shows a "vision unavailable"
  indicator and accumulates no queue.
- Cancellation/window close → `ctx` cancellation and `Close`; capture failure (no camera
  permission, protected content/black frame) does not crash the app and is never retried
  infinitely.

## Testability

- `vision/app`: table-driven tests with fake `ScreenSource`/`WebcamSource`, `VisionDescriber`,
  `ActiveVisionProfile` — limits, cancellation, engine closure, errors, no describer call without
  consent/trigger.
- `adapters/vision/openai`: contract tests on `httptest.NewServer` — JSON (data URL, MIME, base64),
  auth, response, 401/429/5xx/timeout, cancellation, `Close`; no network/real VLLM.
- Downscale/encode/limits: pure table-driven tests with golden JPEG fixtures in `testdata/`; no
  real screen/camera in CI (manual smoke, fakes in CI). Rules:
  [testing.md](../standards/testing.md).

## Technologies: verify at implementation start

- Windows capture: DXGI Desktop Duplication / Windows.Graphics.Capture / GDI BitBlt (syscall or
  library); multi-monitor, DPI scaling, HDR, DRM/protected windows. Linux later:
  PipeWire/portal/Wayland + V4L2.
- Webcam: Media Foundation/DirectShow or library; Windows permissions, device selection, access
  revocation.
- Encoding: stdlib `image/jpeg` (WebP = separate dependency, not added without need);
  `internal/vision/frame` in pure Go for downscale/encode and tests.
- VLLM endpoint: OpenAI-compatible `/v1/chat/completions` with `image_url` data URL, base64,
  context/output limits, latency. Open question (owner): clarify the VLLM format before
  implementation.
- CGO/build: capture is desktop-only with build tags; no server build compatibility required.
  Dependencies/versions only after a prototype and a separate decision; nothing added to
  [libraries.md](../standards/libraries.md) yet.

## MVP status and open questions

Not in the MVP: implementation and dependency selection do not start; no capture, no `vision`
ports, no vision profile, no `SendMessage` change. Starting requires a separate owner decision
and technology verification.

- Open questions (owner/verification): exact VLLM request format and prompt; WebP support (JPEG
  stdlib is the baseline); deferred window masking/exclusion, pause on screen lock, blurring.
- Outside this feature: the "off/native" setting for a vision-capable primary model.
