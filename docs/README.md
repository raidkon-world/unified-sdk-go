# Go SDK — документация

Языковая документация для **raidkon-unified Go SDK**. Контракты API, wire и семантика операций — в общем каталоге [`../../../docs/README.md`](../../../docs/README.md).

---

## Namespace → пакеты

| Контракт | Import path | Статус |
|----------|-------------|--------|
| `fs` | `…/go/fs` | ✅ dispatch, native, registry |
| `fs.ufsr` | `…/go/fs/ufsr` | ✅ read 0.0.1 + Go mutator (write) |
| `serviceBridge` | `…/go/servicebridge` | ✅ |
| `async` | `…/go/async` | ✅ |
| `stream` | `…/go/stream` | ✅ incl. `SocketStream` |
| `exec` | `…/go/exec` | ✅ incl. `ExecuteRegistry` |

Модуль: `github.com/raidkon-world/unified-sdk-go` ([`go.mod`](../go.mod)).

---

## Быстрый старт

### Socket bridge

```go
import (
    "github.com/raidkon-world/unified-sdk-go/async"
    "github.com/raidkon-world/unified-sdk-go/servicebridge"
    "github.com/raidkon-world/unified-sdk-go/servicebridge/protocol"
)

server, _ := servicebridge.NewServer(servicebridge.ServerOption{Socket: "/run/app/service.sock"})
server.OnEvent(func(ev servicebridge.Event) {
    if c, ok := ev.(*servicebridge.EventNewCall); ok {
        _ = c.Resolve(protocol.MetaOnly(map[string]any{"ok": true}))
    }
})
go func() { _, _ = async.Await(server.Loop(0)) }()

client, _ := servicebridge.NewClient(servicebridge.ClientOption{Socket: "/run/app/service.sock"})
res, err := async.Await(client.Call(protocol.MetaOnly(map[string]any{"ping": 1})))
_ = res
_ = err
```

### UFSR mount

```go
import (
    "github.com/raidkon-world/unified-sdk-go/fs"
    "github.com/raidkon-world/unified-sdk-go/fs/ufsr"
)

u, _ := ufsr.FromFile("/path/app.ufsr", ufsr.PackMount, false)
fs.AliasRegistryDefault().Register("/app", []string{"vfs:///app.bundle"}, true)
fs.FsRegistryDefault().Register("vfs:///app.bundle", u)

content := fs.NewEntity("/app/hello.txt").GetContent(nil)
_ = content
```

---

## Документы

| Документ | Описание |
|----------|----------|
| [layout.md](layout.md) | Структура `src/`, тесты |
| [migrate.md](migrate.md) | Статус соответствия глобальным контрактам |
| [service-bridge.md](service-bridge.md) | Go-binding socket-bridge |

---

## Тестирование

```bash
cd sdk/go && GOWORK=off go test ./... -timeout 120s
cd ext/raidkon-unified/tests-cross/go && GOWORK=off go test ./... -timeout 120s
```

PHP cross-read fixture (`php-crypt/tests/glob/stub-ufsr/app.ufsr`, env `RAIDKON_UFSR_FIXTURE`, `SKIP_UFSR_FIXTURE=1`).

Статус: [migrate.md](migrate.md).
