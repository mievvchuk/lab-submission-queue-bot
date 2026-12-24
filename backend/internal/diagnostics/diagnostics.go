// Package diagnostics надсилає власнику помилки, які інакше лишилися б тільки в журналі сервера.
package diagnostics

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"log/slog"
	"regexp"
	"strings"
	"sync"
	"time"
)

const (
	quiet     = 5 * time.Minute // Та сама помилка не частіше.
	maxKnown  = 200
	maxLength = 3000
	timeout   = 5 * time.Second
)

// Report надсилає повідомлення власнику. key не дає надіслати його двічі.
type Report func(ctx context.Context, key, body string) error

// Handler пише в журнал як звичайно, а помилки додатково передає власнику.
type Handler struct {
	slog.Handler
	attrs  []slog.Attr
	shared *shared
}

type shared struct {
	report  Report
	secrets []string
	now     func() time.Time
	mutex   sync.Mutex
	sent    map[string]time.Time
}

func New(next slog.Handler, report Report, secrets ...string) *Handler {
	return &Handler{Handler: next, shared: &shared{report: report, secrets: secrets, now: time.Now, sent: map[string]time.Time{}}}
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &Handler{Handler: h.Handler.WithAttrs(attrs), attrs: append(h.attrs[:len(h.attrs):len(h.attrs)], attrs...), shared: h.shared}
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{Handler: h.Handler.WithGroup(name), attrs: h.attrs, shared: h.shared}
}

func (h *Handler) Handle(ctx context.Context, record slog.Record) error {
	err := h.Handler.Handle(ctx, record)
	if record.Level < slog.LevelError {
		return err
	}
	text := record.Message
	add := func(attr slog.Attr) bool {
		text += "\n" + attr.Key + ": " + attr.Value.String()
		return true
	}
	for _, attr := range h.attrs {
		add(attr)
	}
	record.Attrs(add)
	text = h.shared.redact(text)
	sum := sha256.Sum256([]byte(text))
	code := hex.EncodeToString(sum[:4])
	if !h.shared.claim(code) {
		return err
	}
	if runes := []rune(text); len(runes) > maxLength {
		text = string(runes[:maxLength]) + "…"
	}
	// Запит, що спричинив помилку, міг уже завершитися. Сама доставка не має затримувати відповідь.
	go func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
		defer cancel()
		key := fmt.Sprintf("error:%s:%d", code, record.Time.Unix())
		body := fmt.Sprintf("🛑 <b>Помилка %s</b>\n<pre>%s</pre>", code, html.EscapeString(text))
		if failure := h.shared.report(ctx, key, body); failure != nil {
			// Пишемо повз себе, інакше недоступна база спричинила б нескінченний ланцюжок.
			_ = h.Handler.Handle(ctx, slog.NewRecord(time.Now(), slog.LevelWarn, "owner was not told about the error: "+h.shared.redact(failure.Error()), 0))
		}
	}()
	return err
}

func (s *shared) claim(code string) bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	now := s.now()
	if last, ok := s.sent[code]; ok && now.Sub(last) < quiet {
		return false
	}
	if len(s.sent) >= maxKnown {
		clear(s.sent)
	}
	s.sent[code] = now
	return true
}

var patterns = []*regexp.Regexp{
	regexp.MustCompile(`postgres(?:ql)?://\S+`),
	regexp.MustCompile(`\b\d{6,}:[A-Za-z0-9_-]{20,}`),
	regexp.MustCompile(`(?i)\b(?:bearer|tma)\s+\S+`),
	regexp.MustCompile(`(?i)\b(?:password|api[_-]?key|secret|token|hash)\s*[:=]\s*\S+`),
}

// redact прибирає ключі, навіть якщо їх випадково додала бібліотека.
func (s *shared) redact(text string) string {
	for _, secret := range s.secrets {
		if len(secret) >= 6 {
			text = strings.ReplaceAll(text, secret, "[приховано]")
		}
	}
	for _, pattern := range patterns {
		text = pattern.ReplaceAllString(text, "[приховано]")
	}
	return text
}
