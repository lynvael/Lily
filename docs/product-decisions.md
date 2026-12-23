# Owner decisions (product decisions)

Status: up to date (agreed 2026-12-23)
Date: 2026-12-23

There are no open blocking questions: the owner agreed on the architecture and answered all questions on 2026-12-23. The table records the decisions and their consequences in the documents; the former `open-questions.md` file has been replaced by this document.

## Accepted decisions

| № | Decision | Consequences and where recorded |
|---|---|---|
| 1 | **VLLM — the "eyes" of the main model**: recognition of images/scenes from the screen and webcam for the text-only main LLM. Not being built now, recorded as a feature | Future supporting context `vision` and a vision engine profile; MVP unchanged. [features/vision.md](features/vision.md), [overview.md](architecture/overview.md) |
| 2 | **Frontend**: TypeScript + React; state — Zustand, components — shadcn/ui, styles — Tailwind CSS | Stack and `frontend/` structure fixed; contract — Wails bindings + events. [frontend.md](standards/frontend.md), [project-structure.md](architecture/project-structure.md) |
| 3 | **Storage of history and bindings — SQLite right away** (not an in-memory MVP): `jmoiron/sqlx` v1.4.0 + `modernc.org/sqlite` v1.64.0 (pure Go) + `pressly/goose/v3` v3.30.2 migrations (embed) | `ConversationRepository` and `ChannelBindingRepository` → `adapters/persistence/sqlite`; settings stay a JSON file (`adapters/settings/file`); SQLite tests — a temporary file without testcontainers. Schema/indexes/pragmas/path — [persistence.md](architecture/persistence.md), [ports.md](architecture/ports.md), [testing.md](standards/testing.md) |
| 4 | **Secrets**: `.env` (gitignored; `.env.example` in the repository) + environment variables; config via koanf `github.com/knadh/koanf/v2` v2.4.1 (+ providers/parsers file/json/dotenv/env) | `platform/config` and `SecretResolver` read env/`.env`; profiles contain only `secret_ref`; OS keyring — future. [libraries.md](standards/libraries.md), [ports.md](architecture/ports.md), [project-structure.md](architecture/project-structure.md) |
| 5 | **Discord: text + voice are mandatory**; chosen `disgo` v0.21.0 (REST+gateway+voice, DAVE) + `godave/golibdave` v0.3.0 (CGO binding for `libdave`; `libdave` version per `release.txt` — v1.1.0) + `kazzmir/opus-go` v1.7.1 (Opus, pure Go) | Receive: per-user Opus → DAVE decrypt (disgo) → Opus decode → PCM 48k stereo → resample 16k mono → VAD/STT; transmit: TTS → resample → Opus encode → DAVE encrypt. Windows-first CGO + `libdave_install.ps1`; Connect/Speak permissions, `IntentGuildVoiceStates`; allowlist; tests without a real gateway. `discordgo` v0.29.0 does not support DAVE (PR #1704 open) — hence rejected. [discord.md](integrations/discord.md), [libraries.md](standards/libraries.md) |
| 6 | **`omnivoice.cpp` API**: OpenAI-compatible TTS `POST /v1/audio/speech` (`input`, `language`, `instructions`, `voice`, `seed`, `response_format` wav/pcm, `speed`, `duration`, `num_step`/`steps`, sampler, `denoise`, chunking; unknown fields are ignored); 13 inline sound tags; no STT server | A separate adapter `adapters/tts/omnivoice`, `EngineID("omnivoice")` (not the `openai` profile): its own fields/defaults (`instructions: "mita"`, `language: "ru"`, `response_format: "wav"`/`pcm`) and tags. No STT adapter is created for `omnivoice` (there is no STT server). [engines.md](architecture/engines.md), [project-structure.md](architecture/project-structure.md) |
| 7 | **Target OS: Windows now** (desktop and server), Linux — later, macOS is not a priority | Windows-first: MinGW/CGO, `onnxruntime.dll` 1.31.x, `libdave` (Discord voice), malgo WASAPI; Linux — GTK4/WebKitGTK, `libdave_install.sh` later. [overview.md](architecture/overview.md), [libraries.md](standards/libraries.md), [testing.md](standards/testing.md) |
| 8 | **Audio is not stored as a whole**; MVP — bounded in-memory buffers; a temporary spool in `Temp` when memory is tight — an optional future mechanism | Spool: file deletion, encryption/privacy, tests; disabled by default. [audio-pipeline.md](architecture/audio-pipeline.md), [domain-model.md](architecture/domain-model.md) |
| 9 | **OpenCode: reference — claudian** (an Obsidian plugin) for provider patterns | Versions checked (OpenCode 2.x only), auth (Basic `opencode:<password>` for self-launch), SSE/`server.connected`, cursor history, permissions/forms, steer/inbox, settings/profiles. No code is copied. [opencode.md](integrations/opencode.md), section "claudian reference" |
| 10 | **Voice UX: reference — OpenAI voice mode** | MVP: microphone on/off button, volume control, half-duplex by default. Future: barge-in (cancelling LLM/TTS/playback, the `speaking → capturing` transition) and wake-word; groundwork in the domain/ports. [audio-pipeline.md](architecture/audio-pipeline.md), [domain-model.md](architecture/domain-model.md), [ports.md](architecture/ports.md), [frontend.md](standards/frontend.md) |

## Left for the future (not blocking)

- **OS keyring** for secrets — a separate `SecretResolver` adapter with the same interface; currently `.env`/env.
- **Vision (VLLM)**: screen and webcam capture, choice of technologies and dependencies — [features/vision.md](features/vision.md); not implemented in the MVP.
- **Barge-in and wake-word** in voice mode — the target behavior is described in [audio-pipeline.md](architecture/audio-pipeline.md).
- **Temporary audio spool in `Temp`** when memory is tight — an optional mechanism with deletion/encryption/tests.
- **Linux desktop and macOS** — after the Windows version stabilizes.
- **Discord `edit_stream`** (streaming text by editing a message) and voice control commands (join/leave outside the config).
- **OpenCode**: live verification of the external server authentication scheme, the version matrix, auto-confirming permissions (currently — do not auto-confirm).
- **Frontend i18n** (the UI is currently in English; Russian localization is future), TTS voice selection.

## Still unverified (facts)

- The authentication scheme of an **external** OpenCode server (Bearer pairing token vs Basic `opencode:<password>`, behavior on 401) — verify against a live server; for self-launch the scheme is confirmed by the claudian reference ([opencode.md](integrations/opencode.md)).
- Output names of the Silero VAD ONNX model (`output`/`stateN`) — check against the metadata of `silero_vad.onnx` during integration ([audio-pipeline.md](architecture/audio-pipeline.md)).
- Speed and quality of the `internal/audio` resampler (48↔16 kHz, 16↔48 kHz) — verify with tests on tonal fixtures ([audio-pipeline.md](architecture/audio-pipeline.md)).
