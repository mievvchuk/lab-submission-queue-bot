// Package config читає налаштування сервера зі змінних середовища.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	_ "time/tzdata" // Мінімальний образ не має системної бази часових поясів.

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
)

// Режими отримання оновлень Telegram.
const (
	BotDisabled = "disabled"
	BotPolling  = "polling"
	BotWebhook  = "webhook"
)

type Config struct {
	Host            string
	Port            int
	DatabaseURL     string
	BotToken        string
	BotMode         string
	WebhookSecret   string
	OwnerID         int64
	InitialAdminIDs []int64
	MiniAppURL      string
	StudentGroup    string
	WebDir          string // Каталог зібраного Mini App.
	TelegramURL     string // Лише для перевірки з фіктивним сервером Telegram.
	Location        *time.Location
	SemesterEnd     time.Time
	LogLevel        slog.Level
	Channel         string // Публічний канал із таблицями замін; порожній — не перевіряти.
	ChannelInterval time.Duration
	Recognition     recognition.Settings
	MigrateOnStart  bool   // Застосувати міграції перед запуском: на безкоштовному хостингу немає окремої команди.
	Muted           bool   // Фонові повідомлення отримує лише власник.
	GroupChatID     int64  // Чат групи для опитувань, доки його не прив'язано командою /link_group; 0 — немає.
	LoginID         string // Ключі входу з браузера; порожні — застосунок працює лише в Telegram.
	LoginSecret     string
	AlertsToken     string // Ключ alerts.in.ua; порожній — здача не зупиняється під час тривоги.
}

var channelName = regexp.MustCompile(`^[A-Za-z0-9_]*$`)

// Load перевіряє всі змінні одразу, щоб показати повний перелік помилок.
func Load(getenv func(string) string) (Config, error) {
	r := reader{getenv: getenv}
	cfg := Config{
		Host:          r.text("HTTP_HOST", "0.0.0.0"),
		Port:          int(r.integer("PORT", 8080, 1, 65535)),
		DatabaseURL:   r.text("DATABASE_URL", ""),
		BotToken:      r.text("BOT_TOKEN", ""),
		BotMode:       r.text("BOT_MODE", BotDisabled),
		WebhookSecret: r.text("WEBHOOK_SECRET", ""),
		OwnerID:       r.integer("OWNER_ID", 0, 0, 1<<52),
		MiniAppURL:    r.text("MINI_APP_URL", ""),
		StudentGroup:  r.text("STUDENT_GROUP", "ПІ-231"),
		WebDir:        r.text("WEB_DIR", "web"),
		TelegramURL:   r.text("TELEGRAM_API_URL", ""),
		AlertsToken:   r.text("ALERTS_API_TOKEN", ""),
		LoginID:       r.text("TELEGRAM_LOGIN_CLIENT_ID", ""),
		LoginSecret:   r.text("TELEGRAM_LOGIN_CLIENT_SECRET", ""),
	}
	cfg.GroupChatID = r.integer("GROUP_CHAT_ID", 0, -1<<52, 1<<52)
	cfg.InitialAdminIDs = r.ids("INITIAL_ADMIN_IDS")
	if len(cfg.InitialAdminIDs) == 0 && cfg.OwnerID > 0 {
		cfg.InitialAdminIDs = []int64{cfg.OwnerID}
	}
	cfg.MigrateOnStart = r.flag("MIGRATE_ON_START")
	cfg.Muted = r.flag("MUTE_NOTIFICATIONS")
	cfg.Location = r.location("TZ", "Europe/Kyiv")
	cfg.SemesterEnd = r.date("SEMESTER_END_DATE", "2026-12-14")
	if err := cfg.LogLevel.UnmarshalText([]byte(strings.Replace(r.text("LOG_LEVEL", "INFO"), "WARNING", "WARN", 1))); err != nil {
		r.fail("LOG_LEVEL must be DEBUG, INFO, WARN or ERROR")
	}

	cfg.Channel = strings.Trim(r.text("REPLACEMENTS_CHANNEL", "replacements_xpk"), "@ ")
	if !channelName.MatchString(cfg.Channel) {
		r.fail("REPLACEMENTS_CHANNEL must be a public channel name")
	}
	cfg.ChannelInterval = time.Duration(r.integer("CHANNEL_POLL_SECONDS", 60, 60, 86400)) * time.Second
	cfg.Recognition = r.recognition()

	if cfg.DatabaseURL == "" {
		r.fail("DATABASE_URL is required")
	}
	if cfg.BotToken == "" {
		r.fail("BOT_TOKEN is required")
	}
	if cfg.OwnerID == 0 {
		r.fail("OWNER_ID is required")
	}
	if cfg.MiniAppURL != "" && !validMiniAppURL(cfg.MiniAppURL) {
		r.fail("MINI_APP_URL must be an HTTPS URL ending in /app/ without credentials, query or fragment")
	}
	if (cfg.LoginID == "") != (cfg.LoginSecret == "") || cfg.LoginID != "" && cfg.MiniAppURL == "" {
		r.fail("browser login requires TELEGRAM_LOGIN_CLIENT_ID, TELEGRAM_LOGIN_CLIENT_SECRET and MINI_APP_URL together")
	}
	switch cfg.BotMode {
	case BotDisabled, BotPolling:
	case BotWebhook:
		if cfg.MiniAppURL == "" || len(cfg.WebhookSecret) < 32 {
			r.fail("BOT_MODE=webhook requires MINI_APP_URL and WEBHOOK_SECRET of at least 32 characters")
		}
	default:
		r.fail("BOT_MODE must be disabled, polling or webhook")
	}
	return cfg, errors.Join(r.errs...)
}

// PublicOrigin повертає схему й хост Mini App без шляху.
func (c Config) PublicOrigin() string {
	target, err := url.Parse(c.MiniAppURL)
	if c.MiniAppURL == "" || err != nil {
		return ""
	}
	return target.Scheme + "://" + target.Host
}

func validMiniAppURL(raw string) bool {
	target, err := url.Parse(raw)
	return err == nil && target.Scheme == "https" && target.Host != "" && target.User == nil &&
		target.RawQuery == "" && target.Fragment == "" && strings.TrimRight(target.Path, "/") == "/app"
}

type reader struct {
	getenv func(string) string
	errs   []error
}

// fail називає змінну, але ніколи не її значення: воно може бути секретом.
func (r *reader) fail(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

func (r *reader) text(name, fallback string) string {
	if value := strings.TrimSpace(r.getenv(name)); value != "" {
		return value
	}
	return fallback
}

func (r *reader) integer(name string, fallback, low, high int64) int64 {
	raw := r.text(name, "")
	if raw == "" {
		return fallback
	}
	value, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || value < low || value > high {
		r.fail("%s must be an integer between %d and %d", name, low, high)
		return fallback
	}
	return value
}

// recognition читає ті самі змінні, що й попередня версія. Без ключа розпізнавання вимкнено.
func (r *reader) recognition() recognition.Settings {
	settings := recognition.Settings{
		Provider:  strings.ToLower(r.text("RECOGNITION_PROVIDER", "auto")),
		Key:       r.text("NVIDIA_API_KEY", r.text("RECOGNITION_API_KEY", "")),
		URL:       r.text("NVIDIA_API_URL", "https://integrate.api.nvidia.com/v1/chat/completions"),
		Model:     r.text("NVIDIA_MODEL", "nvidia/nemotron-3.5-super-vl-120b-a12b"),
		Timeout:   time.Duration(r.integer("RECOGNITION_TIMEOUT_SECONDS", 120, 1, 300)) * time.Second,
		MaxTokens: int(r.integer("RECOGNITION_MAX_TOKENS", 4096, 300, 32000)),
	}
	hasNVIDIA := strings.HasPrefix(settings.Key, "nvapi-")
	switch settings.Provider {
	case "auto", "ocr":
		settings.Provider = recognition.Disabled
		if hasNVIDIA {
			settings.Provider = recognition.NVIDIA
		}
	case recognition.Disabled:
	case recognition.Gemini:
		if settings.Key = r.text("GEMINI_API_KEY", ""); settings.Key == "" {
			r.fail("RECOGNITION_PROVIDER=gemini requires GEMINI_API_KEY")
		}
	case recognition.NVIDIA:
		if !hasNVIDIA {
			r.fail("RECOGNITION_PROVIDER=nvidia requires NVIDIA_API_KEY")
		}
	default:
		r.fail("RECOGNITION_PROVIDER must be gemini, nvidia or disabled")
	}
	if target, err := url.Parse(settings.URL); err != nil || target.Scheme != "https" || target.Host == "" {
		r.fail("NVIDIA_API_URL must be an HTTPS URL")
	}
	return settings
}

func (r *reader) ids(name string) []int64 {
	var ids []int64
	for part := range strings.SplitSeq(r.text(name, ""), ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil || id <= 0 {
			r.fail("%s must contain positive Telegram IDs separated by commas", name)
			return nil
		}
		ids = append(ids, id)
	}
	return ids
}

func (r *reader) location(name, fallback string) *time.Location {
	location, err := time.LoadLocation(r.text(name, fallback))
	if err != nil {
		r.fail("%s must be an IANA timezone, for example Europe/Kyiv", name)
		return time.UTC
	}
	return location
}

func (r *reader) date(name, fallback string) time.Time {
	value, err := time.Parse(time.DateOnly, r.text(name, fallback))
	if err != nil {
		r.fail("%s must use YYYY-MM-DD", name)
	}
	return value
}

func (r *reader) flag(name string) bool {
	value := r.text(name, "false")
	if value != "true" && value != "false" {
		r.fail("%s must be true or false", name)
	}
	return value == "true"
}
