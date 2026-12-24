package bot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/admin"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/imports"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/notifications"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	token   = "123456:SYNTHETIC-TEST-TOKEN"
	secret  = "synthetic-webhook-secret-0123456789"
	ownerID = 100
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

type sent struct {
	Method string
	Chat   string
	Text   string
	Markup string
}

// buttons повертає дані всіх кнопок повідомлення.
func (s sent) buttons() []string {
	var markup struct {
		Rows [][]struct {
			Data string `json:"callback_data"`
		} `json:"inline_keyboard"`
	}
	_ = json.Unmarshal([]byte(s.Markup), &markup)
	var data []string
	for _, row := range markup.Rows {
		for _, item := range row {
			data = append(data, item.Data)
		}
	}
	return data
}

// fakeTelegram замінює Telegram: жодне повідомлення не виходить назовні.
type fakeTelegram struct {
	mutex sync.Mutex
	log   []sent
	fail  map[string]string // Відповідь-помилка для методу.
}

func (f *fakeTelegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseMultipartForm(1 << 20)
	method := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
	f.mutex.Lock()
	defer f.mutex.Unlock()
	f.log = append(f.log, sent{method, r.FormValue("chat_id"), r.FormValue("text"), r.FormValue("reply_markup")})
	if failure := f.fail[method]; failure != "" {
		var code struct {
			Code int `json:"error_code"`
		}
		_ = json.Unmarshal([]byte(failure), &code)
		w.WriteHeader(code.Code)
		fmt.Fprint(w, failure)
		return
	}
	if method == "sendMessage" || method == "editMessageText" {
		fmt.Fprint(w, `{"ok":true,"result":{"message_id":1,"date":1,"chat":{"id":1,"type":"private"}}}`)
		return
	}
	fmt.Fprint(w, `{"ok":true,"result":true}`)
}

type world struct {
	t        *testing.T
	telegram *fakeTelegram
	bot      *Bot
	update   int
}

// Фото координатора читається у фоні, а фото студента бот не розпізнає.
func TestReplacementPhoto(t *testing.T) {
	w := newWorld(t)
	w.register(ownerID, "Власник Бота")
	w.register(7, "Коваль Ольга")
	photo := func(id, message int) []sent {
		return w.play(fmt.Sprintf(`"message":{"message_id":%d,"date":1,"media_group_id":"a","from":{"id":%d,"first_name":"T"},"chat":{"id":%d,"type":"private"},
			"photo":[{"file_id":"small","width":1,"height":1},{"file_id":"large","width":9,"height":9}]}`, message, id, id))
	}
	if log := photo(ownerID, 1); len(log) != 1 || !strings.Contains(log[0].Text, "Читаю таблицю") {
		t.Errorf("unexpected answer: %+v", log)
	}
	if log := photo(ownerID, 2); len(log) != 0 {
		t.Errorf("the second photo of an album needs no answer: %+v", log)
	}
	photo(7, 3)
	var count int
	var value string
	if err := w.bot.Base.Pool.QueryRow(t.Context(), "SELECT count(*), max(value) FROM bot_state WHERE key LIKE 'photo_draft:%'").Scan(&count, &value); err != nil {
		t.Fatal(err)
	}
	if count != 1 || !strings.Contains(value, `"photos":["large","large"]`) {
		t.Errorf("%d drafts: %s", count, value)
	}
	log := w.play(fmt.Sprintf(`"callback_query":{"id":"1","from":{"id":%d,"first_name":"T"},"data":"iy:c1:0","message":{"message_id":5,"date":1,"chat":{"id":%[1]d,"type":"private"}}}`, ownerID))
	if len(log) != 1 || log[0].Method != "answerCallbackQuery" || !strings.Contains(log[0].Text, "вже оброблено") {
		t.Errorf("unexpected answer: %+v", log)
	}
}

func newWorld(t *testing.T) *world {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	telegram := &fakeTelegram{fail: map[string]string{}}
	server := httptest.NewServer(telegram)
	t.Cleanup(server.Close)
	store := catalog.NewStore(base)
	roster := students.NewService(base, ownerID, time.UTC)
	queues := queue.NewService(base, store, time.UTC, func(int32) {})
	if err := roster.EnsureOwner(t.Context(), []int64{ownerID}); err != nil {
		t.Fatal(err)
	}
	timetable := schedule.NewService(base, store, "ТЕСТ-1", time.UTC)
	b, err := New(Dependencies{
		Base: base, Students: roster, Queues: queues, Grades: grades.NewService(base, store, time.UTC),
		Schedule: timetable, Catalog: store, Admin: admin.NewService(base, roster, queues, store),
		Imports: imports.NewService(base, store, timetable, recognition.New(recognition.Settings{Provider: recognition.Gemini}, "ТЕСТ-1"), "ТЕСТ-1", "test_channel", ownerID, time.UTC), Polls: polls.NewService(base, time.UTC, 0),
		Token: token, Secret: secret, MiniAppURL: "https://queue.example/app/", Group: "ТЕСТ-1", Location: time.UTC, ServerURL: server.URL,
	})
	if err != nil {
		t.Fatal(err)
	}
	return &world{t: t, telegram: telegram, bot: b}
}

func (w *world) post(body, key string) int {
	w.t.Helper()
	request := httptest.NewRequest("POST", "/telegram/webhook", strings.NewReader(body))
	request.Header.Set(secretHeader, key)
	response := httptest.NewRecorder()
	w.bot.ServeHTTP(response, request)
	return response.Code
}

// play надсилає оновлення й повертає відповіді бота.
func (w *world) play(body string) []sent {
	w.t.Helper()
	w.telegram.mutex.Lock()
	w.telegram.log = nil
	w.telegram.mutex.Unlock()
	w.update++
	if code := w.post(fmt.Sprintf(`{"update_id":%d,%s}`, w.update, body), secret); code != http.StatusOK {
		w.t.Fatalf("webhook answered %d", code)
	}
	w.telegram.mutex.Lock()
	defer w.telegram.mutex.Unlock()
	return slices.Clone(w.telegram.log)
}

func (w *world) say(id int64, text string) sent {
	w.t.Helper()
	log := w.play(fmt.Sprintf(`"message":{"message_id":1,"date":1,"from":{"id":%d,"first_name":"T"},"chat":{"id":%d,"type":"private"},"text":%q}`, id, id, text))
	if len(log) == 0 {
		w.t.Fatalf("no answer to %q", text)
	}
	return log[len(log)-1]
}

// press натискає кнопку й повертає показаний екран та текст підтвердження.
func (w *world) press(id int64, data string) (screen sent, toast string) {
	w.t.Helper()
	if len(data) > 64 {
		w.t.Errorf("button data is too long: %s", data)
	}
	log := w.play(fmt.Sprintf(`"callback_query":{"id":"1","from":{"id":%d,"first_name":"T"},"data":%q,"message":{"message_id":5,"date":1,"chat":{"id":%d,"type":"private"}}}`, id, data, id))
	answers := 0
	for _, item := range log {
		if item.Method == "answerCallbackQuery" {
			answers++
			toast = item.Text
		} else {
			screen = item
		}
	}
	if answers != 1 {
		w.t.Errorf("%s: the button was answered %d times", data, answers)
	}
	return screen, toast
}

func find(t *testing.T, screen sent, prefix string) string {
	t.Helper()
	for _, data := range screen.buttons() {
		if strings.HasPrefix(data, prefix) {
			return data
		}
	}
	t.Fatalf("no button %q in %v", prefix, screen.buttons())
	return ""
}

func (w *world) register(id int64, name string) {
	w.t.Helper()
	w.say(id, "/start")
	if answer := w.say(id, name); !strings.Contains(answer.Text, "підгрупа") {
		w.t.Fatalf("registration failed: %+v", answer)
	}
	w.press(id, "sg:1")
}

func TestRegistration(t *testing.T) {
	w := newWorld(t)
	if answer := w.say(7, "/start@queue_bot"); !strings.Contains(answer.Text, "прізвище") {
		t.Fatalf("unexpected greeting: %s", answer.Text)
	}
	if answer := w.say(7, "<b>1</b>"); !strings.Contains(answer.Text, "⚠️") {
		t.Errorf("a bad name was accepted: %s", answer.Text)
	}
	if answer := w.say(7, "коваль ольга"); !slices.Contains(answer.buttons(), "sg:2") {
		t.Fatalf("subgroup was not requested: %+v", answer)
	}
	if screen, _ := w.press(7, "sg:2"); !strings.Contains(screen.Text, "Коваль Ольга") || !strings.Contains(screen.Text, "Підгрупа: 2") {
		t.Errorf("unexpected profile: %s", screen.Text)
	}
	for _, text := range []string{"/", "/unknown", "щось", "/start", "/menu", "/queue", "/grades", "/labs", "/today", "/tomorrow", "/week", "/remaining", "/polls",
		"/group", "/profile", "/app", "/help", "📓 Мої оцінки", "👤 Профіль"} {
		if answer := w.say(7, text); answer.Text == "" || strings.Contains(answer.Text, genericFailed) {
			t.Errorf("%s: %q", text, answer.Text)
		}
	}
}

// Сценарій: створення черги, запис одним натисканням, перегляд і вихід.
func TestQueueScenario(t *testing.T) {
	w := newWorld(t)
	w.register(7, "Коваль Ольга")
	w.register(8, "Мельник Павло")
	screen, _ := w.press(7, "ql")
	screen, _ = w.press(7, find(t, screen, "qn"))
	screen, _ = w.press(7, find(t, screen, "qn:1"))
	for strings.Contains(screen.Text, "викладача") {
		screen, _ = w.press(7, find(t, screen, "qn:1:1"))
	}
	screen, toast := w.press(7, find(t, screen, "qn:1:1:lesson"))
	if toast != "Чергу відкрито" {
		t.Fatalf("the queue was not created: %q", toast)
	}
	id := strings.TrimPrefix(find(t, screen, "qj:"), "qj:")

	if screen, _ = w.press(7, "qj:"+id); !strings.Contains(screen.Text, "Ваше місце: <b>№1") {
		t.Fatalf("not joined: %s", screen.Text)
	}
	if _, toast = w.press(7, "qj:"+id); !strings.Contains(toast, "уже є") {
		t.Errorf("joined twice: %q", toast)
	}

	// Другий студент обирає дві роботи та час.
	screen, _ = w.press(8, "qp:"+id)
	screen, _ = w.press(8, find(t, screen, "qp:"+id+":1"))
	screen, _ = w.press(8, find(t, screen, "qp:"+id+":3"))
	screen, _ = w.press(8, find(t, screen, "qm:"))
	screen, _ = w.press(8, find(t, screen, "qs:"+id+":3:20"))
	if !strings.Contains(screen.Text, "Ваше місце: <b>№2") || !strings.Contains(screen.Text, "ЛР 1, 2") || !strings.Contains(screen.Text, "Перед вами: 1") {
		t.Fatalf("unexpected card: %s", screen.Text)
	}

	w.register(9, "Ткач Іван")
	screen, _ = w.press(9, "qv:"+id)
	if screen, _ = w.press(9, find(t, screen, "qj:"+id+":5")); !strings.Contains(screen.Text, "Ваше місце: <b>№5") {
		t.Errorf("the chosen place was ignored: %s", screen.Text)
	}

	screen, _ = w.press(8, "q:"+id)
	leave := find(t, screen, "ask:qx:")
	question, _ := w.press(8, leave)
	screen, toast = w.press(8, find(t, question, "qx:"))
	if toast != "Ви вийшли з черги" || strings.Contains(screen.Text, "Мельник") {
		t.Errorf("not left: %q %s", toast, screen.Text)
	}
	if _, toast = w.press(8, find(t, question, "qx:")); toast == "Ви вийшли з черги" {
		t.Error("an old button worked twice")
	}
	if screen, _ = w.press(8, "h:1"); !strings.Contains(screen.Text, "Скасовано") {
		t.Errorf("history is empty: %s", screen.Text)
	}
}

func TestCoordinatorAndTurns(t *testing.T) {
	w := newWorld(t)
	w.register(ownerID, "Власник Бота")
	w.register(7, "Коваль Ольга")
	w.register(8, "Мельник Павло")
	screen, _ := w.press(7, "qn:1:1:lesson")
	id := strings.TrimPrefix(find(t, screen, "qj:"), "qj:")
	w.press(7, "qj:"+id)
	w.press(8, "qj:"+id)

	for _, data := range []string{"m:" + id, "mn:" + id, "ml:" + id + ":90", "mt:" + id + ":pause", "mr:" + id, "me:" + id + ":1"} {
		if _, toast := w.press(7, data); !strings.Contains(toast, "⚠️") {
			t.Errorf("%s is available to a student: %q", data, toast)
		}
	}
	screen, toast := w.press(ownerID, "mn:"+id)
	if toast != "Студента викликано" || !strings.Contains(screen.Text, "Зараз: <b>Коваль Ольга") {
		t.Fatalf("nobody was called: %q %s", toast, screen.Text)
	}
	screen, _ = w.press(7, "q:"+id)
	screen, _ = w.press(7, find(t, screen, "qa:"))
	if !strings.Contains(screen.Text, "Здає роботу") {
		t.Fatalf("the turn did not start: %s", screen.Text)
	}
	screen, _ = w.press(7, "qd:"+id)
	screen, toast = w.press(7, find(t, screen, "qc:"))
	if toast != "Зараховано" || strings.Contains(screen.Text, "Ваше місце") {
		t.Errorf("not credited: %q %s", toast, screen.Text)
	}
	if screen, _ = w.press(7, "l"); !strings.Contains(screen.Text, "✅1") {
		t.Errorf("progress is not updated: %s", screen.Text)
	}

	// Обмін бажаннями, дії над записом, пауза та архів.
	screen, _ = w.press(8, "qo:"+id)
	if screen, _ = w.press(8, find(t, screen, "qw:")); !strings.Contains(screen.Text, "⬆️") {
		t.Errorf("the wish is not shown: %s", screen.Text)
	}
	screen, _ = w.press(ownerID, "m:"+id)
	entry, _ := w.press(ownerID, find(t, screen, "me:"))
	question, _ := w.press(ownerID, find(t, entry, "ask:mc:"))
	if screen, _ = w.press(ownerID, find(t, question, "mc:")); strings.Contains(screen.Text, "Мельник") {
		t.Errorf("the student was not removed: %s", screen.Text)
	}
	if screen, _ = w.press(ownerID, "mt:"+id+":pause"); !strings.Contains(screen.Text, "Призупинено") {
		t.Errorf("not paused: %s", screen.Text)
	}
	if _, toast = w.press(ownerID, "mt:"+id+":archive"); toast != "Чергу архівовано" {
		t.Errorf("not archived: %q", toast)
	}
}

func TestSettingsAndDialogs(t *testing.T) {
	w := newWorld(t)
	w.register(7, "Коваль Ольга")
	if screen, _ := w.press(7, "ps:labs:1"); !slices.Contains(screen.buttons(), "ps:labs:0") {
		t.Errorf("the setting was not saved: %v", screen.buttons())
	}
	w.press(7, "pn")
	if answer := w.say(7, "Коваль Олена"); !strings.Contains(answer.Text, "Коваль Олена") {
		t.Errorf("not renamed: %s", answer.Text)
	}
	w.press(7, "pr")
	if answer := w.say(7, "Кнопка <не> працює"); !strings.Contains(answer.Text, "Дякуємо") {
		t.Errorf("the report was not sent: %s", answer.Text)
	}
	w.press(7, "pn")
	w.say(7, "/cancel")
	if answer := w.say(7, "Інше Ім'я"); !strings.Contains(answer.Text, "Не впізнав") {
		t.Errorf("a cancelled dialog is still active: %s", answer.Text)
	}
}

func TestStaleAndBrokenButtons(t *testing.T) {
	w := newWorld(t)
	if _, toast := w.press(7, "ql"); !strings.Contains(toast, "/start") {
		t.Errorf("an unregistered user got in: %q", toast)
	}
	w.register(7, "Коваль Ольга")
	for _, data := range []string{"old:1", "", "q", "q:x", "q:999", "qx:1", "qj:99", "so:1:2", "sa:none", "qa:1:none:ready", "ask:zz", "qn:1:9:lesson",
		"qp:1", "qs:1:zzzzzzzzzzzzzzzzzz:5", "mc:1:1:1:call"} {
		if _, toast := w.press(7, data); !strings.HasPrefix(toast, "⚠️") || strings.Contains(toast, genericFailed) {
			t.Errorf("%q: %q", data, toast)
		}
	}
}

func TestWebhook(t *testing.T) {
	w := newWorld(t)
	body := `{"update_id":1,"message":{"message_id":1,"date":1,"from":{"id":7},"chat":{"id":7,"type":"private"},"text":"/start"}}`
	for name, tc := range map[string]struct {
		body, key string
		want      int
	}{
		"no secret": {body, "", http.StatusForbidden}, "wrong secret": {body, secret + "x", http.StatusForbidden}, "bad body": {"{", secret, http.StatusBadRequest},
	} {
		if got := w.post(tc.body, tc.key); got != tc.want {
			t.Errorf("%s: %d", name, got)
		}
	}
	for range 3 { // Telegram повторює оновлення, якщо відповідь загубилася.
		if got := w.post(body, secret); got != http.StatusOK {
			t.Fatalf("status %d", got)
		}
	}
	if len(w.telegram.log) != 1 {
		t.Errorf("a repeated update was handled %d times", len(w.telegram.log))
	}
	group := `"message":{"message_id":1,"date":1,"from":{"id":7},"chat":{"id":-5,"type":"group"},"text":"/profile"}`
	if log := w.play(group); len(log) != 0 {
		t.Errorf("the bot answered in a group: %+v", log)
	}
}

func TestEditFallback(t *testing.T) {
	w := newWorld(t)
	w.register(7, "Коваль Ольга")
	w.telegram.fail["editMessageText"] = `{"ok":false,"error_code":400,"description":"Bad Request: message is not modified"}`
	if screen, _ := w.press(7, "p"); screen.Method != "editMessageText" {
		t.Errorf("an unchanged screen was sent again: %+v", screen)
	}
	w.telegram.fail["editMessageText"] = `{"ok":false,"error_code":400,"description":"Bad Request: message can't be edited"}`
	if screen, _ := w.press(7, "p"); screen.Method != "sendMessage" {
		t.Errorf("an old message was not replaced: %+v", screen)
	}
}

func TestSendErrors(t *testing.T) {
	w := newWorld(t)
	message := notifications.Message{TelegramID: 7, Body: "Текст"}
	w.telegram.fail["sendMessage"] = `{"ok":false,"error_code":429,"description":"Too Many Requests","parameters":{"retry_after":7}}`
	var delay notifications.Delay
	if err := w.bot.Send(t.Context(), message); !errors.As(err, &delay) || delay.After != 7*time.Second {
		t.Errorf("retry_after is ignored: %v", err)
	}
	w.telegram.fail["sendMessage"] = `{"ok":false,"error_code":403,"description":"Forbidden: bot was blocked by the user"}`
	if err := w.bot.Send(t.Context(), message); !errors.Is(err, notifications.ErrUnreachable) {
		t.Errorf("unexpected error: %v", err)
	}
	w.bot.ServerURL = "http://127.0.0.1:1"
	offline, err := New(w.bot.Dependencies)
	if err != nil {
		t.Fatal(err)
	}
	if err := offline.Send(context.Background(), message); err == nil || strings.Contains(err.Error(), "SYNTHETIC") {
		t.Errorf("the token leaked into an error: %v", err)
	}
}

func TestProposalButtons(t *testing.T) {
	w := newWorld(t)
	w.register(ownerID, "Власник Бота")
	w.register(7, "Коваль Ольга")
	ctx := t.Context()
	student, err := w.bot.Students.Viewer(ctx, 7)
	if err != nil {
		t.Fatal(err)
	}
	if err := w.bot.Admin.Propose(ctx, student, 0, "Новий предмет", "Вигаданий А.Б."); err != nil {
		t.Fatal(err)
	}
	rows, err := w.bot.Base.ListProposals(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("unexpected proposals: %v, %v", rows, err)
	}
	if _, toast := w.press(7, "cp:"+rows[0].ID+":1"); !strings.Contains(toast, "⚠️") {
		t.Errorf("a student decided on a proposal: %q", toast)
	}
	if screen, _ := w.press(ownerID, "cp:"+rows[0].ID+":1"); !strings.Contains(screen.Text, "Додано") {
		t.Errorf("not approved: %q", screen.Text)
	}
	if screen, _ := w.press(7, "qn"); !strings.Contains(screen.Markup, "Новий предмет") {
		t.Errorf("the new subject is not offered: %+v", screen)
	}
}

// Опитування в чаті групи: прив'язка, голос кнопкою, жодних особистих екранів.
func TestGroupPoll(t *testing.T) {
	w := newWorld(t)
	w.register(ownerID, "Власник Бота")
	w.register(7, "Коваль Ольга")
	ctx := t.Context()
	owner, err := w.bot.Students.Viewer(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	draft := polls.Draft{Question: "Коли консультація?", Options: []string{"Понеділок", "Середа"}, Group: true}
	if err := w.bot.Polls.Create(ctx, owner, draft); err == nil {
		t.Fatal("a poll was sent to an unknown chat")
	}
	say := func(id int, text string) []sent {
		return w.play(fmt.Sprintf(`"message":{"message_id":1,"date":1,"from":{"id":%d,"first_name":"T"},"chat":{"id":-1001,"type":"supergroup"},"text":%q}`, id, text))
	}
	if log := say(7, "/queue"); len(log) != 0 {
		t.Errorf("the bot answered in the group: %+v", log)
	}
	if log := say(7, "/link_group"); len(log) != 1 || log[0].Chat != "7" {
		t.Errorf("a student linked the chat: %+v", log)
	}
	if log := say(ownerID, "/link_group@queue_bot"); len(log) != 1 || log[0].Chat != "-1001" {
		t.Fatalf("not linked: %+v", log)
	}
	if err := w.bot.Polls.Create(ctx, owner, draft); err != nil {
		t.Fatal(err)
	}
	press := func(data string) []sent {
		return w.play(fmt.Sprintf(`"callback_query":{"id":"1","from":{"id":7,"first_name":"T"},"data":%q,"message":{"message_id":5,"date":1,"chat":{"id":-1001,"type":"supergroup"}}}`, data))
	}
	if log := press("g"); len(log) != 0 {
		t.Errorf("a private screen is available in the group: %+v", log)
	}
	id := find(t, w.say(7, "/polls"), "vo:")[len("vo:"):]
	log := press("v:" + id + ":1")
	if len(log) != 2 || log[0].Text != "Голос прийнято" || log[1].Chat != "-1001" || !strings.Contains(log[1].Text, "Проголосували: 1") {
		t.Fatalf("unexpected answer: %+v", log)
	}
	if strings.Contains(log[1].Text+log[1].Markup, "✅") || strings.Contains(log[1].Text, "Коваль") {
		t.Errorf("the group sees a personal choice: %+v", log[1])
	}
	if screen, _ := w.press(7, "vo:"+id); !strings.Contains(screen.Text, "100%") || !strings.Contains(screen.Text, "Коваль Ольга") {
		t.Errorf("no results after voting: %s", screen.Text)
	}
	if screen, _ := w.press(7, "vl"); !strings.Contains(screen.Markup, "Коли консультація?") {
		t.Errorf("the poll is not listed: %+v", screen)
	}
}

// Знімок до звернення бачить координатор, а текстове оголошення про заміну стає чернеткою.
func TestReportPhotoAndNotice(t *testing.T) {
	w := newWorld(t)
	w.register(ownerID, "Власник Бота")
	w.register(7, "Коваль Ольга")
	for _, id := range []int{7, ownerID} {
		w.say(int64(id), "/bug")
		log := w.play(fmt.Sprintf(`"message":{"message_id":9,"date":1,"from":{"id":%d,"first_name":"T"},"chat":{"id":%[1]d,"type":"private"},
			"caption":"Кнопка не працює","photo":[{"file_id":"screen","width":1,"height":1}]}`, id))
		if len(log) != 1 || !strings.Contains(log[0].Text, "Звернення передано") {
			t.Fatalf("unexpected answer: %+v", log)
		}
	}
	log := w.play(`"callback_query":{"id":"1","from":{"id":100,"first_name":"T"},"data":"rp:1","message":{"message_id":5,"date":1,"chat":{"id":100,"type":"private"}}}`)
	if len(log) != 2 || log[0].Method != "sendPhoto" || log[0].Chat != "100" {
		t.Errorf("the photo was not shown: %+v", log)
	}
	if _, toast := w.press(7, "rp:1"); !strings.Contains(toast, "⚠️") {
		t.Errorf("a student saw the report: %q", toast)
	}

	// Допис переслано наступного дня: «завтра» рахуємо від дня, коли його написали.
	_, err := w.bot.Base.Pool.Exec(t.Context(), `INSERT INTO schedule_lessons (day_key, week_type, pair, position, subject, teacher, room, lessons, start_time, end_time, note)
		SELECT 'tuesday', week, 1, 0, 'Тестовий модуль Бета', 'Макетний В.С.', '201', '1-2', '08:30', '09:50', '' FROM unnest(ARRAY['numerator', 'denominator']) AS week`)
	if err != nil {
		t.Fatal(err)
	}
	written := time.Now().AddDate(0, 0, 3)
	notice := fmt.Sprintf(`"message":{"message_id":10,"date":%d,"from":{"id":%%d,"first_name":"T"},"chat":{"id":%%[1]d,"type":"private"},
		"forward_origin":{"type":"hidden_user","date":%d,"sender_user_name":"T"},"text":"Завтра 4 пара за розкладом 1 пари вівторка"}`, written.AddDate(0, 0, 1).Unix(), written.Unix())
	if log := w.play(fmt.Sprintf(notice, 7)); len(log) != 1 || !strings.Contains(log[0].Text, "Не впізнав") {
		t.Errorf("a student sent a notice: %+v", log)
	}
	if log := w.play(fmt.Sprintf(notice, ownerID)); len(log) != 0 {
		t.Errorf("unexpected answer: %+v", log)
	}
	owner, err := w.bot.Students.Viewer(t.Context(), ownerID)
	if err != nil {
		t.Fatal(err)
	}
	overview, err := w.bot.Imports.List(t.Context(), owner)
	if err != nil || len(overview.Drafts) != 1 {
		t.Fatalf("unexpected drafts: %+v, %v", overview, err)
	}
	draft := overview.Drafts[0]
	if draft.Date != written.UTC().AddDate(0, 0, 1).Format(time.DateOnly) || draft.Replacements[0].Pair != 4 || draft.Replacements[0].Subject != "Тестовий модуль Бета" {
		t.Errorf("unexpected draft: %+v", draft)
	}
}
