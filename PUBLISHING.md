# Публикация Go-модуля

Для владельца. Модуль — `github.com/notificator-org/notificator-go`. Отдельного реестра нет: Go берёт модуль прямо
из публичного репозитория по тегу версии.

## Первый раз
1. Репозиторий `notificator-go` в организации `notificator-org` — **публичный**, код в корне (как в этой папке).
2. Проверить и поставить тег:
   ```bash
   go vet ./... && go test ./...
   git tag v0.1.0
   git push origin v0.1.0
   ```
3. Проверка через 5–10 минут: `go list -m github.com/notificator-org/notificator-go@v0.1.0`;
   в чистой папке `go mod init check && go get github.com/notificator-org/notificator-go@v0.1.0`.
   На https://pkg.go.dev модуль появится в течение нескольких часов.

## Новая версия
Новый тег: `git tag v0.1.1 && git push origin v0.1.1`. Опубликованный тег не переставлять и не удалять:
Go запоминает содержимое версии навсегда.
