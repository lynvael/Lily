# Фронтенд

Статус: актуально (согласовано 2026-12-23)
Дата: 2026-12-23

Решение владельца: **TypeScript + React**; состояние — **Zustand**, компоненты — **shadcn/ui**,
стили — **Tailwind CSS**. Фронтенд — представление и локальный UI-state; бизнес-логика, данные
и секреты — на Go. Контракт с бэкендом: сгенерированные Wails bindings + события; физическая
структура и точки сборки — [project-structure.md](../architecture/project-structure.md).

Версии проверены 2026-12-23: npm-пакеты — через `https://registry.npmjs.org/<pkg>/latest`,
шаблон Wails — по исходникам тега `v3.1.0` (<https://github.com/wailsapp/wails/tree/v3.1.0>).

## Стек и версии

| Пакет | Версия | Примечание |
|---|---|---|
| Node.js | 26 (установлен) | покрывает engines всех пакетов ниже (vite `>=22.12`, eslint `>=24`, vitest `>=26`) |
| npm | из поставки Node | менеджер пакетов: дефолт без доп. настройки, `PACKAGE_MANAGER` в Taskfile Wails уже `npm`; bun/pnpm без необходимости не вводим; `package-lock.json` коммитим |
| React / react-dom | 19.3.1 (latest) | шаблон Wails пинит `^18.2.0` — поднимаем до 19 (решение): shadcn/ui и Zustand 5 поддерживают React 19; типы — `@types/react` 19.3.4 |
| TypeScript | мажор 5.x (шаблон Wails: `^5.2.2`) | latest в registry — 7.1.2 (нативный компилятор); старт с мажора шаблона, точную версию зафиксировать при скаффолде; переход на 7.x — после проверки совместимости с тулчейном |
| Vite, @vitejs/plugin-react | 8.4.5, 6.4.0 (latest) | шаблон: `vite ^8.2.4`, `plugin-react ^6.0.0` |
| Tailwind CSS, @tailwindcss/vite | 4.3.5, 4.3.5 (latest) | v4: CSS-first (`@import "tailwindcss"`, `@theme`), `tailwind.config.*` не нужен; плагин Vite вместо PostCSS-цепочки |
| shadcn (CLI) | 4.24.1 (latest) | `npx shadcn@latest init` / `add`; компоненты копируются в `src/components/ui` и коммитятся; совместим с Tailwind v4 |
| Zustand | 5.1.1 (latest) | сторы по фичам, без провайдер-обёрток |
| @wailsio/runtime | 3.1.0 | пинится генератором в lockstep с CLI Wails (v3.1.0 — [libraries.md](libraries.md)) |
| ESLint | 10.17.0 (latest) | flat config (`eslint.config.js`) |
| Vitest | 5.1.2 (latest, опционально) | только чистая логика сторов/утилит |

## Wails v3: шаблон и сборка

- Скаффолд — `wails3 init -t react`: в v3.1.0 TypeScript-шаблон называется `react`
  («React + Vite (TypeScript)»); `react-ts` принимается как легаси-суффикс, JS-вариант — `react-js`.
- Шаблон создаёт `frontend/` (`index.html`, `src/`, `vite.config.ts`, `tsconfig.json`) и Taskfile
  в корне; `vite.config.ts` подключает плагин `wails("./bindings")` из `@wailsio/runtime/plugins/vite`.
- `wails3 dev` / `wails3 build` собирают фронтенд и генерируют bindings в
  `frontend/bindings/github.com/lynvael/Lily/internal/ui/...`: JS-модули с JSDoc
  (`chatservice.js`, `settingsservice.js`, `models.js`, `events/index.js`). Сгенерированное
  не редактируем и не коммитим (`.gitignore`); в CI/сборке генерируется на месте.
- `frontend/dist` (результат `vite build`) встраивается в бинарник через `embed.FS` в корневом
  `assets.go` (`package lily`, `//go:embed all:frontend/dist`) либо раздаётся Wails server build
  (server-режим). `frontend/dist/.gitkeep` — placeholder для embed на чистом клоне: `.gitignore`
  игнорирует `frontend/dist/*`, кроме `.gitkeep`; Vite пересоздаёт `dist` при сборке.
- Продакшн-сборка фронта: `tsc && vite build --mode production` (скрипты шаблона); dev-порт
  задаёт Wails (`WAILS_VITE_PORT`, дефолт 9245, `strictPort`).

## Структура `frontend/`

```
frontend/
├── src/
│   ├── app/                  # входная точка, компоновка/маршрутизация экранов
│   ├── components/
│   │   ├── ui/               # примитивы shadcn/ui (копируются CLI, коммитятся)
│   │   └── common/           # общие презентационные компоненты
│   ├── features/
│   │   ├── chat/             # чат: сообщения, ввод, отмена генерации
│   │   ├── voice/            # голос: кнопка микрофона, индикатор состояния
│   │   ├── settings/         # профиль модели, sampling, промпт, устройства
│   │   └── integrations/     # OpenCode/Discord: подключение, привязки, статус
│   ├── stores/               # Zustand: chatStore, voiceStore, settingsStore, integrationStore
│   ├── lib/
│   │   └── wails/            # типизированные обёртки над bindings и событиями
│   ├── hooks/                # общие хуки (подписки на события и т.п.)
│   └── styles/               # точка входа Tailwind (globals.css), токены темы
├── bindings/                 # генерируется wails3; не редактировать, не коммитить
├── dist/                     # билд Vite; встраивается в бинарник
├── index.html
├── vite.config.ts
└── tsconfig.json
```

Фактически в первом срезе реализованы `features/chat`, `features/settings`, `stores/chatStore|settingsStore|uiStore`, `lib/backend.ts|wailsBackend.ts|mockBackend.ts`; `features/voice`, `features/integrations`, `stores/voiceStore` — план.

Правила:

- Направление импортов: `app` → `features` → `components` → `components/ui`; `stores` и `lib`
  не зависят от `features`/`components`.
- Bindings генерируются как JS-модули с JSDoc и не коммитятся, поэтому TS-типы DTO сейчас
  зеркалятся вручную в `src/lib/backend.ts` (сверено с `internal/ui/dto.go`), а сервисные модули
  подключаются динамически через `import.meta.glob` в `src/lib/wailsBackend.ts` по маскам
  `../../bindings/**/chatservice.js` и `../../bindings/**/settingsservice.js` — без
  сгенерированных bindings проект компилируется. События подписываются через `Events.On` из
  `@wailsio/runtime`.
- Выбор бэкенда — `getBackend()` в `src/lib/backend.ts`: `VITE_BACKEND=mock` → in-memory мок
  (`mockBackend.ts`, разработка в браузере без Go); `VITE_BACKEND=wails` без bindings → ошибка с
  подсказкой `wails3 generate bindings`; иначе Wails-бэкенд при наличии bindings, иначе мок.
- Стор — срез состояния фичи (селекторы, без бизнес-правил); настройки персистятся только
  через Go (`SettingsService`), не в localStorage.
- `components/ui` — только примитивы shadcn; кастомные компоненты — в `components/common`
  или внутри фичи.

## Контракт с Go

Bound-сервисы в `internal/ui` (тонкий presentation-адаптер — [project-structure.md](../architecture/project-structure.md)):

| Сервис | UI-сценарии |
|---|---|
| `ChatService` (есть) | отправка сообщения, потоковый ответ, отмена генерации, история диалога |
| `SettingsService` (есть) | профиль основной модели (системный промпт, sampling), профили STT/TTS, сохранение настроек |
| `VoiceService` (план) | вкл/выкл микрофона, состояние голосовой сессии, устройства/громкость |
| `IntegrationService` (план) | подключение OpenCode/Discord, привязки каналов, статус |

- Методы принимают примитивы/DTO и возвращают DTO/ошибки; доменные типы наружу не выставляются
  (контракты — [ports.md](../architecture/ports.md)).
- Потоковые ответы — через Wails events: `reply.delta`, `reply.done`, `reply.failed`,
  `reply.cancelled`. Payload-поля — camelCase из JSON-тегов `internal/ui/dto.go`:
  `conversationId`, `messageId`, плюс `delta` / `text` / `error`; `SendMessage(conversationID, text)`
  сразу возвращает `messageId` assistant-сообщения, дальнейшие чанки и терминальное состояние —
  событиями. Состояние голосовой сессии — `voice.state` (план). В UI — обёртка `src/lib/wailsBackend.ts`
  и `Events.On` из `@wailsio/runtime` с отпиской в `useEffect`.
- `SettingsService`: `GetSettings()` возвращает `defaultModel { llmProfileId, systemPrompt, params }`,
  `sttProfile`, `ttsProfile`, `llmProfiles [{ id, model, endpoint }]` (без секретов);
  `UpdateDefaultModel(args)` возвращает `void` (`Promise<void>`) — UI перечитывает `GetSettings()`
  после сохранения, потому что бэкенд нормализует/мёржит `params` (null/omitted поля → дефолты
  бэкенда); пустой `sttProfile`/`ttsProfile` означает «профиль не выбран». Также есть
  `SelectSTTProfile(id)` и `SelectTTSProfile(id)`.
- Отмена — вызов bound-метода (`CancelGeneration`, `Stop`), не локальная эмуляция; UI
  отражает терминальное событие, а не собственное предположение.
- В server-режиме голос недоступен (нет аудио-адаптеров): голосовые контролы скрываются или
  блокируются по состоянию бэкенда, а не по флагу сборки фронта.

## Голосовой UX

Референс — голосовой режим OpenAI: одна кнопка микрофона + честный индикатор состояния.
MVP — half-duplex (см. [audio-pipeline.md](../architecture/audio-pipeline.md)):

- Кнопка «микрофон вкл/выкл» — единственная точка активации; VAD-сегментация — внутри Go.
- Индикатор состояния сессии: `listening → capturing → transcribing → thinking → speaking`;
  источник истины — события `voice.state` от Go, таймеров и догадок в UI нет.
- Регулировка громкости воспроизведения и выбор устройств (микрофон/динамики) — если бэкенд
  их отдаёт; нет выбора на уровне ОС/движка — не показываем контрол.
- UI не блокирует поток: дельты рендерятся инкрементально, голосовой статус — отдельный
  индикатор, чат остаётся прокручиваемым.
- Ошибки (нет активного профиля STT/TTS, сбой провайдера) показывает Go: UI отображает
  сообщение, сессия возвращается в `listening`.

Без лишних экранов: чат + настройки (+ голосовые контролы). Barge-in и wake-word — future.

## Тесты и проверки

- Обязательно: `tsc --noEmit` (типы), `eslint` (линт), `vite build` (сборка).
- Vitest (опционально) — только чистая логика: селекторы/редьюсеры сторов, утилиты `lib/`,
  разбор событий. Компонентные и e2e-браузерные тесты в MVP не вводим — см. [testing.md](testing.md).
- Правило табличных Go-тестов (testify/testcontainers) — к Go; фронт-тесты не раздуваем.
- Node-шаги CI появятся при появлении `frontend/package.json` (см. `.github/workflows/ci.yml`;
  сейчас workflow покрывает только Go).

```bash
npm run typecheck   # tsc --noEmit
npm run lint        # eslint
npm run build       # tsc && vite build --mode production
npm run test        # vitest run (когда добавим)
```

## Безопасность и UX-базы

- Секреты (API-ключи) во фронте не хранятся: ни в localStorage, ни в бандле. UI знает только
  факт наличия ключа (маскированный индикатор); значения идут через Go (`SecretResolver`,
  env/.env) — см. [product-decisions.md](../product-decisions.md), [libraries.md](libraries.md).
- Никаких прямых сетевых вызовов к провайдерам из браузера: весь I/O — через bindings/events.
- Ошибки bound-методов и события `failed` показываем пользователю (тост/инлайн), без
  незакрытых промисов; отмена — явное действие, не таймаут.
- i18n не вводим: UI на русском; мультиязычность — future.
- База доступности: клавиатурная навигация, видимый фокус, `aria`-состояния для индикатора
  голоса и статусов отправки.

## Future

- Barge-in и wake-word, выбор голосов TTS; i18n; переход на TypeScript 7 (нативный компилятор)
  после проверки тулчейна.

## Ссылки

- [project-structure.md](../architecture/project-structure.md) — `frontend/`, bindings, точки сборки
- [audio-pipeline.md](../architecture/audio-pipeline.md) — голосовой цикл и состояния сессии
- [ports.md](../architecture/ports.md) — контракты `ReplyStream`, голосовые порты, настройки
- [libraries.md](libraries.md) — Go-зависимости и Wails v3.1.0
- [testing.md](testing.md) — подход к тестированию
