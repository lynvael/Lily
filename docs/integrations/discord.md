# Discord integration

Status: Planned (not implemented; root channel contract exists only)
Scope: planned Discord text and voice integration — flows, domain mapping, intents and
permissions, platform limitations, testing and security constraints. Current state:
`internal/integrations` contains only the root channel contract (`ChannelKind`,
`ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText` outbound text); no integration
runtime, bindings, adapters, consumers, registry, permission wiring or voice exists, and the
libraries below are not in `go.mod`.

## Planned scope and current status

Text and voice are both planned: without voice the integration makes no sense (owner decision,
[product-decisions.md](../product-decisions.md) item 5). Text messages would map into Lily's one
dialogue through Lily's shared `SendMessages` entry and send the reply back as outbound text; in a
voice channel the bot would hear speech (VAD → STT → dialogue → TTS) and reply by voice. Only the
root channel contract exists now; Discord runtime, bindings, adapters, consumers, permission
wiring and voice are not implemented, and the assumed host was dropped (see Where the bot runs).
There is no `channel_bindings` table in the single-dialogue schema; any chat-routing/grouping is
future contract work.

Discord voice is mandatory: since March 1, 2026 E2EE (DAVE) is mandatory for all voice/video calls
and unencrypted fallback was removed (announcement May 18, 2026:
<https://discord.com/blog/every-voice-and-video-call-on-discord-is-now-end-to-end-encrypted>;
specification: <https://daveprotocol.com/>).

## Libraries (planned; not in `go.mod` yet)

| Module | Version | Role |
|---|---|---|
| `github.com/disgoorg/disgo` | `v0.21.0` (2026-12-20) | REST + gateway + voice; DAVE hook via `voice.WithDaveSessionCreateFunc(golibdave.NewSession)` |
| `github.com/disgoorg/godave/golibdave` | `v0.3.0` | CGO binding of `libdave` (DAVE E2EE for disgo voice) |
| `github.com/kazzmir/opus-go` | `v1.7.1` | Pure Go Opus encoder/decoder (transpiled libopus, no cgo); PCM always 48 kHz |
| `github.com/gorilla/websocket` | `v1.5.3` | Only if needed; not in `go.mod`/transitive today (actual indirect module: `github.com/coder/websocket`) |

Chosen for DAVE support and complete voice transport in one module (REST + gateway + voice);
`libdave` is a mandatory CGO component installed by a godave script; Opus is pure Go without
ffmpeg. Add them deliberately via [libraries.md](../standards/libraries.md) when the integration
starts.

## Where the bot runs

The bot was planned for **server/headless** mode (a Wails server build): persistent process with
gateway connection and voice transport, no window or local audio devices. The owner dropped that
mode on 2026-12-24; no host/runtime is decided now. The voice part requires CGO and `libdave`;
build/CI is CGO-only (`!cgo` stubs keep only text code paths compilable, not a supported build).
See [project-structure.md](../architecture/project-structure.md).

## Configuration (planned)

Configuration lives in a profile/settings layer (koanf, not in the domain):

- `enabled` (bool).
- `token_ref` — secret reference (`DISCORD_BOT_TOKEN` in `.env`/env via `SecretResolver`); never
  written to the config file. Planned integration setting, distinct from engine-profile derived
  references (`LILY_<TYPE>_<ID>` from type/id).
- `allowed_channels` — text channel/thread IDs where the bot replies; empty = no replies
  (fail-closed).
- `voice_channels` — `{guild_id, channel_id}` pairs joined at startup, left on stop; empty = voice
  off (fail-closed); no channels outside the list.
- `reply_mode` — `final` (planned first cut) or `edit_stream` (future).

One process = one disgo gateway session (reconnect is disgo-side); no sharding in the first cut;
the bot ignores its own messages/audio and other bots.

## Text flow

1. Gateway `MessageCreate` handler; ignore bot messages (including itself), empty text, channels
   outside `allowed_channels`.
2. Planned channel destination is `ChannelRef{Kind: <Discord channel kind>, ExternalRef:
   channelID}` (channel, thread or DM). No `ChannelBinding` domain/port/repository or runtime
   exists yet; no `channel_bindings` table exists in `000001_init.sql`; binding/routing semantics
   between channels and the one Lily dialogue are future contract work
   ([persistence.md](../architecture/persistence.md)).
3. Text → Lily `SendMessages` common entry (not `conversation/app` directly, and not an OpenCode
   bridge or turn driver); one active reply application-wide (new sends are rejected/unavailable
   while active; a future single-dialogue queue is deferred without a timeline); read the reply
   until its terminal event. OpenCode is planned as a model-invoked `tools.Tool`,
   not a channel or turn driver; Lily has no project/workspace model and an external agent owns
   its own project selection ([ADR-0028](../decisions/0028-one-lily-one-history.md)).
4. First cut `reply_mode=final`: accumulate full text, send after the reply completes through
   `ChannelResponder.SendText(ctx, ChannelRef{Kind: <Discord>, ExternalRef: channelID}, text)`
   (outbound text contract only; no adapter/consumer exists yet). Split long replies into parts
   ≤ 2000 characters (Discord limit), preferably at newline/space; never send empty messages.
   Failed reply → short error message without internal details/secrets.
5. `edit_stream` (future): periodically edit one message with the delta under the Discord rate
   limit; not in the first cut (complexity, 429s).

## Voice flow

Voice is a full-fledged planned scenario, not "later", but no voice integration, contract,
runtime or voice output on `ChannelResponder` exists yet; `ChannelResponder.SendText` is outbound
text only. The pipeline mirrors the local one
([audio-pipeline.md](../architecture/audio-pipeline.md)) over a Discord voice channel with 48 kHz
stereo at the Discord boundary. `voice/app.Service` owns one voice session; the bot creates one
Service instance per voice channel rather than sharing sessions.

### Connection and DAVE

- `gateway.WithIntents(...)` (below) and
  `bot.WithVoiceManagerConfigOpts(voice.WithDaveSessionCreateFunc(golibdave.NewSession))`: one DAVE
  session per connection; MLS exchange, key rotation and packet encryption run on disgo + libdave
  (no own crypto). Open a connection per voice channel (not self-deafened/muted), set the
  microphone speaking flag while transmitting, close to leave.
- Disgo delivers **already DAVE-decrypted** Opus packets keyed by `userID`; for sending it takes
  Opus frames from a provider and applies DAVE encryption. Packet format: Opus 48 kHz stereo,
  20 ms frame (960 samples per channel).

### Receiving (Discord → dialogue)

1. Drop bots and users outside allowed voice channels; buffer per user (SSRC/userID → user).
2. `opus-go` decodes Opus 48 kHz stereo → PCM s16le → float32.
3. `internal/audio`: downmix mono, resample 48→16 kHz, slice 512-sample frames (32 ms).
4. Silero VAD (same adapter as local voice) + segmenter; `SpeechSegment` 16 kHz mono → STT →
   Lily `SendMessages` shared entry (binding `externalRef = voiceChannelID` is future routing,
   not a Lily conversation target). One voice channel/worker maps to the one dialogue under the
   no-concurrent-reply rule. Half-duplex or decoded barge-in semantics are future design; the
   current local voice supports `bargeIn` with AEC. Multiple speakers are handled in turn by
   segment end time.

### Transmitting (dialogue → Discord)

1. LLM reply → `SentenceSplitter` → TTS (`Synthesizer` by active profile) → `AudioClip`.
2. `internal/audio`: resample engine rate → 48 kHz stereo (duplicate mono to both channels), slice
   20 ms frames (960 samples per channel).
3. `opus-go` encodes PCM → Opus per frame; bounded queue (backpressure; empty queue yields a
   silence Opus frame so the stream does not break) → DAVE encryption (disgo) → channel.
4. Playback is strictly sequential; `Stop`/error cancels TTS and the queue; the connection closes
   only on explicit `Close`/bot stop.

Lily does not store audio (bounded in-memory buffers; temp spool to Temp is an optional future
mechanism, [audio-pipeline.md](../architecture/audio-pipeline.md)).

## Mapping to the domain

| Discord | Lily / contract | Note |
|---|---|---|
| Text channel/thread/DM (`channelID`) | `ChannelRef{Kind, ExternalRef: channelID}` | Root channel contract destination key; no binding model/repository exists |
| Voice channel (`voiceChannelID`) | Future voice design | No voice integration/contract exists yet; `ChannelResponder` is text-only |
| `MessageCreate.Content` | User message in the one Lily dialogue | Planned via Lily `SendMessages` |
| Recognized user speech | User message in the one Lily dialogue | Planned via Lily `SendMessages` after STT |
| Lily reply (text) | `ChannelResponder.SendText` | Outbound text contract; split 2000 chars; no adapter/consumer exists |
| Lily reply (voice) | Opus frames via provider | Future design only; no voice runtime |
| Generation/STT/TTS error | Short error in text/log | details in log, not Discord |

Discord data (author, guildID, messageID, SSRC) never enters the domain; no Discord runtime or
consumer exists yet. Contracts: [contexts.md](../architecture/contexts.md),
[ports.md](../architecture/ports.md), [domain-model.md](../architecture/domain-model.md),
[voice-contracts.md](../architecture/voice-contracts.md).

## Intents and permissions

- **Intents**: `gateway.IntentGuilds`, `gateway.IntentGuildMessages`,
  `gateway.IntentGuildVoiceStates` (mandatory for voice state/server updates),
  `gateway.IntentMessageContent` (privileged — enable in Developer Portal → Bot → Privileged
  Gateway Intents; without it guild text arrives empty), `gateway.IntentDirectMessages` only if
  DMs are consciously enabled.
- **Minimal permissions**: View Channels, Send Messages, Read Message History, Connect, Speak
  (same in threads); no Administrator.
- Text/voice channel allowlists only; other channels/guilds are ignored (fail-closed). No joining
  foreign voice channels or channel changes without restart/configuration. Lily permission checks
  are not implemented (`internal/permissions` is contracts only; Discord permissions are platform
  configuration).

## Adapter boundaries (not created)

- No `adapters/integrations/discord`, `integrations/app`, `integrations/ports` or
  `ChannelBindingRepository` exists; `internal/integrations` contains only the root channel
  contract (`ChannelKind`, `ChannelRef{Kind, ExternalRef}`, `ChannelResponder.SendText` outbound
  text). There is no integration runtime, consumer, registry, permission wiring or voice.
- A future Discord adapter would wrap disgo (client, intents, voice state, handlers, allowlist
  filters, text sending/splitting), map events to its own DTOs, implement
  `ChannelResponder.SendText` for outbound text, and send inbound turns through Lily
  `SendMessages`. Only that future adapter would import disgo/golibdave/opus-go;
  `conversation`/`voice` know nothing of Discord (and there is no project/workspace model in Lily;
  external agents/integrations own their mapping).
- Voice is future design only; if implemented it would reuse `voice/ports` (`Transcriber`,
  `Synthesizer`, `VoiceActivityDetector`) and `internal/audio`; no separate Discord STT/TTS or
  voice responder exists.

## Platform limitations (Windows-first)

- `golibdave` needs **CGO** and dynamically links `libdave`; Windows needs MinGW and installed
  `libdave` (DLLs next to the binary or in `PATH`).
- Install on Windows (PowerShell, godave scripts dir):
  `Set-ExecutionPolicy RemoteSigned -Scope Process; .\libdave_install.ps1 <version>`. Version from
  `libdave/release.txt` of `godave` tag v0.3.0 — **v1.1.0** (README master shows v1.3.0; rely on
  the installed version's `release.txt`). A `libdave` minor change may require reinstalling godave.
- `kazzmir/opus-go`: pure Go (transpiled libopus), no cgo/ffmpeg; Go 1.27+ (project 1.27.5).
  Linux later: `libdave_install.sh`; macOS not a priority.
- `libdave` and native libraries are not committed (`.gitignore`); provisioning/packaging is
  defined with the integration (planned).

## Testing (planned)

- No Discord runtime, adapter, binding or voice code and no tests exist yet; only the root
  channel contract in `internal/integrations` exists. CI uses no real Discord or voice UDP. Voice pipeline on a
  fake transport (fake Opus frame receiver/provider, fake voice connection) and fake DAVE layer:
  routing by `userID`, ignoring the bot, `opus-go` roundtrip on fixtures, resampling 48↔16 kHz,
  VAD segmentation with a fake VAD, bounded queue and silence frames, cancellation/stop.
- Gateway/REST mapping: table-driven fake events and `httptest`/injected HTTP client — allowlist,
  splitting > 2000 chars, error handling; `go test -race` for concurrent handlers/voice buffers.
- `libdave`/CGO code in regular `go test ./...` needs no real voice connection; contract smoke is
  manual only (dev environment, test bot + test server, token via env, never repo/logs). See
  [testing.md](../standards/testing.md).

## Security

- Token only from the secret store (OS keyring, env/`.env` fallback; precedence
  `process env > keyring > .env`), never logged or shown in errors/UI; on leak rotate in the
  Developer Portal.
- Least privilege and text/voice allowlists; ignore own messages/audio and other bots; DMs
  disabled by default.
- User texts and voice transcripts are not logged in full (metadata/sizes only) and not in
  metrics. Audio is not stored (bounded buffers; temp spool to Temp only in the future, with
  encryption/deletion — [audio-pipeline.md](../architecture/audio-pipeline.md)).
- DAVE always on (mandatory); keys/sessions never exported or logged.
- No attachments or commands in the first cut; if enabled, validate sizes/types separately.

## References

- [product-decisions.md](../product-decisions.md) item 5,
  [contexts.md](../architecture/contexts.md), [ports.md](../architecture/ports.md),
  [domain-model.md](../architecture/domain-model.md),
  [persistence.md](../architecture/persistence.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md),
  [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md),
  [ADR-0028](../decisions/0028-one-lily-one-history.md)
