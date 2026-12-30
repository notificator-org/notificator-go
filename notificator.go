// Package notificator — официальный SDK Notificator для Go: отправка сообщений WhatsApp и Telegram
// по HTTP API и проверка подписи вебхуков.
//
// Send WhatsApp and Telegram messages over the Notificator HTTP API and verify webhook signatures.
//
// Один [Client] — одно подключение из кабинета; мессенджер задан подключением. Клиент создаётся через [New],
// сообщение отправляется методом [Client.SendMessage], вебхук проверяется функцией [VerifyWebhook].
// Notificator использует Telegram API и не связан с Telegram.
//
// Документация: https://notificator.org/developers/
//
// Только стандартная библиотека, Go 1.21+.
package notificator

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	// DefaultAPIURL — адрес API по умолчанию.
	DefaultAPIURL = "https://server.notificator.org"
	// DefaultTimeout — таймаут запроса по умолчанию.
	DefaultTimeout = 30 * time.Second
	// MaxMessageLen — предел длины текста сообщения, символов.
	MaxMessageLen = 20000
)

// Config — настройки клиента.
type Config struct {
	APIURL     string        // по умолчанию DefaultAPIURL
	IDInstance int64         // ID подключения (idInstance) из кабинета
	APIToken   string        // API-токен подключения из кабинета
	Timeout    time.Duration // по умолчанию DefaultTimeout
	// HTTPClient — свой HTTP-клиент (прокси, трассировка). Его Timeout не используется — действует Timeout выше.
	HTTPClient *http.Client
	// WaitOnTestRateLimit — тестовый режим: при test_rate_limit подождать RetryAfter секунд и повторить запрос
	// один раз. По умолчанию выключено. test_daily_limit и test_recipients_limit не повторяются никогда.
	WaitOnTestRateLimit bool
}

// maxWait — дольше этого при WaitOnTestRateLimit не ждём (интервал тестового режима — 15 с).
const maxWait = 60 * time.Second

// Client — клиент публичного API одного подключения. Безопасен для одновременного использования.
// Токен не попадает в текст ошибок и в вывод fmt (%v, %+v, %#v).
type Client struct {
	apiURL     string
	idInstance int64
	token      secret
	timeout    time.Duration
	http       *http.Client
	waitRate   bool
	sleep      func(ctx context.Context, d time.Duration) error // пауза перед повтором; подменяется в тестах
}

// secret — значение, которое fmt не печатает.
type secret string

func (secret) String() string   { return "***" }
func (secret) GoString() string { return `"***"` }

// Error — единственный тип ошибки SDK.
//   - Status — HTTP-статус ответа (0 — ответа не было: неверный номер, сеть, таймаут);
//   - Code — код ошибки сервера (not_authorized, test_rate_limit, …) или SDK
//     (invalid_phone, invalid_config, network_error, timeout, invalid_response, http_error);
//   - Message — описание;
//   - RetryAfter — через сколько секунд повторить (test_rate_limit, test_daily_limit, instance_create_limit,
//     too_many_requests, new_recipients_limit, sending_paused); 0 — не указано;
//   - Recipients — закреплённые номера тестового режима (test_recipients_limit).
type Error struct {
	Status     int
	Code       string
	Message    string
	RetryAfter int
	Recipients []string
}

// IsTestModeLimit — ограничение тестового режима: подключение не оплачено (после оплаты таких ошибок нет).
func (e *Error) IsTestModeLimit() bool {
	return e.Code == CodeTestRecipientsLimit || e.Code == CodeTestRateLimit || e.Code == CodeTestDailyLimit
}

func (e *Error) Error() string {
	return fmt.Sprintf("notificator: %s (%d): %s", e.Code, e.Status, e.Message)
}

// Коды ошибок сервера и SDK.
const (
	CodeUnauthorized     = "unauthorized"
	CodeAccountBlocked   = "account_blocked"
	CodeInvalidRequest   = "invalid_request"
	CodeNotOnWhatsApp    = "not_on_whatsapp"
	CodeUnsupportedChat  = "unsupported_chat"
	CodeInvalidChatType  = "invalid_chat_type"
	CodeChatTypeDisabled = "chat_type_disabled"
	CodeNotAuthorized    = "not_authorized"
	CodeSendFailed       = "send_failed"
	CodeInternal         = "internal"

	// Telegram.
	CodeNotOnTelegram      = "not_on_telegram"      // получателя нет в Telegram или он скрыл номер
	CodeChatUnknown        = "chat_unknown"         // <id>@tg неизвестен подключению
	CodeMessageTooLong     = "message_too_long"     // длиннее предела Telegram
	CodeNewRecipientsLimit = "new_recipients_limit" // 429, RetryAfter — до полуночи по Бишкеку
	CodeUnsupportedChannel = "unsupported_channel"  // метод не для мессенджера этого подключения

	// Ограничения отправки, оба канала.
	CodeSendingPaused   = "sending_paused"    // 429, RetryAfter
	CodeTooManyRequests = "too_many_requests" // 429, RetryAfter

	// Тестовый режим (подключение не оплачено).
	CodeTestRecipientsLimit = "test_recipients_limit" // 403, номера — в Recipients
	CodeTestRateLimit       = "test_rate_limit"       // 429, RetryAfter
	CodeTestDailyLimit      = "test_daily_limit"      // 429, RetryAfter — до полуночи по Бишкеку
	// CodeInstanceCreateLimit — создание подключения в кабинете (3 за сутки); в методах SDK не встречается.
	CodeInstanceCreateLimit = "instance_create_limit"

	CodeInvalidPhone    = "invalid_phone"
	CodeInvalidConfig   = "invalid_config"
	CodeNetworkError    = "network_error"
	CodeTimeout         = "timeout"
	CodeInvalidResponse = "invalid_response"
	CodeHTTPError       = "http_error"
)

// IsCode — err это *Error с кодом code.
func IsCode(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}

var badToken = regexp.MustCompile(`[/?#\s]`)

// New — клиент; неверные настройки — *Error с кодом invalid_config.
func New(cfg Config) (*Client, error) {
	if cfg.IDInstance <= 0 {
		return nil, &Error{Code: CodeInvalidConfig, Message: "IDInstance must be a positive number"}
	}
	token := strings.TrimSpace(cfg.APIToken)
	if token == "" || badToken.MatchString(token) {
		return nil, &Error{Code: CodeInvalidConfig, Message: "APIToken is empty or malformed"}
	}
	apiURL := strings.TrimRight(strings.TrimSpace(cfg.APIURL), "/")
	if apiURL == "" {
		apiURL = DefaultAPIURL
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	hc := cfg.HTTPClient
	if hc == nil {
		hc = &http.Client{}
	}
	// Редиректы не выполняем: повтор запроса на другой адрес унёс бы токен.
	noRedirect := *hc
	noRedirect.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	noRedirect.Timeout = 0
	return &Client{apiURL: apiURL, idInstance: cfg.IDInstance, token: secret(token), timeout: timeout, http: &noRedirect,
		waitRate: cfg.WaitOnTestRateLimit, sleep: sleepCtx}, nil
}

// String — без токена.
func (c Client) String() string {
	return fmt.Sprintf("notificator.Client{APIURL: %q, IDInstance: %d, APIToken: ***}", c.apiURL, c.idInstance)
}

// GoString — без токена (%#v).
func (c Client) GoString() string { return c.String() }

// StateInstance — notAuthorized (номер не привязан) · starting (привязан, идёт соединение) · authorized (готов отправлять).
type StateInstance string

const (
	StateNotAuthorized StateInstance = "notAuthorized"
	StateStarting      StateInstance = "starting"
	StateAuthorized    StateInstance = "authorized"
)

// StateResponse — ответ GetState.
type StateResponse struct {
	StateInstance StateInstance `json:"stateInstance"`
}

// QrResponse — ответ GetQr: Type qrCode (Message — base64 PNG без префикса), alreadyLogged или error.
type QrResponse struct {
	Type    string `json:"type"`
	Message string `json:"message"`
}

// LogoutResponse — ответ Logout.
type LogoutResponse struct {
	IsLogout bool `json:"isLogout"`
}

// CheckWhatsappResponse — ответ CheckWhatsapp.
type CheckWhatsappResponse struct {
	ExistsWhatsapp bool `json:"existsWhatsapp"`
}

// CheckAccountResponse — ответ CheckAccount.
type CheckAccountResponse struct {
	Exists bool `json:"exists"`
}

// SendMessageResponse — ответ SendMessage. У Telegram IDMessage уникален только внутри подключения:
// храните вместе с ID подключения.
type SendMessageResponse struct {
	IDMessage string `json:"idMessage"`
}

// GetState — состояние номера. Работает без оплаты.
func (c *Client) GetState(ctx context.Context) (StateResponse, error) {
	var out StateResponse
	return out, c.do(ctx, http.MethodGet, "getStateInstance", nil, &out)
}

// GetQr — QR для привязки номера. Код обновляется примерно каждые 20 секунд. Работает без оплаты.
func (c *Client) GetQr(ctx context.Context) (QrResponse, error) {
	var out QrResponse
	return out, c.do(ctx, http.MethodGet, "qr", nil, &out)
}

// Logout — отвязать номер от подключения. Работает без оплаты.
func (c *Client) Logout(ctx context.Context) (LogoutResponse, error) {
	var out LogoutResponse
	return out, c.do(ctx, http.MethodGet, "logout", nil, &out)
}

// CheckWhatsapp — есть ли номер в WhatsApp. Номер — в любом виде или chatId «…@c.us».
// Только WhatsApp (у Telegram — unsupported_channel). Без оплаты — тестовый режим.
func (c *Client) CheckWhatsapp(ctx context.Context, phone string) (CheckWhatsappResponse, error) {
	var out CheckWhatsappResponse
	digits, err := ToDigits(phone)
	if err != nil {
		return out, err
	}
	n, _ := strconv.ParseInt(digits, 10, 64) // 15 цифр помещаются в int64
	return out, c.do(ctx, http.MethodPost, "checkWhatsapp", map[string]int64{"phoneNumber": n}, &out)
}

// CheckAccount — есть ли номер в мессенджере подключения (WhatsApp или Telegram). Только номер, не @ник.
// Без оплаты — тестовый режим.
func (c *Client) CheckAccount(ctx context.Context, phone string) (CheckAccountResponse, error) {
	var out CheckAccountResponse
	digits, err := ToDigits(phone)
	if err != nil {
		return out, err
	}
	n, _ := strconv.ParseInt(digits, 10, 64) // 15 цифр помещаются в int64
	return out, c.do(ctx, http.MethodPost, "checkAccount", map[string]int64{"phoneNumber": n}, &out)
}

// SendMessage — отправить текст. Получатель — номер в любом виде или chatId «…@c.us»; у Telegram ещё
// «@username» и «<id>@tg» из входящего вебхука. Текст — 1–20 000 символов (предел Telegram меньше —
// ошибка message_too_long). Без оплаты — тестовый режим.
func (c *Client) SendMessage(ctx context.Context, to, text string) (SendMessageResponse, error) {
	var out SendMessageResponse
	if strings.TrimSpace(text) == "" || utf8.RuneCountInString(text) > MaxMessageLen {
		return out, &Error{Code: CodeInvalidRequest, Message: "text must be 1–20000 characters"}
	}
	chatID, err := ToChatID(to)
	if err != nil {
		return out, err
	}
	return out, c.do(ctx, http.MethodPost, "sendMessage", map[string]string{"chatId": chatID, "message": text}, &out)
}

func (c *Client) do(ctx context.Context, method, name string, body, out any) error {
	if ctx == nil {
		ctx = context.Background()
	}
	err := c.once(ctx, method, name, body, out)
	// Только test_rate_limit и только если вызывающий попросил: один повтор после паузы.
	var e *Error
	if c.waitRate && errors.As(err, &e) && e.Code == CodeTestRateLimit {
		wait := time.Duration(max(e.RetryAfter, 1)) * time.Second
		if wait > maxWait {
			return err
		}
		if serr := c.sleep(ctx, wait); serr != nil {
			return &Error{Code: CodeNetworkError, Message: name + ": request canceled"}
		}
		return c.once(ctx, method, name, body, out)
	}
	return err
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (c *Client) once(ctx context.Context, method, name string, body, out any) error {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	u := fmt.Sprintf("%s/waInstance%d/%s/%s", c.apiURL, c.idInstance, name, url.PathEscape(string(c.token)))
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return &Error{Code: CodeInvalidRequest, Message: err.Error()}
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, reader)
	if err != nil {
		return &Error{Code: CodeInvalidConfig, Message: name + ": invalid APIURL"}
	}
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		// *url.Error содержит адрес запроса — с токеном. Наружу — только причина, без адреса.
		var ue *url.Error
		cause := err
		if errors.As(err, &ue) {
			cause = ue.Err
		}
		var ne net.Error
		if errors.Is(err, context.DeadlineExceeded) || (errors.As(cause, &ne) && ne.Timeout()) {
			return &Error{Code: CodeTimeout, Message: fmt.Sprintf("%s: no response within %v", name, c.timeout)}
		}
		if errors.Is(err, context.Canceled) {
			return &Error{Code: CodeNetworkError, Message: name + ": request canceled"}
		}
		return &Error{Code: CodeNetworkError, Message: name + ": " + c.redact(cause.Error())}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 10<<20))
	if err != nil {
		return &Error{Status: resp.StatusCode, Code: CodeNetworkError, Message: name + ": read response: " + c.redact(err.Error())}
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		var e struct {
			Code       string   `json:"code"`
			Error      string   `json:"error"`
			Message    string   `json:"message"`
			RetryAfter *float64 `json:"retryAfter"`
			Recipients []string `json:"recipients"`
		}
		_ = json.Unmarshal(raw, &e)
		code, msg := e.Code, e.Error
		if code == "" {
			code = CodeHTTPError
		}
		if msg == "" {
			msg = e.Message
		}
		if msg == "" {
			msg = "HTTP " + strconv.Itoa(resp.StatusCode)
		}
		return &Error{Status: resp.StatusCode, Code: code, Message: c.redact(msg),
			RetryAfter: parseRetryAfter(e.RetryAfter, resp.Header.Get("Retry-After"), time.Now()), Recipients: e.Recipients}
	}
	if len(bytes.TrimSpace(raw)) == 0 || bytes.TrimSpace(raw)[0] != '{' || json.Unmarshal(raw, out) != nil {
		return &Error{Status: resp.StatusCode, Code: CodeInvalidResponse, Message: name + ": response is not a JSON object"}
	}
	return nil
}

func (c *Client) redact(s string) string {
	t := string(c.token)
	return strings.ReplaceAll(strings.ReplaceAll(s, t, "***"), url.PathEscape(t), "***")
}

// parseRetryAfter — секунды до повтора: поле retryAfter тела (fromBody), иначе заголовок Retry-After (секунды или
// HTTP-дата). Нет — 0.
func parseRetryAfter(fromBody *float64, header string, now time.Time) int {
	if fromBody != nil && *fromBody >= 0 {
		return int(math.Ceil(*fromBody))
	}
	h := strings.TrimSpace(header)
	if h == "" {
		return 0
	}
	if n, err := strconv.Atoi(h); err == nil && n >= 0 {
		return n
	}
	at, err := http.ParseTime(h)
	if err != nil {
		return 0
	}
	if d := at.Sub(now); d > 0 {
		return int(math.Ceil(d.Seconds()))
	}
	return 0
}
