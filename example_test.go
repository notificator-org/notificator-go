package notificator_test

// Примеры для pkg.go.dev. Без строки «Output:» они компилируются при go test, но не выполняются.

import (
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"os"

	notificator "github.com/notificator-org/notificator-go"
)

// Отправка в WhatsApp: ID и токен — от подключения WhatsApp.
func Example() {
	client, err := notificator.New(notificator.Config{IDInstance: 1100000001, APIToken: os.Getenv("NOTIFICATOR_API_TOKEN")})
	if err != nil {
		log.Fatal(err)
	}
	res, err := client.SendMessage(context.Background(), "+996 555 123-456", "Здравствуйте!")
	if err != nil {
		log.Fatal(err)
	}
	log.Println(res.IDMessage)
}

// Telegram: тот же метод, ID и токен — от подключения Telegram. По нику — только после оплаты.
func ExampleClient_SendMessage_telegram() {
	client, err := notificator.New(notificator.Config{IDInstance: 1100000002, APIToken: os.Getenv("NOTIFICATOR_API_TOKEN")})
	if err != nil {
		log.Fatal(err)
	}
	if _, err := client.SendMessage(context.Background(), "@aibek_shop", "Здравствуйте!"); err != nil {
		if notificator.IsCode(err, notificator.CodeNotOnTelegram) {
			log.Println("такого получателя нет")
			return
		}
		log.Fatal(err)
	}
}

func ExampleClient_CheckAccount() {
	client, err := notificator.New(notificator.Config{IDInstance: 1100000001, APIToken: os.Getenv("NOTIFICATOR_API_TOKEN")})
	if err != nil {
		log.Fatal(err)
	}
	res, err := client.CheckAccount(context.Background(), "+996 555 123-456")
	if err != nil {
		log.Fatal(err)
	}
	log.Println(res.Exists)
}

// Приём вебхука: сначала подпись по сырому телу, потом разбор.
func ExampleVerifyWebhook() {
	http.HandleFunc("/notificator/webhook", func(w http.ResponseWriter, r *http.Request) {
		raw, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil || !notificator.VerifyWebhook(raw, r.Header.Get(notificator.SignatureHeader), os.Getenv("NOTIFICATOR_WEBHOOK_SECRET")) {
			http.Error(w, "bad signature", http.StatusUnauthorized)
			return
		}
		var ev notificator.IncomingMessageWebhook
		if json.Unmarshal(raw, &ev) == nil && ev.TypeWebhook == notificator.TypeIncomingMessage {
			log.Println(ev.SenderData.ChatID, ev.MessageData.Text())
		}
		w.WriteHeader(http.StatusOK)
	})
}
