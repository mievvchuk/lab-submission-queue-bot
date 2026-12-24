// Package imports перетворює фото таблиці замін на чернетку, яку перед публікацією підтверджує людина.
// Чернетки лежать у bot_state у форматі попередньої версії, тому перехід між версіями їх не губить.
package imports

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/db"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

// Стани чернетки.
const (
	waiting   = "waiting" // Фото отримано, таблицю ще не прочитано.
	pending   = "pending" // Чекає на рішення людини.
	confirmed = "confirmed"
	rejected  = "rejected"
	expired   = "expired" // День таблиці вже минув.
	failed    = "failed"
	skipped   = "skipped"
)

const (
	photoPrefix = "photo_draft:"
	// recognizerVersion не дає попередній версії після відкату розпізнавати чернетку повторно.
	recognizerVersion = 5
	albumPause        = 3 * time.Second // За цей час надходить друге фото альбому.
)

type Service struct {
	base     *database.DB
	catalog  *catalog.Store
	schedule *schedule.Service
	reader   *recognition.Reader
	group    string
	channel  string
	ownerID  int64
	location *time.Location
	now      func() time.Time
	site     channelSite
	failures int // Поспіль невдалих перевірок каналу. Змінює лише Watch.
}

func NewService(base *database.DB, store *catalog.Store, timetable *schedule.Service, reader *recognition.Reader,
	group, channel string, ownerID int64, location *time.Location) *Service {
	return &Service{base: base, catalog: store, schedule: timetable, reader: reader, group: group, channel: channel,
		ownerID: ownerID, location: location, now: time.Now, site: newChannelSite()}
}

// draft — чернетка в bot_state. Назви полів не змінюйте: у базі вже є такі чернетки.
type draft struct {
	Status       string  `json:"status"`
	Date         string  `json:"date,omitempty"`
	Replacements []item  `json:"replacements"`
	Confidence   float64 `json:"confidence,omitempty"`
	Source       string  `json:"source,omitempty"`
	Reason       string  `json:"reason,omitempty"`
	Version      int     `json:"version,omitempty"`
	PhotoCount   int     `json:"photo_count,omitempty"`
	Notified     bool    `json:"notified,omitempty"`
	// Лише для фото, надісланих боту.
	Chat     int64    `json:"chat,omitempty"`
	Photos   []string `json:"photos,omitempty"`
	Messages []int    `json:"messages,omitempty"`
	Received int64    `json:"received,omitempty"`
	Guessed  bool     `json:"date_guessed,omitempty"` // Дати на фото не було: її має підтвердити людина.
}

type item struct {
	Date    string  `json:"date"`
	Group   string  `json:"group_name"`
	Pair    int     `json:"lesson_number"`
	Time    *string `json:"exam_time"`
	Subject string  `json:"new_subject"`
	Teacher *string `json:"teacher"`
	Room    *string `json:"room"`
	Note    *string `json:"source_note"`
}

func (d *draft) set(date, group string, changes []schedule.Replacement) {
	d.Date, d.Replacements = date, make([]item, len(changes))
	optional := func(text string) *string {
		if text == "" {
			return nil
		}
		return &text
	}
	for i, change := range changes {
		d.Replacements[i] = item{Date: date, Group: group, Pair: change.Pair, Time: optional(change.Time), Subject: change.Subject,
			Teacher: optional(change.Teacher), Room: optional(change.Room), Note: optional(change.Note)}
	}
}

func (d *draft) changes() []schedule.Replacement {
	result := make([]schedule.Replacement, len(d.Replacements))
	text := func(value *string) string {
		if value == nil {
			return ""
		}
		return *value
	}
	for i, row := range d.Replacements {
		result[i] = schedule.Replacement{Pair: row.Pair, Time: text(row.Time), Subject: row.Subject, Teacher: text(row.Teacher), Room: text(row.Room), Note: text(row.Note)}
	}
	return result
}

// Import — чернетка на екрані координатора.
type Import struct {
	ID           string                 `json:"id"`
	Revision     string                 `json:"revision"`
	Source       string                 `json:"source"` // Посилання на допис; порожнє для фото, надісланого боту.
	Date         string                 `json:"date"`
	Problem      string                 `json:"problem"` // Чому не можна опублікувати без виправлення.
	Existing     int                    `json:"existing"`
	Replacements []schedule.Replacement `json:"replacements"`
}

// Overview — чернетки та стан перевірки каналу.
type Overview struct {
	Enabled bool     `json:"enabled"`
	Channel string   `json:"channel"`
	Checked string   `json:"checked"` // Час останньої успішної перевірки.
	Problem string   `json:"problem"`
	Drafts  []Import `json:"drafts"`
}

func (s *Service) channelPrefix() string { return "channel_draft:" + s.channel + ":" }

// key перетворює номер чернетки з кнопки або адреси на ключ bot_state.
func (s *Service) key(id string) (string, error) {
	if post, ok := strings.CutPrefix(id, "c"); ok {
		if _, err := strconv.ParseUint(post, 10, 31); err == nil {
			return s.channelPrefix() + post, nil
		}
	}
	if photo, ok := strings.CutPrefix(id, "p"); ok {
		return photoPrefix + photo, nil
	}
	return "", apperr.New(apperr.NotFound, "Чернетку не знайдено.")
}

func fromChannel(id string) bool { return strings.HasPrefix(id, "c") }

// allow: дописи каналу підтверджує лише власник, власні фото — будь-який координатор.
func allow(actor students.Student, id string) error {
	if err := actor.RequireAdmin(); err != nil || !fromChannel(id) {
		return err
	}
	return actor.RequireOwner()
}

func read[T any](ctx context.Context, q *db.Queries, key string) (value T, found bool, err error) {
	raw, err := q.GetState(ctx, key)
	if database.Missing(err) {
		return value, false, nil
	}
	if err == nil {
		err = json.Unmarshal([]byte(raw), &value)
	}
	return value, err == nil, err
}

func write(ctx context.Context, q *db.Queries, key string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return q.SetState(ctx, db.SetStateParams{Key: key, Value: string(raw)})
}

func (s *Service) List(ctx context.Context, actor students.Student) (Overview, error) {
	if err := actor.RequireAdmin(); err != nil {
		return Overview{}, err
	}
	result := Overview{Enabled: s.reader.Enabled(), Channel: s.channel, Drafts: []Import{}}
	var err error
	if result.Checked, _, err = read[string](ctx, s.base.Queries, "channel_last_success"); err != nil {
		return result, err
	}
	problem, _, err := read[*string](ctx, s.base.Queries, "channel_error_reason")
	if err != nil {
		return result, err
	}
	if problem != nil {
		result.Problem = *problem
	}
	for kind, prefix := range map[string]string{"c": s.channelPrefix(), "p": photoPrefix} {
		if allow(actor, kind) != nil {
			continue
		}
		rows, err := s.base.ListStates(ctx, prefix)
		if err != nil {
			return result, err
		}
		for _, row := range rows {
			var saved draft
			if err := json.Unmarshal([]byte(row.Value), &saved); err != nil {
				return result, err
			}
			if saved.Status != pending {
				continue
			}
			view, err := s.view(ctx, s.base.Queries, kind+strings.TrimPrefix(row.Key, prefix), saved)
			if err != nil {
				return result, err
			}
			result.Drafts = append(result.Drafts, view)
		}
	}
	slices.SortFunc(result.Drafts, func(a, b Import) int { return cmp.Or(cmp.Compare(a.Date, b.Date), cmp.Compare(a.ID, b.ID)) })
	return result, nil
}

// view рахує відбиток разом із чинними замінами дня: публікація не перезапише того, чого людина не бачила.
func (s *Service) view(ctx context.Context, q *db.Queries, id string, saved draft) (Import, error) {
	changes, problem := s.schedule.Check(saved.Date, saved.changes())
	existing, err := s.schedule.Existing(ctx, q, saved.Date)
	if err != nil {
		return Import{}, err
	}
	result := Import{ID: id, Source: saved.Source, Date: saved.Date, Existing: len(existing), Replacements: changes,
		Revision: schedule.Revision([]any{saved.Status, saved.Date, saved.Guessed, changes, existing})}
	if saved.Guessed {
		result.Problem = "Дату на фото не прочитано. Перевірте й збережіть її."
	}
	if problem != nil {
		message, ok := apperr.Message(problem)
		if !ok {
			return Import{}, problem
		}
		result.Problem = message
	}
	return result, nil
}

// change змінює чернетку, якщо відтоді її ніхто не змінив і не обробив.
func (s *Service) change(ctx context.Context, actor students.Student, id, revision, action string, act func(q *db.Queries, key string, saved *draft) error) error {
	if err := allow(actor, id); err != nil {
		return err
	}
	key, err := s.key(id)
	if err != nil {
		return err
	}
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockTimetable(ctx); err != nil {
			return err
		}
		saved, found, err := read[draft](ctx, q, key)
		if err != nil {
			return err
		}
		if !found || saved.Status != pending {
			return apperr.New(apperr.Conflict, "Цю чернетку вже оброблено.")
		}
		current, err := s.view(ctx, q, id, saved)
		if err != nil {
			return err
		}
		if current.Revision != revision {
			return apperr.WithCode(apperr.Conflict, "stale", "Чернетка або заміни цього дня змінилися. Перевірте ще раз.")
		}
		if err := act(q, key, &saved); err != nil {
			return err
		}
		if err := write(ctx, q, key, saved); err != nil {
			return err
		}
		return students.Audit(ctx, q, actor.TelegramID, action, cmp.Or(saved.Source, "фото")+" → "+saved.Date)
	})
}

// Save виправляє дату й заміни чернетки. Групі ще нічого не видно.
func (s *Service) Save(ctx context.Context, actor students.Student, id, revision, date string, changes []schedule.Replacement) (result Import, err error) {
	if _, err := time.Parse(time.DateOnly, date); err != nil {
		return result, apperr.New(apperr.Invalid, "Вкажіть правильну дату.")
	}
	changes, problem := s.schedule.Check(date, changes)
	if apperr.Is(problem, apperr.Invalid) {
		return result, problem
	}
	err = s.change(ctx, actor, id, revision, "edit_import", func(q *db.Queries, _ string, saved *draft) error {
		saved.set(date, s.group, changes)
		saved.Guessed = false
		result, err = s.view(ctx, q, id, *saved)
		return err
	})
	return result, err
}

// Publish замінює всі заміни дня чернеткою й повідомляє групу.
func (s *Service) Publish(ctx context.Context, actor students.Student, id, revision string) error {
	return s.change(ctx, actor, id, revision, "publish_import", func(q *db.Queries, key string, saved *draft) error {
		if saved.Guessed {
			return apperr.New(apperr.Conflict, "Дату на фото не прочитано. Перевірте її в Mini App.")
		}
		if fromChannel(id) {
			newer, err := s.newerPost(ctx, q, key, saved.Date)
			if err != nil {
				return err
			}
			if newer {
				return apperr.New(apperr.Conflict, "На цю дату вже опубліковано новіший допис.")
			}
		}
		saved.Status = confirmed
		return s.schedule.Publish(ctx, q, saved.Date, saved.changes())
	})
}

func (s *Service) newerPost(ctx context.Context, q *db.Queries, key, date string) (bool, error) {
	number := func(key string) int {
		post, _ := strconv.Atoi(strings.TrimPrefix(key, s.channelPrefix()))
		return post
	}
	rows, err := q.ListStates(ctx, s.channelPrefix())
	if err != nil {
		return false, err
	}
	for _, row := range rows {
		var other draft
		if err := json.Unmarshal([]byte(row.Value), &other); err != nil {
			return false, err
		}
		if other.Status == confirmed && other.Date == date && number(row.Key) > number(key) {
			return true, nil
		}
	}
	return false, nil
}

// Reject закриває чернетку. Розклад не змінюється.
func (s *Service) Reject(ctx context.Context, actor students.Student, id, revision string) error {
	return s.change(ctx, actor, id, revision, "reject_import", func(_ *db.Queries, _ string, saved *draft) error {
		saved.Status = rejected
		return nil
	})
}

// Get повертає одну чернетку: бот показує її знову, якщо повідомлення застаріло.
func (s *Service) Get(ctx context.Context, actor students.Student, id string) (Import, error) {
	if err := allow(actor, id); err != nil {
		return Import{}, err
	}
	key, err := s.key(id)
	if err != nil {
		return Import{}, err
	}
	saved, found, err := read[draft](ctx, s.base.Queries, key)
	if err != nil {
		return Import{}, err
	}
	if !found || saved.Status != pending {
		return Import{}, apperr.New(apperr.Conflict, "Цю чернетку вже оброблено.")
	}
	return s.view(ctx, s.base.Queries, id, saved)
}

// AddPhoto запам'ятовує фото, яке координатор надіслав боту. Таблицю читає ReadPhotos: це триває довше за одне оновлення.
// Повертає true для першого фото альбому.
func (s *Service) AddPhoto(ctx context.Context, actor students.Student, album string, message int, fileID string) (first bool, err error) {
	if err := actor.RequireAdmin(); err != nil {
		return false, err
	}
	if !s.reader.Enabled() {
		return false, apperr.New(apperr.Unavailable, "Розпізнавання фото вимкнено. Внесіть заміни вручну в Mini App.")
	}
	key := photoPrefix + photoID(actor, cmp.Or(album, strconv.Itoa(message)))
	err = s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockTimetable(ctx); err != nil {
			return err
		}
		saved, found, err := read[draft](ctx, q, key)
		if err != nil {
			return err
		}
		if slices.Contains(saved.Messages, message) {
			return nil
		}
		if found && saved.Status != waiting {
			return apperr.New(apperr.Conflict, "Частина альбому надійшла запізно. Надішліть обидва фото разом новим альбомом.")
		}
		first = !found
		saved.Status, saved.Chat, saved.Received = waiting, actor.TelegramID, s.now().Unix()
		saved.Messages, saved.Photos = append(saved.Messages, message), append(saved.Photos, fileID)
		return write(ctx, q, key, saved)
	})
	return first, err
}

// AddNotice робить чернетку з оголошення текстом. sent — коли його написали: пересланий допис міг бути вчорашнім.
func (s *Service) AddNotice(ctx context.Context, actor students.Student, message int, text string, sent time.Time) error {
	if err := actor.RequireAdmin(); err != nil {
		return err
	}
	table, err := recognition.ReadNotice(text, s.group, sent.In(s.location))
	if err != nil {
		return err
	}
	changes, err := s.resolve(ctx, table, table.Date)
	if err != nil {
		return err
	}
	id := photoID(actor, strconv.Itoa(message))
	saved := draft{Status: pending, Chat: actor.TelegramID, Received: s.now().Unix()}
	saved.set(table.Date, s.group, changes)
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockTimetable(ctx); err != nil {
			return err
		}
		if err := write(ctx, q, photoPrefix+id, saved); err != nil {
			return err
		}
		return s.ask(ctx, q, actor.TelegramID, "p"+id, saved)
	})
}

// photoID — номер чернетки. Він не містить Telegram ID, бо потрапляє в адреси.
func photoID(actor students.Student, message string) string {
	sum := sha256.Sum256(fmt.Appendf(nil, "%d:%s", actor.TelegramID, message))
	return hex.EncodeToString(sum[:8])
}

// Files завантажує фото з Telegram.
type Files interface {
	Photo(ctx context.Context, fileID string) ([]byte, error)
}

// ReadPhotos розпізнає надіслані фото. Перерване розпізнавання почнеться знову після перезапуску.
func (s *Service) ReadPhotos(ctx context.Context, files Files) error {
	rows, err := s.base.ListStates(ctx, photoPrefix)
	if err != nil {
		return err
	}
	for _, row := range rows {
		var saved draft
		if err := json.Unmarshal([]byte(row.Value), &saved); err != nil {
			return err
		}
		if saved.Status != waiting || s.now().Sub(time.Unix(saved.Received, 0)) < albumPause {
			continue
		}
		if err := s.readPhoto(ctx, files, row.Key, saved); err != nil {
			return err
		}
	}
	return nil
}

func (s *Service) readPhoto(ctx context.Context, files Files, key string, saved draft) error {
	var photos [][]byte
	var problem error
	if len(saved.Photos) > recognition.MaxPhotos {
		problem = apperr.New(apperr.Invalid, "Надішліть не більше двох фото однієї таблиці.")
	}
	for _, id := range saved.Photos {
		if problem != nil {
			break
		}
		photo, err := files.Photo(ctx, id)
		if err != nil {
			slog.WarnContext(ctx, "photo was not downloaded", "error", err)
			problem = apperr.New(apperr.Unavailable, "Не вдалося завантажити фото з Telegram. Надішліть його ще раз.")
		}
		photos = append(photos, photo)
	}
	var result reading
	if problem == nil {
		result, problem = s.recognize(ctx, photos)
	}
	if problem == nil && len(result.changes) == 0 {
		problem = apperr.New(apperr.NotFound, "Для групи %s замін на фото немає.", s.group)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	text, expected := apperr.Message(problem)
	if problem != nil && !expected {
		slog.ErrorContext(ctx, "photo was not recognized", "error", problem)
		text = "Не вдалося обробити фото. Спробуйте ще раз або внесіть заміни вручну."
	}
	id := "p" + strings.TrimPrefix(key, photoPrefix)
	return s.base.Tx(ctx, func(q *db.Queries) error {
		if err := q.LockTimetable(ctx); err != nil {
			return err
		}
		current, found, err := read[draft](ctx, q, key)
		if err != nil {
			return err
		}
		if !found || current.Status != waiting || len(current.Photos) != len(saved.Photos) {
			return nil // Надійшло ще одне фото або таблицю вже прочитав інший процес.
		}
		current.PhotoCount = len(current.Photos)
		if problem != nil {
			current.Status, current.Reason, current.Replacements = failed, text, []item{}
			if err := write(ctx, q, key, current); err != nil {
				return err
			}
			return notifications.Queue(ctx, q, notifications.Message{TelegramID: current.Chat, Key: "import:" + id, Body: "⚠️ " + escape(text)})
		}
		current.Status, current.Guessed = pending, result.guessed
		current.set(result.date, s.group, result.changes)
		if err := write(ctx, q, key, current); err != nil {
			return err
		}
		return s.ask(ctx, q, current.Chat, id, current)
	})
}

// ask просить людину перевірити чернетку.
func (s *Service) ask(ctx context.Context, q *db.Queries, chat int64, id string, saved draft) error {
	view, err := s.view(ctx, q, id, saved)
	if err != nil {
		return err
	}
	return notifications.Queue(ctx, q, notifications.Message{TelegramID: chat, Key: "import:" + id, Body: view.HTML(), Buttons: view.Buttons()})
}

type reading struct {
	date    string
	guessed bool
	changes []schedule.Replacement
}

// recognize читає таблицю й вибирає заміни групи. apperr.Invalid означає, що повторювати немає сенсу.
func (s *Service) recognize(ctx context.Context, photos [][]byte) (reading, error) {
	today := s.now().In(s.location)
	table, err := s.reader.Read(ctx, photos, today.Format(time.DateOnly))
	if err != nil {
		return reading{}, err
	}
	result := reading{date: table.Date, guessed: table.Date == ""}
	if result.guessed {
		next := today.AddDate(0, 0, 1)
		if next.Weekday() == time.Sunday {
			next = next.AddDate(0, 0, 1)
		}
		result.date = next.Format(time.DateOnly)
	}
	result.changes, err = s.resolve(ctx, table, result.date)
	return result, err
}

// resolve розшифровує таблицю за каталогом і розкладом групи.
func (s *Service) resolve(ctx context.Context, table recognition.Table, date string) ([]schedule.Replacement, error) {
	reference := recognition.Reference{Group: s.group}
	var err error
	if reference.Catalog, err = s.catalog.Get(ctx); err != nil {
		return nil, err
	}
	if reference.Planned, reference.Timetable, reference.Week, err = s.schedule.Reference(ctx, date); err != nil {
		return nil, err
	}
	return table.Replacements(reference)
}

// Clean вилучає давні фото-чернетки. Дописи каналу лишаються: за ними видно, що вже оброблено.
func (s *Service) Clean(ctx context.Context) error { return s.base.DeleteOldStates(ctx, photoPrefix) }
