package notificator

// Telegram и общие ограничения отправки: те же случаи, что в SDK для Node.js и Python.

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"testing"
	"time"
)

func TestCheckAccount(t *testing.T) {
	srv, seen := fakeServer(t, reply{200, `{"exists":true}`}, reply{200, `{"exists":false}`})
	c, ctx := newClient(t, srv.URL), context.Background()
	if res, err := c.CheckAccount(ctx, "+996 555 123-456"); err != nil || !res.Exists {
		t.Fatalf("есть: %+v %v", res, err)
	}
	if res, err := c.CheckAccount(ctx, "996555123456@c.us"); err != nil || res.Exists {
		t.Fatalf("нет: %+v %v", res, err)
	}
	for _, bad := range []string{"@aibek_shop", "123456789@tg", "abc"} {
		if _, err := c.CheckAccount(ctx, bad); !IsCode(err, CodeInvalidPhone) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	got := seen()
	if len(got) != 2 {
		t.Fatalf("запросов %d, ожидали 2", len(got))
	}
	for _, r := range got {
		if r.method != "POST" || r.path != "/waInstance1100000001/checkAccount/"+testToken ||
			r.body["phoneNumber"] != float64(996555123456) || len(r.body) != 1 {
			t.Errorf("запрос: %+v", r)
		}
	}
}

func TestSendRecipients(t *testing.T) {
	cases := []struct{ to, chatID string }{
		{"+996 555 123-456", "996555123456@c.us"},
		{"996555123456@c.us", "996555123456@c.us"},
		{"123456789@tg", "123456789@tg"},
		{"@aibek_shop", "@aibek_shop"},
		{"  @Aibek_Shop  ", "@Aibek_Shop"},
	}
	var replies []reply
	for range cases {
		replies = append(replies, reply{200, `{"idMessage":"1234"}`})
	}
	srv, seen := fakeServer(t, replies...)
	c, ctx := newClient(t, srv.URL), context.Background()
	for _, tc := range cases {
		if id, err := ToChatID(tc.to); err != nil || id != tc.chatID {
			t.Errorf("ToChatID(%q) = %q %v", tc.to, id, err)
		}
		if res, err := c.SendMessage(ctx, tc.to, "Привет"); err != nil || res.IDMessage != "1234" {
			t.Fatalf("%q: %+v %v", tc.to, res, err)
		}
	}
	for i, r := range seen() {
		if r.body["chatId"] != cases[i].chatID || r.body["message"] != "Привет" {
			t.Errorf("запрос %d: %v", i, r.body)
		}
	}
}

func TestChannelErrors(t *testing.T) {
	cases := []struct {
		status     int
		code, body string
		retryAfter int
	}{
		{400, CodeNotOnTelegram, `{"code":"not_on_telegram","error":"x"}`, 0},
		{400, CodeChatUnknown, `{"code":"chat_unknown","error":"x"}`, 0},
		{400, CodeMessageTooLong, `{"code":"message_too_long","error":"x"}`, 0},
		{400, CodeUnsupportedChannel, `{"code":"unsupported_channel","error":"x"}`, 0},
		{429, CodeNewRecipientsLimit, `{"code":"new_recipients_limit","error":"x","retryAfter":3600}`, 3600},
		{429, CodeSendingPaused, `{"code":"sending_paused","error":"x","retryAfter":86400}`, 86400},
		{429, CodeTooManyRequests, `{"code":"too_many_requests","error":"x","retryAfter":3}`, 3},
	}
	var replies []reply
	for _, tc := range cases {
		replies = append(replies, reply{tc.status, tc.body})
	}
	srv, seen := fakeServer(t, replies...)
	c, err := New(Config{APIURL: srv.URL, IDInstance: 5, APIToken: testToken, WaitOnTestRateLimit: true})
	if err != nil {
		t.Fatal(err)
	}
	c.sleep = func(context.Context, time.Duration) error {
		t.Error("паузы быть не должно")
		return nil
	}
	for _, tc := range cases {
		_, err := c.SendMessage(context.Background(), "@aibek_shop", "x")
		var e *Error
		if !errors.As(err, &e) || e.Status != tc.status || e.Code != tc.code || e.RetryAfter != tc.retryAfter || e.IsTestModeLimit() {
			t.Errorf("%s: %+v", tc.code, err)
		}
	}
	if n := len(seen()); n != len(cases) {
		t.Errorf("запросов %d, ожидали %d (без повторов)", n, len(cases))
	}
}

func TestRetryAfterHeaderOnly(t *testing.T) {
	srv, _ := hdrServer(t,
		hdrReply{429, `{"code":"new_recipients_limit","error":"x"}`, map[string]string{"Retry-After": "120"}},
		hdrReply{429, `{"code":"sending_paused","error":"x"}`, map[string]string{"Retry-After": "60"}},
	)
	c := newClient(t, srv.URL)
	for _, want := range []struct {
		code    string
		seconds int
	}{{CodeNewRecipientsLimit, 120}, {CodeSendingPaused, 60}} {
		_, err := c.SendMessage(context.Background(), "123456789@tg", "x")
		var e *Error
		if !errors.As(err, &e) || e.Code != want.code || e.RetryAfter != want.seconds {
			t.Errorf("%s: %+v", want.code, err)
		}
	}
}

func TestTelegramWebhook(t *testing.T) {
	body := []byte(`{"typeWebhook":"incomingMessageReceived","instanceData":{"idInstance":5,"wid":"996555000111@c.us","typeInstance":"telegram"},
	"timestamp":1,"idMessage":"77","senderData":{"chatId":"123456789@tg","sender":"123456789@tg","senderName":"Айбек"},
	"messageData":{"typeMessage":"textMessage","textMessageData":{"textMessage":"Привет"}}}`)
	mac := hmac.New(sha256.New, []byte("s"))
	mac.Write(body)
	if !VerifyWebhook(body, "sha256="+hex.EncodeToString(mac.Sum(nil)), "s") {
		t.Fatal("подпись")
	}
	var ev IncomingMessageWebhook
	if err := json.Unmarshal(body, &ev); err != nil {
		t.Fatal(err)
	}
	if id, _ := ToChatID(ev.SenderData.ChatID); ev.InstanceData.TypeInstance != InstanceTelegram || id != "123456789@tg" {
		t.Errorf("%+v", ev)
	}
}
