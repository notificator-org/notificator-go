package notificator

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	// SignatureHeader — заголовок с подписью вебхука: «sha256=<hex HMAC-SHA256 тела>».
	SignatureHeader = "X-Notificator-Signature"
	// EventHeader — заголовок с событием: incomingMessage · messageStatus · stateChanged · test.
	EventHeader = "X-Notificator-Event"
)

// VerifyWebhook — подпись вебхука верна. rawBody — тело запроса как пришло (до json.Unmarshal);
// signatureHeader — значение X-Notificator-Signature; secret — webhookSecret из кабинета.
// Сравнение за постоянное время. Пустая или неверная подпись — false.
func VerifyWebhook(rawBody []byte, signatureHeader, secret string) bool {
	h := strings.TrimSpace(signatureHeader)
	if secret == "" || len(h) < len("sha256=") || !strings.EqualFold(h[:len("sha256=")], "sha256=") {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(rawBody)
	want := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(strings.ToLower(h[len("sha256="):])), []byte(want))
}

// Webhook — общие поля всех событий; по TypeWebhook — разбирать тело в нужную структуру:
// incomingMessageReceived → IncomingMessageWebhook, outgoingMessageStatus → OutgoingMessageStatusWebhook,
// stateInstanceChanged → StateInstanceChangedWebhook, test — только общие поля.
type Webhook struct {
	TypeWebhook  string       `json:"typeWebhook"`
	InstanceData InstanceData `json:"instanceData"`
	Timestamp    int64        `json:"timestamp"` // Unix-время, секунды
}

// Типы событий (поле typeWebhook).
const (
	TypeIncomingMessage = "incomingMessageReceived"
	TypeOutgoingStatus  = "outgoingMessageStatus"
	TypeStateChanged    = "stateInstanceChanged"
	TypeTest            = "test"
)

// Значения InstanceData.TypeInstance.
const (
	InstanceWhatsApp = "whatsapp"
	InstanceTelegram = "telegram"
)

// InstanceData — подключение, от которого событие.
type InstanceData struct {
	IDInstance   int64  `json:"idInstance"`
	Wid          string `json:"wid"`          // номер подключения: «996555000111@c.us»
	TypeInstance string `json:"typeInstance"` // InstanceWhatsApp или InstanceTelegram
}

// IncomingMessageWebhook — входящее сообщение.
type IncomingMessageWebhook struct {
	Webhook
	IDMessage   string      `json:"idMessage"`
	SenderData  SenderData  `json:"senderData"`
	MessageData MessageData `json:"messageData"`
}

// SenderData — кто прислал.
type SenderData struct {
	ChatID     string `json:"chatId"`
	Sender     string `json:"sender"`
	SenderName string `json:"senderName"`
}

// MessageData — содержимое: TypeMessage textMessage (TextMessageData), extendedTextMessage (ExtendedTextMessageData);
// у медиа (imageMessage, videoMessage, documentMessage, …) — только тип и Caption.
type MessageData struct {
	TypeMessage             string                   `json:"typeMessage"`
	TextMessageData         *TextMessageData         `json:"textMessageData,omitempty"`
	ExtendedTextMessageData *ExtendedTextMessageData `json:"extendedTextMessageData,omitempty"`
	Caption                 string                   `json:"caption,omitempty"`
}

// Text — текст сообщения (обычного или расширенного), иначе подпись медиа.
func (m MessageData) Text() string {
	switch {
	case m.TextMessageData != nil:
		return m.TextMessageData.TextMessage
	case m.ExtendedTextMessageData != nil:
		return m.ExtendedTextMessageData.Text
	}
	return m.Caption
}

// TextMessageData — обычный текст.
type TextMessageData struct {
	TextMessage string `json:"textMessage"`
}

// ExtendedTextMessageData — текст со ссылкой или цитатой.
type ExtendedTextMessageData struct {
	Text string `json:"text"`
}

// OutgoingMessageStatusWebhook — статус отправленного сообщения: delivered или read
// (у Telegram — только read).
type OutgoingMessageStatusWebhook struct {
	Webhook
	IDMessage string `json:"idMessage"`
	ChatID    string `json:"chatId"`
	Status    string `json:"status"`
}

// StateInstanceChangedWebhook — сменилось состояние номера.
type StateInstanceChangedWebhook struct {
	Webhook
	StateInstance StateInstance `json:"stateInstance"`
}
