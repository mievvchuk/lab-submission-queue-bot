package recognition

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
)

const today = "2026-12-01"

// provider повертає відповіді по черзі й запам'ятовує запити.
type provider struct {
	answers  []string
	statuses []int
	bodies   [][]byte
	headers  []http.Header
}

func (p *provider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	p.bodies, p.headers = append(p.bodies, body), append(p.headers, r.Header)
	if len(p.statuses) > 0 {
		status := p.statuses[0]
		p.statuses = p.statuses[1:]
		if status != http.StatusOK {
			http.Error(w, "secret details", status)
			return
		}
	}
	answer := p.answers[0]
	p.answers = p.answers[1:]
	_, _ = io.WriteString(w, answer)
}

func newReader(t *testing.T, kind, model string, p *provider) *Reader {
	t.Helper()
	server := httptest.NewServer(p)
	t.Cleanup(server.Close)
	reader := New(Settings{Provider: kind, Key: "test-key", URL: server.URL, Model: model, Timeout: 5 * time.Second, MaxTokens: 4096}, "ПІ-231")
	reader.geminiURL, reader.parseURL = server.URL, server.URL
	old := pauses
	pauses = []time.Duration{0, 0}
	t.Cleanup(func() { pauses = old })
	return reader
}

func gemini(content, reason string) string {
	raw, _ := json.Marshal(object{"candidates": []object{{"finishReason": reason, "content": object{"parts": []object{
		{"thought": true, "text": "Міркування не входять до відповіді."}, {"text": content}}}}}})
	return string(raw)
}

func nvidia(content, reason string) string {
	raw, _ := json.Marshal(object{"choices": []object{{"finish_reason": reason, "message": object{"content": content}}}})
	return string(raw)
}

func reference(week string) Reference {
	return Reference{Group: "ПІ-231", Week: week, Catalog: &catalog.Catalog{},
		Planned: []schedule.Lesson{{Pair: 1, Subject: "Звичайна перша"}, {Pair: 4, Subject: "Звичайна четверта"}},
		Timetable: []schedule.BaseLesson{
			{Day: "monday", Week: "denominator", Pair: 3, Subject: "Тестовий модуль Гама", Teachers: []schedule.Teacher{{Name: "Зразковий Д.С.", Room: "231а"}}},
			{Day: "thursday", Week: "denominator", Pair: 1, Subject: "Знаменник", Teachers: []schedule.Teacher{{Name: "Викладач Чт", Room: "201"}}},
			{Day: "thursday", Week: "numerator", Pair: 1, Subject: "Чисельник"},
			{Day: "friday", Week: "denominator", Pair: 4, Subject: "П'ятнична"},
		}}
}

func summary(changes []schedule.Replacement) string {
	var lines []string
	for _, change := range changes {
		when := change.Time
		if when == "" {
			when = string(rune('0' + change.Pair))
		}
		lines = append(lines, strings.Join([]string{when, change.Subject, change.Teacher, change.Room}, "|"))
	}
	return strings.Join(lines, "\n")
}

func TestGeminiReadsBothPages(t *testing.T) {
	p := &provider{answers: []string{
		gemini(`{"dateText":"09 грудня 2026 р.\nСереда","confidence":0.95,"tableReadable":true,"rows":[["ПІ-251","1-2","","Лінійна алгебра","","125"]]}`, "STOP"),
		gemini(`{"date":null,"confidence":"0.95","tableReadable":true,"rows":[
			["КІ-231,233 ПІ-231,232","5-6","","Психологічна підготовка","Уявна",138],
			["КІ-231,233","7-8","","Захист","Приклад","111"],["ПІ-231,232","","","","",""],
			["КІ-231,233","9-10","","Чужа пара",null,"111"]]}`, "STOP"),
	}}
	table, err := newReader(t, Gemini, "", p).Read(t.Context(), [][]byte{[]byte("\xff\xd8\xfffirst"), []byte("\xff\xd8\xffsecond")}, today)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := table.Replacements(reference("denominator"))
	if err != nil {
		t.Fatal(err)
	}
	if table.Date != "2026-12-09" || summary(changes) != "3|Психологічна підготовка|Уявна|138\n4|Захист|Приклад|111" {
		t.Errorf("unexpected table for %s:\n%s", table.Date, summary(changes))
	}
	if len(p.bodies) != 2 || p.headers[0].Get("X-Goog-Api-Key") != "test-key" {
		t.Fatalf("unexpected requests: %d", len(p.bodies))
	}
	if body := string(p.bodies[0]); !strings.Contains(body, `"mimeType":"image/jpeg"`) || !strings.Contains(body, `"responseMimeType":"application/json"`) {
		t.Error("the request does not follow the Gemini contract")
	}
}

func TestProviderFailures(t *testing.T) {
	good := `{"date":"2026-12-09","confidence":0.9,"tableReadable":true,"rows":[]}`
	for name, tc := range map[string]struct {
		kind  string
		p     *provider
		want  apperr.Kind
		calls int
	}{
		"truncated":        {Gemini, &provider{answers: []string{gemini(good, "MAX_TOKENS")}}, apperr.Invalid, 1},
		"not json":         {Gemini, &provider{answers: []string{gemini("Вибачте", "STOP")}}, apperr.Invalid, 1},
		"nvidia truncated": {NVIDIA, &provider{answers: []string{nvidia(good, "length")}}, apperr.Invalid, 1},
		"nvidia empty":     {NVIDIA, &provider{answers: []string{nvidia("", "length")}}, apperr.Unavailable, 1},
		"bad key":          {NVIDIA, &provider{statuses: []int{401}}, apperr.Unavailable, 1},
		"outage":           {NVIDIA, &provider{statuses: []int{503, 503, 503}}, apperr.Unavailable, 3},
		"html instead":     {Gemini, &provider{answers: []string{"<html>"}}, apperr.Unavailable, 1},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := newReader(t, tc.kind, "m", tc.p).Read(t.Context(), [][]byte{[]byte("photo")}, today)
			if !apperr.Is(err, tc.want) || len(tc.p.bodies) != tc.calls {
				t.Fatalf("%d calls: %v", len(tc.p.bodies), err)
			}
			if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "test-key") {
				t.Errorf("the error reveals the response: %v", err)
			}
		})
	}
	p := &provider{statuses: []int{502, 200}, answers: []string{nvidia("```json\n"+good+"\n```", "stop")}}
	if table, err := newReader(t, NVIDIA, "m", p).Read(t.Context(), [][]byte{[]byte("photo")}, today); err != nil || table.Date != "2026-12-09" {
		t.Errorf("a temporary failure was not retried: %+v, %v", table, err)
	}
}

func TestSuspiciousDateIsReadAgain(t *testing.T) {
	p := &provider{answers: []string{
		gemini(`{"date":"2020-12-09","confidence":0.9,"tableReadable":true,"rows":[]}`, "STOP"),
		gemini(`{"dateText":"Заміни в розкладі 09 грудня 2026 р.\nСереда"}`, "STOP"),
	}}
	table, err := newReader(t, Gemini, "", p).Read(t.Context(), [][]byte{photo(t, 400, 300)}, today)
	if err != nil || table.Date != "2026-12-09" || len(p.bodies) != 2 {
		t.Errorf("date = %q after %d requests: %v", table.Date, len(p.bodies), err)
	}
}

func TestUnreadablePages(t *testing.T) {
	for name, answer := range map[string]string{
		"not readable":     `{"date":"2026-12-09","confidence":0.9,"tableReadable":false,"rows":[]}`,
		"no answer":        `{"date":"2026-12-09","confidence":0.9,"rows":[]}`,
		"low confidence":   `{"date":"2026-12-09","confidence":0.4,"tableReadable":true,"rows":[]}`,
		"odd confidence":   `{"date":"2026-12-09","confidence":"NaN","tableReadable":true,"rows":[]}`,
		"shifted columns":  `{"date":"2026-12-09","confidence":0.9,"tableReadable":true,"rows":[["ПІ-231","1-2","Предмет"]]}`,
		"rows are strings": `{"date":"2026-12-09","confidence":0.9,"tableReadable":true,"rows":["ПІ-231"]}`,
	} {
		p := &provider{answers: []string{gemini(answer, "STOP")}}
		if _, err := newReader(t, Gemini, "", p).Read(t.Context(), [][]byte{[]byte("photo")}, today); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := merge([]page{{Date: "2026-12-09", Confidence: "1", Readable: true}, {Date: "2026-12-10", Confidence: "1", Readable: true}}); err == nil {
		t.Error("pages of different days were merged")
	}
}

func TestGroupRows(t *testing.T) {
	row := func(group, hours, subject string) Row { return Row{Group: group, Hours: hours, Subject: subject} }
	for name, tc := range map[string]struct {
		rows []Row
		want string
	}{
		"other group":       {[]Row{row("КІ-231", "1-2", "Чужа")}, ""},
		"merged group cell": {[]Row{row("ПІ-231", "1-2", "Перша"), row("", "3-4", "Друга"), row("ПІ-232", "5-6", "Чужа")}, "1|Перша||\n2|Друга||"},
		"latin letters":     {[]Row{row("пi 231", "10:00", "Предмет")}, "2|Предмет||"},
		"long lesson":       {[]Row{row("ПІ-231", "1–4", "Практика")}, "1|Практика||\n2|Практика||"},
		"cancelled":         {[]Row{row("ПІ-231", "3-4", "Немає паон")}, "2|Немає пари||"},
		"exam":              {[]Row{row("ПІ-231", "9.15", "ТЕХ екзамен")}, "09:15|ТЕХ екзамен||"},
		"exam on the bell":  {[]Row{row("ПІ-231", "8:30", "Іспит ТЕХ")}, "08:30|Іспит ТЕХ||"},
		"as scheduled":      {[]Row{{"ПІ-231", "1-2", "", "По розклад", "Новий", "241"}}, "1|Звичайна перша|Новий|241"},
		"repeated":          {[]Row{row("ПІ-231", "1-2", "Перша"), row("ПІ-231", "1-2", "Перша")}, "1|Перша||"},
	} {
		changes, err := Table{Rows: tc.rows, Certain: true}.Replacements(reference("numerator"))
		if err != nil || summary(changes) != tc.want {
			t.Errorf("%s:\n%s\n%v", name, summary(changes), err)
		}
	}
	for name, table := range map[string]Table{
		"no hours":       {Rows: []Row{{"ПІ-231", "?", "", "Предмет", "Хтось", ""}}, Certain: true},
		"off bell":       {Rows: []Row{row("ПІ-231", "9:15", "Предмет")}, Certain: true},
		"no subject":     {Rows: []Row{{"ПІ-231", "1-2", "", "", "Хтось", ""}}, Certain: true},
		"no rows":        {Certain: true},
		"uncertain none": {Rows: []Row{row("КІ-231", "1-2", "Чужа")}},
	} {
		if changes, err := table.Replacements(reference("numerator")); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: %v, %v", name, changes, err)
		}
	}
}

func TestHeaderNotes(t *testing.T) {
	other := []Row{{Group: "КІ-231", Hours: "1-2", Subject: "Чужа"}}
	note := Override{TargetPair: 4, SourceDay: "thursday", SourcePair: 1, Week: "denominator"}
	for name, tc := range map[string]struct {
		table Table
		want  string
	}{
		"parsed by code":  {Table{Rows: other, Notes: []string{"ЧЕТВЕРТІ ПАРИ ПРОВОДЯТЬСЯ ЗА РОЗКЛАДОМ 3-Ї пари ПОНЕДІЛКА (знаменник)"}}, "4|Тестовий модуль Гама|Зразковий Д.С.|231а"},
		"wrapped":         {Table{Rows: other, Notes: []string{"ЧЕТВЕРТІ ПАРИ ПРОВОДЯТЬСЯ", "ЗА РОЗКЛАДОМ ПЕРШОЇ ПАРИ ЧЕТВЕРГА (знаменник)"}}, "4|Знаменник|Викладач Чт|201"},
		"week of the day": {Table{Rows: other, Notes: []string{"4 пари за розкладом 1 пари четверга"}}, "4|Чисельник|—|—"},
		"fourth is not Thursday": {Table{Rows: other, Week: "denominator", Notes: []string{"Перші пари за розкладом четвертої пари п’ятниці"}},
			"1|П'ятнична|—|—"},
		"model note":  {Table{Rows: other, Overrides: []Override{note}}, "4|Знаменник|Викладач Чт|201"},
		"row details": {Table{Rows: []Row{{"ПІ-231", "7-8", "", "За розкладом", "Новий", "305"}}, Overrides: []Override{note}}, "4|Знаменник|Новий|305"},
		"row wins":    {Table{Rows: []Row{{"ПІ-231", "7-8", "", "Інше", "Новий", ""}}, Overrides: []Override{note}}, "4|Інше|Новий|"},
	} {
		tc.table.Certain = true
		changes, err := tc.table.Replacements(reference("numerator"))
		if err != nil || summary(changes) != tc.want {
			t.Errorf("%s:\n%s\n%v", name, summary(changes), err)
		}
	}
	bad := func(change func(o *Override)) Table {
		wrong := note
		change(&wrong)
		return Table{Rows: other, Overrides: []Override{wrong}}
	}
	for name, table := range map[string]Table{
		"unknown day":    bad(func(o *Override) { o.SourceDay = "someday" }),
		"empty lesson":   bad(func(o *Override) { o.SourcePair = 5 }),
		"no target":      bad(func(o *Override) { o.TargetPair = 0 }),
		"two for a pair": {Rows: other, Overrides: []Override{note, note}},
		"unparsed":       {Rows: other, Unparsed: []string{"Нерозбірлива зміна"}},
		"not understood": {Rows: other, Notes: []string{"Четверті пари за розкладом нерозбірливого дня"}},
	} {
		table.Certain = true
		if changes, err := table.Replacements(reference("numerator")); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s was silently accepted: %v, %v", name, changes, err)
		}
	}
}

func TestParseDate(t *testing.T) {
	for want, lines := range map[string][]string{
		"2026-11-18": {"Заміни в розкладі 18 листопада 2026 р.", "4 пари за розкладом понеділка 3 пари"},
		"2026-11-14": {"Заміни в розкладі 4 листопада 2026 р.", "Субота – чисельник"},
		"2026-11-24": {"Заміни в розкладі 24.11.2026", "Вівторок – знаменник"},
		"2026-12-09": {"09 грудня 202б р. Середа"},
	} {
		if got := parseDate(lines); got != want {
			t.Errorf("%q: got %q, want %q", lines, got, want)
		}
	}
	for _, lines := range [][]string{{"24 листопада 0000"}, {"31.02.2026"}, {"Заміни"}, {"2 грудня 2026", "Неділя"}} {
		if got := parseDate(lines); got != "" {
			t.Errorf("%q must not become %s", lines, got)
		}
	}
}

const parseHeader = "<x_0.20><y_0.01>**Заміни в розкладі 09 грудня 2026 р.**<class_Section-header>\n<x_0.20><y_0.03>Середа – знаменник<class_Text>\n"

const parseTable = parseHeader + `
\begin{tabular}{llllll}
Група & № & Кого замінили & Предмет & Викладач & Ауд. \\
\multicolumn{6}{c}{Черговий викладач: Приклад Т.О.} \\ \hline
АТ-242 & 8:30 & & Охорона праці екзамен & Приклад & 237а \\
КІ-231,233 \newline ПІ-231,232 & 5-6 & & Психологічна \& підготовка & Уявна & 138 \\
КІ-231,233 & 7-8 & & Захист & Приклад & 111 \\
ПІ-231,232 & & & & & \\
\end{tabular}<class_Table>
`

func TestNemotronParse(t *testing.T) {
	answer := func(content, reason string) string {
		raw, _ := json.Marshal(object{"content": content, "finish_reason": reason})
		return string(raw)
	}
	p := &provider{answers: []string{answer(parseTable, "stop")}}
	table, err := newReader(t, NVIDIA, parseModel, p).Read(t.Context(), [][]byte{photo(t, 100, 50)}, today)
	if err != nil {
		t.Fatal(err)
	}
	changes, err := table.Replacements(reference("numerator"))
	if err != nil || table.Date != "2026-12-09" || table.Week != "denominator" ||
		summary(changes) != "3|Психологічна & підготовка|Уявна|138\n4|Захист|Приклад|111" {
		t.Errorf("unexpected table %s %s:\n%s\n%v", table.Date, table.Week, summary(changes), err)
	}
	_, params, _ := mime.ParseMediaType(p.headers[0].Get("Content-Type"))
	form, err := multipart.NewReader(bytes.NewReader(p.bodies[0]), params["boundary"]).ReadForm(1 << 20)
	if err != nil || len(form.File["document"]) != 1 || form.Value["options"][0] != `{"decoding":{"max_output_tokens":4096}}` {
		t.Errorf("unexpected form: %+v, %v", form, err)
	}
	for name, content := range map[string]string{
		"no table":       parseHeader,
		"missing column": strings.Replace(parseTable, " & 138", "", 1),
		"cut table":      parseTable + `\begin{tabular}{l}`,
	} {
		if _, err := parsePage(content); !apperr.Is(err, apperr.Invalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func photo(t *testing.T, width, height int) []byte {
	t.Helper()
	picture := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := range height {
		for x := range width {
			picture.Set(x, y, color.RGBA{uint8(255 * x / width), 0, 0, 255})
		}
	}
	var result bytes.Buffer
	if err := png.Encode(&result, picture); err != nil {
		t.Fatal(err)
	}
	return result.Bytes()
}

func TestEnlarge(t *testing.T) {
	size := func(photo []byte) image.Config {
		config, _, err := image.DecodeConfig(bytes.NewReader(photo))
		if err != nil {
			t.Fatal(err)
		}
		return config
	}
	if got := size(enlarge(photo(t, 1000, 500))); got.Width != 2400 || got.Height != 1200 {
		t.Errorf("enlarged to %dx%d", got.Width, got.Height)
	}
	if large := photo(t, 2000, 10); !bytes.Equal(enlarge(large), large) {
		t.Error("a large photo must stay as it is")
	}
	if got := size(cropHeader(photo(t, 800, 1000))); got.Width != 1600 || got.Height != 300 {
		t.Errorf("header is %dx%d", got.Width, got.Height)
	}
	if !bytes.Equal(enlarge([]byte("webp")), []byte("webp")) || cropHeader([]byte("webp")) != nil {
		t.Error("an unknown format must not fail")
	}
	middle := resize(decode(photo(t, 100, 10)), 3).RGBAAt(150, 15)
	if middle.R < 120 || middle.R > 134 || middle.A != 255 {
		t.Errorf("unexpected colour in the middle: %v", middle)
	}
}
