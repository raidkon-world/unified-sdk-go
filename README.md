# raidkon-unified — Go SDK

Go-реализация контрактов `raidkon.unified`: socket bridge, service bridge, async, stream.
Эталон контрактов — [`raidkon-world/unified-package`](https://github.com/raidkon-world/unified-package).

**Версия:** см. [`VERSION`](VERSION) · **Модуль:** `github.com/raidkon-world/unified-sdk-go` · **Go:** 1.22+

## Установка

```bash
go get github.com/raidkon-world/unified-sdk-go/fs
go get github.com/raidkon-world/unified-sdk-go/stream
go get github.com/raidkon-world/unified-sdk-go/servicebridge
```

## Структура

```text
async/           Promise / CallPromise контракты
exec/            потоковая работа с процессами
fs/              FS backend (UFSR)
servicebridge/   клиент/сервер поверх socket bridge
stream/          потоки байтов
docs/            документация по разделам
```

## Сборка и тесты

```bash
GOWORK=off go build ./...
GOWORK=off go test ./...
```

`GOWORK=off` обязателен: репозиторий не входит в `go.work` workspace.

## Лицензия

AGPL-3.0 — см. [LICENSE](LICENSE).
