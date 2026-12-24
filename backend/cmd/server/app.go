package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/admin"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/alerts"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/api"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/auth"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/bot"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/config"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/imports"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/jobs"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

type application struct {
	handler http.Handler
	events  *api.Hub
	bot     *bot.Bot
	jobs    *jobs.Jobs
}

// build створює сервіси один раз: бот і Mini App працюють з тими самими.
func build(ctx context.Context, cfg config.Config, base *database.DB) (*application, error) {
	events := api.NewHub()
	store := catalog.NewStore(base)
	roster := students.NewService(base, cfg.OwnerID, cfg.Location)
	queues := queue.NewService(base, store, cfg.Location, events.Publish)
	var alarm *alerts.Service
	if cfg.AlertsToken != "" && cfg.BotMode != config.BotDisabled {
		alarm = alerts.New(base, cfg.AlertsToken)
		queues.Paused = alarm.Paused
	}
	journal := grades.NewService(base, store, cfg.Location)
	timetable := schedule.NewService(base, store, cfg.StudentGroup, cfg.Location)
	timetable.SemesterEnd = cfg.SemesterEnd
	drafts := imports.NewService(base, store, timetable, recognition.New(cfg.Recognition, cfg.StudentGroup),
		cfg.StudentGroup, cfg.Channel, cfg.OwnerID, cfg.Location)
	office := admin.NewService(base, roster, queues, store)
	surveys := polls.NewService(base, cfg.Location, cfg.GroupChatID)
	telegram, err := bot.New(bot.Dependencies{
		Base: base, Students: roster, Queues: queues, Grades: journal, Schedule: timetable, Catalog: store, Admin: office, Imports: drafts, Polls: surveys,
		Token: cfg.BotToken, Secret: webhookToken(cfg.WebhookSecret), MiniAppURL: cfg.MiniAppURL, Group: cfg.StudentGroup, Location: cfg.Location, ServerURL: cfg.TelegramURL,
	})
	if err != nil {
		return nil, err
	}
	sessions := auth.NewService(base, cfg.BotToken)
	deps := api.Dependencies{
		Ready: base.Ready, Auth: sessions, Students: roster, Queues: queues, Grades: journal,
		Schedule: timetable, Catalog: store, Admin: office, Imports: drafts, Polls: surveys, Files: telegram, Events: events, Origin: cfg.PublicOrigin(), Group: cfg.StudentGroup,
		Web: webFiles(cfg.WebDir),
	}
	if cfg.LoginID != "" {
		deps.Browser = auth.NewBrowser(sessions, cfg.LoginID, cfg.LoginSecret, cfg.PublicOrigin())
	}
	if cfg.BotMode == config.BotWebhook {
		deps.Webhook = telegram
	}
	if err := base.Ready(ctx); err != nil {
		// Без міграції сервер не бере користувачів, але лишається живим, щоб причину було видно в /api/health/ready.
		slog.Error("database is not ready", "error", err)
	} else if err := roster.EnsureOwner(ctx, cfg.InitialAdminIDs); err != nil {
		return nil, err
	}
	var sender notifications.Sender = telegram
	if cfg.Muted {
		sender = notifications.Mute(telegram, cfg.OwnerID)
	}
	return &application{handler: api.NewRouter(deps), events: events, bot: telegram, jobs: &jobs.Jobs{
		Base: base, Queues: queues, Schedule: timetable, Grades: journal, Worker: notifications.NewWorker(base, sender),
		Sender: sender, Location: cfg.Location, Imports: drafts, Files: telegram, ChannelInterval: channelInterval(cfg), Alerts: alarm, Polls: surveys,
	}}, nil
}

// webhookToken перетворює секрет на шістнадцятковий рядок: Telegram приймає лише літери, цифри, «_» і «-».
func webhookToken(secret string) string {
	if secret == "" {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256([]byte(secret)))
}

// channelInterval вимикає перевірку каналу, якщо фото немає чим читати.
func channelInterval(cfg config.Config) time.Duration {
	if cfg.Channel == "" || cfg.Recognition.Provider == recognition.Disabled {
		return 0
	}
	return cfg.ChannelInterval
}

func webFiles(directory string) fs.FS {
	files := os.DirFS(directory)
	if _, err := fs.Stat(files, "index.html"); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			slog.Warn("mini app files are not readable", "error", err)
		}
		return nil
	}
	return files
}

// start запускає бота й фонову роботу. У режимі disabled сервер лише читає й змінює дані через API:
// так його можна перевіряти поруч зі старою версією, не перехоплюючи її оновлень і не дублюючи сповіщень.
func (a *application) start(ctx context.Context, cfg config.Config, workers *sync.WaitGroup) {
	if cfg.BotMode == config.BotDisabled {
		return
	}
	workers.Go(func() { a.jobs.Run(ctx) })
	workers.Go(func() {
		connect := a.bot.Poll
		if cfg.BotMode == config.BotWebhook {
			connect = func(ctx context.Context) error { return a.bot.RegisterWebhook(ctx, cfg.PublicOrigin()) }
		}
		retry(ctx, "bot connection", connect)
	})
	workers.Go(func() { retry(ctx, "bot menu", a.bot.Prepare) })
}

// retry повторює дію, доки Telegram не відповість: короткий збій мережі під час запуску не має вимикати бота.
func retry(ctx context.Context, name string, act func(ctx context.Context) error) {
	for wait := time.Second; ; wait = min(2*wait, time.Minute) {
		err := act(ctx)
		if err == nil || ctx.Err() != nil {
			return
		}
		slog.Warn("telegram is not available", "action", name, "error", err)
		select {
		case <-ctx.Done():
			return
		case <-time.After(wait):
		}
	}
}
