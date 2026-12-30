# Vision: screen and webcam as the primary LLM's eyes (future)

Status: Planned (not in MVP; code and dependencies not chosen)
Scope: future visual input — idea, scenarios, privacy, failure behavior and open questions.

## Goal and scope

Vision gives the primary text-to-text model eyes: a separate vision-language model takes a frame
and returns a text description for the primary model's context. A viewer model is needed only for
a text-only primary model; a vision-capable primary model needs no external viewer (future
setting). Desktop only (Windows first, Linux later), consistent with desktop-only scope
(owner decision on [product-decisions.md](../product-decisions.md) item 1).

In scope (future): one-off snapshot of a monitor or webcam by explicit action; periodic mode with
a visible indicator; frame compression; OpenAI-compatible vision endpoint; the description joins
the turn as context; device, limit and consent settings.

Out of scope: video or frame streaming, recording, hidden capture, frame storage, biometrics,
window masking (future), wake-word or voice triggers, native multimodality of the primary model,
Linux capture.

## User scenarios

| Scenario | Behavior |
|---|---|
| Ask about the screen | Explicit trigger (button or hotkey; voice later) → indicator → snapshot of the active or selected monitor → description → question sent to the dialogue with that context |
| Webcam | User selects a camera and sees an indicator or preview; the snapshot goes to the vision model and video is not recorded |
| Periodic snapshots | Only when explicitly enabled: configured interval and frame limit, permanent visible indicator, one-button off |
| Settings | Source and device, interval, frame size, consent, local or remote endpoint, global switch |

Without explicit action and consent no capture occurs. The indicator is mandatory and cannot be
hidden by settings. Capture can be cancelled before sending, and the description can be previewed
before it enters the dialogue.

## Proposed shape

- A supporting vision context, not core, outside conversation and voice domains; separate from
  settings and the dialogue.
- Single-shot providers only: capture screen or webcam, describe a compressed image (JPEG or
  WebP), resolve the active vision profile through settings, build the describer, describe, close
  the engine. Only the compressed frame crosses boundaries, never raw pixel buffers, and the frame
  is not stored.
- A dedicated vision engine type and an OpenAI-compatible vision adapter with an endpoint (local
  model server or compatible API), model, prompt, limits and timeout; secrets use the standard
  derived profile-secret pattern ([engines.md](../architecture/engines.md),
  [providers.md](../architecture/providers.md)). The chat model port is not overloaded: vision
  stays single-shot.
- The description reaches the primary model as an ephemeral context note on the current turn's
  request, not stored in history; a future voice trigger uses the same chain
  ([conversation-contracts.md](../architecture/conversation-contracts.md)).

## Data flow

1. Trigger → consent, mode, rate and size checks, device selection.
2. Snapshot → downscale to a reference of at most roughly 1280–1568 px on the longer side →
   encode within a byte limit.
3. Describe with timeout, cancellation and limited retries for transient failures (never for 4xx
   or cancellation); the frame goes only to this endpoint.
4. Validate the description (non-empty, trimmed to the context limit).
5. UI sends the question with the description → system context in the primary request → reply.

## Privacy and security

- Explicit consent and trigger only; a visible indicator even in periodic mode; no background
  capture. Global switch; cancel before sending; preview where possible.
- Local vision model on loopback by default; a remote endpoint only after explicit configuration
  and warning, HTTPS only except loopback. Frames are never sent separately to the primary model.
- No disk writes: frames stay in memory until the reply, temporary files are prohibited by
  default. Logs carry metadata only (source, dimensions, bytes, duration, status), never image
  bytes, base64 or description text.
- Secrets only through the profile secret reference.
- Limits on rate, frame size and bytes, timeout, and at most one frame in flight; cancellation
  frees resources.
- Window masking or exclusion (passwords, banks), pause on screen lock and blurring are future
  work; today risk is reduced by conscious start, preview and no storage.
- Capture exists only in the desktop build; no headless capture path.

## Failure, degradation and cancellation

- Missing active profile, capture unavailable or permission denied, oversized or unsupported
  frame, vision unavailable, timeout, rate limit and invalid response are distinct errors.
  Provider HTTP and network failures map to the shared port error semantics
  ([ports.md](../architecture/ports.md)).
- An unavailable, timed-out or invalid describer never passes a fabricated description to the
  primary model. The user may retry or ask without vision; periodic mode skips the cycle, backs
  off, shows an unavailable indicator and queues nothing.
- Cancellation or window close cancels the request and closes the engine; capture failure (no
  permission, protected content, black frame) does not crash the app and is never retried
  infinitely.

## Testability

- Vision application logic is table-driven with fake capture and describer providers: limits,
  cancellation, engine closure, errors, and no description without consent and trigger.
- The OpenAI-compatible adapter is contract-tested against a local HTTP server: request shape
  (data URL, MIME, base64), auth, response parsing, 401/429/5xx/timeout, cancellation and close;
  no network or real model.
- Downscale, encode and limits are pure unit tests with fixture images; real screens and cameras
  are manual smoke only. Rules: [testing.md](../standards/testing.md).

## Technologies to verify at implementation start

- Windows capture (DXGI Desktop Duplication, Windows.Graphics.Capture or GDI BitBlt): multiple
  monitors, DPI scaling, HDR, DRM or protected windows. Linux later: PipeWire/portal/Wayland and
  V4L2.
- Webcam: Media Foundation or DirectShow; Windows permissions, device selection, access
  revocation.
- Encoding: standard-library JPEG as baseline; WebP only if verified, and a separate dependency
  needs approval.
- Vision endpoint format: OpenAI-compatible chat completions with an `image_url` data URL,
  base64, context and output limits, latency. The exact format and prompt are an open owner
  question.
- Capture is desktop-only behind build tags; dependencies and versions are chosen only after a
  prototype and a separate decision. Nothing is added to
  [libraries.md](../standards/libraries.md) yet.

## MVP status and open questions

Not in the MVP: implementation and dependency selection do not start; no capture, vision
provider, vision profile or send-path change exists. Starting requires a separate owner decision
and technology verification.

- Open questions (owner/verification): exact vision request format and prompt; WebP support
  (JPEG is the baseline); deferred window masking or exclusion, pause on screen lock, blurring.
- Outside this feature: the off/native setting for a vision-capable primary model.
