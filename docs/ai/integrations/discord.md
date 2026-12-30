# Discord integration

Status: Planned (not implemented; only the root channel contract exists)
Scope: planned Discord text and voice integration — scope, host question, flows, platform
limitations, security and verification constraints. No integration runtime, bindings, adapters,
consumers, registry, permission wiring or voice exists, and the libraries below are not in
`go.mod`.

## Planned scope and current status

Text and voice are both planned: without voice the integration makes no sense (owner decision,
[product-decisions.md](../product-decisions.md) item 5). Text messages would enter Lily's one
dialogue through the shared send path and the reply would be sent back as outbound text; in a
voice channel the bot would hear speech (activity detection → STT → dialogue → TTS) and reply by
voice. Only the root channel contract exists: a channel kind, an external reference and an
outbound text responder. There is no channel-binding table or routing contract; grouping or
routing between Discord channels and the one dialogue is future contract work.

Discord voice requires end-to-end encryption: since March 1, 2026 the DAVE protocol is mandatory
for all voice and video calls, and unencrypted fallback was removed. Any voice design must use
DAVE.

## Planned libraries

`disgo` (REST, gateway and voice, with a DAVE session hook), `godave`/`libdave` (CGO binding for
DAVE), and a pure-Go Opus implementation are the chosen stack: one module covers REST, gateway
and voice, `libdave` is a mandatory CGO component, and Opus needs no ffmpeg. They are added
deliberately through [libraries.md](../standards/libraries.md) only when the integration starts.

## Where the bot runs

The bot was planned for server/headless mode: a persistent process with a gateway connection and
voice transport, no window or local audio devices. The owner dropped that mode, so no runtime host
is decided now. Voice requires CGO and `libdave`; non-CGO build stubs are not a supported build.
See [project-structure.md](../architecture/project-structure.md).

## Configuration (planned)

Configuration lives in settings, not in the domain:

- An enabled switch.
- A token secret reference from the secret store; never written to the configuration file and
  distinct from engine-profile derived secret references.
- Text channel and thread allowlists: empty means no replies (fail-closed).
- Voice channel pairs joined at startup and left on stop: empty means voice off (fail-closed);
  channels outside the list are never joined.
- Reply mode: final text first; streamed edits later.

One process runs one gateway session, relying on client reconnection; no sharding in the first
cut; the bot ignores its own messages and audio and other bots.

## Text flow

1. Incoming messages from other users in allowed channels are accepted; bot messages, empty text
   and other channels are ignored.
2. The channel destination is a kind plus the platform channel id; no chat-binding model exists
   yet, and routing between channels and the one dialogue is future contract work.
3. Text enters Lily through its shared send path, not a direct application call or an external
   turn driver. One reply is active application-wide, so sends while active are rejected or
   unavailable (a future single-dialogue queue is deferred without a timeline). OpenCode is a
   model-invoked tool, not a channel; Lily has no project model
   ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
4. First cut replies with final text after completion, split into parts of at most 2000
   characters, preferably at newlines or spaces, never empty. A failed reply produces a short
   error without internal details or secrets.
5. Streamed edits are future: periodically editing a message under the Discord rate limit,
   deferred because of complexity and rate limiting.

## Voice flow

Voice is a planned scenario, not a later add-on, but no voice integration, contract, runtime or
voice output on the channel responder exists. The pipeline mirrors local voice
([audio-pipeline.md](../architecture/audio-pipeline.md)) over a Discord voice channel at 48 kHz
stereo. Each voice channel gets its own voice session rather than sharing sessions.

### Connection and encryption

- One DAVE session per connection; key exchange, rotation and packet encryption are delegated to
  the Discord modules, never implemented in Lily.
- Join per voice channel, not self-deafened or muted, set the speaking flag while transmitting,
  and leave by closing the connection.
- The gateway delivers already DAVE-decrypted Opus packets keyed by user; sending encrypts Opus
  packets. Frames are 20 ms of 48 kHz stereo.

### Receiving

1. Drop bots and users outside allowed voice channels; buffer per user.
2. Decode Opus to PCM, downmix to mono, resample 48 to 16 kHz and slice into 32 ms frames.
3. Run the same local speech detection and segmentation, transcribe, and enter the shared send
   path; voice channel identity is future routing, not a Lily conversation target. One voice
   channel maps to the one dialogue under the one-active-reply rule. Whether interaction is
   half-duplex or decoded barge-in is future design; multiple speakers are handled in turn by
   segment end time.

### Transmitting

1. Reply text → sentence split → TTS with the active profile.
2. Resample to 48 kHz stereo, slice 20 ms frames, encode Opus per frame.
3. Bounded queue provides backpressure; when empty, send a silence frame so the stream does not
   break; then encrypt and send. Playback is strictly sequential; stop or error cancels TTS and
   the queue; the connection closes only on explicit close or bot stop.

Lily does not store audio: buffers are bounded in memory. A temporary spool is a future
mechanism only ([audio-pipeline.md](../architecture/audio-pipeline.md)).

## Mapping and boundaries

| Discord | Lily contract | Rule |
|---|---|---|
| Text channel, thread or DM | Channel kind and external reference | Destination key only; no binding model exists |
| Voice channel | Future voice design | No voice contract exists; outbound responder is text-only |
| Incoming text or recognized speech | User message in the one dialogue | Accepted through the shared send path |
| Lily text reply | Outbound channel text | Split at 2000 characters; no adapter exists yet |
| Lily voice reply | Opus frame provider | Future design only |
| Generation, STT or TTS error | Short error message and log | Details in log, never on Discord |

Discord identities, guild and message ids and voice session identifiers never enter the domain.
A future adapter isolates Discord behind the channel contract and reuses the local audio and
voice ports; conversation and voice know nothing of Discord. Only the future adapter depends on
the Discord libraries.

## Platform limitations

- The DAVE binding requires CGO and dynamically links `libdave`; on Windows it needs MinGW and an
  installed library beside the binary or on `PATH`. The version must match the binding release,
  not a newer upstream release. The pure-Go Opus implementation needs Go 1.27 or later.
- Native libraries are not committed; provisioning and packaging are defined with the
  integration.

## Intents and permissions

- Intents: guilds, guild messages, guild voice states (required for voice presence) and message
  content (privileged; enable it in the developer portal or guild text arrives empty). Direct
  messages only if DMs are consciously enabled.
- Minimal permissions: view channels, send messages, read message history, connect, speak; no
  administrator.
- Only allowlisted text and voice channels are used; other channels and guilds are ignored
  (fail-closed). The bot does not join foreign voice channels or change channels without
  configuration or restart. Lily's own permission support is contracts only; Discord permissions
  are platform configuration.

## Testing

No Discord code or tests exist yet. Planned verification: the voice pipeline on a fake transport
with a fake DAVE layer (routing by user, ignoring the bot, Opus round-trip, 48↔16 kHz resampling,
segmentation with fake detection, bounded queue and silence frames, cancellation); gateway and
REST mapping with fake events and an HTTP test server (allowlists, splitting over 2000
characters, errors), with race detection for concurrent handlers and buffers. CI never uses real
Discord or voice UDP; a contract smoke against a test bot and server is manual only, with the
token from the environment, never in the repository or logs
([testing.md](../standards/testing.md)).

## Security

- Token only from the secret store, never logged or shown in errors or UI; on leak rotate it in
  the developer portal.
- Least privilege and allowlists; ignore own messages and audio and other bots; DMs disabled by
  default.
- User text and voice transcripts are never logged in full and never appear in metrics; audio is
  not stored (bounded buffers; any future temporary spool must be encrypted and deleted).
- DAVE is always on; keys and sessions are never exported or logged.
- No attachments or commands in the first cut; enabling them requires separate size and type
  validation.

## Verification and pending gates

Nothing is implemented beyond the root channel contract, and no host runtime is decided after
server/headless mode was dropped. Implementation requires a revived host decision, then the
adapter, voice design and tests above; real platform smoke is manual only.

## References

- [product-decisions.md](../product-decisions.md) item 5,
  [contexts.md](../architecture/contexts.md), [ports.md](../architecture/ports.md),
  [domain-model.md](../architecture/domain-model.md),
  [persistence.md](../architecture/persistence.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md),
  [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md),
  [ADR-0028](../decisions/0028-one-lily-one-history.md)
