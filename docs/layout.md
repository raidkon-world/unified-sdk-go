# Layout Go SDK

Структура репозитория, import paths и запуск тестов. Контракты — [`../../../docs/`](../../../docs/README.md).

**Все шесть разделов global docs обязательны для Go SDK** — FS, UFSR, Socket bridge, Async, Stream, Exec.

---

## Дерево каталогов

```text
go/
├── go.mod / go.sum          # модуль github.com/raidkon-world/unified-sdk-go
├── README.md                # краткий entry point → go/docs/README.md
├── docs/                    # языковая документация (этот индекс)
# пакеты в корне
│   ├── servicebridge/       # raidkon.unified.serviceBridge
│   │   ├── client.go
│   │   ├── server.go
│   │   ├── peer.go
│   │   ├── options.go
│   │   ├── types.go
│   │   ├── errors.go
│   │   ├── server_test.go
│   │   └── protocol/        # wire v2 (внутренний слой L2)
│   │       ├── conn.go
│   │       ├── envelope.go
│   │       ├── frame.go
│   │       ├── data.go
│   │       ├── ops.go
│   │       ├── fd_linux.go / fd_other.go
│   │       ├── blob_linux_frames.go / blob_other.go
│   │       └── *_test.go
│   ├── async/               # raidkon.unified.async (placeholder)
│   ├── stream/              # raidkon.unified.stream (placeholder)
│   ├── fs/                  # raidkon.unified.fs (план — migrate.md)
│   │   ├── provider/
│   │   │   └── native/      # os-backed Fs backend
│   │   └── ufsr/            # raidkon.unified.fs.ufsr (план)
│   ├── exec/                # raidkon.unified.exec (план)
│   └── deprecated/          # legacy aliases → к удалению
```

Кросс-языковые тесты: [`../../../tests-cross/go/`](../../../tests-cross/go/) (отдельный `go.mod` на уровне `raidkon-unified/`).

`protocol/` логически принадлежит service bridge, но вынесен как подпакет: wire-код не смешивается с event API.

---

## Import paths

Модуль объявлен в [`go.mod`](../go.mod):

```text
module github.com/raidkon-world/unified-sdk-go
```

Типичные импорты (текущее состояние):

```go
import (
    "github.com/raidkon-world/unified-sdk-go/servicebridge"
    "github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
)
```

Целевые (после миграции):

```go
import (
    "github.com/raidkon-world/unified-sdk-go/async"
    "github.com/raidkon-world/unified-sdk-go/stream"
    "github.com/raidkon-world/unified-sdk-go/fs"
    "github.com/raidkon-world/unified-sdk-go/fs/ufsr"
    "github.com/raidkon-world/unified-sdk-go/exec"
    "github.com/raidkon-world/unified-sdk-go/servicebridge"
)
```

**Не импортировать** `deprecated` — пакет удалён; см. [drop.md](drop.md).

### Зависимости

| Пакет | Внешние deps | Зависит от |
|-------|--------------|------------|
| `servicebridge` | `github.com/vmihailenco/msgpack/v5` (через `protocol`) | `async`, `stream` (цель) |
| `protocol` | msgpack, `golang.org/x/sys` (Linux fd passing) | `stream` (цель) |
| `async` | пока нет | — |
| `stream` | пока нет | — |
| `fs` | пока нет | `stream` |
| `fs/ufsr` | пока нет | `fs`, `stream` |
| `exec` | пока нет | `stream`, `async` |

---

## Слои внутри SDK

```text
  fs / ufsr / exec              ← приложения, CLI, pack
           │
           ▼
  servicebridge.Client / Server ← публичный L2 API (сейчас — context + channels)
           │
           ▼
  servicebridge/protocol.Conn   ← msgpack frames, BLOB_FD (Linux)
           │
           ▼
  stream.Interface              ← цель; сейчас — net.UnixConn напрямую
```

---

## Соглашения кода

| Тема | Соглашение |
|------|------------|
| Экспорт | Контрактные имена — PascalCase (`Send`, `Call`, целевые `Loop`, `OnEvent`) |
| Ошибки | `errors.Is` / typed errors; цель — `ServiceBridgeError`, `CallRejectedError`, `FsError`, `ExecError` |
| Goroutines | Client: `readLoop` в `NewClient`; Server: `acceptLoop` в `NewServer` (изменится с `Loop`) |
| Тесты | `package servicebridge_test` для black-box ([`server_test.go`](../servicebridge/server_test.go)) |

---

## Тестирование

Из корня monorepo или каталога `go/`:

```bash
cd ext/raidkon-unified/sdk/go
GOWORK=off go test ./...
```

Только service bridge + protocol:

```bash
GOWORK=off go test ./servicebridge/... ./servicebridge/protocol/...
```

С verbose и race (рекомендуется для protocol):

```bash
GOWORK=off go test -race -v ./servicebridge/protocol/...
```

### Cross-language

Каталог [`tests-cross/go/`](../../../tests-cross/go/) — отдельный `go.mod`, тесты Go↔TypeScript/Python:

```bash
cd ext/raidkon-unified/tests-cross/go
GOWORK=off go test -v ./...
```

Требования для TS-тестов: `node`, каталог `raidkon-unified/sdk/ts` рядом с `go/`. При отсутствии — `t.Skip`.

### Coverage

```bash
GOWORK=off go test -coverprofile=coverage.out ./servicebridge/...
go tool cover -html=coverage.out
```

`GOWORK=off` — изолировать модуль от workspace root, если в корне есть `go.work`.

---

## Сборка / установка

Go SDK — библиотека, без отдельного binary (кроме test harness):

```bash
cd ext/raidkon-unified/sdk/go
GOWORK=off go build ./...
```

Потребители в monorepo подключают модуль через `replace` или общий workspace.

---

## Связанные документы

| Документ | Содержание |
|----------|------------|
| [service-bridge.md](service-bridge.md) | Детали binding Client/Server |
| [migrate.md](migrate.md) | Что менять в перечисленных файлах |
| [polyfill.md](polyfill.md) | Целевые пакеты `async`, `stream`, `fs`, `ufsr`, `exec` |
