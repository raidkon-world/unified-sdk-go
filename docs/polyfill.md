# Shim-слой и адаптеры для Go (целевое состояние)

В PHP SDK есть явный polyfill (`php/src/inc/polyfill/`) — подмена нативных типов до загрузки расширения. **В Go нет runtime-подмены пакетов** — нет `init()`-хуков для перехвата импортов.

Вместо PHP-polyfill здесь — **целевые shim-пакеты и адаптеры**, которые выравнивают идиоматичный Go с кросс-языковыми контрактами [`../../../docs/`](../../../docs/README.md). Документ описывает **end state**, не текущую реализацию.

**Все шесть разделов global docs требуют Go-binding** — fs, ufsr, socket-bridge, async, stream, exec.

---

## Принцип

```text
  Контракт (TS-схема в docs/)
           │
           ├── raidkon.unified/stream     ← StreamInterface, адаптеры
           ├── raidkon.unified/async      ← PromiseInterface, CallPromiseInterface, timeout
           ├── raidkon.unified/fs         ← Path, Entity, Fs, реестры
           │       └── fs/ufsr            ← UfsrFs backend
           ├── raidkon.unified/exec       ← Execute, ProcessPipes
           │
           ▼
  raidkon.unified/servicebridge  ← Client, Server (только контрактный API)
           │
           ▼
  servicebridge/protocol    ← wire v2; читает/пишет через stream.Interface
```

Service Bridge **не** обходит stream-слой прямым `net.Conn` — см. [`transport.md`](../../../docs/socket-bridge/transport.md), [`wire.md`](../../../docs/socket-bridge/wire.md).

---

## `raidkon.unified/stream` → `src/stream/`

Контракт: [`../../../docs/stream/README.md`](../../../docs/stream/README.md).

| Контракт | Целевой Go-тип | Файл (план) |
|----------|----------------|-------------|
| `StreamInterface` | `stream.Interface` — `Read`, `Write`, `Close`, `IsClosed`, capabilities, poll-ready | `interface.go` |
| `UnixSocketStream` | `stream.UnixSocket` — `Connect(path)`, `FromAccepted(conn net.Conn)` | `unix_socket.go` |
| `Bytes` | `[]byte` (контракт допускает string \| bytes) | — |
| `StatInfo`, whence enums | `stream.Stat`, `stream.SeekWhence` | `types.go` |
| `SocketStreamInterface` | `stream.SocketStream` | `socket_stream.go` |
| `ProxyStream`, `SocketProxyStream` | `stream.Proxy`, `stream.SocketProxy` | `proxy.go` |
| `LockOperation`, `CryptoMethod` | `stream.LockOp`, `stream.CryptoMethod` | `enums.go` |

### Адаптер `net.Conn` → `stream.Interface`

Минимальный shim для L1 Service Bridge и interop:

```go
// stream/adapt.go (план)
func FromNetConn(c net.Conn, uri string) stream.Interface
```

`protocol.Conn` принимает `stream.Interface`, а не `net.Conn` напрямую. Сегодня [`protocol/conn.go`](../src/servicebridge/protocol/conn.go) встраивает `net.Conn` — целевое состояние: зависимость только от `stream.Interface`.

### Адаптер `io.Reader`/`io.Writer` → `stream.Interface`

Для exec pipes и fs content:

```go
// stream/adapt.go (план)
func FromReadWriteCloser(rwc io.ReadWriteCloser, uri string, caps Capabilities) stream.Interface
```

---

## `raidkon.unified/async` — контракт и реализация

Контракт: [`../../../docs/async/README.md`](../../../docs/async/README.md). В namespace контракта — **только интерфейсы** `PromiseInterface` / `CallPromiseInterface` и функции; **нет** экспортируемого concrete-type как части spec.

| Слой | Пакет (план) | Содержимое |
|------|--------------|------------|
| Контракт | `async` | `PromiseInterface`, `CallPromiseInterface`, `Timeout`, `Sleep`, комбинаторы, errors |
| **Реализация (polyfill)** | `async/polyfill` или `async/internal` | struct `promise[T]` — реализация `PromiseInterface` |

Go не имеет встроенного `CallPromiseInterface` с `cancel()`. Целевой polyfill-пакет — **не** обёртка `context.Context` в публичном API:

| Контракт (interface) | Реализация (struct) | Файл (план) |
|----------------------|---------------------|-------------|
| `PromiseInterface[T]` | `polyfill.Promise[T]` | `polyfill/promise.go` |
| `CallPromiseInterface[T]` | `polyfill.CallPromise[T]` + `Cancel()` | `polyfill/promise.go` |
| `timeout(p, ms)` | `async.Timeout` — возвращает `PromiseInterface[T]` | `timeout.go` |
| `sleep(ms)` | `async.Sleep` | `sleep.go` |
| `all`, … | `async.All`, … | `combinators.go` |

### Связь с `context`

Внутри transport goroutine **может** использовать `context` для отмены I/O, но это **деталь реализации**, не публичный контракт. Снаружи:

- `Client.Send()` → `async.PromiseInterface[bool]`
- `Client.Call()` → `async.CallPromiseInterface[servicebridge.Data]`
- ожидание — через `Data()` / блокирующий helper `async.Await(ctx, p)` только как **опциональный** bridge для interop с `context`, не замена контракта

`ClientOption.Timeout` **не** входит в контракт — таймауты только через `async.Timeout(sendOrCall, ms)`.

---

## `raidkon.unified/fs` → `src/fs/`

Контракт: [`../../../docs/fs/README.md`](../../../docs/fs/README.md).

В Go нет PHP-builtin перехвата — публичный OOP API **и есть** целевой слой. Shim нужен только для адаптации платформенных API:

| Контракт | Целевой Go-тип | Файл (план) | Адаптер |
|----------|----------------|-------------|---------|
| `Path` | `fs.Path` | `path.go` | — |
| `Entity` | `fs.Entity` | `entity.go` | — |
| `Finder` | `fs.Finder` | `finder.go` | — |
| `AliasRegistry` | `fs.AliasRegistry` | `alias_registry.go` | — |
| `FsRegistry` | `fs.FsRegistry` | `fs_registry.go` | — |
| `Fs` (backend) | `fs.Fs` interface | `fs.go` | — |
| Native backend | `native.Fs` | `provider/native/fs.go` | `os` / `io/fs` → `Fs` |
| `Entity.open()` → stream | `native` + `stream` | `provider/native/entity.go` | `os.File` → `stream.Interface` |

### Present/stream dispatch

Аналог PHP `polyfill/fs/dispatch.inc` — не polyfill, а внутренний роутер:

```go
// fs/dispatch.go (план)
func ResolvePresentPath(present string) (mount string, streamPath string, err error)
```

---

## `raidkon.unified/fs/ufsr` → `src/fs/ufsr/`

Контракт: [`../../../docs/ufsr/README.md`](../../../docs/ufsr/README.md).

Чистая реализация формата UFSR 0.0.1 без платформенного shim — единственный адаптер:

| Контракт | Целевой Go-тип | Файл (план) |
|----------|----------------|-------------|
| `UfsrFs` | `ufsr.Fs` implements `fs.Fs` | `ufsr_fs.go` |
| `fromFile(path, …)` | `ufsr.FromFile(path, mount, allowWrite)` | `ufsr_fs.go` |
| `ContentStream` | `ufsr.ContentStream` implements `stream.Interface` | `content_stream.go` |
| Binary format 0.0.1 | `ufsr.Image`, `ufsr.Superblock`, … | `format.go`, `wire.go` |
| `initRegistryFiles` | `ufsr.Packer` | `packer.go` |

**Адаптер host-файла:** `os.File` / `*os.File` как backing store образа `.ufsr` с `flock` для writable mode ([freelist.md](../../../docs/ufsr/freelist.md)).

---

## `raidkon.unified/exec` → `src/exec/`

Контракт: [`../../../docs/exec/README.md`](../../../docs/exec/README.md).

| Контракт | Целевой Go-тип | Файл (план) | Адаптер |
|----------|----------------|-------------|---------|
| `Execute` | `exec.Execute` | `execute.go` | — |
| `ExecuteSpecCompiler` | `exec.Compiler` | `compiler.go` | shell-строка → `exec.Cmd` argv |
| `ExecuteResponse` | `exec.Response` | `response.go` | — |
| `ProcessPipes` | `exec.Pipes` | `pipes.go` | `os/exec` stdin/stdout/stderr |
| `ExecuteProcess` | `exec.Process` | `process.go` | `*os.Process` + pipes |
| `ExecuteRegistry` | `exec.Registry` | `registry.go` | хуки до/после spawn |

### Адаптер `os/exec` → контракт

```go
// exec/os_adapter.go (план)
func spawn(spec exec.Spec, opt exec.Option) (*exec.Process, *exec.Pipes, error)
```

Pipe FD маппятся в `stream.Interface` через `stream.FromReadWriteCloser`. Stdin inject — `stream.Proxy` поверх pipe write end ([proxy.md](../../../docs/stream/proxy.md)).

---

## Service Bridge — контрактные типы поверх async/stream

| Контракт | Целевой binding в `servicebridge` |
|----------|-----------------------------------|
| `ServerOption.stream` | поле `Stream stream.Interface` + `Socket string` (одно обязательно) |
| `ClientOption.stream` | то же |
| `Client.GetStream()` | `func (c *Client) GetStream() stream.Interface` |
| `Server.onEvent(fn)` | callback; внутри — dispatch на `EventNewConnection` / `EventNewMessage` / `EventNewCall` |
| `Server.loop(ms)` | `func (s *Server) Loop(ms int) async.PromiseInterface[struct{}]` |
| `Blob` | `servicebridge.Blob` с `FormatRaw`, `FormatBin`, `Bytes()`, `Format()` |

`Event`-интерфейсы с методами `Data()`, `IsAllowExtract()`, `ExtractToServer()` — см. [`api.md`](../../../docs/socket-bridge/api.md).

---

## `src/deprecated/` — не shim

Пакет [`deprecated`](../src/deprecated/) — **алиасы старых import path**, не адаптер к контракту. В целевой архитектуре **отсутствует**; см. [drop.md](drop.md).

---

## Отличия от PHP polyfill (не «не будет в Go»)

| Идея из PHP SDK | Go-эквивалент |
|-----------------|---------------|
| Подмена namespace до load | нет аналога — прямой import пакетов |
| `polyfill\fs` builtin-перехваты (87 функций) | не нужны — Go не имеет глобальных FS builtins |
| `polyfill\exec` перехват `exec`/`proc_*` | не нужны — публичный `exec.Execute` |
| `polyfill\stream` wrapper `raidkonunified://` | `stream.FromNetConn`, `stream.UnixSocket` |
| `polyfill\async` Fiber EventLoop | `async.PromiseInterface` на goroutines + channels |
| Двойной публичный API (context + PromiseInterface) | один контрактный API; `context` только internal |

---

## Порядок внедрения (рекомендация)

1. `stream.Interface` + `UnixSocket` + `FromNetConn` + рефакторинг `protocol.Conn`
2. `async.PromiseInterface` / `CallPromiseInterface` + исключения
3. `async.Timeout`, `Sleep`, комбинаторы
4. Переписать `Client` / `Server` на контрактный API
5. `fs` — `Path`, `Entity`, реестры, native backend
6. `exec` — `Execute`, `ProcessPipes` (через stream-адаптеры)
7. `fs/ufsr` — read 0.0.1, `UfsrFs`, `ContentStream`
8. `stream` — `ProxyStream`, `SocketStream` (для exec inject и расширенного IO)
9. `EventNewConnection`, `ExtractToServer`, `Loop`
10. `fs/ufsr` — writable, packer
11. Удалить legacy — [drop.md](drop.md)

Подробные приоритеты — [migrate.md](migrate.md).
