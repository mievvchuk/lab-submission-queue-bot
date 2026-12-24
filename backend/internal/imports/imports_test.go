package imports

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

var (
	owner  = students.Student{TelegramID: 100, Admin: true, Owner: true}
	deputy = students.Student{TelegramID: 7, Admin: true}
	member = students.Student{TelegramID: 8}
)

// world замінює канал Telegram і модель: жоден запит не виходить назовні.
type world struct {
	*Service
	t      *testing.T
	base   *database.DB
	mu     sync.Mutex
	page   string
	tables []string // Відповіді моделі по черзі.
	status int      // Код відповіді моделі.
	asked  int
	day    string // Майбутня дата: публікація в минуле заборонена.
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	if _, err := base.Pool.Exec(t.Context(), `INSERT INTO users (telegram_id, full_name) VALUES (100, 'Власник Бота'), (7, 'Коваль Ольга'), (8, 'Мельник Павло')`); err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, base: base, status: http.StatusOK, day: time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)}
	server := httptest.NewServer(w)
	t.Cleanup(server.Close)
	store := catalog.NewStore(base)
	reader := recognition.New(recognition.Settings{Provider: recognition.NVIDIA, URL: server.URL + "/model", Timeout: 5 * time.Second, MaxTokens: 4096}, "ТЕ-101")
	w.Service = NewService(base, store, schedule.NewService(base, store, "ТЕ-101", time.UTC), reader, "ТЕ-101", "test_channel", 100, time.UTC)
	w.site = channelSite{client: server.Client(), origin: server.URL, allow: func(address *url.URL) bool { return "http://"+address.Host == server.URL }}
	return w
}

func (w *world) ServeHTTP(response http.ResponseWriter, r *http.Request) {
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case r.URL.Path == "/s/test_channel":
		_, _ = io.WriteString(response, strings.ReplaceAll(w.page, "HOST", "http://"+r.Host))
	case strings.HasPrefix(r.URL.Path, "/file/"):
		_, _ = io.WriteString(response, "\xff\xd8\xffphoto")
	case r.URL.Path == "/model":
		w.asked++
		if w.status != http.StatusOK {
			response.WriteHeader(w.status)
			return
		}
		raw, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{"content": w.tables[0]}}}})
		w.tables = w.tables[1:]
		_, _ = response.Write(raw)
	default:
		http.NotFound(response, r)
	}
}

func table(date string, rows ...string) string {
	return fmt.Sprintf(`{"date":%q,"confidence":0.95,"tableReadable":true,"rows":[%s]}`, date, strings.Join(rows, ","))
}

const (
	ours   = `["ТЕ-101","3-4","","тмб","Макетний","204"]`
	theirs = `["КІ-231","1-2","","Чужа","",""]`
)

func channelPost(id, photos int) string {
	text := fmt.Sprintf(`<div class="tgme_widget_message js-widget_message" data-post="test_channel/%d">`, id)
	for i := range photos {
		text += fmt.Sprintf(`<a class="tgme_widget_message_photo_wrap x" href="#" style="width:9px;background-image:url(&#39;HOST/file/%d-%d&#39;)"></a>`, id, i)
	}
	return text + "</div>"
}

func (w *world) watch() {
	w.t.Helper()
	if err := w.Watch(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) drafts(actor students.Student) []Import {
	w.t.Helper()
	overview, err := w.List(w.t.Context(), actor)
	if err != nil {
		w.t.Fatal(err)
	}
	return overview.Drafts
}

// messages повертає тексти повідомлень для одного студента.
func (w *world) messages(id int64) []string {
	w.t.Helper()
	rows, err := w.base.Pool.Query(w.t.Context(), "SELECT body || coalesce(buttons::text, '') FROM notifications WHERE telegram_id = $1 ORDER BY id", id)
	if err != nil {
		w.t.Fatal(err)
	}
	defer rows.Close()
	var result []string
	for rows.Next() {
		var body string
		if err := rows.Scan(&body); err != nil {
			w.t.Fatal(err)
		}
		result = append(result, body)
	}
	return result
}

func (w *world) state(key string) (value string) {
	w.t.Helper()
	if err := w.base.Pool.QueryRow(w.t.Context(), "SELECT value FROM bot_state WHERE key = $1", key).Scan(&value); err != nil {
		w.t.Fatal(key, err)
	}
	return value
}

func (w *world) lessons() []schedule.Lesson {
	w.t.Helper()
	day, _ := time.Parse(time.DateOnly, w.day)
	days, err := w.schedule.Days(w.t.Context(), day, 1)
	if err != nil {
		w.t.Fatal(err)
	}
	return days[0].Lessons
}

func TestChannelDraftIsPublishedByTheOwner(t *testing.T) {
	w := newWorld(t)
	w.page = channelPost(898, 1) + channelPost(899, 2)
	w.tables = []string{table(w.day, theirs), table(w.day, ours)}
	w.watch()
	w.watch() // Нових дописів немає: модель удруге не потрібна.
	if w.asked != 2 || w.state("channel_cursor:test_channel") != "899" {
		t.Fatalf("%d requests, cursor %s: the first start must read only the last post", w.asked, w.state("channel_cursor:test_channel"))
	}
	list := w.drafts(owner)
	if len(list) != 1 || list[0].ID != "c899" || list[0].Problem != "" || list[0].Replacements[0].Subject != "Тестовий модуль Бета" || list[0].Replacements[0].Teacher != "Макетний В.С." {
		t.Fatalf("unexpected drafts: %+v", list)
	}
	if sent := w.messages(100); len(sent) != 1 || !strings.Contains(sent[0], "iy:c899:"+list[0].Revision) || !strings.Contains(sent[0], "2 пара</b> · Тестовий модуль Бета") {
		t.Errorf("unexpected question to the owner: %q", sent)
	}
	if len(w.lessons()) != 0 || len(w.messages(8)) != 0 {
		t.Error("nothing may change before the approval")
	}
	if len(w.drafts(deputy)) != 0 {
		t.Error("channel drafts belong to the owner")
	}
	for _, actor := range []students.Student{deputy, member} {
		if err := w.Publish(t.Context(), actor, "c899", list[0].Revision); !apperr.Is(err, apperr.Forbidden) {
			t.Errorf("published by %d: %v", actor.TelegramID, err)
		}
	}

	results := make([]error, 5)
	var group sync.WaitGroup
	for i := range results {
		group.Go(func() { results[i] = w.Publish(context.Background(), owner, "c899", list[0].Revision) })
	}
	group.Wait()
	published := 0
	for _, err := range results {
		if err == nil {
			published++
		} else if !apperr.Is(err, apperr.Conflict) {
			t.Error(err)
		}
	}
	if published != 1 || len(w.messages(8)) != 1 {
		t.Errorf("published %d times, %d messages", published, len(w.messages(8)))
	}
	if lessons := w.lessons(); len(lessons) != 1 || lessons[0].Pair != 2 || lessons[0].Room != "204" {
		t.Errorf("unexpected lessons: %+v", lessons)
	}
	if !strings.Contains(w.state("channel_draft:test_channel:899"), `"status":"confirmed"`) {
		t.Error("the previous version must see the post as confirmed")
	}
}

func TestChannelPostsThatAreNotTables(t *testing.T) {
	w := newWorld(t)
	w.page = channelPost(10, 1)
	past := time.Now().UTC().AddDate(0, 0, -3).Format(time.DateOnly)
	w.tables = []string{table(past, ours)}
	w.watch()
	w.page += channelPost(11, 5) + channelPost(12, 1) + channelPost(13, 1)
	w.tables = []string{`{"tableReadable":false}`, table(w.day, theirs)}
	w.watch()
	w.watch()
	for post, status := range map[int]string{10: "expired", 11: "skipped", 12: "failed", 13: "pending"} {
		if state := w.state(fmt.Sprintf("channel_draft:test_channel:%d", post)); !strings.Contains(state, `"status":"`+status+`"`) {
			t.Errorf("post %d: %s", post, state)
		}
	}
	sent := w.messages(100)
	if len(sent) != 2 || !strings.Contains(sent[0], "не вдалося прочитати") || !strings.Contains(sent[1], "замін немає") {
		t.Errorf("unexpected messages: %q", sent)
	}
	// Перевірена відсутність замін теж публікується: група дізнається, що все за розкладом.
	draft := w.drafts(owner)[0]
	if err := w.Publish(t.Context(), owner, draft.ID, draft.Revision); err != nil {
		t.Fatal(err)
	}
	if sent := w.messages(8); len(sent) != 1 || !strings.Contains(sent[0], "Замін немає") {
		t.Errorf("unexpected message: %q", sent)
	}
}

func TestChannelOutage(t *testing.T) {
	w := newWorld(t)
	w.page, w.status = channelPost(20, 1), http.StatusTooManyRequests
	for range 5 {
		w.watch()
	}
	if sent := w.messages(100); len(sent) != 1 || !strings.Contains(sent[0], "Не вдається перевірити канал") {
		t.Errorf("the owner must hear about an outage once: %q", sent)
	}
	w.status, w.tables = http.StatusOK, []string{table(w.day, ours)}
	w.watch()
	if len(w.drafts(owner)) != 1 {
		t.Error("the post was lost during the outage")
	}
	if overview, err := w.List(t.Context(), owner); err != nil || overview.Problem != "" || overview.Checked == "" {
		t.Errorf("unexpected overview: %+v, %v", overview, err)
	}
}

func TestNewerPostWins(t *testing.T) {
	w := newWorld(t)
	w.page, w.tables = channelPost(30, 1), []string{table(w.day, ours)}
	w.watch()
	w.page, w.tables = channelPost(31, 1), []string{table(w.day, `["ТЕ-101","1-2","","Новіша","",""]`)}
	w.watch()
	publish := func(id string) error {
		draft, err := w.Get(t.Context(), owner, id)
		if err != nil {
			t.Fatal(err)
		}
		return w.Publish(t.Context(), owner, id, draft.Revision)
	}
	if err := publish("c31"); err != nil {
		t.Fatal(err)
	}
	if err := publish("c30"); !apperr.Is(err, apperr.Conflict) || w.lessons()[0].Subject != "Новіша" {
		t.Errorf("an older post replaced a newer one: %v", err)
	}
}

func TestOlderDraft(t *testing.T) {
	w := newWorld(t)
	saved := fmt.Sprintf(`{"date":%q,"confidence":0.9,"source":"https://t.me/test_channel/5","status":"pending","version":5,"notified":true,"preview_id":4,
		"replacements":[{"date":%[1]q,"group_name":"ТЕ-101","lesson_number":1,"new_subject":"Предмет","teacher":null,"room":null,"old_subject":null}]}`, w.day)
	if _, err := w.base.Pool.Exec(t.Context(), "INSERT INTO bot_state (key, value) VALUES ('channel_draft:test_channel:5', $1)", saved); err != nil {
		t.Fatal(err)
	}
	draft := w.drafts(owner)[0]
	if err := w.Publish(t.Context(), owner, draft.ID, draft.Revision); err != nil || w.lessons()[0].Subject != "Предмет" {
		t.Errorf("a draft from the previous version was not published: %v", err)
	}
}

type files struct{ err error }

func (f files) Photo(context.Context, string) ([]byte, error) {
	return bytes.Clone([]byte("\xff\xd8\xffphoto")), f.err
}

func (w *world) photo(actor students.Student, album string, message int) (bool, error) {
	return w.AddPhoto(w.t.Context(), actor, album, message, fmt.Sprintf("file-%d", message))
}

func (w *world) readPhotos(f files) {
	w.t.Helper()
	w.now = func() time.Time { return time.Now().Add(time.Minute) }
	if err := w.ReadPhotos(w.t.Context(), f); err != nil {
		w.t.Fatal(err)
	}
	w.now = time.Now
}

func TestPhotoAlbum(t *testing.T) {
	w := newWorld(t)
	if _, err := w.photo(member, "", 1); !apperr.Is(err, apperr.Forbidden) {
		t.Fatalf("a student uploaded a table: %v", err)
	}
	if first, err := w.photo(deputy, "album", 1); !first || err != nil {
		t.Fatal(first, err)
	}
	if first, err := w.photo(deputy, "album", 2); first || err != nil {
		t.Fatal(first, err)
	}
	if err := w.ReadPhotos(t.Context(), files{}); err != nil || w.asked != 0 {
		t.Fatalf("the album was read before all photos arrived: %v", err)
	}
	w.tables = []string{table(w.day, theirs), `{"date":null,"confidence":0.9,"tableReadable":true,"rows":[` + ours + `]}`}
	w.readPhotos(files{})
	w.readPhotos(files{})
	if w.asked != 2 || len(w.messages(7)) != 1 {
		t.Fatalf("%d requests, %d messages", w.asked, len(w.messages(7)))
	}
	if _, err := w.photo(deputy, "album", 3); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a late photo was accepted: %v", err)
	}

	draft := w.drafts(deputy)[0]
	known, err := w.schedule.Changes(t.Context(), deputy, w.day)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.schedule.SaveChanges(t.Context(), deputy, w.day, known.Revision, []schedule.Replacement{{Pair: 5, Subject: "Внесено вручну"}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Publish(t.Context(), deputy, draft.ID, draft.Revision); apperr.CodeOf(err) != "stale" {
		t.Errorf("a manual change was silently erased: %v", err)
	}
	if draft = w.drafts(deputy)[0]; draft.Existing != 1 || !strings.Contains(draft.HTML(), "повністю замінить") {
		t.Errorf("the draft does not warn about existing changes: %+v", draft)
	}
	fixed, err := w.Save(t.Context(), deputy, draft.ID, draft.Revision, w.day, []schedule.Replacement{{Pair: 1, Subject: "Виправлено"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := w.Publish(t.Context(), deputy, draft.ID, fixed.Revision); err != nil {
		t.Fatal(err)
	}
	if lessons := w.lessons(); len(lessons) != 1 || lessons[0].Subject != "Виправлено" {
		t.Errorf("unexpected lessons: %+v", lessons)
	}
	if err := w.Reject(t.Context(), deputy, draft.ID, fixed.Revision); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a published draft was rejected: %v", err)
	}
}

func TestPhotoWithoutDate(t *testing.T) {
	w := newWorld(t)
	w.tables = []string{`{"date":null,"confidence":0.9,"tableReadable":true,"rows":[` + ours + `]}`}
	if _, err := w.photo(deputy, "", 1); err != nil {
		t.Fatal(err)
	}
	w.readPhotos(files{})
	draft := w.drafts(deputy)[0]
	if draft.Problem == "" || strings.Contains(w.messages(7)[0], "iy:") {
		t.Errorf("a guessed date can be published at once: %+v", draft)
	}
	if err := w.Publish(t.Context(), deputy, draft.ID, draft.Revision); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("a guessed date was published: %v", err)
	}
	past, err := w.Save(t.Context(), deputy, draft.ID, draft.Revision, "2020-01-01", draft.Replacements)
	if err != nil || past.Problem == "" {
		t.Fatalf("a past date has no warning: %+v, %v", past, err)
	}
	if err := w.Publish(t.Context(), deputy, draft.ID, past.Revision); !apperr.Is(err, apperr.Conflict) {
		t.Errorf("published into the past: %v", err)
	}
	fixed, err := w.Save(t.Context(), deputy, draft.ID, past.Revision, w.day, draft.Replacements)
	if err != nil || fixed.Problem != "" {
		t.Fatalf("%+v, %v", fixed, err)
	}
	if err := w.Reject(t.Context(), deputy, draft.ID, fixed.Revision); err != nil || len(w.lessons()) != 0 || len(w.drafts(deputy)) != 0 {
		t.Errorf("the rejected draft left a trace: %v", err)
	}
}

func TestPhotoProblems(t *testing.T) {
	for name, tc := range map[string]struct {
		photos int
		table  string
		files  files
		want   string
	}{
		"too many":     {3, "", files{}, "не більше двох"},
		"no download":  {1, "", files{errors.New("https://api.telegram.org/file/botTOKEN")}, "Не вдалося завантажити"},
		"not a table":  {1, `{"tableReadable":false}`, files{}, "Не вдалося повністю прочитати"},
		"other groups": {1, table("2099-01-05", theirs), files{}, "замін на фото немає"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			w.tables = []string{tc.table}
			for message := range tc.photos {
				if _, err := w.photo(deputy, "album", message+1); err != nil {
					t.Fatal(err)
				}
			}
			w.readPhotos(tc.files)
			if sent := w.messages(7); len(sent) != 1 || !strings.Contains(sent[0], tc.want) || strings.Contains(sent[0], "TOKEN") {
				t.Errorf("unexpected answer: %q", sent)
			}
			if len(w.drafts(deputy)) != 0 {
				t.Error("a failed photo left a draft")
			}
		})
	}
}

func TestOnlyTelegramPhotosAreLoaded(t *testing.T) {
	page := `<div data-post="test_channel/1">`
	for _, address := range []string{"https://cdn4.telesco.pe/file/a", "https://evil.example/a", "http://cdn4.telesco.pe/b", "https://telesco.pe.evil.example/c"} {
		page += `<a class="tgme_widget_message_photo_wrap" style="background-image:url('` + address + `')"></a>`
	}
	posts := newChannelSite().posts(page+`<div data-post="other/2"><a class="tgme_widget_message_photo_wrap" style="background-image:url('https://cdn4.telesco.pe/z')"></a>`, "test_channel")
	if len(posts) != 1 || len(posts[0].photos) != 1 || posts[0].photos[0] != "https://cdn4.telesco.pe/file/a" {
		t.Errorf("unexpected posts: %+v", posts)
	}
}
