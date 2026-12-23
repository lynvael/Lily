# ADR-0001: Wails v3 как desktop- и server-оболочка

Статус: Принято
Дата: 2026-12-23

## Контекст

Lily — Go-приложение с UI, которому нужны десктопное окно и headless/server-режим (Discord-бот, интеграции) на одной кодовой базе. Требуется Go-ориентированный фреймворк с встроенной раздачей фронтенда, bindings Go↔frontend и сборкой серверного бинаря.

## Решение

Использовать Wails **v3.1.0** (`github.com/wailsapp/wails/v3`), Go ≥ 1.26 (рекомендованы 1.26.10/1.27.3+). Desktop-режим — нативный CGO-backend Wails по умолчанию; server/headless — Wails server build (`go build -tags server`). Экспериментальный CGO-free backend (purego) не используется как опорный. Bindings генерируются `wails3 generate bindings` из сервисов `internal/ui`.

## Последствия

- Проще: один бинарник/кодовая база для desktop и server, встроенный frontend, генерация bindings, события в UI.
- Сложнее: обязательный Go 1.26 и cgo-тулчейн для desktop (сейчас Windows-first: MinGW, `onnxruntime.dll`, `libdave` для Discord voice; Linux позже — GTK4/WebKitGTK); ONNX Runtime и аудио всё равно требуют cgo; на headless нет локальных аудиоустройств (голос Discord работает через сетевой транспорт).
- Сгенерированные bindings перезаписываются — не редактируются руками.
- Альтернативы (Wails v2, Fyne, Gio, отдельный web-UI + браузер) отклонены: v2 не имеет server build и устарел; Fyne/Gio дают слабее контроль над веб-фронтендом; отдельный сервер увеличивает число артефактов.

Подробности — [overview.md](../architecture/overview.md), [project-structure.md](../architecture/project-structure.md), [libraries.md](../standards/libraries.md).
