package notificator

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

const testToken = "tok3n-s3cr3t-value"

type seenReq struct {
	method, path, contentType string
	body                      map[string]any
}

type reply struct {
	status int
	body   string
}

// fakeServer отвечает по очереди заданными ответами и запоминает запросы.
func fakeServer(t *testing.T, replies ...reply) (*httptest.Server, func() []seenReq) {
	t.Helper()
	var mu sync.Mutex
	var seen []seenReq
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		s := seenReq{method: r.Method, path: r.URL.Path, contentType: r.Header.Get("Content-Type")}
		if len(raw) > 0 {
			_ = json.Unmarshal(raw, &s.body)
		}
		mu.Lock()
		seen = append(seen, s)
		rep := reply{200, "{}"}
		if len(replies) > 0 {
			rep, replies = replies[0], replies[1:]
		}
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rep.status)
		_, _ = io.WriteString(w, rep.body)
	}))
	t.Cleanup(srv.Close)
	return srv, func() []seenReq { mu.Lock(); defer mu.Unlock(); return append([]seenReq(nil), seen...) }
}

func newClient(t *testing.T, apiURL string) *Client {
	t.Helper()
	c, err := New(Config{APIURL: apiURL + "/", IDInstance: 1100000001, APIToken: testToken})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestPathsAndBodies(t *testing.T) {
	srv, seen := fakeServer(t,
		reply{200, `{"stateInstance":"authorized"}`},
		reply{200, `{"type":"alreadyLogged","message":"instance account already authorized"}`},
		reply{200, `{"isLogout":true}`},
		reply{200, `{"existsWhatsapp":true}`},
		reply{200, `{"idMessage":"3EB0"}`},
		reply{200, `{"idMessage":"3EB1"}`},
	)
	c, ctx := newClient(t, srv.URL), context.Background()
	if st, err := c.GetState(ctx); err != nil || st.StateInstance != StateAuthorized {
		t.Fatalf("GetState: %+v %v", st, err)
	}
	if qr, err := c.GetQr(ctx); err != nil || qr.Type != "alreadyLogged" {
		t.Fatalf("GetQr: %+v %v", qr, err)
	}
	if lo, err := c.Logout(ctx); err != nil || !lo.IsLogout {
		t.Fatalf("Logout: %+v %v", lo, err)
	}
	if ex, err := c.CheckWhatsapp(ctx, "+996 555 123-456"); err != nil || !ex.ExistsWhatsapp {
		t.Fatalf("CheckWhatsapp: %+v %v", ex, err)
	}
	if m, err := c.SendMessage(ctx, "+996 (555) 123-456", "Здравствуйте!"); err != nil || m.IDMessage != "3EB0" {
		t.Fatalf("SendMessage: %+v %v", m, err)
	}
	if _, err := c.SendMessage(ctx, "996555123456@c.us", "Ещё"); err != nil {
		t.Fatal(err)
	}
	p := "/waInstance1100000001"
	want := []string{
		"GET " + p + "/getStateInstance/" + testToken,
		"GET " + p + "/qr/" + testToken,
		"GET " + p + "/logout/" + testToken,
		"POST " + p + "/checkWhatsapp/" + testToken,
		"POST " + p + "/sendMessage/" + testToken,
		"POST " + p + "/sendMessage/" + testToken,
	}
	got := seen()
	for i, w := range want {
		if g := got[i].method + " " + got[i].path; g != w {
			t.Errorf("запрос %d: %s, ожидали %s", i, g, w)
		}
	}
	if got[0].body != nil {
		t.Errorf("у GET есть тело: %v", got[0].body)
	}
	if b := got[3].body; fmt.Sprint(b["phoneNumber"]) != "9.96555123456e+11" || got[3].contentType != "application/json" {
		t.Errorf("checkWhatsapp: %v %q", b, got[3].contentType)
	}
	for i, text := range map[int]string{4: "Здравствуйте!", 5: "Ещё"} {
		if b := got[i].body; b["chatId"] != "996555123456@c.us" || b["message"] != text || len(b) != 2 {
			t.Errorf("sendMessage %d: %v", i, b)
		}
	}
}

func TestPhoneNormalization(t *testing.T) {
	for in, want := range map[string]string{
		"+996 555 123-456": "996555123456", "(996) 555-123-456": "996555123456",
		"996555123456": "996555123456", "996555123456@c.us": "996555123456",
	} {
		if got, err := ToDigits(in); err != nil || got != want {
			t.Errorf("ToDigits(%q) = %q %v", in, got, err)
		}
	}
	if id, _ := ToChatID("+7 (914) 764-14-79"); id != "79147641479@c.us" {
		t.Errorf("ToChatID: %q", id)
	}
	if id, _ := ToChatID("120363000000000000@g.us"); id != "120363000000000000@g.us" {
		t.Errorf("готовый адрес изменён: %q", id)
	}
	for _, bad := range []string{"", "1234567", "1234567890123456", "+996 555 12x 456", "996.555.123.456"} {
		if _, err := ToDigits(bad); !IsCode(err, CodeInvalidPhone) {
			t.Errorf("ToDigits(%q): %v", bad, err)
		}
	}
	srv, seen := fakeServer(t)
	c, ctx := newClient(t, srv.URL), context.Background()
	if _, err := c.SendMessage(ctx, "12-34", "текст"); !IsCode(err, CodeInvalidPhone) {
		t.Errorf("SendMessage неверный номер: %v", err)
	}
	if _, err := c.CheckWhatsapp(ctx, "abc"); !IsCode(err, CodeInvalidPhone) {
		t.Errorf("CheckWhatsapp неверный номер: %v", err)
	}
	if _, err := c.SendMessage(ctx, "996555123456", "   "); !IsCode(err, CodeInvalidRequest) {
		t.Errorf("пустой текст: %v", err)
	}
	if n := len(seen()); n != 0 {
		t.Errorf("запросов %d, ожидали 0", n)
	}
}

func TestErrorsWithoutToken(t *testing.T) {
	srv, _ := fakeServer(t,
		reply{403, `{"code":"account_blocked","error":"account is blocked, contact support"}`},
		reply{409, `{"code":"not_authorized","error":"phone number is not linked ` + testToken + `"}`},
		reply{502, `<html>bad gateway</html>`},
		reply{200, `not json`},
	)
	c, ctx := newClient(t, srv.URL), context.Background()
	_, err1 := c.SendMessage(ctx, "996555123456", "x")
	_, err2 := c.GetState(ctx)
	_, err3 := c.GetState(ctx)
	_, err4 := c.GetState(ctx)
	check := func(err error, status int, code string) {
		t.Helper()
		var e *Error
		if !errors.As(err, &e) || e.Status != status || e.Code != code {
			t.Errorf("ошибка %v, ожидали %d %s", err, status, code)
		}
	}
	check(err1, 403, CodeAccountBlocked)
	check(err2, 409, CodeNotAuthorized)
	check(err3, 502, CodeHTTPError)
	check(err4, 200, CodeInvalidResponse)
	if e := err1.(*Error); e.Message != "account is blocked, contact support" || e.IsTestModeLimit() {
		t.Errorf("message %q", e.Message)
	}
	for _, err := range []error{err1, err2, err3, err4} {
		if s := fmt.Sprintf("%v %+v %#v", err, err, err); strings.Contains(s, testToken) {
			t.Errorf("токен в ошибке: %s", s)
		}
	}
	if s := fmt.Sprintf("%v %+v %#v %s", c, c, c, c); strings.Contains(s, testToken) {
		t.Errorf("токен в выводе клиента: %s", s)
	}
	if s := fmt.Sprintf("%v %+v %#v", *c, *c, *c); strings.Contains(s, testToken) {
		t.Errorf("токен в выводе структуры: %s", s)
	}
	srv.Close()
	_, err := c.GetState(ctx)
	check(err, 0, CodeNetworkError)
	if strings.Contains(err.Error(), testToken) {
		t.Errorf("токен в сетевой ошибке: %v", err)
	}
}

func TestTimeout(t *testing.T) {
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-block }))
	defer srv.Close()
	defer close(block)
	c, err := New(Config{APIURL: srv.URL, IDInstance: 1, APIToken: testToken, Timeout: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.GetState(context.Background()); !IsCode(err, CodeTimeout) || strings.Contains(err.Error(), testToken) {
		t.Errorf("таймаут: %v", err)
	}
}

func TestConfig(t *testing.T) {
	if _, err := New(Config{IDInstance: 0, APIToken: testToken}); !IsCode(err, CodeInvalidConfig) {
		t.Errorf("IDInstance 0: %v", err)
	}
	if _, err := New(Config{IDInstance: 1}); !IsCode(err, CodeInvalidConfig) {
		t.Errorf("без токена: %v", err)
	}
	if c, _ := New(Config{IDInstance: 1, APIToken: testToken}); c.apiURL != DefaultAPIURL {
		t.Errorf("адрес по умолчанию: %s", c.apiURL)
	}
}

func TestVerifyWebhook(t *testing.T) {
	secret := "whsec"
	body := []byte(`{"typeWebhook":"stateInstanceChanged","stateInstance":"authorized"}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	for _, c := range []struct {
		name        string
		body        []byte
		sig, secret string
		want        bool
	}{
		{"верная", body, sig, secret, true},
		{"верная, hex заглавными", body, "sha256=" + strings.ToUpper(sig[7:]), secret, true},
		{"тело изменено", append(append([]byte(nil), body...), ' '), sig, secret, false},
		{"чужой секрет", body, sig, "other", false},
		{"неверная", body, "sha256=" + strings.Repeat("0", 64), secret, false},
		{"без префикса", body, sig[7:], secret, false},
		{"пустая", body, "", secret, false},
		{"пустой секрет", body, sig, "", false},
	} {
		if got := VerifyWebhook(c.body, c.sig, c.secret); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
}

func TestWebhookTypes(t *testing.T) {
	raw := `{"typeWebhook":"incomingMessageReceived","instanceData":{"idInstance":1100000001,"wid":"996555000111@c.us","typeInstance":"whatsapp"},
	"timestamp":1760889600,"idMessage":"3EB0","senderData":{"chatId":"996555123456@c.us","sender":"996555123456@c.us","senderName":"Айбек"},
	"messageData":{"typeMessage":"textMessage","textMessageData":{"textMessage":"Здравствуйте!"}}}`
	var head Webhook
	var msg IncomingMessageWebhook
	if json.Unmarshal([]byte(raw), &head) != nil || json.Unmarshal([]byte(raw), &msg) != nil {
		t.Fatal("разбор")
	}
	if head.TypeWebhook != TypeIncomingMessage || msg.InstanceData.IDInstance != 1100000001 ||
		msg.SenderData.SenderName != "Айбек" || msg.MessageData.Text() != "Здравствуйте!" {
		t.Errorf("%+v", msg)
	}
}

// hdrServer — ответы с заголовками; считает запросы.
type hdrReply struct {
	status  int
	body    string
	headers map[string]string
}

func hdrServer(t *testing.T, replies ...hdrReply) (*httptest.Server, *int) {
	t.Helper()
	var mu sync.Mutex
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		n++
		rep := hdrReply{200, "{}", nil}
		if len(replies) > 0 {
			rep, replies = replies[0], replies[1:]
		}
		mu.Unlock()
		for k, v := range rep.headers {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(rep.status)
		_, _ = io.WriteString(w, rep.body)
	}))
	t.Cleanup(srv.Close)
	return srv, &n
}

func TestTestModeErrors(t *testing.T) {
	srv, _ := hdrServer(t,
		hdrReply{403, `{"code":"test_recipients_limit","error":"only 3","recipients":["996555000001","996555000002","996555000003"]}`, nil},
		hdrReply{429, `{"code":"test_rate_limit","error":"15 s","retryAfter":11}`, map[string]string{"Retry-After": "11"}},
		hdrReply{429, `{"code":"test_daily_limit","error":"100 per day"}`, map[string]string{"Retry-After": "3600"}},
		hdrReply{429, `{"code":"instance_create_limit","error":"3 per day","retryAfter":86000}`, nil},
		hdrReply{409, `{"code":"not_authorized","error":"not linked"}`, nil},
	)
	c, ctx := newClient(t, srv.URL), context.Background()
	var errs []*Error
	for _, call := range []func() error{
		func() error { _, err := c.SendMessage(ctx, "996555000004", "x"); return err },
		func() error { _, err := c.SendMessage(ctx, "996555000001", "x"); return err },
		func() error { _, err := c.CheckWhatsapp(ctx, "996555000001"); return err },
		func() error { _, err := c.GetState(ctx); return err },
		func() error { _, err := c.GetState(ctx); return err },
	} {
		var e *Error
		if !errors.As(call(), &e) {
			t.Fatal("ожидали *Error")
		}
		errs = append(errs, e)
	}
	if e := errs[0]; e.Status != 403 || e.Code != CodeTestRecipientsLimit || !e.IsTestModeLimit() || e.RetryAfter != 0 ||
		strings.Join(e.Recipients, ",") != "996555000001,996555000002,996555000003" {
		t.Errorf("recipients: %+v", e)
	}
	if e := errs[1]; e.Status != 429 || e.Code != CodeTestRateLimit || e.RetryAfter != 11 || !e.IsTestModeLimit() {
		t.Errorf("rate: %+v", e)
	}
	if e := errs[2]; e.Code != CodeTestDailyLimit || e.RetryAfter != 3600 { // только из заголовка
		t.Errorf("daily: %+v", e)
	}
	if e := errs[3]; e.Code != CodeInstanceCreateLimit || e.RetryAfter != 86000 || e.IsTestModeLimit() {
		t.Errorf("create: %+v", e)
	}
	if e := errs[4]; e.Code != CodeNotAuthorized || e.RetryAfter != 0 || e.Recipients != nil || e.IsTestModeLimit() {
		t.Errorf("not_authorized: %+v", e)
	}
	f := 2.2
	now := time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC)
	for _, c := range []struct {
		body   *float64
		header string
		want   int
	}{
		{nil, "7", 7},
		{&f, "7", 3}, // тело важнее, округление вверх
		{nil, "Thu, 03 Dec 2026 10:00:30 GMT", 30},
		{nil, "завтра", 0},
		{nil, "", 0},
	} {
		if got := ParseRetryAfter(c.body, c.header, now); got != c.want {
			t.Errorf("ParseRetryAfter(%v, %q) = %d, ожидали %d", c.body, c.header, got, c.want)
		}
	}
}

func TestWaitOnTestRateLimit(t *testing.T) {
	rate := hdrReply{429, `{"code":"test_rate_limit","error":"wait","retryAfter":9}`, map[string]string{"Retry-After": "9"}}
	var slept []time.Duration
	client := func(url string, wait bool) *Client {
		c, err := New(Config{APIURL: url, IDInstance: 1, APIToken: testToken, WaitOnTestRateLimit: wait})
		if err != nil {
			t.Fatal(err)
		}
		c.sleep = func(_ context.Context, d time.Duration) error { slept = append(slept, d); return nil }
		return c
	}
	ctx := context.Background()

	// Выключено (по умолчанию): ошибка сразу, один запрос.
	srv, n := hdrServer(t, rate, hdrReply{200, `{"idMessage":"A"}`, nil})
	if _, err := client(srv.URL, false).SendMessage(ctx, "996555000001", "x"); !IsCode(err, CodeTestRateLimit) || *n != 1 || len(slept) != 0 {
		t.Fatalf("выключено: %v, запросов %d, пауз %v", err, *n, slept)
	}
	// Включено: пауза 9 с, повтор — успех.
	srv, n = hdrServer(t, rate, hdrReply{200, `{"idMessage":"B"}`, nil})
	if res, err := client(srv.URL, true).SendMessage(ctx, "996555000001", "x"); err != nil || res.IDMessage != "B" ||
		*n != 2 || len(slept) != 1 || slept[0] != 9*time.Second {
		t.Fatalf("включено: %+v %v, запросов %d, пауз %v", res, err, *n, slept)
	}
	// Повтор тоже упёрся в интервал — второй раз не ждём.
	slept = nil
	srv, n = hdrServer(t, rate, rate, hdrReply{200, `{"idMessage":"C"}`, nil})
	if _, err := client(srv.URL, true).CheckWhatsapp(ctx, "996555000001"); !IsCode(err, CodeTestRateLimit) || *n != 2 || len(slept) != 1 {
		t.Fatalf("повтор упёрся: %v, запросов %d, пауз %v", err, *n, slept)
	}
	// Суточный предел и чужие номера не повторяются даже с опцией.
	slept = nil
	srv, n = hdrServer(t,
		hdrReply{429, `{"code":"test_daily_limit","error":"day","retryAfter":5}`, nil},
		hdrReply{403, `{"code":"test_recipients_limit","error":"3","recipients":[]}`, nil},
		hdrReply{200, `{"idMessage":"D"}`, nil},
	)
	c := client(srv.URL, true)
	if _, err := c.SendMessage(ctx, "996555000001", "x"); !IsCode(err, CodeTestDailyLimit) {
		t.Fatalf("daily: %v", err)
	}
	if _, err := c.SendMessage(ctx, "996555000009", "x"); !IsCode(err, CodeTestRecipientsLimit) {
		t.Fatalf("recipients: %v", err)
	}
	if *n != 2 || len(slept) != 0 {
		t.Fatalf("повторы: запросов %d, пауз %v", *n, slept)
	}
	// Отмена контекста во время паузы — ошибка, без повтора.
	srv, n = hdrServer(t, rate, hdrReply{200, `{"idMessage":"E"}`, nil})
	c, _ = New(Config{APIURL: srv.URL, IDInstance: 1, APIToken: testToken, WaitOnTestRateLimit: true})
	cctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, err := c.SendMessage(cctx, "996555000001", "x"); err == nil || *n != 1 {
		t.Fatalf("отмена во время паузы: %v, запросов %d", err, *n)
	}
}
