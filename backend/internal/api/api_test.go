package api

import (
	"bufio"
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/getkin/kin-openapi/openapi3filter"
	"github.com/getkin/kin-openapi/routers"
	"github.com/getkin/kin-openapi/routers/gorillamux"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/admin"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/auth"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/imports"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/recognition"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	botToken = "123456:SYNTHETIC-TEST-TOKEN"
	origin   = "https://queue.example"
	ownerID  = 100
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

func initData(telegramID int64, at time.Time) string {
	user := fmt.Sprintf(`{"id":%d}`, telegramID)
	mac := func(key, message string) string {
		h := hmac.New(sha256.New, []byte(key))
		h.Write([]byte(message))
		return string(h.Sum(nil))
	}
	stamp := fmt.Sprint(at.Unix())
	hash := hex.EncodeToString([]byte(mac(mac("WebAppData", botToken), "auth_date="+stamp+"\nuser="+user)))
	return url.Values{"auth_date": {stamp}, "user": {user}, "hash": {hash}}.Encode()
}

// app — справжній маршрутизатор із PostgreSQL. Кожну відповідь звіряємо з OpenAPI.
type app struct {
	base     *database.DB
	t        *testing.T
	handler  http.Handler
	contract routers.Router
	events   *Hub
	files    *chatFiles
}

// chatFiles замінює чат Telegram.
type chatFiles struct{ sent []string }

func (f *chatFiles) SendFile(_ context.Context, _ int64, name string, content []byte) error {
	f.sent = append(f.sent, name+":"+string(content))
	return nil
}

func (f *chatFiles) UploadPhoto(_ context.Context, _ int64, _ []byte) (int, string, error) {
	f.sent = append(f.sent, "photo")
	return len(f.sent), "file", nil
}

func loadContract(t *testing.T) *openapi3.T {
	t.Helper()
	document, err := openapi3.NewLoader().LoadFromFile("../../../contracts/openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if err := document.Validate(t.Context()); err != nil {
		t.Fatal(err)
	}
	return document
}

func newApp(t *testing.T) *app {
	t.Helper()
	base := testdb.New(t)
	testdb.SeedCatalog(t, base)
	events := NewHub()
	store := catalog.NewStore(base)
	roster := students.NewService(base, ownerID, time.UTC)
	queues := queue.NewService(base, store, time.UTC, events.Publish)
	if err := roster.EnsureOwner(t.Context(), []int64{ownerID}); err != nil {
		t.Fatal(err)
	}
	contract, err := gorillamux.NewRouter(loadContract(t))
	if err != nil {
		t.Fatal(err)
	}
	timetable := schedule.NewService(base, store, "ТЕСТ-1", time.UTC)
	files := &chatFiles{}
	sessions := auth.NewService(base, botToken)
	return &app{t: t, base: base, files: files, contract: contract, events: events, handler: NewRouter(Dependencies{
		Ready: base.Ready, Auth: sessions, Browser: auth.NewBrowser(sessions, "42", "synthetic-secret", origin), Students: roster, Queues: queues,
		Grades: grades.NewService(base, store, time.UTC), Schedule: timetable,
		Catalog: store, Admin: admin.NewService(base, roster, queues, store),
		Imports: imports.NewService(base, store, timetable, recognition.New(recognition.Settings{Provider: recognition.Gemini}, "ТЕСТ-1"), "ТЕСТ-1", "test_channel", ownerID, time.UTC), Files: files, Polls: polls.NewService(base, time.UTC, 0), Events: events, Origin: origin, Group: "ТЕСТ-1",
		Web: fstest.MapFS{"index.html": {Data: []byte("<title>app</title>")}, "assets/a.js": {Data: []byte("1")}},
	})}
}

// user надсилає запити з підписаним initData, як Mini App без cookie.
type user struct {
	*app
	id int64
}

func (a *app) as(id int64) user { return user{a, id} }

func (u user) send(method, path string, body any) *httptest.ResponseRecorder {
	u.t.Helper()
	raw, binary := body.([]byte)
	if !binary && body != nil {
		raw, _ = json.Marshal(body)
	}
	request := httptest.NewRequest(method, origin+path, bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	if binary {
		request.Header.Set("Content-Type", "application/octet-stream")
	}
	if u.id != 0 {
		request.Header.Set("Authorization", "tma "+initData(u.id, time.Now()))
	}
	response := httptest.NewRecorder()
	u.handler.ServeHTTP(response, request)
	u.checkContract(request, raw, response)
	return response
}

func (a *app) checkContract(request *http.Request, body []byte, response *httptest.ResponseRecorder) {
	a.t.Helper()
	path := request.Clone(context.Background())
	path.URL = &url.URL{Path: request.URL.Path, RawQuery: request.URL.RawQuery}
	route, params, err := a.contract.FindRoute(path)
	if err != nil {
		a.t.Fatalf("%s %s is not in the contract: %v", request.Method, request.URL.Path, err)
	}
	path.Body = io.NopCloser(bytes.NewReader(body))
	input := &openapi3filter.RequestValidationInput{Request: path, PathParams: params, Route: route,
		Options: &openapi3filter.Options{AuthenticationFunc: openapi3filter.NoopAuthenticationFunc}}
	if response.Code < 300 {
		if err := openapi3filter.ValidateRequest(a.t.Context(), input); err != nil {
			a.t.Errorf("request differs from the contract: %v", err)
		}
	}
	err = openapi3filter.ValidateResponse(a.t.Context(), &openapi3filter.ResponseValidationInput{
		RequestValidationInput: input, Status: response.Code, Header: response.Header(), Body: io.NopCloser(bytes.NewReader(response.Body.Bytes()))})
	if err != nil {
		a.t.Errorf("%s %s: response differs from the contract: %v", request.Method, request.URL.Path, err)
	}
}

// call очікує успіх і повертає розібрану відповідь.
func call[T any](u user, method, path string, body any) T {
	u.t.Helper()
	response := u.send(method, path, body)
	var result T
	if response.Code >= 300 {
		u.t.Fatalf("%s %s: %d %s", method, path, response.Code, response.Body)
	}
	if response.Code != http.StatusNoContent {
		if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil {
			u.t.Fatal(err)
		}
	}
	return result
}

func (u user) refused(status int, method, path string, body any) {
	u.t.Helper()
	if response := u.send(method, path, body); response.Code != status {
		u.t.Errorf("%s %s: status %d, want %d: %s", method, path, response.Code, status, response.Body)
	}
}

func (a *app) register(id int64, name string) user {
	a.t.Helper()
	u := a.as(id)
	call[profile](u, "POST", "/api/me", nameRequest{name})
	return u
}

type object = map[string]any

// Сценарій: координатор створює чергу, студенти записуються, бачать порядок і виходять.
func TestQueueScenario(t *testing.T) {
	a := newApp(t)
	a.as(7).refused(http.StatusForbidden, "GET", "/api/me", nil)
	boss, first, second := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга"), a.register(8, "Мельник Павло")

	created := call[queue.Queue](boss, "POST", "/api/queues", object{"subjectId": 1, "teacherId": 1, "type": "lesson"})
	path := fmt.Sprintf("/api/queues/%d", created.ID)
	join := object{"labs": created.Suggested.Labs, "minutes": created.Suggested.Minutes}
	joined := call[queue.Queue](first, "POST", path+"/entries", join)
	first.refused(http.StatusConflict, "POST", path+"/entries", join)
	call[queue.Queue](second, "POST", path+"/entries", join)

	list := call[[]queue.Queue](second, "GET", "/api/queues", nil)
	if len(list) != 1 || list[0].Ahead != 1 || list[0].Mine.Position != 2 {
		t.Fatalf("unexpected list: %+v", list)
	}
	entry := func(id int32, action string) string { return fmt.Sprintf("/api/queue-entries/%d/%s", id, action) }
	reference := object{"queueId": created.ID, "revision": joined.Mine.Revision}
	second.refused(http.StatusConflict, "POST", entry(joined.Mine.ID, "leave"), reference) // Чужий запис.
	second.refused(http.StatusForbidden, "POST", entry(joined.Mine.ID, "command"),
		object{"queueId": created.ID, "revision": joined.Mine.Revision, "command": "remove"})
	left := call[queue.Queue](first, "POST", entry(joined.Mine.ID, "leave"), reference)
	if left.Mine != nil || left.Count != 1 {
		t.Errorf("unexpected queue after leaving: %+v", left)
	}
	if history := call[historyResponse](first, "GET", "/api/queue-entries?page=1", nil); len(history.Items) != 1 || history.More {
		t.Errorf("unexpected history: %+v", history)
	}

	called := call[queue.Queue](boss, "POST", path+"/next", nil)
	if called.Lesson == nil || called.Lesson.Current != "Мельник Павло" {
		t.Fatalf("nobody was called: %+v", called.Lesson)
	}
	mine := call[queue.Queue](second, "GET", path, nil)
	serving := call[queue.Queue](second, "POST", "/api/turns", object{"token": mine.Lesson.Token, "action": "ready"})
	if serving.Mine.Status != queue.InProgress {
		t.Errorf("status = %s", serving.Mine.Status)
	}
	done := call[queue.Queue](second, "POST", entry(serving.Mine.ID, "complete"),
		object{"queueId": created.ID, "revision": serving.Mine.Revision, "labs": serving.Mine.Labs})
	if done.Mine != nil || !done.Labs[0].Done {
		t.Errorf("the work was not credited: %+v", done)
	}
	if progress := call[grades.Progress](second, "GET", "/api/labs", nil); progress.Done != 1 {
		t.Errorf("unexpected progress: %+v", progress)
	}
	call[any](boss, "POST", path+"/state", object{"action": "archive"})
	first.refused(http.StatusNotFound, "GET", path, nil)
}

func TestReadEndpoints(t *testing.T) {
	a := newApp(t)
	boss := a.register(ownerID, "Власник Бота")
	student := a.register(7, "Коваль Ольга")
	for _, path := range []string{"/api/me", "/api/groups/me", "/api/subjects", "/api/schedule?week=1", "/api/labs", "/api/grades",
		"/api/queues", "/api/queue-entries", "/api/swaps"} {
		call[any](student, "GET", path, nil)
	}
	for _, path := range []string{"/api/admin/students", "/api/admin/log", "/api/admin/reports"} {
		call[any](boss, "GET", path, nil)
		student.refused(http.StatusForbidden, "GET", path, nil)
	}
	student.refused(http.StatusBadRequest, "GET", "/api/schedule?week=99", nil)
	student.refused(http.StatusBadRequest, "GET", "/api/grades?period=x", nil)
}

func TestProfileAndGrades(t *testing.T) {
	a := newApp(t)
	student, other := a.register(7, "Коваль Ольга"), a.register(8, "Мельник Павло")
	if got := call[profile](student, "PATCH", "/api/me", object{"subgroup": 2}); got.Subgroup != 2 {
		t.Errorf("unexpected profile: %+v", got)
	}
	if got := call[settings](student, "PATCH", "/api/settings", object{"labs": true}); !got.Labs {
		t.Errorf("unexpected settings: %+v", got)
	}
	grade := object{"subject": "тестовиймодульальфа", "kind": "lab", "number": 1, "part": 1, "grade": 4, "revision": nil}
	call[grades.Journal](student, "PUT", "/api/grades", grade)
	if body := other.send("GET", "/api/grades", nil).Body.String(); strings.Contains(body, `"grade":4`) {
		t.Error("another student sees a private grade")
	}
	grade["userId"] = 1 // Чужого студента вказати неможливо: такого поля немає.
	other.refused(http.StatusBadRequest, "PUT", "/api/grades", grade)
	student.refused(http.StatusForbidden, "PUT", "/api/semesters/control", object{"subject": "тестовиймодульальфа", "control": "exam"})
}

func TestAdminActions(t *testing.T) {
	a := newApp(t)
	boss, student := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга")
	queued := call[queue.Queue](boss, "POST", "/api/queues", object{"subjectId": 1, "teacherId": 1, "type": "lesson"})
	path := fmt.Sprintf("/api/queues/%d", queued.ID)
	call[queue.Queue](student, "POST", path+"/entries", object{"labs": []int{1}, "minutes": 20})
	find := func(name string) admin.Person {
		t.Helper()
		for _, person := range call[[]admin.Person](boss, "GET", "/api/admin/students", nil) {
			if person.Name == name {
				return person
			}
		}
		t.Fatalf("%s is missing", name)
		return admin.Person{}
	}
	target := fmt.Sprintf("/api/admin/students/%d", find("Коваль Ольга").ID)
	boss.refused(http.StatusConflict, "DELETE", target, nil) // Студент ще в черзі.
	call[any](boss, "POST", target+"/ban", object{"days": 3})
	student.refused(http.StatusForbidden, "GET", "/api/me", nil)
	if left := call[queue.Queue](boss, "GET", path, nil); left.Count != 0 {
		t.Error("a banned student still holds a place")
	}
	call[any](boss, "DELETE", target+"/ban", nil)
	call[any](boss, "PATCH", target, nameRequest{"Коваль Олена"})
	call[any](boss, "PUT", fmt.Sprintf("/api/admin/coordinators/%d", find("Коваль Олена").ID), object{"enabled": true, "role": "headman"})
	boss.refused(http.StatusConflict, "POST", target+"/ban", object{"days": 0}) // Координатора заблокувати не можна.
	student.refused(http.StatusForbidden, "PUT", fmt.Sprintf("/api/admin/coordinators/%d", find("Власник Бота").ID), object{"enabled": false})
	student.refused(http.StatusConflict, "POST", fmt.Sprintf("/api/admin/students/%d/ban", find("Власник Бота").ID), object{"days": 1})
	student.refused(http.StatusForbidden, "PUT", "/api/admin/maintenance", object{"enabled": true})

	call[any](boss, "POST", "/api/admin/students", nameRequest{"Новий Студент"})
	call[any](boss, "DELETE", fmt.Sprintf("/api/admin/students/%d", find("Новий Студент").ID), nil)
	call[any](boss, "PUT", "/api/admin/labs", object{"subjectId": 1, "number": 4, "title": "Нова", "minMinutes": 0, "maxMinutes": 30})
	if labs := call[queue.Queue](boss, "GET", path, nil).Labs; len(labs) != 4 {
		t.Errorf("the new lab is not visible: %+v", labs)
	}
	call[any](boss, "DELETE", "/api/admin/labs/1/4", nil)
	boss.refused(http.StatusNotFound, "DELETE", "/api/admin/labs/1/4", nil)

	call[any](student, "POST", "/api/reports", object{"text": "Не бачу кнопки"})
	report := call[[]admin.Report](boss, "GET", "/api/admin/reports", nil)[0]
	call[any](boss, "POST", fmt.Sprintf("/api/admin/reports/%d/close", report.ID), object{"reply": "Виправлено"})
	guest := a.register(12, "Гість Іван")
	call[any](boss, "PUT", "/api/admin/maintenance", object{"enabled": true, "until": "20:15", "notify": true})
	if response := guest.send("GET", "/api/me", nil); !strings.Contains(response.Body.String(), "до 20:15") {
		t.Errorf("the end of maintenance is not shown: %s", response.Body)
	}
	boss.refused(http.StatusBadRequest, "PUT", "/api/admin/maintenance", object{"enabled": true, "until": "пізніше"})
	call[any](boss, "PUT", "/api/admin/maintenance", object{"enabled": false})
	student.refused(http.StatusForbidden, "POST", "/api/admin/announcements", object{"text": "Привіт"})
	boss.refused(http.StatusBadRequest, "POST", "/api/admin/announcements", object{"text": " "})
	call[any](boss, "POST", "/api/admin/announcements", object{"text": "Збори <о 15:00>"})
	var announced, about int
	if err := a.base.Pool.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE body LIKE '%&lt;о 15:00&gt;%'), count(*) FILTER (WHERE body LIKE '%Технічні роботи%')
		FROM notifications WHERE telegram_id = 7`).Scan(&announced, &about); err != nil || announced != 1 || about != 1 {
		t.Errorf("%d announcements, %d notices, %v", announced, about, err)
	}
	if events := call[[]admin.Event](boss, "GET", "/api/admin/log", nil); len(events) < 8 {
		t.Errorf("actions are not logged: %d", len(events))
	}
}

func TestSubjectsAndProposals(t *testing.T) {
	a := newApp(t)
	boss, student := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга")
	queued := call[queue.Queue](boss, "POST", "/api/queues", object{"subjectId": 1, "teacherId": 1, "type": "lesson"})
	call[any](student, "POST", "/api/proposals", object{"subjectId": 0, "subject": "Новий предмет", "teacher": "Вигаданий А.Б."})
	call[any](student, "POST", "/api/proposals", object{"subjectId": 1, "subject": "", "teacher": "Вигаданий А.Б."})
	student.refused(http.StatusBadRequest, "POST", "/api/proposals", object{"subjectId": 0, "subject": "", "teacher": "Вигаданий А.Б."})
	student.refused(http.StatusForbidden, "GET", "/api/admin/proposals", nil)
	proposals := call[[]admin.Proposal](boss, "GET", "/api/admin/proposals", nil)
	if len(proposals) != 2 {
		t.Fatalf("unexpected proposals: %+v", proposals)
	}
	for _, proposal := range proposals {
		student.refused(http.StatusForbidden, "POST", "/api/admin/proposals/"+proposal.ID, object{"approve": true})
		call[any](boss, "POST", "/api/admin/proposals/"+proposal.ID, object{"approve": true})
		boss.refused(http.StatusConflict, "POST", "/api/admin/proposals/"+proposal.ID, object{"approve": false})
	}
	subjects := call[[]subject](student, "GET", "/api/subjects", nil)
	if last := subjects[len(subjects)-1]; last.Name != "Новий предмет" || subjects[0].Teachers[len(subjects[0].Teachers)-1].Name != "Вигаданий А.Б." {
		t.Fatalf("proposals were not applied: %+v", subjects)
	}

	call[any](boss, "POST", "/api/admin/subjects", object{"name": "Ще предмет", "teacher": "Макетний В.С."})
	call[any](boss, "POST", "/api/admin/subjects/1/teachers", nameRequest{"Новий В.Г."})
	call[any](boss, "PATCH", "/api/admin/subjects/1", nameRequest{"Інша назва"})
	boss.refused(http.StatusConflict, "DELETE", "/api/admin/subjects/1/teachers/1", nil) // До викладача відкрито чергу.
	boss.refused(http.StatusConflict, "DELETE", "/api/admin/subjects/1", nil)
	call[any](boss, "PATCH", "/api/admin/subjects/1", object{"archived": true})
	student.refused(http.StatusNotFound, "GET", fmt.Sprintf("/api/queues/%d", queued.ID), nil)
	student.refused(http.StatusConflict, "POST", "/api/queues", object{"subjectId": 1, "teacherId": 1, "type": "lesson"})
	call[any](boss, "PATCH", "/api/admin/subjects/1", object{"archived": false})
	call[queue.Queue](student, "POST", "/api/queues", object{"subjectId": 1, "teacherId": 1, "type": "lesson"})
	call[any](boss, "PATCH", "/api/admin/subjects/2", object{"archived": true})
	call[any](boss, "DELETE", "/api/admin/subjects/2", nil)
	call[any](boss, "PUT", "/api/admin/remaining", object{"subject": "Інша назва", "count": 5})
	if rows := call[[]schedule.Remaining](student, "GET", "/api/schedule/remaining", nil); len(rows) != 1 || *rows[0].Count != 5 {
		t.Errorf("unexpected lessons: %+v", rows)
	}
	student.refused(http.StatusForbidden, "PUT", "/api/admin/remaining", object{"subject": "Інша назва", "count": 5})
	for _, request := range [][2]string{{"POST", "/api/admin/subjects"}, {"POST", "/api/admin/subjects/1/teachers"}, {"PATCH", "/api/admin/subjects/1"}} {
		body := object{"name": "Предмет"}
		if request[1] == "/api/admin/subjects" {
			body["teacher"] = "Макетний В.С."
		}
		student.refused(http.StatusForbidden, request[0], request[1], body)
	}
	student.refused(http.StatusForbidden, "DELETE", "/api/admin/subjects/1", nil)
	student.refused(http.StatusForbidden, "DELETE", "/api/admin/subjects/1/teachers/1", nil)
}

func TestTimetableFileAndPhotoUpload(t *testing.T) {
	a := newApp(t)
	boss, student := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга")
	table := call[schedule.Timetable](boss, "GET", "/api/admin/timetable", nil)
	lesson := object{"pair": 2, "subject": "Тестовий модуль Бета", "teacher": "Макетний В.С.", "room": "201"}
	file := object{"revision": table.Revision, "days": object{
		"monday": []object{lesson}, "friday": object{"regular": []object{}, "numerator": []object{lesson, lesson}},
	}}
	student.refused(http.StatusForbidden, "PUT", "/api/admin/timetable/file", file)
	saved := call[schedule.Timetable](boss, "PUT", "/api/admin/timetable/file", file)
	if len(saved.Lessons) != 4 || saved.Lessons[0].Teachers[0].Room != "201" {
		t.Fatalf("unexpected timetable: %+v", saved)
	}
	boss.refused(http.StatusConflict, "PUT", "/api/admin/timetable/file", file) // Розклад відтоді змінився.
	for name, days := range map[string]object{
		"no lessons": {}, "unknown day": {"someday": []object{lesson}}, "bad pair": {"monday": []object{{"pair": 99, "subject": "Х"}}},
		"bad week": {"monday": object{"weekly": []object{lesson}}}, "not a list": {"monday": "Х"}, "no subject": {"monday": []object{{"pair": 1}}},
	} {
		if response := boss.send("PUT", "/api/admin/timetable/file", object{"revision": saved.Revision, "days": days}); response.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", name, response.Code)
		}
	}
	student.refused(http.StatusForbidden, "POST", "/api/admin/timetable/file", nil)
	call[any](boss, "POST", "/api/admin/timetable/file", nil)
	content, _ := strings.CutPrefix(a.files.sent[0], "schedule.json:")
	days := object{}
	if err := json.Unmarshal([]byte(content), &days); err != nil {
		t.Fatal(err)
	}
	if again := call[schedule.Timetable](boss, "PUT", "/api/admin/timetable/file", object{"revision": saved.Revision, "days": days}); again.Revision != saved.Revision {
		t.Errorf("the exported file changes the timetable: %+v", again)
	}

	photo := append([]byte("\xff\xd8\xff\xe0"), make([]byte, 100)...)
	student.refused(http.StatusForbidden, "POST", "/api/admin/imports/photos", photo)
	boss.refused(http.StatusBadRequest, "POST", "/api/admin/imports/photos", []byte("not a photo"))
	boss.refused(http.StatusBadRequest, "POST", "/api/admin/imports/photos", append(photo, make([]byte, maxPhoto)...))
	for range 2 {
		call[any](boss, "POST", "/api/admin/imports/photos?album=a", photo)
	}
	var drafts int
	if err := a.base.Pool.QueryRow(t.Context(), "SELECT count(*) FROM bot_state WHERE key LIKE 'photo_draft:%'").Scan(&drafts); err != nil || drafts != 1 {
		t.Errorf("%d drafts, %v", drafts, err)
	}
}

func TestPolls(t *testing.T) {
	a := newApp(t)
	boss, student := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга")
	draft := object{"question": "Коли зручно?", "options": []string{"Зранку", "Ввечері"}, "anonymous": true, "multiple": false, "group": false, "minutes": 60}
	student.refused(http.StatusForbidden, "POST", "/api/admin/polls", draft)
	call[any](boss, "POST", "/api/admin/polls", draft)
	list := call[[]polls.Poll](student, "GET", "/api/polls", nil)
	if len(list) != 1 || !list[0].Active || list[0].Results || list[0].ClosesAt == nil {
		t.Fatalf("unexpected polls: %+v", list)
	}
	path := fmt.Sprintf("/api/polls/%d/vote", list[0].ID)
	if voted := call[polls.Poll](student, "POST", path, object{"option": 1}); !voted.Options[1].Mine || voted.Total != 1 {
		t.Errorf("unexpected vote: %+v", voted)
	}
	student.refused(http.StatusBadRequest, "POST", path, object{"option": 2})
	student.refused(http.StatusForbidden, "POST", fmt.Sprintf("/api/admin/polls/%d/close", list[0].ID), nil)
	call[any](boss, "POST", fmt.Sprintf("/api/admin/polls/%d/close", list[0].ID), nil)
	student.refused(http.StatusConflict, "POST", path, object{"option": 0})
}

func TestTimetableEditing(t *testing.T) {
	a := newApp(t)
	boss, student := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга")
	table := call[schedule.Timetable](boss, "GET", "/api/admin/timetable", nil)
	slot := object{"revision": table.Revision, "day": "monday", "weeks": []string{"numerator", "denominator"}, "pair": 2,
		"lessons": []object{{"subject": "Алгоритми", "note": "", "teachers": []object{{"name": "Макетний В.С.", "room": "201"}}}}}
	if saved := call[schedule.Timetable](boss, "PUT", "/api/admin/timetable", slot); len(saved.Lessons) != 2 || saved.Revision == table.Revision {
		t.Errorf("unexpected timetable: %+v", saved)
	}
	boss.refused(http.StatusConflict, "PUT", "/api/admin/timetable", slot)

	date := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	path := "/api/admin/replacements/" + date
	day := call[schedule.Changes](boss, "GET", path, nil)
	body := object{"revision": day.Revision, "replacements": []object{{"pair": 3, "time": "", "subject": "Заміна", "teacher": "", "room": "", "note": ""}}}
	if saved := call[schedule.Changes](boss, "PUT", path, body); len(saved.Replacements) != 1 {
		t.Errorf("unexpected changes: %+v", saved)
	}
	call[[]schedule.ChangedDay](boss, "GET", "/api/admin/replacements", nil)
	call[any](boss, "POST", "/api/admin/schedule/"+date+"/announce", nil)

	saturday := call[[]schedule.Saturday](boss, "GET", "/api/admin/saturdays", nil)[1].Date
	call[any](boss, "PUT", "/api/admin/saturdays/"+saturday, object{"day": "monday", "week": "", "pairs": 0})
	boss.refused(http.StatusBadRequest, "GET", "/api/admin/replacements/tomorrow", nil)
	for _, path := range []string{"/api/admin/timetable", "/api/admin/replacements", path, "/api/admin/saturdays"} {
		student.refused(http.StatusForbidden, "GET", path, nil)
	}
	student.refused(http.StatusForbidden, "PUT", path, body)
	student.refused(http.StatusForbidden, "POST", "/api/admin/schedule/"+date+"/announce", nil)
}

func TestImportDrafts(t *testing.T) {
	a := newApp(t)
	boss, student := a.register(ownerID, "Власник Бота"), a.register(7, "Коваль Ольга")
	date := time.Now().UTC().AddDate(0, 0, 7).Format(time.DateOnly)
	for post := 1; post <= 2; post++ {
		saved := fmt.Sprintf(`{"status":"pending","date":%q,"source":"https://t.me/test_channel/%d","replacements":[{"lesson_number":1,"new_subject":"Предмет"}]}`, date, post)
		if _, err := a.base.Pool.Exec(t.Context(), "INSERT INTO bot_state (key, value) VALUES ($1, $2)", fmt.Sprintf("channel_draft:test_channel:%d", post), saved); err != nil {
			t.Fatal(err)
		}
	}
	overview := call[imports.Overview](boss, "GET", "/api/admin/imports", nil)
	if len(overview.Drafts) != 2 {
		t.Fatalf("unexpected drafts: %+v", overview)
	}
	change := object{"pair": 2, "time": "", "subject": "Виправлено", "teacher": "", "room": "", "note": ""}
	draft := call[imports.Import](boss, "PUT", "/api/admin/imports/c1", object{"revision": overview.Drafts[0].Revision, "date": date, "replacements": []object{change}})
	call[any](boss, "POST", "/api/admin/imports/c2/reject", object{"revision": overview.Drafts[1].Revision})
	student.refused(http.StatusForbidden, "POST", "/api/admin/imports/c1/publish", object{"revision": draft.Revision})
	boss.refused(http.StatusConflict, "POST", "/api/admin/imports/c1/publish", object{"revision": "old"})
	call[any](boss, "POST", "/api/admin/imports/c1/publish", object{"revision": draft.Revision})
	boss.refused(http.StatusConflict, "POST", "/api/admin/imports/c1/publish", object{"revision": draft.Revision})
	boss.refused(http.StatusNotFound, "POST", "/api/admin/imports/x/publish", object{"revision": ""})
	student.refused(http.StatusForbidden, "GET", "/api/admin/imports", nil)
	student.refused(http.StatusForbidden, "PUT", "/api/admin/imports/c1", object{"revision": "", "date": date, "replacements": []object{}})
}

func TestAuthentication(t *testing.T) {
	a := newApp(t)
	a.register(7, "Коваль Ольга")
	a.as(0).refused(http.StatusUnauthorized, "GET", "/api/me", nil)

	do := func(method, path, body string, headers map[string]string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, origin+path, strings.NewReader(body))
		for key, value := range headers {
			request.Header.Set(key, value)
		}
		for _, item := range cookies {
			request.AddCookie(item)
		}
		response := httptest.NewRecorder()
		a.handler.ServeHTTP(response, request)
		return response
	}
	login := do("POST", "/api/auth", fmt.Sprintf(`{"initData":%q}`, initData(7, time.Now())), nil)
	if login.Code != http.StatusOK {
		t.Fatalf("login: %d %s", login.Code, login.Body)
	}
	session := login.Result().Cookies()[0]
	if !session.HttpOnly || !session.Secure || strings.Contains(login.Body.String(), session.Value) {
		t.Error("the session key must be available to the server only")
	}
	var keys loginResponse
	_ = json.Unmarshal(login.Body.Bytes(), &keys)
	change := `{"subgroup":1}`
	cases := []struct {
		name    string
		headers map[string]string
		want    int
	}{
		{"no csrf", nil, http.StatusForbidden},
		{"wrong csrf", map[string]string{csrfHeader: "x"}, http.StatusForbidden},
		{"another site", map[string]string{csrfHeader: keys.CSRF, "Origin": "https://evil.example"}, http.StatusForbidden},
		{"valid", map[string]string{csrfHeader: keys.CSRF, "Origin": origin}, http.StatusOK},
	}
	for _, tc := range cases {
		if got := do("PATCH", "/api/me", change, tc.headers, session); got.Code != tc.want {
			t.Errorf("%s: %d, want %d", tc.name, got.Code, tc.want)
		}
	}
	if got := do("GET", "/api/auth", "", nil, session); !strings.Contains(got.Body.String(), keys.CSRF) {
		t.Errorf("the page did not get its key: %d %s", got.Code, got.Body)
	}
	stale := map[string]string{"Authorization": "tma " + initData(7, time.Now().Add(-2*time.Hour))}
	if got := do("GET", "/api/me", "", stale); got.Code != http.StatusUnauthorized {
		t.Errorf("expired initData: %d", got.Code)
	}
	if got := do("DELETE", "/api/auth", "", map[string]string{csrfHeader: keys.CSRF}, session); got.Code != http.StatusNoContent {
		t.Errorf("logout: %d", got.Code)
	}
	if got := do("GET", "/api/me", "", nil, session); got.Code != http.StatusUnauthorized {
		t.Errorf("a closed session: %d", got.Code)
	}
	if state := call[sessionResponse](a.as(0), "GET", "/api/auth", nil); state.CSRF != "" || !state.BrowserLogin {
		t.Errorf("unexpected session: %+v", state)
	}

	// Вхід із браузера: повний обмін із Telegram перевіряє пакет auth.
	start := do("GET", "/auth/telegram/start", "", nil)
	flow := start.Result().Cookies()[0]
	if start.Code != http.StatusFound || !strings.HasPrefix(start.Header().Get("Location"), "https://oauth.telegram.org/auth?") || !flow.HttpOnly || !flow.Secure {
		t.Errorf("unexpected start: %d %v", start.Code, start.Header())
	}
	back := do("GET", "/auth/telegram/callback?state=forged&code=x", "", nil, flow)
	if back.Header().Get("Location") != "/app/?login=expired" || back.Result().Cookies()[0].MaxAge >= 0 {
		t.Errorf("a forged answer: %d %v", back.Code, back.Header())
	}
}

func TestInvalidRequests(t *testing.T) {
	a := newApp(t)
	student := a.register(7, "Коваль Ольга")
	send := func(body string) int {
		request := httptest.NewRequest("PATCH", origin+"/api/me", strings.NewReader(body))
		request.Header.Set("Authorization", "tma "+initData(7, time.Now()))
		response := httptest.NewRecorder()
		a.handler.ServeHTTP(response, request)
		return response.Code
	}
	for _, body := range []string{"", "{", `{"admin":true}`, `{"subgroup":"1"}`, `{"subgroup":1}{}`, `{"name":"` + strings.Repeat("а", maxBody) + `"}`} {
		if got := send(body); got != http.StatusBadRequest {
			t.Errorf("body %.20q: %d", body, got)
		}
	}
	student.refused(http.StatusNotFound, "GET", "/api/queues/999999", nil)
	response := httptest.NewRecorder()
	a.handler.ServeHTTP(response, httptest.NewRequest("GET", "/api/unknown", nil))
	if response.Code != http.StatusNotFound || !strings.Contains(response.Body.String(), `"code":"not_found"`) {
		t.Errorf("unknown address: %d %s", response.Code, response.Body)
	}
}

func TestRateLimit(t *testing.T) {
	limit := newLimiter(2)
	if !limit.allow("a") || !limit.allow("a") || limit.allow("a") || !limit.allow("b") {
		t.Error("the limit must be counted per user")
	}
}

func TestEvents(t *testing.T) {
	a := newApp(t)
	a.register(7, "Коваль Ольга")
	server := httptest.NewServer(a.handler)
	defer server.Close()
	request, _ := http.NewRequestWithContext(t.Context(), "GET", server.URL+"/api/events", nil)
	request.Header.Set("Authorization", "tma "+initData(7, time.Now()))
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	lines := bufio.NewScanner(response.Body)
	lines.Scan() // retry: перший рядок означає, що підписка вже діє.
	a.events.Publish(42)
	for lines.Scan() && lines.Text() != "data: 42" {
	}
	if lines.Text() != "data: 42" {
		t.Error("the change was not announced")
	}
	a.events.Close()
	if _, err := io.Copy(io.Discard, response.Body); err != nil {
		t.Errorf("the stream must end when the server stops: %v", err)
	}
}

func TestHealthAndWebApp(t *testing.T) {
	broken := NewRouter(Dependencies{Ready: func(context.Context) error { return errors.New("connection refused") }})
	a := newApp(t)
	cases := []struct {
		handler      http.Handler
		method, path string
		want         int
	}{
		{a.handler, "GET", "/api/health/live", http.StatusOK},
		{a.handler, "GET", "/api/health/ready", http.StatusOK},
		{broken, "GET", "/api/health/live", http.StatusOK},
		{broken, "GET", "/api/health/ready", http.StatusServiceUnavailable},
		{a.handler, "GET", "/app/", http.StatusOK},
		{a.handler, "GET", "/app/queues/5", http.StatusOK},
		{a.handler, "GET", "/app/assets/a.js", http.StatusOK},
		{a.handler, "GET", "/app/assets/missing.js", http.StatusNotFound},
		{a.handler, "GET", "/", http.StatusFound},
	}
	for _, tc := range cases {
		response := httptest.NewRecorder()
		tc.handler.ServeHTTP(response, httptest.NewRequest(tc.method, tc.path, nil))
		if response.Code != tc.want {
			t.Errorf("%s %s: %d, want %d", tc.method, tc.path, response.Code, tc.want)
		}
	}
}

// Маршрути сервера та контракту мають збігатися в обидва боки.
func TestRoutesMatchContract(t *testing.T) {
	expected := map[string]bool{}
	for path, item := range loadContract(t).Paths.Map() {
		for method := range item.Operations() {
			expected[method+" "+path] = true
		}
	}
	for _, item := range (&server{}).routes() {
		if !expected[item.pattern] {
			t.Errorf("%s is missing from the contract", item.pattern)
		}
		delete(expected, item.pattern)
	}
	for pattern := range expected {
		t.Errorf("%s is missing from the server", pattern)
	}
}
