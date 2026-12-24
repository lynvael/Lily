# Discord Integration

Status: planned (not implemented; design agreed)
Date: 2026-12-23

The Discord integration is **planned, not implemented**: there is no `internal/integrations`,
`adapters/integrations` or `IntegrationService` code yet, the libraries below are not in `go.mod`,
and the bot's originally assumed host (server/headless mode) was dropped from scope by the owner on 2026-12-24; no host/runtime is decided now.

The Discord integration includes **both text and voice**: without voice the integration makes no sense (owner decision, [product-decisions.md](../product-decisions.md), item 5). Text messages are mapped to a Lily dialogue, the reply (LLM — and a future OpenCode tool where applicable) is sent back; in a voice channel the bot receives users' speech (VAD → STT → dialogue → TTS) and replies by voice. Discord voice is mandatory: since March 1, 2026, E2EE (DAVE) is mandatory for all voice/video calls, fallback to unencrypted connections has been removed (Discord announcement of May 18, 2026: <https://discord.com/blog/every-voice-and-video-call-on-discord-is-now-end-to-end-encrypted>, specification — <https://daveprotocol.com/>).

## Libraries (planned; not in `go.mod` yet)

| Module | Version | Role |
|---|---|---|
| `github.com/disgoorg/disgo` | `v0.21.0` (2026-12-20) | REST + gateway + voice (connect/receive/send), DAVE hook via `voice.WithDaveSessionCreateFunc(golibdave.NewSession)` |
| `github.com/disgoorg/godave/golibdave` | `v0.3.0` | CGO binding of `libdave` (the DAVE E2EE implementation for disgo voice) |
| `github.com/kazzmir/opus-go` | `v1.7.1` | Opus encoder/decoder in pure Go (transpiled libopus, no cgo); PCM is always 48 kHz |
| `github.com/gorilla/websocket` | `v1.5.3` | Planned only if needed; not in `go.mod` and not transitive today (the actual indirect websocket module in `go.mod` is `github.com/coder/websocket`) |

Add them deliberately via [libraries.md](../standards/libraries.md) when the integration starts.

Why disgo: it is the chosen library with DAVE support and a complete voice transport (REST+gateway+voice) in one module; `libdave` is a mandatory CGO component (installed by a script from the godave repository), Opus is pure Go without a separate ffmpeg. Versions and sources — [libraries.md](../standards/libraries.md).

## Where the bot lives

The Discord bot was planned to run in **server/headless** mode (a Wails server build): a persistent process with a gateway connection and voice transport, without a window and without local audio devices. That mode was dropped from scope by the owner on 2026-12-24 (see [project-structure.md](../architecture/project-structure.md)); no host/runtime for the bot is decided now and the integration remains planned, not implemented. The voice part requires CGO and `libdave`; the project build/CI contract is CGO-only (a `!cgo` stub keeps only text code paths compilable and is not a supported build).

Integration configuration (profile/settings via koanf, not in the domain):
- `enabled` (bool);
- `token_ref` — secret reference (`DISCORD_BOT_TOKEN` in `.env`/env via `SecretResolver`); the token itself is not written to the config file; this is a planned integration setting, distinct from engine-profile derived references (profiles derive `LILY_<TYPE>_<ID>` from type/id);
- `allowed_channels` — list of text channel/thread IDs where the bot replies; an empty list = the bot does not reply in text (fail-closed);
- `voice_channels` — list of `{guild_id, channel_id}` pairs of voice channels the bot joins at startup and leaves on stop; an empty list = voice is off (fail-closed); the bot does not visit channels outside the list;
- `reply_mode` — `final` (planned first cut) or `edit_stream` (future).

One process — one disgo gateway session; gateway reconnection is on the disgo side. Sharding is not needed in the first cut. The bot ignores its own messages/audio and messages from other bots.

## Text flow and mapping

1. Gateway handler on `MessageCreate`; ignore bot messages (including itself), empty text, channels outside `allowed_channels`.
2. Binding key: `externalRef = channelID` (channel, thread or DM channel). `integrations/app` looks up `ChannelBinding{ChannelDiscord, externalRef}`; if none — creates a dialogue via `conversation/app.CreateConversation` and saves `ChannelBinding` (SQLite, [persistence.md](../architecture/persistence.md)). Result: one Discord channel ↔ one Lily dialogue (channel history = dialogue history).
3. Message text → `conversation/app.SendMessage` (or the OpenCode bridge, if the binding is configured that way); reading `ReplyStream` until the terminal event.
4. Planned first cut `reply_mode=final`: accumulate the full text and send after `ReplyDone`; split long replies into parts ≤ 2000 characters (Discord limit), preferably at a newline/space; do not send empty messages. `ReplyFailed` → a short error message (without internal details and secrets).
5. `edit_stream` (future): periodically edit one message with the delta, throttling under the Discord rate limit; not planned for the first cut to avoid complexity and 429s.

## Voice flow

Voice is a full-fledged scenario, not "later". The pipeline is symmetric to the local one ([audio-pipeline.md](../architecture/audio-pipeline.md)), but the transport is a Discord voice channel and 48 kHz stereo at the Discord boundary. `voice/app.Service` owns one voice session by design; the planned bot creates one Service instance per voice channel (session) rather than sharing a session across channels.

**Connection and DAVE:**
- When creating the client: `gateway.WithIntents(...)` (see below) and `bot.WithVoiceManagerConfigOpts(voice.WithDaveSessionCreateFunc(golibdave.NewSession))` — a DAVE session is created for every voice connection; MLS exchange, key rotation and packet encryption are on the disgo+libdave side, we do not write our own crypto code.
- Input: `client.VoiceManager.CreateConn(guildID)` → `conn.Open(ctx, channelID, false, false)`; `conn.SetSpeaking(ctx, voice.SpeakingFlagMicrophone)` when transmitting audio. Output: `conn.Close(ctx)`.
- Receiving and transmitting frames: `conn.SetOpusFrameReceiver(handler)` — disgo gives **already DAVE-decrypted** Opus packets with `userID` (`ReceiveOpusFrame(userID, packet)`); `conn.SetOpusFrameProvider(provider)` — disgo takes Opus frames for sending and encrypts them with DAVE itself (`ProvideOpusFrame() ([]byte, error)`). Packet format — Opus 48 kHz stereo, 20 ms frame (960 samples per channel).

**Receiving (Discord → dialogue):**
1. `OpusFrameReceiver` filters out the bot/bots and users outside allowed voice channels; packets are spread across per-user buffers (SSRC/userID → user).
2. `opus-go` decoder: Opus 48 kHz stereo → PCM s16le, conversion to float32.
3. `internal/audio`: downmix to mono and resampling 48→16 kHz; slicing into 512-sample frames (32 ms).
4. Silero VAD (the same adapter as for local voice) and the segmenter; `SpeechSegment` 16 kHz mono → STT → `conversation/app` (binding `externalRef = voiceChannelID`; one voice channel ↔ one dialogue).
5. The turn worker serializes utterances (one active generation per dialogue); in half-duplex (default) segments during `speaking` are discarded so that the bot does not reply to itself and does not interrupt itself. Multiple speakers in a channel are processed in turn; the order is by segment end time.

**Transmitting (dialogue → Discord):**
1. LLM reply → `SentenceSplitter` → TTS (`Synthesizer`, including `omnivoice`/`openai` by the active profile) → `AudioClip`.
2. `internal/audio`: resampling from the engine rate to 48 kHz stereo (duplicating mono into two channels), slicing into 20-ms frames (960 samples per channel).
3. `opus-go` encoder: PCM → Opus packet per frame; a bounded frame queue (backpressure; when the queue is empty, the provider returns a silence Opus frame so that the stream does not break) → `OpusFrameProvider` → DAVE encrypt (disgo) → send to the channel.
4. Playback order is strictly sequential; `Stop`/an error cancels TTS and the queue and closes the connection only on an explicit `Close`/bot stop.

**Lily does not store audio** (bounded buffers in memory; temporary spool to Temp — an optional future mechanism, [audio-pipeline.md](../architecture/audio-pipeline.md)).

## Mapping to the domain

| Discord | Lily | Note |
|---|---|---|
| Text channel/thread/DM (`channelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: channelID}` | Uniqueness of `(channel, externalRef)` is ensured by the repository |
| Voice channel (`voiceChannelID`) | `ChannelBinding{ChannelDiscord, ExternalRef: voiceChannelID}` | A separate binding; voice channel history = dialogue history |
| `MessageCreate.Content` | user message in `Conversation` | Via `conversation/app` |
| Recognized user speech | user message in `Conversation` | Via `conversation/app` after STT |
| Lily reply (text) | `ChannelMessageSend` | Split by 2000 characters, planned first cut — one final message |
| Lily reply (voice) | Opus frames via `OpusFrameProvider` | TTS → 48 kHz stereo → Opus 20 ms → DAVE |
| Generation/STT/TTS error | short error message in text/log | Details — in the log, not in Discord |

Discord data (author, guildID, messageID, SSRC) does not leak into the domain; at most — incoming event metadata in `integrations/app`.

## Intents and permissions

- **Intents**: `gateway.IntentGuilds`, `gateway.IntentGuildMessages`, `gateway.IntentGuildVoiceStates` (mandatory for voice state/voice server updates), `gateway.IntentMessageContent` (privileged: enable in Discord Developer Portal → Bot → Privileged Gateway Intents; without it text in guilds arrives empty), `gateway.IntentDirectMessages` — only if DMs are consciously enabled.
- **Minimal bot permissions**: View Channels, Send Messages, Read Message History, Connect, Speak (in thread channels — the same permissions). Do not grant Administrator.
- The bot works only with the allowlist of text and voice channels; channels/guilds outside the allowlist are ignored (fail-closed). Joining voice in foreign channels and changing a channel without a restart/configuration are not performed.

## Adapter boundaries

- `adapters/integrations/discord`: wrapper over disgo (client creation, intents, voice state, handlers, allowlist filters, sending/splitting text), voice bridge (`opus-go` Opus codecs, `golibdave`, resampling via `internal/audio`, VAD/STT/TTS calls via ports), mapping events to the integration's own DTOs. Configuration via Functional Options (`WithClient`/`WithVoiceTransport`/`WithLogger`/...) for tests. Only this package imports disgo/golibdave/opus-go; `conversation`/`voice` know nothing about Discord.
- `integrations/app`: `ChannelService` — bindings, allowlist policy, `conversation/app` calls, routing outgoing messages to `ChannelResponder`/the adapter.
- The voice pipeline reuses `voice/ports` (`Transcriber`, `Synthesizer`, `VoiceActivityDetector`) and `internal/audio`; no separate STT/TTS implementation for Discord is created.

## Platform limitations (Windows-first)

- `golibdave` requires **CGO** and dynamically links with `libdave`; on Windows MinGW and installed `libdave` are needed (DLLs must be next to the binary or in `PATH`).
- Installing `libdave` on Windows (PowerShell, from the godave scripts directory):
  `Set-ExecutionPolicy RemoteSigned -Scope Process; .\libdave_install.ps1 <version>`
  Take the version from `libdave/release.txt` of the `godave` tag v0.3.0 — **v1.1.0** (in the README of master the examples show v1.3.0; rely on the `release.txt` of the installed version). When updating godave with a `libdave` minor change, a reinstall may be required.
- `kazzmir/opus-go` — pure Go (transpiled libopus), without cgo and without ffmpeg; requires Go 1.27+ (1.27.5 in the project).
- Linux — later: `libdave_install.sh` from godave; macOS is not a priority.
- `libdave` and native libraries are not committed to the repository (`.gitignore`); provisioning/packaging will be defined with the integration (planned).

## Testing (planned)

- No Discord code or tests exist yet. When implemented: without real Discord in CI the voice pipeline is tested via a fake transport (fake `OpusFrameReceiver`/`OpusFrameProvider`, fake voice connection) and a fake DAVE layer; verified: routing by `userID`, ignoring the bot, Opus decoding/encoding (`opus-go` roundtrip on fixtures), resampling 48↔16 kHz, VAD segmentation with fake VAD, bounded queue and silence frames, cancellation/stop.
- Gateway/REST mapping — table-driven tests on fake events and `httptest`/an injected HTTP client; allowlist, splitting text >2000, error handling; `go test -race` for concurrent handlers and voice buffers.
- The `libdave`/CGO part in a regular `go test ./...` does not require a real voice connection; contract smoke — only manually/in a dev environment with a test bot and a test server (token via env, not in the repository and not in logs).
- No real gateway connections and voice UDP packets in CI. Approach details — [testing.md](../standards/testing.md).

## Security

- Token — only from the secret store (OS keyring with env/`.env` fallback; precedence `process env > keyring > .env`), not logged, not included in errors/UI; on leak — rotation in the Developer Portal.
- Least-privilege principle and channel allowlist (text and voice); the bot ignores its own messages/audio and other bots. DMs are disabled by default.
- User texts and voice transcripts are not written to logs in full (only metadata/sizes); message content is not included in metrics. Audio is not stored (bounded buffers; temporary spool to Temp — only future and with encryption/deletion, [audio-pipeline.md](../architecture/audio-pipeline.md)).
- DAVE is always enabled (mandatory in Discord); its keys/sessions are not exported or logged.
- Do not accept attachments/commands in the first cut; if enabled — separately validate sizes/types.
