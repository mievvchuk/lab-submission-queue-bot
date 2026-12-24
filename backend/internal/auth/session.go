package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const SessionLifetime = 7 * 24 * time.Hour

// Service створює та перевіряє сесії. У базі зберігається лише хеш ключа сесії.
type Service struct {
	base     *database.DB
	botToken string
	now      func() time.Time
}

func NewService(base *database.DB, botToken string) *Service {
	return &Service{base: base, botToken: botToken, now: time.Now}
}

type Session struct {
	Token string // Для HttpOnly cookie; JavaScript його не бачить.
	CSRF  string // Для заголовка кожної зміни.
}

// Login обмінює initData на сесію.
func (s *Service) Login(ctx context.Context, initData string) (Session, error) {
	telegramID, err := s.Verify(initData)
	if err != nil {
		return Session{}, err
	}
	return s.open(ctx, telegramID)
}

func (s *Service) open(ctx context.Context, telegramID int64) (Session, error) {
	session := Session{Token: randomHex(), CSRF: randomHex()}
	return session, s.base.SaveSession(ctx, db.SaveSessionParams{
		TokenHash: hash(session.Token), Uid: telegramID, Csrf: session.CSRF, Expires: s.now().Add(SessionLifetime).Unix(),
	})
}

// Verify перевіряє initData без створення сесії: для клієнтів, де cookie у вбудованому вікні заблоковано.
func (s *Service) Verify(initData string) (int64, error) {
	return VerifyInitData(initData, s.botToken, s.now())
}

// Check повертає Telegram ID чинної сесії. Для змін потрібен ще й CSRF-ключ.
func (s *Service) Check(ctx context.Context, token, csrf string, change bool) (int64, error) {
	session, err := s.base.GetBrowserSession(ctx, db.GetBrowserSessionParams{TokenHash: hash(token), Now: s.now().Unix()})
	if database.Missing(err) {
		return 0, unauthorized()
	}
	if err != nil {
		return 0, err
	}
	if change && subtle.ConstantTimeCompare([]byte(session.Csrf), []byte(csrf)) != 1 {
		return 0, apperr.WithCode(apperr.Forbidden, "csrf", "Сторінка застаріла. Відкрийте застосунок ще раз.")
	}
	return session.Uid, nil
}

// CSRF повертає ключ для змін чинної сесії.
func (s *Service) CSRF(ctx context.Context, token string) (string, error) {
	session, err := s.base.GetBrowserSession(ctx, db.GetBrowserSessionParams{TokenHash: hash(token), Now: s.now().Unix()})
	if database.Missing(err) {
		return "", unauthorized()
	}
	return session.Csrf, err
}

func (s *Service) Logout(ctx context.Context, token string) error {
	return s.base.DeleteBrowserSession(ctx, hash(token))
}

func hash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func randomHex() string {
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	return hex.EncodeToString(raw)
}
