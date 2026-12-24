package imports

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
)

const (
	maxPage  = 4 << 20
	maxPhoto = 15 << 20
	alarmAt  = 3 // Одинична помилка мережі не варта повідомлення власнику.
)

// channelSite — публічна сторінка каналу t.me/s/<канал>. Бот не є його учасником, тому інших способів немає.
type channelSite struct {
	client *http.Client
	origin string
	allow  func(address *url.URL) bool // Звідки дозволено завантажувати фото.
}

func newChannelSite() channelSite {
	site := channelSite{origin: "https://t.me", allow: telegramCDN}
	site.client = &http.Client{Timeout: time.Minute, CheckRedirect: func(request *http.Request, via []*http.Request) error {
		if len(via) > 3 || request.URL.Hostname() != via[0].URL.Hostname() && !telegramCDN(request.URL) {
			return errors.New("redirect to an unexpected host")
		}
		return nil
	}}
	return site
}

func telegramCDN(address *url.URL) bool {
	host := address.Hostname()
	return address.Scheme == "https" && (strings.HasSuffix(host, ".telesco.pe") || strings.HasSuffix(host, ".telegram-cdn.org"))
}

func (c channelSite) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	request.Header.Set("User-Agent", "Mozilla/5.0 (compatible; LabQueueBot/2.0)")
	request.Header.Set("Referer", "https://t.me/")
	response, err := c.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", response.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(response.Body, limit+1))
	if err == nil && int64(len(body)) > limit {
		err = errors.New("the response is too large")
	}
	return body, err
}

type post struct {
	id     int
	photos []string
}

var (
	postStart = regexp.MustCompile(`data-post="([A-Za-z0-9_]+)/(\d+)"`)
	photoTag  = regexp.MustCompile(`<a\b[^>]*\btgme_widget_message_photo_wrap\b[^>]*>`)
	photoURL  = regexp.MustCompile(`background-image:\s*url\(['"]?(https?://[^'")]+)`)
)

// posts знаходить дописи з фото. Кожен допис починається з атрибута data-post.
func (c channelSite) posts(page, channel string) []post {
	var result []post
	starts := postStart.FindAllStringSubmatchIndex(page, -1)
	for i, start := range starts {
		end := len(page)
		if i+1 < len(starts) {
			end = starts[i+1][0]
		}
		id, err := strconv.Atoi(page[start[4]:start[5]])
		if err != nil || !strings.EqualFold(page[start[2]:start[3]], channel) {
			continue
		}
		found := post{id: id}
		for _, tag := range photoTag.FindAllString(page[start[1]:end], -1) {
			match := photoURL.FindStringSubmatch(html.UnescapeString(tag))
			if match == nil {
				continue
			}
			address, err := url.Parse(match[1])
			if err == nil && c.allow(address) && !slices.Contains(found.photos, match[1]) {
				found.photos = append(found.photos, match[1])
			}
		}
		if len(found.photos) > 0 {
			result = append(result, found)
		}
	}
	slices.SortFunc(result, func(a, b post) int { return cmp.Compare(a.id, b.id) })
	return result
}

// Watch перевіряє канал один раз. Власник дізнається про збій, коли він повторився кілька разів поспіль.
func (s *Service) Watch(ctx context.Context) error {
	err := s.poll(ctx)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err == nil {
		s.failures = 0
		return errors.Join(
			write(ctx, s.base.Queries, "channel_last_success", s.now().In(s.location).Format(time.RFC3339)),
			write(ctx, s.base.Queries, "channel_last_error", nil),
			write(ctx, s.base.Queries, "channel_error_reason", nil),
		)
	}
	s.failures++
	reason, expected := apperr.Message(err)
	if !expected {
		reason = "Не вдалося обробити канал."
	}
	slog.WarnContext(ctx, "channel was not checked", "error", err, "failures", s.failures)
	if err := write(ctx, s.base.Queries, "channel_error_reason", reason); err != nil {
		return err
	}
	if s.failures != alarmAt {
		return nil
	}
	return notifications.Queue(ctx, s.base.Queries, notifications.Message{TelegramID: s.ownerID, Key: fmt.Sprintf("channel_problem:%d", s.now().Unix()),
		Body: "⚠️ <b>Не вдається перевірити канал замін.</b>\n" + escape(reason) + "\nСпроби тривають. Це не означає, що замін немає."})
}

func (s *Service) cursorKey() string { return "channel_cursor:" + s.channel }

// poll обробляє нові дописи. За один раз розпізнає не більше одного, щоб не вичерпати ліміт моделі.
func (s *Service) poll(ctx context.Context) error {
	page, err := s.site.get(ctx, s.site.origin+"/s/"+s.channel, maxPage)
	if err != nil {
		slog.WarnContext(ctx, "channel page was not loaded", "error", err)
		return apperr.New(apperr.Unavailable, "Сторінка каналу недоступна.")
	}
	posts := s.site.posts(string(page), s.channel)
	if len(posts) == 0 {
		return apperr.New(apperr.Unavailable, "На сторінці каналу не знайдено фото.")
	}
	if err := write(ctx, s.base.Queries, "channel_latest_post", posts[len(posts)-1].id); err != nil {
		return err
	}
	cursor, started, err := read[int](ctx, s.base.Queries, s.cursorKey())
	if err != nil {
		return err
	}
	if !started {
		cursor = posts[len(posts)-1].id - 1 // Перший запуск бере лише останній допис, а не всю історію.
	}
	for _, found := range posts {
		if found.id <= cursor {
			continue
		}
		saved := draft{Status: skipped, Reason: "album", Replacements: []item{}}
		if len(found.photos) <= recognition.MaxPhotos { // Більші альбоми в каналі — не таблиці.
			if saved, err = s.readPost(ctx, found); err != nil {
				return err
			}
		}
		if err := s.savePost(ctx, found, saved); err != nil {
			return err
		}
		if saved.Status != skipped {
			return nil
		}
	}
	return nil
}

// readPost розпізнає допис. Помилка означає тимчасовий збій: цей самий допис буде оброблено наступного разу.
func (s *Service) readPost(ctx context.Context, source post) (draft, error) {
	saved := draft{Source: fmt.Sprintf("https://t.me/%s/%d", s.channel, source.id), Version: recognizerVersion, PhotoCount: len(source.photos),
		Notified: true, Replacements: []item{}}
	var photos [][]byte
	for _, address := range source.photos {
		photo, err := s.site.get(ctx, address, maxPhoto)
		if err != nil || !strings.HasPrefix(http.DetectContentType(photo), "image/") {
			slog.WarnContext(ctx, "channel photo was not loaded", "post", source.id, "error", err)
			return saved, apperr.New(apperr.Unavailable, "Не вдалося завантажити фото допису №%d.", source.id)
		}
		photos = append(photos, photo)
	}
	result, err := s.recognize(ctx, photos)
	if err == nil && result.guessed {
		err = apperr.New(apperr.Invalid, "Не вдалося визначити дату таблиці.")
	}
	switch {
	case apperr.Is(err, apperr.Invalid):
		// Оголошення чи нечітке фото: повтор нічого не дасть, а наступні дописи чекали б вічно.
		saved.Status, saved.Reason = failed, err.Error()
	case err != nil:
		return saved, err
	default:
		saved.Status = pending
		if result.date < s.now().In(s.location).Format(time.DateOnly) {
			saved.Status = expired
		}
		saved.set(result.date, s.group, result.changes)
	}
	return saved, nil
}

// savePost зберігає результат разом із позицією в каналі та повідомленням власнику.
func (s *Service) savePost(ctx context.Context, source post, saved draft) error {
	key := s.channelPrefix() + strconv.Itoa(source.id)
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockTimetable(ctx); err != nil {
			return err
		}
		cursor, _, err := read[int](ctx, q, s.cursorKey())
		if err != nil || cursor >= source.id {
			return err // Допис уже обробив інший процес.
		}
		if err := write(ctx, q, s.cursorKey(), source.id); err != nil {
			return err
		}
		if _, found, err := read[draft](ctx, q, key); err != nil || found {
			return err
		}
		if err := write(ctx, q, key, saved); err != nil {
			return err
		}
		id := "c" + strconv.Itoa(source.id)
		switch saved.Status {
		case pending:
			return s.ask(ctx, q, s.ownerID, id, saved)
		case failed:
			return notifications.Queue(ctx, q, notifications.Message{TelegramID: s.ownerID, Key: "import:" + id,
				Body: `⚠️ <a href="` + escape(saved.Source) + `">Допис у каналі</a> не вдалося прочитати як таблицю замін.` + "\n" + escape(saved.Reason) + "\nПеревірте його вручну."})
		}
		return nil
	})
}
