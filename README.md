# notificator-go — Go SDK для Notificator

Официальный SDK [Notificator](https://notificator.org) для Go: отправка сообщений WhatsApp через API,
состояние номера, QR для привязки и проверка подписи вебхуков.

- Go 1.21+.
- Ноль зависимостей: только стандартная библиотека.

## Установка

```bash
go get github.com/notificator-org/notificator-go
```

```go
import notificator "github.com/notificator-org/notificator-go"
```

## Настройка

ID подключения и API-токен — в кабинете, на странице подключения. Храните их в переменных окружения, не в коде:

```bash
NOTIFICATOR_API_URL=https://server.notificator.org   # можно не задавать — это адрес по умолчанию
NOTIFICATOR_ID_INSTANCE=1100000001
NOTIFICATOR_API_TOKEN=...
```

```go
id, _ := strconv.ParseInt(os.Getenv("NOTIFICATOR_ID_INSTANCE"), 10, 64)
client, err := notificator.New(notificator.Config{
	APIURL:              os.Getenv("NOTIFICATOR_API_URL"), // по умолчанию https://server.notificator.org
	IDInstance:          id,
	APIToken:            os.Getenv("NOTIFICATOR_API_TOKEN"),
	Timeout:             30 * time.Second, // по умолчанию 30 секунд
	WaitOnTestRateLimit: false,            // тестовый режим: при test_rate_limit подождать и повторить (см. ниже)
})
if err != nil {
	log.Fatal(err)
}
```

`Client` безопасен для одновременного использования из разных горутин — создайте один на приложение.

## Отправка сообщения

```go
res, err := client.SendMessage(ctx, "+996 555 123-456", "Здравствуйте! Ваш заказ готов.")
if err != nil {
	return err
}
log.Println(res.IDMessage)
```

Номер — в любом виде: `+996 555 123-456`, `(996) 555-123-456`, `996555123456` или готовый `chatId`
`996555123456@c.us`. SDK сам приводит его к формату сервера; неверный номер (меньше 8 или больше 15 цифр, буквы)
— ошибка `invalid_phone` ещё до запроса. Текст — от 1 до 20 000 символов.

Без оплаты отправка и проверка номера работают в [тестовом режиме](#тестовый-режим) — с ограничениями; после оплаты ограничений нет.

## Состояние номера и привязка

```go
st, err := client.GetState(ctx) // st.StateInstance: notificator.StateAuthorized, StateStarting, StateNotAuthorized

qr, err := client.GetQr(ctx)
if err == nil && qr.Type == "qrCode" {
	png, _ := base64.StdEncoding.DecodeString(qr.Message) // картинка QR
	_ = png
}

ex, err := client.CheckWhatsapp(ctx, "+996 555 123-456") // ex.ExistsWhatsapp
_, err = client.Logout(ctx)                              // отвязать номер
```

| Метод | Что делает | Без оплаты |
|---|---|---|
| `GetState(ctx)` | состояние номера | работает |
| `GetQr(ctx)` | QR для привязки (обновляется примерно каждые 20 с) | работает |
| `Logout(ctx)` | отвязать номер | работает |
| `CheckWhatsapp(ctx, phone)` | есть ли номер в WhatsApp | тестовый режим |
| `SendMessage(ctx, to, text)` | отправить текст | тестовый режим |

## Вебхуки

Адрес вебхука, события и секрет подписи настраиваются в кабинете. Каждый запрос подписан: заголовок
`X-Notificator-Signature: sha256=<hex>` — HMAC-SHA256 тела секретом. Проверяйте подпись по **сырому** телу,
до разбора JSON:

```go
http.HandleFunc("/notificator/webhook", func(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		http.Error(w, "bad body", http.StatusBadRequest)
		return
	}
	if !notificator.VerifyWebhook(raw, r.Header.Get(notificator.SignatureHeader), os.Getenv("NOTIFICATOR_WEBHOOK_SECRET")) {
		http.Error(w, "bad signature", http.StatusUnauthorized)
		return
	}
	var head notificator.Webhook
	if err := json.Unmarshal(raw, &head); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	switch head.TypeWebhook {
	case notificator.TypeIncomingMessage:
		var ev notificator.IncomingMessageWebhook
		_ = json.Unmarshal(raw, &ev)
		log.Println(ev.SenderData.ChatID, ev.MessageData.Text())
	case notificator.TypeOutgoingStatus:
		var ev notificator.OutgoingMessageStatusWebhook
		_ = json.Unmarshal(raw, &ev)
		log.Println(ev.IDMessage, ev.Status) // delivered | read
	case notificator.TypeStateChanged:
		var ev notificator.StateInstanceChangedWebhook
		_ = json.Unmarshal(raw, &ev)
		log.Println(ev.StateInstance)
	}
	w.WriteHeader(http.StatusOK) // отвечайте быстро: таймаут доставки — 10 с
})
```

## Тестовый режим

Пока подключение не оплачено, API работает **бесплатно и без срока**, но с ограничениями — на каждое подключение:

| Правило | Значение | Ошибка |
|---|---|---|
| Получатели | первые **3** разных номера, на которые сообщение **ушло**, закрепляются; на другие — нельзя | `403 test_recipients_limit` |
| Интервал | не чаще **1 запроса в 15 с** — `SendMessage` и `CheckWhatsapp` вместе | `429 test_rate_limit` |
| В сутки | не больше **100** запросов (сутки по Бишкеку) | `429 test_daily_limit` |

- Номер закрепляется только после успешной отправки: `not_on_whatsapp`, `send_failed` и другие ошибки места не занимают.
- Интервал и суточный предел тратит **любая попытка**, дошедшая до сервера, — в том числе отказ
  `test_recipients_limit` и ошибки WhatsApp. Неверный номер и пустой текст SDK отклоняет до запроса — они не тратятся.
- `CheckWhatsapp` номера не закрепляет, но входит в интервал и предел.
- Закреплённые номера не меняются (сбросить может только поддержка). После оплаты ограничений нет; подписка
  закончилась — снова тестовый режим с теми же номерами.
- Тестовое сообщение из кабинета считается по тем же правилам и счётчикам.
- К сообщениям ничего не добавляется — уходит ровно ваш текст.

**Как отличить от боевой ошибки.** Коды `test_*` приходят только у неоплаченного подключения — у ошибки
`e.IsTestModeLimit()` истинно. Все остальные ошибки такие же, как после оплаты. В ошибке есть `RetryAfter` (через сколько
секунд можно снова) и `Recipients` (закреплённые номера).

**Подождать и повторить.** Поле `WaitOnTestRateLimit: true` в `Config` (по умолчанию выключено): при `test_rate_limit` SDK ждёт `RetryAfter`
секунд и повторяет запрос **один раз** (ожидание прерывается отменой `ctx`). Если и повтор упёрся в интервал,
ошибка возвращается вам. `test_daily_limit` и `test_recipients_limit` не повторяются никогда.

```go
client, _ := notificator.New(notificator.Config{
	IDInstance:          id,
	APIToken:            os.Getenv("NOTIFICATOR_API_TOKEN"),
	WaitOnTestRateLimit: true, // при test_rate_limit подождать RetryAfter секунд и повторить один раз
})

_, err := client.SendMessage(ctx, phone, text)
var e *notificator.Error
if errors.As(err, &e) && e.IsTestModeLimit() {
	if e.Code == notificator.CodeTestRecipientsLimit {
		log.Println("Тестовый режим: можно только на", e.Recipients) // [996555123456 …]
	} else {
		log.Printf("Тестовый режим: повторите через %d с", e.RetryAfter) // test_rate_limit, test_daily_limit
	}
} else if err != nil {
	return err
}
```

## Ошибки

Все ошибки запросов — `*notificator.Error` с полями `Status` (HTTP-статус; `0` — ответа не было), `Code`
и `Message`. API-токен в текст ошибки и в вывод `fmt` клиента не попадает.

```go
_, err := client.SendMessage(ctx, phone, text)
var e *notificator.Error
if errors.As(err, &e) && e.Code == notificator.CodeNotOnWhatsApp {
	// номера нет в WhatsApp — повтор не поможет
}
// или короче: notificator.IsCode(err, notificator.CodeNotOnWhatsApp)
```

| `Code` | `Status` | Что значит |
|---|---|---|
| `unauthorized` | 401 | неверный ID подключения или токен |
| `account_blocked` | 403 | аккаунт заблокирован — напишите в поддержку |
| `not_authorized` | 409 | номер не привязан или ещё не подключился |
| `not_on_whatsapp` | 400 | номера нет в WhatsApp |
| `invalid_request` | 400 | неверный номер или текст (пустой, длиннее 20 000 символов) |
| `unsupported_chat` | 400 | отправка в такой чат пока не поддерживается (группы) |
| `invalid_chat_type` | 400 | неизвестный тип чата |
| `chat_type_disabled` | 400 | тип чата выключен администрацией |
| `test_recipients_limit` | 403 | тестовый режим: только 3 закреплённых номера — они в `Recipients` |
| `test_rate_limit` | 429 | тестовый режим: не чаще 1 запроса в 15 с — повторить через `RetryAfter` секунд |
| `test_daily_limit` | 429 | тестовый режим: 100 запросов за сутки исчерпаны — `RetryAfter` до полуночи по Бишкеку |
| `send_failed` | 502 | WhatsApp не принял запрос — можно повторить позже |
| `internal` | 500 | ошибка сервера |
| `invalid_phone` | 0 | неверный номер — запрос не отправлялся |
| `network_error` | 0 | сеть недоступна |
| `timeout` | 0 | нет ответа за `Timeout` |
| `invalid_response` | — | ответ сервера не JSON |
| `http_error` | — | другой ответ с ошибкой без кода |

`RetryAfter` заполняется из поля `retryAfter` ответа или заголовка `Retry-After`. Код `instance_create_limit` (429, не больше 3 новых подключений в сутки) бывает только при создании подключения в кабинете — методы SDK его не возвращают.

### Повторы

SDK сам не повторяет запросы (кроме `test_rate_limit` с опцией `WaitOnTestRateLimit` — см. «Тестовый режим»). Повторять имеет смысл только `send_failed`, `network_error` и `timeout` — с паузой
и ограниченным числом попыток. Остальные ошибки повтор не исправит.

Учтите: при `timeout` и `network_error` сервер мог успеть отправить сообщение — повтор может прислать его дважды.

```go
func sendWithRetry(ctx context.Context, c *notificator.Client, to, text string) (notificator.SendMessageResponse, error) {
	const attempts = 3
	for i := 1; ; i++ {
		res, err := c.SendMessage(ctx, to, text)
		retryable := notificator.IsCode(err, notificator.CodeSendFailed) ||
			notificator.IsCode(err, notificator.CodeNetworkError) || notificator.IsCode(err, notificator.CodeTimeout)
		if err == nil || !retryable || i == attempts {
			return res, err
		}
		select {
		case <-time.After(time.Duration(2*i) * time.Second): // 2 с, 4 с, …
		case <-ctx.Done():
			return res, ctx.Err()
		}
	}
}
```

## Лицензия

MIT

## Другие языки и документация

- Node.js — https://github.com/notificator-org/notificator-node (`npm install notificator-sdk`)
- Python — https://github.com/notificator-org/notificator-python (`pip install notificator-sdk`)
- Go — https://github.com/notificator-org/notificator-go (`go get github.com/notificator-org/notificator-go`)
- Документация API — https://notificator.org/developers/
