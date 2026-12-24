// Package recognition читає фото таблиці замін за допомогою Gemini або NVIDIA.
// Модель лише переписує таблицю: рядки групи, дату й примітки розбирає код, щоб помилка моделі не стала заміною.
package recognition

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

// Провайдери розпізнавання.
const (
	Disabled = "disabled"
	Gemini   = "gemini"
	NVIDIA   = "nvidia"
)

// MaxPhotos: таблиця приходить одним фото або двома частинами.
const MaxPhotos = 2

type Settings struct {
	Provider  string
	Key       string
	URL       string // Адреса чату NVIDIA.
	Model     string // Модель NVIDIA.
	Timeout   time.Duration
	MaxTokens int
}

type Reader struct {
	Settings
	group     string
	client    *http.Client
	geminiURL string
	parseURL  string
}

func New(settings Settings, group string) *Reader {
	return &Reader{Settings: settings, group: group, client: &http.Client{Timeout: settings.Timeout}, geminiURL: geminiURL, parseURL: parseURL}
}

func (r *Reader) Enabled() bool { return r.Provider != Disabled }

// unreadable — проблема самого фото: повторний запит нічого не змінить.
func unreadable(format string, args ...any) error {
	return apperr.New(apperr.Invalid, format, args...)
}

// unavailable — збій сервісу: той самий запит може вдатися пізніше.
func unavailable(format string, args ...any) error {
	return apperr.New(apperr.Unavailable, format, args...)
}

// Row — рядок таблиці замін.
type Row struct{ Group, Hours, Replaced, Subject, Teacher, Room string }

// Override — примітка над таблицею: «4 пара за розкладом 1 пари четверга (знаменник)».
type Override struct {
	Group      string `json:"group"`
	TargetPair int    `json:"targetPair"`
	SourceDay  string `json:"sourceDay"`
	SourcePair int    `json:"sourcePair"`
	Week       string `json:"weekType"`
	Text       string `json:"text"`
}

// Table — уся таблиця з одного або двох фото.
type Table struct {
	Date      string // Порожня, якщо дату не прочитано.
	Certain   bool   // Модель упевнена настільки, що можна повірити у відсутність замін.
	Week      string
	Rows      []Row
	Notes     []string
	Unparsed  []string
	Overrides []Override
}

// page — відповідь моделі про одне фото.
type page struct {
	Date       label      `json:"date"`
	DateText   label      `json:"dateText"`
	Confidence label      `json:"confidence"`
	Readable   bool       `json:"tableReadable"`
	Week       label      `json:"headerWeekType"`
	Notes      []string   `json:"notes"`
	Unparsed   []string   `json:"unparsedNotes"`
	Overrides  []Override `json:"scheduleOverrides"`
	Rows       [][]label  `json:"rows"`
}

// label приймає рядок, число або null: моделі не тримаються одного типу.
type label string

func (l *label) UnmarshalJSON(raw []byte) error {
	if string(raw) == "null" {
		*l = ""
		return nil
	}
	var text string
	if json.Unmarshal(raw, &text) != nil {
		var number json.Number
		if err := json.Unmarshal(raw, &number); err != nil {
			return err
		}
		text = number.String()
	}
	*l = label(strings.TrimSpace(text))
	return nil
}

// Read читає одну таблицю. today потрібна, щоб перечитати підозрілу дату з минулого.
func (r *Reader) Read(ctx context.Context, photos [][]byte, today string) (Table, error) {
	if !r.Enabled() {
		return Table{}, unavailable("Розпізнавання фото вимкнено. Внесіть заміни вручну в Mini App.")
	}
	if len(photos) == 0 || len(photos) > MaxPhotos {
		return Table{}, unreadable("Надішліть одне або два фото однієї таблиці.")
	}
	ctx, cancel := context.WithTimeout(ctx, 2*r.Timeout)
	defer cancel()
	pages := make([]page, len(photos))
	for i, photo := range photos {
		var err error
		if pages[i], err = r.page(ctx, enlarge(photo), i+1, len(photos)); err != nil {
			return Table{}, err
		}
	}
	table, err := merge(pages)
	if err != nil {
		return Table{}, err
	}
	if table.Date < today && !r.parses() {
		if date := r.reread(ctx, photos); date != "" {
			table.Date = date
		}
	}
	return table, nil
}

func (r *Reader) parses() bool { return r.Provider == NVIDIA && r.Model == parseModel }

func (r *Reader) page(ctx context.Context, photo []byte, number, total int) (page, error) {
	if r.parses() {
		content, err := r.askParse(ctx, photo)
		if err != nil {
			return page{}, err
		}
		return parsePage(content)
	}
	instruction := prompt(r.group)
	if total > 1 {
		instruction += fmt.Sprintf(pagePrompt, number, total)
	}
	raw, err := r.ask(ctx, instruction, [][]byte{photo}, max(r.MaxTokens, 4096))
	if err != nil {
		return page{}, err
	}
	var result page
	if err := json.Unmarshal(raw, &result); err != nil {
		return page{}, unreadable("Модель повернула таблицю в неправильному форматі. Надішліть чіткіше фото.")
	}
	return result, nil
}

// ask надсилає фото з вказівкою й повертає JSON із відповіді моделі.
func (r *Reader) ask(ctx context.Context, prompt string, photos [][]byte, maxTokens int) ([]byte, error) {
	if r.Provider == Gemini {
		return r.askGemini(ctx, prompt, photos, maxTokens)
	}
	return r.askNVIDIA(ctx, prompt, photos, maxTokens)
}

// reread ще раз читає дату зі збільшеного заголовка: дрібні цифри року модель часто плутає.
func (r *Reader) reread(ctx context.Context, photos [][]byte) string {
	var headers [][]byte
	for _, photo := range photos {
		if header := cropHeader(photo); header != nil {
			headers = append(headers, header)
		}
	}
	if headers == nil {
		return ""
	}
	raw, err := r.ask(ctx, headerPrompt, headers, 160)
	if err != nil {
		slog.WarnContext(ctx, "table header was not read again", "error", err)
		return ""
	}
	var answer struct {
		DateText string `json:"dateText"`
	}
	if json.Unmarshal(raw, &answer) != nil {
		return ""
	}
	return parseDate(strings.Split(answer.DateText, "\n"))
}

// merge об'єднує сторінки. Одна нечітка сторінка робить нечіткою всю таблицю.
func merge(pages []page) (Table, error) {
	table := Table{Certain: true}
	for _, item := range pages {
		score, err := strconv.ParseFloat(string(item.Confidence), 64)
		if err != nil || math.IsNaN(score) || score < 0.5 || score > 1 || !item.Readable {
			return Table{}, unreadable("Не вдалося повністю прочитати таблицю. Надішліть чіткіше фото або внесіть заміни вручну.")
		}
		table.Certain = table.Certain && score >= 0.8
		if date := item.date(); date != "" {
			if table.Date != "" && table.Date != date {
				return Table{}, unreadable("На фото різні дати. Перевірте, чи це частини однієї таблиці.")
			}
			table.Date = date
		}
		if week := string(item.Week); week == "numerator" || week == "denominator" {
			if table.Week != "" && table.Week != week {
				return Table{}, unreadable("На фото різні тижні. Перевірте, чи це частини однієї таблиці.")
			}
			table.Week = week
		}
		for _, cells := range item.Rows {
			if len(cells) != 6 {
				return Table{}, unreadable("Модель змістила або пропустила стовпці таблиці. Перевірте фото вручну.")
			}
			cell := func(i int) string { return strings.Join(strings.Fields(string(cells[i])), " ") }
			table.Rows = append(table.Rows, Row{cell(0), cell(1), cell(2), cell(3), cell(4), cell(5)})
		}
		table.Notes = append(table.Notes, item.Notes...)
		table.Unparsed = append(table.Unparsed, item.Unparsed...)
		table.Overrides = append(table.Overrides, item.Overrides...)
	}
	return table, nil
}

// date довіряє надрукованому заголовку більше, ніж даті, яку склала модель.
func (p page) date() string {
	if date := parseDate(strings.Split(string(p.DateText), "\n")); date != "" {
		return date
	}
	if day, err := time.Parse(time.DateOnly, string(p.Date)); err == nil {
		return day.Format(time.DateOnly)
	}
	return ""
}
