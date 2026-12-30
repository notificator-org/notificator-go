package notificator

import "strings"

// ToDigits — номер в формате сервера, только цифры (8–15). Принимает «+996 555 123-456», «(996) 555-123-456»,
// «996555123456» или chatId «996555123456@c.us». Иначе — *Error с кодом invalid_phone (до запроса).
func ToDigits(phone string) (string, error) {
	s := strings.TrimSuffix(strings.TrimSpace(phone), "@c.us")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' || r == ' ' || r == '-' || r == '(' || r == ')' || r == '\t':
		default:
			return "", invalidPhone()
		}
	}
	if n := b.Len(); n < 8 || n > 15 {
		return "", invalidPhone()
	}
	return b.String(), nil
}

// ToChatID — chatId личного чата «996555123456@c.us». Другой адрес с «@» («<id>@tg», «@username») передаётся серверу как есть.
func ToChatID(to string) (string, error) {
	s := strings.TrimSpace(to)
	if strings.Contains(s, "@") && !strings.HasSuffix(s, "@c.us") {
		return s, nil
	}
	digits, err := ToDigits(s)
	if err != nil {
		return "", err
	}
	return digits + "@c.us", nil
}

func invalidPhone() error {
	return &Error{Code: CodeInvalidPhone, Message: "phone number must be 8–15 digits"}
}
