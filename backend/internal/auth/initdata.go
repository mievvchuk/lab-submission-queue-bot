// Package auth перевіряє особу користувача Mini App.
package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

const (
	maxInitData  = 8192
	maxFields    = 30
	maxAge       = time.Hour
	maxClockSkew = 30 * time.Second
	maxUserID    = 1 << 52
)

func unauthorized() error {
	return apperr.New(apperr.Unauthorized, "Відкрийте застосунок із меню бота в Telegram. Якщо він уже відкритий — закрийте й відкрийте знову.")
}

// VerifyInitData перевіряє підпис Telegram і повертає id користувача.
// Причину відмови навмисно не уточнюємо й не логуємо: рядок містить персональні дані.
func VerifyInitData(raw, botToken string, now time.Time) (int64, error) {
	if raw == "" || len(raw) > maxInitData || strings.Count(raw, "&") >= maxFields {
		return 0, unauthorized()
	}
	values, err := url.ParseQuery(raw)
	if err != nil {
		return 0, unauthorized()
	}
	var lines []string
	for key, list := range values {
		if len(list) != 1 {
			return 0, unauthorized() // Поле, вказане двічі, можна було б прочитати по-різному.
		}
		if key != "hash" {
			lines = append(lines, key+"="+list[0])
		}
	}
	slices.Sort(lines)
	received, err := hex.DecodeString(values.Get("hash"))
	if err != nil || !hmac.Equal(received, sign([]byte(strings.Join(lines, "\n")), sign([]byte(botToken), []byte("WebAppData")))) {
		return 0, unauthorized()
	}

	stamp, err := strconv.ParseInt(values.Get("auth_date"), 10, 64)
	if err != nil {
		return 0, unauthorized()
	}
	if age := now.Sub(time.Unix(stamp, 0)); age < -maxClockSkew || age > maxAge {
		return 0, unauthorized()
	}
	var user struct {
		ID    int64 `json:"id"`
		IsBot bool  `json:"is_bot"`
	}
	if json.Unmarshal([]byte(values.Get("user")), &user) != nil || user.ID <= 0 || user.ID >= maxUserID || user.IsBot {
		return 0, unauthorized()
	}
	return user.ID, nil
}

func sign(message, key []byte) []byte {
	mac := hmac.New(sha256.New, key)
	mac.Write(message)
	return mac.Sum(nil)
}
