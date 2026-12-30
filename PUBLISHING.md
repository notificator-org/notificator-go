# Публикация Go-модуля

Для владельца. Модуль `github.com/notificator-org/notificator-go`. Реестра нет: Go берёт модуль из публичного репозитория по тегу,
**сам тег и есть публикация**.

**Тег `v1.0.0` ставить только после того, как сервер с Telegram выложен на прод:** до этого `CheckAccount` на проде отвечает 404.

## Один раз

Репозиторий `notificator-go` в организации `notificator-org` — публичный, код в корне. Больше настраивать нечего.

## Каждая версия

1. Поднять версию (в файлах Go версии нет — это тег) и добавить раздел `## X.Y.Z` в `CHANGELOG.md`. Для 1.0.0 это уже сделано.
2. Закоммитить и отправить ветку, дождаться зелёного запуска **test** на вкладке Actions:
   ```bash
   git add -A && git commit -m "X.Y.Z"
   git push
   ```
3. Поставить тег — дальше всё делает GitHub:
   ```bash
   git tag vX.Y.Z
   git push origin vX.Y.Z
   ```

4. Проверка через 5–10 минут: `go list -m github.com/notificator-org/notificator-go@vX.Y.Z`.

Запуск **publish** по тегу только проверяет код (`gofmt`, `go vet`, `go test`): **если он упал, версия всё равно уже доступна.**
Поэтому тег ставят только на коммит с зелёным **test**. Тег не переставлять и не удалять (Go запоминает содержимое версии навсегда) —
выпустить следующую, а в `go.mod` можно отозвать плохую строкой `retract vX.Y.Z`.

## Запасной способ: проверить локально перед тегом

```bash
gofmt -l . && go vet ./... && go test ./...
```

## Страница репозитория на GitHub

«About» → шестерёнка. **Description:** `Notificator SDK for Go — send WhatsApp and Telegram messages via HTTP API, verify webhooks`,
**Website:** `https://notificator.org/developers/sdk/`,
**Topics:** `golang`, `whatsapp`, `whatsapp-api`, `telegram`, `messaging`, `notifications`, `webhooks`, `sdk`, `kyrgyzstan`.
