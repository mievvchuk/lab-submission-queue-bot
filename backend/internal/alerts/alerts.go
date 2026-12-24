// Package alerts призупиняє здачу під час повітряної тривоги в Хмельницькому районі.
package alerts

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
)

const (
	source        = "https://api.alerts.in.ua/v1/alerts/active.json"
	district      = "Хмельницький район"
	stateKey      = "attendance_air_alert"
	grace         = 5 * time.Minute // Після відбою даємо час повернутися з укриття.
	interval      = 20 * time.Second
	slowInterval  = 45 * time.Second // Після обмеження запитів перевіряємо рідше.
	slowPeriod    = time.Hour
	staleAfter    = time.Minute
	maxDelay      = 2 * time.Minute
	maxBody       = 1 << 20
	unauthorized  = 5 * time.Minute
	maxRetryAfter = time.Hour
)

// saved переживає перезапуск сервера, щоб час простою під час тривоги теж не забрав хвилин у студентів.
type saved struct {
	Active   bool  `json:"active"`
	ResumeAt int64 `json:"resume_at"`
	FrozenAt int64 `json:"frozen_at"`
	Paused   bool  `json:"paused"`
}

// Service перевіряє тривогу. Невідомий стан вважається тривогою: краще зачекати, ніж викликати з укриття.
type Service struct {
	base   *database.DB
	token  string
	url    string
	client *http.Client
	now    func() time.Time

	// calm — проміжок, у якому дозволено викликати студентів. Його читають усі зміни черг.
	mutex sync.Mutex
	calm  struct{ from, until time.Time }

	// Решту змінює лише Watch, який виконує одна фонова робота.
	loaded  bool
	state   saved
	checked time.Time // Останній завершений запит.
	retry   time.Time
	slow    time.Time // До цього часу діє рідша перевірка.
	fails   int
}

func New(base *database.DB, token string) *Service {
	return &Service{base: base, token: token, url: source, client: &http.Client{Timeout: 10 * time.Second}, now: time.Now}
}

// Paused — чи не можна зараз нікого викликати.
func (s *Service) Paused() bool {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	now := s.now()
	return now.Before(s.calm.from) || !now.Before(s.calm.until)
}

func (s *Service) publish() {
	s.mutex.Lock()
	defer s.mutex.Unlock()
	s.calm.from, s.calm.until = time.Unix(s.state.ResumeAt, 0), s.checked.Add(staleAfter)
	if s.state.Active {
		s.calm.until = time.Time{}
	}
}

// Watch оновлює стан тривоги та зсуває час на відповідь, доки здачу призупинено.
func (s *Service) Watch(ctx context.Context) error {
	if err := s.load(ctx); err != nil {
		return err
	}
	before := s.state
	s.refresh(ctx)
	s.publish()
	return s.freeze(ctx, before)
}

func (s *Service) load(ctx context.Context) error {
	if s.loaded {
		return nil
	}
	raw, err := s.base.GetState(ctx, stateKey)
	switch {
	case database.Missing(err):
		s.state = saved{Active: true, FrozenAt: s.now().Unix()}
	case err != nil:
		return err
	default:
		if err := json.Unmarshal([]byte(raw), &s.state); err != nil {
			s.state = saved{Active: true, FrozenAt: s.now().Unix()}
		}
	}
	s.loaded = true
	return nil
}

func (s *Service) refresh(ctx context.Context) {
	now := s.now()
	wait := interval
	if now.Before(s.slow) {
		wait = slowInterval
	}
	if now.Before(s.retry) || now.Sub(s.checked) < wait {
		return
	}
	active, failure := s.request(ctx)
	if ctx.Err() != nil {
		return
	}
	s.checked = now
	if failure != nil {
		s.fails++
		delay := max(wait, failure.delay(s.fails))
		if failure.status == http.StatusTooManyRequests {
			s.slow = now.Add(slowPeriod)
		}
		s.retry = now.Add(delay)
		s.state.Active, s.state.ResumeAt = true, 0
		// Текст помилки не записуємо: у ньому може бути адреса або відповідь із ключем.
		slog.WarnContext(ctx, "air alerts are not available, lessons are paused", "status", failure.status, "attempt", s.fails, "retry_in", delay)
		return
	}
	if s.fails > 0 {
		slog.InfoContext(ctx, "air alerts recovered", "failures", s.fails)
	}
	s.fails, s.retry = 0, time.Time{}
	if active {
		s.state.ResumeAt = 0
	} else if s.state.Active {
		s.state.ResumeAt = now.Add(grace).Unix()
	}
	s.state.Active = active
}

type failure struct {
	status int
	after  time.Duration // Прохання сервера зачекати.
}

func (f failure) delay(attempt int) time.Duration {
	delay := min(maxDelay, interval<<min(attempt-1, 3))
	switch f.status {
	case http.StatusUnauthorized, http.StatusForbidden:
		delay = unauthorized
	case http.StatusTooManyRequests:
		delay = max(delay, time.Minute)
	}
	return max(delay, min(f.after, maxRetryAfter))
}

func (s *Service) request(ctx context.Context) (active bool, failed *failure) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return false, &failure{}
	}
	request.Header.Set("Authorization", "Bearer "+s.token)
	response, err := s.client.Do(request)
	if err != nil {
		return false, &failure{}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return false, &failure{response.StatusCode, s.retryAfter(response.Header.Get("Retry-After"))}
	}
	active, err = parse(response.Body)
	if err != nil {
		return false, &failure{status: response.StatusCode}
	}
	return active, nil
}

func (s *Service) retryAfter(header string) time.Duration {
	if seconds, err := strconv.Atoi(header); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if moment, err := http.ParseTime(header); err == nil {
		return moment.Sub(s.now())
	}
	return 0
}

// parse шукає чинну тривогу будь-якого типу саме в цьому районі. Незнайома відповідь — помилка, а не «тихо».
func parse(body io.Reader) (bool, error) {
	var answer struct {
		Alerts *[]struct {
			Title    string  `json:"location_title"`
			Type     string  `json:"location_type"`
			Finished *string `json:"finished_at"`
		} `json:"alerts"`
	}
	if err := json.NewDecoder(io.LimitReader(body, maxBody)).Decode(&answer); err != nil {
		return false, err
	}
	if answer.Alerts == nil {
		return false, errors.New("unexpected alerts response")
	}
	active := false
	for _, alert := range *answer.Alerts {
		if alert.Title == "" || alert.Type == "" {
			return false, errors.New("unexpected alerts response")
		}
		finished := alert.Finished != nil && *alert.Finished != ""
		active = active || !finished && alert.Type == "raion" && alert.Title == district
	}
	return active, nil
}

// freeze зберігає стан і повертає студентам час паузи. Кінець пари не зсувається.
func (s *Service) freeze(ctx context.Context, before saved) error {
	now := s.now()
	next := s.state
	next.FrozenAt, next.Paused = now.Unix(), s.Paused()
	if !before.Paused && !next.Paused && before.Active == next.Active && before.ResumeAt == next.ResumeAt {
		return nil
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return err
	}
	err = s.base.Tx(ctx, func(q *db.Queries) error {
		if before.Paused {
			// Спершу відповіді: вони звіряються з початком здачі до його зсуву.
			if err := q.ShiftTurnsSince(ctx, db.ShiftTurnsSinceParams{Now: now.Unix(), Since: before.FrozenAt}); err != nil {
				return err
			}
			if err := q.ShiftRunsSince(ctx, db.ShiftRunsSinceParams{Now: now.Unix(), Since: before.FrozenAt}); err != nil {
				return err
			}
		}
		return q.SetState(ctx, db.SetStateParams{Key: stateKey, Value: string(raw)})
	})
	if err == nil {
		s.state = next
	}
	return err
}
