# История версий

## 1.0.0

Начиная с 1.0.0 несовместимые изменения выходят только со сменой первой цифры версии.

Убрано по сравнению с 0.1.0: функция `ParseRetryAfter` (секунды до повтора уже есть в `Error.RetryAfter`).

Telegram: тот же код работает с подключениями обоих каналов. Прежние вызовы не изменились.

- Новый метод `CheckAccount` — есть ли номер в мессенджере подключения (`exists`), оба канала.
- `SendMessage`: у Telegram получатель — номер, `@username` или `<id>@tg`.
- Типы: `CheckAccountResponse`; константы `InstanceWhatsApp`, `InstanceTelegram` и коды ошибок `CodeNotOnTelegram`,
  `CodeChatUnknown`, `CodeMessageTooLong`, `CodeNewRecipientsLimit`, `CodeUnsupportedChannel`, `CodeSendingPaused`,
  `CodeTooManyRequests`.
- Описаны ошибки `not_on_telegram`, `chat_unknown`, `message_too_long`, `unsupported_channel`,
  `new_recipients_limit`, `sending_paused`, `too_many_requests`; `RetryAfter` заполняется у ограничений.
- Исправлены описания: без оплаты отправка и проверка номера работают в тестовом режиме.

## 0.1.0

Первая версия: WhatsApp.
