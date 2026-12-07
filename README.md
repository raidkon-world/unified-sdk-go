# raidkon-unified — Go SDK

Go-реализация контрактов `raidkon.unified`: socket bridge, service bridge, async, stream.
Эталон контрактов — [`raidkon-world/unified-package`](https://github.com/raidkon-world/unified-package).

**Версия:** см. [`VERSION`](VERSION) · **Модуль:** `raidkon/unified` · **Go:** 1.22+

## Установка

```bash
go get raidkon/unified/fs
go get raidkon/unified/stream
go get raidkon/unified/servicebridge
```

## Структура

```text
src/
  async/           Promise / CallPromise контракты
  exec/            потоковая работа с процессами
  fs/              FS backend (UFSR)
  servicebridge/   клиент/сервер поверх socket bridge
  stream/          потоки байтов
docs/              документация по разделам
```

## Сборка и тесты

```bash
cd src
GOWORK=off go build ./...
GOWORK=off go test ./...
```

`GOWORK=off` обязателен: репозиторий не входит в `go.work` workspace.

## Лицензия

AGPL-3.0 — см. [LICENSE](LICENSE).
