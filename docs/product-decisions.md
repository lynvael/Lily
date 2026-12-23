# Решения владельца (product decisions)

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Открытых блокирующих вопросов нет: владелец согласовал архитектуру и ответил на все вопросы 2026-12-23. Таблица фиксирует решения и их последствия в документах; прежний файл `open-questions.md` заменён этим документом.

## Принятые решения

| № | Решение | Последствия и где зафиксировано |
|---|---|---|
| 1 | **VLLM — «глаза» основной модели**: распознавание изображений/сцены с экрана и веб-камеры для text-only основной LLM. Сейчас не делается, фиксируется как фича | Будущий supporting-контекст `vision` и профиль vision-движка; MVP без изменений. [features/vision.md](features/vision.md), [overview.md](architecture/overview.md) |
| 2 | **Фронтенд**: TypeScript + React; состояние — Zustand, компоненты — shadcn/ui, стили — Tailwind CSS | Стек и структура `frontend/` зафиксированы; контракт — Wails bindings + события. [frontend.md](standards/frontend.md), [project-structure.md](architecture/project-structure.md) |
| 3 | **Хранение истории и привязок — SQLite сразу** (не in-memory MVP): `jmoiron/sqlx` v1.4.0 + `modernc.org/sqlite` v1.64.0 (pure Go) + миграции `pressly/goose/v3` v3.30.2 (embed) | `ConversationRepository` и `ChannelBindingRepository` → `adapters/persistence/sqlite`; настройки остаются JSON-файлом (`adapters/settings/file`); тесты SQLite — временный файл без testcontainers. Схема/индексы/прагмы/путь — [persistence.md](architecture/persistence.md), [ports.md](architecture/ports.md), [testing.md](standards/testing.md) |
| 4 | **Секреты**: `.env` (gitignored; в репозитории `.env.example`) + переменные окружения; конфиг через koanf `github.com/knadh/koanf/v2` v2.4.1 (+ providers/parsers file/json/dotenv/env) | `platform/config` и `SecretResolver` читают env/`.env`; в профилях только `secret_ref`; OS keyring — future. [libraries.md](standards/libraries.md), [ports.md](architecture/ports.md), [project-structure.md](architecture/project-structure.md) |
| 5 | **Discord: текст + голос обязательны**; выбраны `disgo` v0.21.0 (REST+gateway+voice, DAVE) + `godave/golibdave` v0.3.0 (CGO-биндинг `libdave`; версия `libdave` по `release.txt` — v1.1.0) + `kazzmir/opus-go` v1.7.1 (Opus, чистый Go) | Приём: per-user Opus → DAVE decrypt (disgo) → Opus decode → PCM 48k stereo → resample 16k mono → VAD/STT; передача: TTS → resample → Opus encode → DAVE encrypt. Windows-first CGO + `libdave_install.ps1`; права Connect/Speak, `IntentGuildVoiceStates`; allowlist; тесты без реального gateway. `discordgo` v0.29.0 не поддерживает DAVE (PR #1704 открыт) — поэтому отклонён. [discord.md](integrations/discord.md), [libraries.md](standards/libraries.md) |
| 6 | **API `omnivoice.cpp`**: OpenAI-совместимый TTS `POST /v1/audio/speech` (`input`, `language`, `instructions`, `voice`, `seed`, `response_format` wav/pcm, `speed`, `duration`, `num_step`/`steps`, сэмплер, `denoise`, чанкинг; неизвестные поля игнорируются); 13 инлайн-тегов звуков; STT-сервера нет | Отдельный адаптер `adapters/tts/omnivoice`, `EngineID("omnivoice")` (не профиль `openai`): свои поля/дефолты (`instructions: "mita"`, `language: "ru"`, `response_format: "wav"`/`pcm`) и теги. STT-адаптер для `omnivoice` не создаётся (STT-сервера нет). [engines.md](architecture/engines.md), [project-structure.md](architecture/project-structure.md) |
| 7 | **Целевая ОС: Windows сейчас** (desktop и server), Linux — позже, macOS не приоритет | Windows-first: MinGW/CGO, `onnxruntime.dll` 1.31.x, `libdave` (Discord voice), malgo WASAPI; Linux — GTK4/WebKitGTK, `libdave_install.sh` позже. [overview.md](architecture/overview.md), [libraries.md](standards/libraries.md), [testing.md](standards/testing.md) |
| 8 | **Аудио целиком не сохраняется**; MVP — ограниченные буферы в памяти; временный спул в `Temp` при нехватке памяти — опциональный future-механизм | Спут: удаление файлов, шифрование/приватность, тесты; по умолчанию выключен. [audio-pipeline.md](architecture/audio-pipeline.md), [domain-model.md](architecture/domain-model.md) |
| 9 | **OpenCode: референс — claudian** (Obsidian-плагин) для паттернов провайдера | Сверены версии (только OpenCode 2.x), auth (Basic `opencode:<password>` для самозапуска), SSE/`server.connected`, курсорная история, permissions/forms, steer/inbox, настройки/профили. Код не копируется. [opencode.md](integrations/opencode.md), раздел «Референс claudian» |
| 10 | **Голосовой UX: референс — голосовой режим OpenAI** | MVP: кнопка вкл/выкл микрофона, регулировка громкости, half-duplex по умолчанию. Future: barge-in (отмена LLM/TTS/воспроизведения, переход `speaking → capturing`) и wake-word; задел в домене/портах. [audio-pipeline.md](architecture/audio-pipeline.md), [domain-model.md](architecture/domain-model.md), [ports.md](architecture/ports.md), [frontend.md](standards/frontend.md) |

## Осталось на будущее (не блокирует)

- **OS keyring** для секретов — отдельный адаптер `SecretResolver` того же интерфейса; сейчас `.env`/env.
- **Vision (VLLM)**: захват экрана и веб-камеры, выбор технологий и зависимостей — [features/vision.md](features/vision.md); в MVP не реализуется.
- **Barge-in и wake-word** в голосовом режиме — целевое поведение описано в [audio-pipeline.md](architecture/audio-pipeline.md).
- **Временный спул аудио в `Temp`** при нехватке памяти — опциональный механизм с удалением/шифрованием/тестами.
- **Linux-десктоп и macOS** — после стабилизации Windows-версии.
- **Discord `edit_stream`** (стриминг текста редактированием сообщения) и команды управления голосом (join/leave вне конфига).
- **OpenCode**: живая проверка схемы аутентификации внешнего сервера, матрица версий, авто-подтверждение разрешений (сейчас — не подтверждать).
- **i18n** фронтенда (сейчас UI на русском), выбор голосов TTS.

## Остались непроверенными (факты)

- Схема аутентификации **внешнего** сервера OpenCode (Bearer pairing-токен vs Basic `opencode:<password>`, поведение при 401) — проверить на живом сервере; для самозапуска схема подтверждена референсом claudian ([opencode.md](integrations/opencode.md)).
- Имена выходов модели Silero VAD ONNX (`output`/`stateN`) — сверить с метаданными `silero_vad.onnx` при интеграции ([audio-pipeline.md](architecture/audio-pipeline.md)).
- Скорость и качество ресемплера `internal/audio` (48↔16 кГц, 16↔48 кГц) — проверить тестами на тональных фикстурах ([audio-pipeline.md](architecture/audio-pipeline.md)).
