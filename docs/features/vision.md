# Vision: Screen and Webcam as the Primary LLM's "Eyes"

Status: future / backlog (not MVP, code and dependencies not chosen)
Date: 2026-12-23

## Status and goal

The feature is fixed for the future: it is not in the MVP, implementation and dependency selection do not start. The goal is to give the primary text-to-text model understanding of the screen and webcam: a separate vision-language model (VLLM) receives a frame and returns text for the primary LLM's context. VLLM is needed only for a text-only model; if the primary model is itself vision-capable, an external "viewer" is not needed (future setting, outside this feature). Target OS: Windows desktop → Linux desktop; capture only in the desktop app (server/headless mode is out of scope — dropped 2026-12-24). See [overview.md](../architecture/overview.md); the VLLM decision — [product-decisions.md](../product-decisions.md) (item 1).

## Boundaries

- In scope (future): one-off snapshot of a monitor or webcam by explicit action; periodic mode with a visible indicator; frame compression; OpenAI-compatible vision endpoint; description in `conversation/app`; device, limit and consent settings.
- Out of scope: video/frame stream, recording, hidden capture, frame storage, biometrics, window masking (future), wake-word/voice triggers (future), native multimodality of the primary model, Linux capture.

## User scenarios

| Scenario | Behavior |
|---|---|
| "What's on the screen?" | Explicit trigger (button/hotkey; voice command — future) → indicator → snapshot of the active/selected monitor → description → question in the dialogue with context |
| Webcam | The user selects a camera, sees the indicator/preview; the snapshot goes to the vision model, video is not recorded |
| Periodic snapshots | Only when explicitly enabled: configured interval and frame limit, a permanent visible indicator, one-button off |
| Settings | Source and device (monitor/camera), period, frame size, consent, local/remote VLLM endpoint, global switch |

Without an explicit action/consent, capture is not performed; the indicator is mandatory and is not hidden by settings; capture can be cancelled before sending and the description can be seen before transfer to the dialogue.

## Architecture

A new supporting context `vision` (`internal/vision`: `domain`, `app`, `ports`): the feature is not a core part of the product and must not end up in `conversation/domain`/`voice`; `vision` does not import `conversation`/`settings`, it depends only on `engines` (ID/types) and stdlib. Ports are declared by the consumer (`vision/app`) — `internal/vision/ports`; adapters — `adapters/vision/*`. Rules — [contexts.md](../architecture/contexts.md).

```go
type SnapshotRequest struct{ DeviceID string; MaxWidth, MaxHeight int } // DeviceID "" = default; 0 = from settings
type ScreenSource interface { Snapshot(ctx context.Context, req SnapshotRequest) (domain.ImageFrame, error) }
type WebcamSource interface { Snapshot(ctx context.Context, req SnapshotRequest) (domain.ImageFrame, error) }
// Single request without streaming; the description prompt is set by the profile.
type VisionDescriber interface {
    Describe(ctx context.Context, frame domain.ImageFrame) (domain.Description, error)
    Close() error
}
type VisionDescriberFactory interface { Build(ctx context.Context, profileID engines.ProfileID) (VisionDescriber, error) }
// Implemented by an adapter over settings/app in the composition root.
type ActiveVisionProfile interface { ActiveVisionProfileID(ctx context.Context) (engines.ProfileID, error) }
```

`vision/domain`: `ImageSource` (`screen`/`webcam`), `ImageFrame{Bytes, MIME, Width, Height, CapturedAt, Source}` (validation: non-empty bytes/MIME, dimensions > 0, known source), `Description{Text string}` (non-empty after trim) and sentinel errors. Only the compressed frame (JPEG/WebP) passes through the ports, not raw RGBA. `vision/app.Service` based on the trigger and consent selects the source, gets the frame, obtains the `ProfileID` via `ActiveVisionProfile`, builds the `VisionDescriber` with the factory, calls `Describe`, closes the engine, returns `Description`; the frame is not stored.

**Engine.** In `engines`, `EngineType("vision")` and a `*engines.Registry[vision/ports.VisionDescriber]` registry are added (explicit registration in the composition root, `internal/bootstrap/engines.go`). Adapter `adapters/vision/openai`, `EngineID("openai")`, `Type: "vision"`, `EngineProfile` profile with `endpoint` (local VLLM or OpenAI-compatible server), `model`, `params` (prompt, limits, timeout); the secret reference follows the same derived model (`LILY_<TYPE>_<ID>`, not stored in the profile). Request — `POST {endpoint}/chat/completions` with the part `{"type":"image_url","image_url":{"url":"data:image/jpeg;base64,..."}}`. We do not overload `ChatModel` (it is text, streaming, tied to `conversation`); vision is a separate single-shot port. For a vision-capable primary model the adapter is not used (future setting "off/native"); registry — [engines.md](../architecture/engines.md).

**Transfer to the primary LLM.** The UI-bound service, on trigger, calls `vision/app.CaptureAndDescribe`, then `conversation/app.SendMessage` with an ephemeral context (future extension):

```go
// conversation/app
type ContextNote struct{ Source, Text string } // Source: "vision:screen" | "vision:webcam"
// SendMessageCommand{ConversationID, Text, Context []ContextNote}
```

`conversation/app` adds `Context` to the current turn's `ChatRequest` as a system block (next to the system prompt); the notes are not written to `Conversation` or history; a future voice trigger uses the same chain through the app API.

## Data flow

1. Trigger → `vision/app`: consent/mode, rate and size limit checks; device selection.
2. `ScreenSource`/`WebcamSource.Snapshot` → downscale (reference ≤1280–1568 px on the longer side) → encode JPEG (stdlib `image/jpeg`; WebP — after verification) with a byte limit.
3. `VisionDescriber.Describe`: `POST /chat/completions` to the selected profile; timeout, cancellation via `ctx`, limited retries for transient errors (not for 4xx/cancellation); the frame goes only to this endpoint.
4. Validation of `Description` (not empty, trimming to the context limit) → return to `vision/app`.
5. UI passes the question and `Description` to `conversation/app.SendMessage` → system context in the primary model's `ChatRequest` → `ReplyStream` → reply.

## Privacy and security

- Only explicit consent and a trigger; the capture indicator is always visible, including periodic; there is no background capture without an indicator. Global switch, cancellation before sending, frame/description preview where possible.
- Local VLLM (loopback) — by default. Remote endpoint — only after explicit configuration and a warning; remote URL only HTTPS (except loopback). Frames are not sent to the primary LLM separately.
- Frames are not written to disk (in memory until the reply, then freed), temporary files are prohibited by default. Logs — metadata only (source, dimensions, bytes, duration, status), without bytes/base64/description text. Secrets — only via the derived `Profile.SecretRef()`/`SecretResolver` (same `LILY_<TYPE>_<ID>` convention).
- Limits: rate, frame size and bytes, timeout, no more than one frame in flight; context cancellation frees resources.
- Window masking/exclusion (passwords, banks), pause on screen lock, blurring — future; for now risk reduction is conscious start, preview/confirmation and no storage.
- Capture only in the desktop build; server/headless mode is out of scope, so there is no headless capture path.

## Errors and degradation

- Sentinel errors: `ErrNoActiveVisionProfile`, `ErrCaptureUnavailable`/`ErrPermissionDenied`, `ErrFrameTooLarge`, `ErrUnsupportedFormat`, `ErrVisionUnavailable`, `ErrVisionTimeout`, `ErrRateLimited`, `ErrInvalidResponse`; the adapter maps HTTP statuses/network into port errors (`ErrProviderUnavailable`, `ErrProviderUnauthorized`, `ErrRateLimited`, `ErrInvalidRequest` — as in [ports.md](../architecture/ports.md)).
- VLLM unavailable/timeout/invalid response → clear error; a fabricated description does **not** go to the primary LLM. You can retry or ask without vision ("I can't see the screen, I'll answer from text"); in periodic mode — skip the cycle and backoff, "vision unavailable" indicator, without accumulating a queue.
- Cancellation/window close → `ctx` cancellation and `VisionDescriber.Close`; a capture failure (no camera permission, protected content/black frame) does not crash the application and is not retried infinitely.

## Testability

- `vision/app` — table-driven tests with fake `ScreenSource`/`WebcamSource`, fake `VisionDescriber`, fake `ActiveVisionProfile`: limits, cancellation, engine closure, errors, absence of a describer call without consent/trigger.
- `adapters/vision/openai` — contract tests on `httptest.NewServer`: JSON (data URL, MIME, base64), auth, response, 401/429/5xx/timeout, cancellation, `Close`; network and real VLLM are not needed.
- Downscale/encode/limits — pure table-driven tests with golden JPEG fixtures in `testdata/`; real screen/camera are not used in CI (manual smoke, fakes in CI).

## Technologies: verify at implementation start

- Windows screen capture: DXGI Desktop Duplication / Windows.Graphics.Capture / GDI BitBlt (syscall or library); multi-monitor, DPI scaling, HDR, DRM/protected windows. Linux later: PipeWire/portal/Wayland + V4L2.
- Webcam: Media Foundation/DirectShow or a library; Windows permissions, device selection, access revocation.
- Encoding: `image/jpeg` stdlib (WebP — a separate dependency, do not add without need); `internal/vision/frame` (pure Go) for downscale/encode and tests.
- VLLM endpoint: OpenAI-compatible `/v1/chat/completions` with `image_url` (data URL), base64, context/output limits, latency; clarify the VLLM format with the owner. See [engines.md](../architecture/engines.md).
- CGO/build: capture — desktop-only, build tags; server/headless mode is out of scope, so no server build compatibility is required; dependencies and versions — only after a prototype and a separate decision; we do not add anything to [libraries.md](../standards/libraries.md) yet.

## MVP vs future

The feature is not in the MVP: no capture, no `vision` ports, no vision profile, no `SendMessage` change. Everything above is backlog; starting requires a separate owner decision and technology verification.
