# Service Bridge — Go binding

Go-специфика реализации [`raidkon.unified.serviceBridge`](../../../docs/socket-bridge/README.md). Канон API: [`api.md`](../../../docs/socket-bridge/api.md), wire: [`wire.md`](../../../docs/socket-bridge/wire.md), операции: [`operations.md`](../../../docs/socket-bridge/operations.md).

---

## Namespace и пакеты

| Контракт | Go |
|----------|-----|
| `raidkon.unified.serviceBridge` | `zetep/.../go/src/servicebridge` |
| wire / `Data` | `.../go/src/servicebridge/protocol` |

Публичный alias `Data` в корне пакета ([`types.go`](../src/servicebridge/types.go)):

```go
type Data = protocol.Data
```

---

## Текущий API vs контракт

### Client

| Контракт | Go сейчас | Файл |
|----------|-----------|------|
| `constructor(options)` | `NewClient(opt ClientOption) (*Client, error)` | [`client.go`](../src/servicebridge/client.go) |
| `getStream()` | 📋 | — |
| `send(data?) → PromiseInterface<boolean>` | `Send(ctx, Data) (bool, error)` | [`client.go`](../src/servicebridge/client.go) |
| `call(data?) → CallPromiseInterface` | `Call(ctx, Data) (Data, error)` | [`client.go`](../src/servicebridge/client.go) |
| `close()` | `Close() error` | [`client.go`](../src/servicebridge/client.go) |

**Поведение send/call (фактическое):**

- `Send` ждёт `message.send.ack` на wire — соответствует [`operations.md`](../../../docs/socket-bridge/operations.md)
- `Call` при отмене `ctx` шлёт `call.cancel` ([`client.go:195-200`](../src/servicebridge/client.go)) — семантика близка к `CallPromiseInterface.cancel()`, но тип ошибки — `ctx.Err()`, не `CallCancelledError`
- Очередь outbound send **не** вынесена в отдельный `pendingSend` как в TS — записи идут синхронно из вызывающей goroutine

### Server

| Контракт | Go сейчас | Файл |
|----------|-----------|------|
| `constructor(options)` | `NewServer(opt ServerOption) (*Server, error)` | [`server.go`](../src/servicebridge/server.go) |
| `onEvent(callback)` | 📋 | — |
| `loop(ms?)` | 📋 | — |
| `close()` | `Close() error` | [`server.go`](../src/servicebridge/server.go) |
| — | `Events() <-chan Event` | [`server.go`](../src/servicebridge/server.go) |
| — | `Path() string` | [`server.go`](../src/servicebridge/server.go) |

`NewServer` создаёт unix socket (`MkdirAll`, `Remove`, `ListenUnix`, `Chmod 0660`), сразу запускает `acceptLoop`.

### Options

```go
// options.go — текущее состояние
type ServerOption struct { Socket string }
type ClientOption struct {
    Socket  string
    Timeout time.Duration // вне контракта
}
```

Контракт требует `socket` **или** `stream` ([`api.md`](../../../docs/socket-bridge/api.md)). Пустые оба — `SocketError`; сейчас — `fmt.Errorf("empty socket path")`.

---

## События Server

### Контракт

```typescript
type Event = EventNewConnection | EventNewMessage | EventNewCall;
```

С методами `data()`, `isAllowExtract()`, `extractToServer()`, для call — `isCanceled()`, `resolve`, `reject`.

### Go

| Тип | Есть | Поля / методы |
|-----|:----:|----------------|
| `EventNewConnection` | 📋 | — |
| `EventNewMessage` | ✅ | `Conn ConnInfo`, `Data Data` (поле, не метод) |
| `EventNewCall` | ✅ | `Resolve`, `Reject`, `IsCanceled` | [`types.go`](../src/servicebridge/types.go) |

Обработка на стороне peer — [`peer.go`](../src/servicebridge/peer.go):

1. `handshake` — `conn.hello` / `conn.hello.ack`, `conn_id` = `c{N}`
2. `message.send` → ack + `EventNewMessage` в channel
3. `call.invoke` → `EventNewCall` с `context.WithCancel`
4. `call.cancel` → cancel context активного call

`Reject` маппит `*RejectError` в body `call.reject` ([`peer.go:127-137`](../src/servicebridge/peer.go)).

---

## Wire и protocol

Реализация v2 в [`protocol/`](../src/servicebridge/protocol/):

| Компонент | Файлы |
|-----------|-------|
| Опкоды | [`ops.go`](../src/servicebridge/protocol/ops.go) |
| CTRL + msgpack | [`envelope.go`](../src/servicebridge/protocol/envelope.go), [`conn.go`](../src/servicebridge/protocol/conn.go) |
| BLOB_STREAM / BLOB_FD | [`frame.go`](../src/servicebridge/protocol/frame.go), [`fd_linux.go`](../src/servicebridge/protocol/fd_linux.go) |
| Данные | [`data.go`](../src/servicebridge/protocol/data.go) — `MetaOnly`, `WithBlob`, `ToBody` |

**Расхождение с контрактом transport:** `protocol.Conn` встраивает `net.Conn` и читает/пишет напрямую. Spec: только через [`StreamInterface`](../../../docs/stream/stream-interface.md).

### Linux BLOB_FD

На Linux большие `[]byte` в meta кодируются out-of-band ([`conn.go`](../src/servicebridge/protocol/conn.go) `encodeBody` / `resolveBody`). На других GOOS — [`blob_other.go`](../src/servicebridge/protocol/blob_other.go), [`fd_other.go`](../src/servicebridge/protocol/fd_other.go).

Публичного типа `Blob` с `FORMAT_RAW` / `FORMAT_BIN` нет — см. [migrate.md § Blob](migrate.md#10-blob).

---

## Ошибки

| Go | Контракт | Использование |
|----|----------|---------------|
| `ErrClosed` | — | закрытый client/server |
| `ErrProtocol` | `ProtocolError` | неверный op при handshake/dispatch |
| `ErrCanceled` | `CallCancelledError` | `EventNewCall` после отмены |
| `RejectError` | `CallRejectedError` | `call.reject` на клиенте |
| `ErrTimeout`, `ErrCallReject` | — | **не используются** — к удалению |

Иерархия `ServiceBridgeError` не реализована — [migrate.md](migrate.md).

---

## Идиомы Go в binding

| Контракт (PromiseInterface) | Рекомендуемый Go после миграции |
|--------------------|----------------------------------|
| `await send()` | `send.Data()` или `async.Await(ctx, send)` для interop |
| `loop()` блокирует async | `Loop(0)` блокирует goroutine до `Close`; внутри — `select` / park |
| `close(): void` | `Close()` без возвращаемого значения или `error` только при flush failure |

Фабрики `NewClient` / `NewServer` с `error` — нормальная идиома для dial/listen failures; контракт TS использует throw/async constructor.

---

## Пример (текущий API)

```go
server, err := servicebridge.NewServer(servicebridge.ServerOption{Socket: sock})
if err != nil { /* ... */ }
defer server.Close()

go func() {
    for ev := range server.Events() {
        switch e := ev.(type) {
        case *servicebridge.EventNewMessage:
            _ = e.Data.Meta // поле, не data()
        case *servicebridge.EventNewCall:
            if e.IsCanceled() { continue }
            _ = e.Resolve(protocol.MetaOnly(map[string]any{"ok": true}))
        }
    }
}()

client, err := servicebridge.NewClient(servicebridge.ClientOption{Socket: sock})
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
ok, err := client.Send(ctx, protocol.MetaOnly(map[string]any{"ping": 1}))
res, err := client.Call(ctx, protocol.MetaOnly(map[string]any{"module": "echo"}))
```

Целевой вид — [README.md § Быстрый старт](README.md) (после миграции) и [polyfill.md](polyfill.md).

---

## Cross-language

[`tests-cross/go/cross_test.go`](../../../tests-cross/go/cross_test.go) проверяет совместимость wire с TypeScript/Python. Wire стабилен; при смене Go API тесты обновляются, протокол — нет.

---

## См. также

- [migrate.md](migrate.md) — приоритеты выравнивания (все шесть разделов)
- [drop.md](drop.md) — legacy снят
- [layout.md](layout.md) — тесты и структура каталогов
- [polyfill.md](polyfill.md) — shim-слой stream, fs, ufsr, exec
