# Discord integration

Status: Planned (not implemented; design agreed)
Scope: planned Discord text and voice integration — flows, domain mapping, intents and
permissions, platform limitations, testing and security constraints. No `internal/integrations`,
`adapters/integrations` or `IntegrationService` code exists; the libraries below are not in
`go.mod`.

## Planned scope and current status

Text and voice are both planned: without voice the integration makes no sense (owner decision,
[product-decisions.md](../product-decisions.md) item 5). Text messages map to a Lily dialogue and
send back the reply (LLM, and a future OpenCode tool where applicable); in a voice channel the bot
hears speech (VAD → STT → dialogue → TTS) and replies by voice. The integration is planned, not
implemented; its assumed host was dropped (see Where the bot runs).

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
2. Binding key `externalRef = channelID` (channel, thread or DM). `integrations/app` looks up
   `ChannelBinding{ChannelDiscord, externalRef}`; if absent, creates a dialogue via
   `conversation/app.CreateConversation` and saves the binding in SQLite
   ([persistence.md](../architecture/persistence.md)); one channel ↔ one dialogue (channel
   history = dialogue history).
3. Text → `conversation/app.SendMessage` (or the OpenCode bridge if the binding is configured so);
   read `ReplyStream` until the terminal event.
4. First cut `reply_mode=final`: accumulate full text, send after `ReplyDone`; split long replies
   into parts ≤ 2000 characters (Discord limit), preferably at newline/space; never send empty
   messages. `ReplyFailed` → short error message without internal details/secrets.
5. `edit_stream` (future): periodically edit one message with the delta under the Discord rate
   limit; not in the first cut (complexity, 429s).

## Voice flow

Voice is a full-fledged scenario, not "later". The pipeline mirrors the local one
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
   `conversation/app` (binding `externalRef = voiceChannelID`; one voice channel ↔ one dialogue).
5. Turn worker serializes utterances (one active generation per dialogue). Half-duplex (default):
   segments during `speaking` are discarded so the bot does not reply to or interrupt itself.
   Multiple speakers are handled in turn by segment end time.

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

| Discord | Lily | Note |
|---|---|---|
| Text channel/thread/DM (`channelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: channelID}` | Unique `(channel, externalRef)` via repository |
| Voice channel (`voiceChannelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: voiceChannelID}` | Separate binding; history = dialogue |
| `MessageCreate.Content` | User message in `Conversation` | via `conversation/app` |
| Recognized user speech | User message in `Conversation` | via `conversation/app` after STT |
| Lily reply (text) | `ChannelMessageSend` | split 2000 chars; first cut sends one final message |
| Lily reply (voice) | Opus frames via provider | TTS → 48 kHz stereo → Opus 20 ms → DAVE |
| Generation/STT/TTS error | Short error in text/log | details in log, not Discord |

Discord data (author, guildID, messageID, SSRC) never enters the domain; at most incoming event
metadata in `integrations/app`. Contracts: [contexts.md](../architecture/contexts.md),
[ports.md](../architecture/ports.md), [voice-contracts.md](../architecture/voice-contracts.md).

## Intents and permissions

- **Intents**: `gateway.IntentGuilds`, `gateway.IntentGuildMessages`,
  `gateway.IntentGuildVoiceStates` (mandatory for voice state/server updates),
  `gateway.IntentMessageContent` (privileged — enable in Developer Portal → Bot → Privileged
  Gateway Intents; without it guild text arrives empty), `gateway.IntentDirectMessages` only if
  DMs are consciously enabled.
- **Minimal permissions**: View Channels, Send Messages, Read Message History, Connect, Speak
  (same in threads); no Administrator.
- Text/voice channel allowlists only; other channels/guilds are ignored (fail-closed). No joining
  foreign voice channels or channel changes without restart/configuration.

## Adapter boundaries

- `adapters/integrations/discord`: wrapper over disgo (client, intents, voice state, handlers,
  allowlist filters, text sending/splitting) and voice bridge (`opus-go`, `golibdave`, resampling
  via `internal/audio`, VAD/STT/TTS via ports); maps events to own DTOs; Functional Options
  (`WithClient`/`WithVoiceTransport`/`WithLogger`/...) for tests. Only this package imports
  disgo/golibdave/opus-go; `conversation`/`voice` know nothing of Discord.
- `integrations/app`: `ChannelService` — bindings, allowlist policy, `conversation/app` calls,
  routing outgoing messages to `ChannelResponder`/the adapter.
- Voice reuses `voice/ports` (`Transcriber`, `Synthesizer`, `VoiceActivityDetector`) and
  `internal/audio`; no separate Discord STT/TTS.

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

- No Discord code or tests exist yet; CI uses no real Discord or voice UDP. Voice pipeline on a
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
  [persistence.md](../architecture/persistence.md),
  [audio-pipeline.md](../architecture/audio-pipeline.md),
  [libraries.md](../standards/libraries.md), [testing.md](../standards/testing.md)
