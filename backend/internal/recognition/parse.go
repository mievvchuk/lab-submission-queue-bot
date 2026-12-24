package recognition

import (
	"regexp"
	"strings"
)

// Nemotron Parse повертає таблицю в LaTeX, а не JSON.
var (
	layoutTag   = regexp.MustCompile(`<(?:[xy]_[\d.]+|class_[^<>]+)>`)
	tabular     = regexp.MustCompile(`(?s)\\begin\{tabular\}\{[^{}\n]+\}(.*?)\\end\{tabular\}`)
	spanCell    = regexp.MustCompile(`(?s)^\\multicolumn\{([1-6])\}\{[^{}]*\}\{(.*)\}$`)
	rowSpan     = regexp.MustCompile(`(?s)\\multirow\{\d+\}\{[^{}]*\}\{(.*)\}`)
	styled      = regexp.MustCompile(`\\(?:textbf|textit|makecell)\{([^{}]*)\}`)
	ruler       = regexp.MustCompile(`\\(?:hline|cline\{[^{}]*\})\s*`)
	lineBreak   = regexp.MustCompile(`\\(?:newline\b|\\)`)
	printedWeek = regexp.MustCompile(`(?im)^\s*\p{L}[\p{L}'’]*\s*[-–—]\s*(знаменник|чисельник)\s*[.)]?\s*$`)
)

func parsePage(content string) (page, error) {
	content = layoutTag.ReplaceAllString(content, "")
	tables := tabular.FindAllStringSubmatch(content, -1)
	if len(tables) == 0 || len(tables) != strings.Count(content, `\begin{tabular}`) {
		return page{}, unreadable("Nemotron Parse не повернув повну таблицю для одного з фото.")
	}
	header := strings.ReplaceAll(tabular.ReplaceAllString(content, "\n"), "**", "")
	// Оцінки впевненості тут немає: повноту перевіряє структура таблиці.
	result := page{DateText: label(strings.TrimSpace(header)), Confidence: "0.8", Readable: true}
	for line := range strings.Lines(header) {
		if line = strings.TrimSpace(line); line != "" {
			result.Notes = append(result.Notes, line)
		}
	}
	if week := printedWeek.FindStringSubmatch(header); week != nil {
		result.Week = label(map[string]string{"знаменник": "denominator", "чисельник": "numerator"}[strings.ToLower(week[1])])
	}
	for _, table := range tables {
		for _, raw := range splitLatex(table[1], `\\`) {
			cells, note := parseRow(raw)
			if note != "" {
				result.Notes = append(result.Notes, note)
			}
			if strings.Join(cells, "") == "" || strings.EqualFold(strings.Trim(cells[0], "*"), "група") {
				continue
			}
			if len(cells) != 6 || cells[0] != "" && len(groups(cells[0])) == 0 {
				return page{}, unreadable("Nemotron Parse не зміг однозначно прочитати стовпці таблиці замін.")
			}
			// Рядок без годин може бути лише продовженням довгого коду групи.
			if cells[1] == "" && strings.Join(cells[2:], "") != "" || cells[1] != "" && cells[3] == "" {
				return page{}, unreadable("Nemotron Parse не прочитав номер пари або предмет у таблиці замін.")
			}
			row := make([]label, len(cells))
			for i, cell := range cells {
				row[i] = label(cell)
			}
			result.Rows = append(result.Rows, row)
		}
	}
	return result, nil
}

// parseRow повертає клітинки рядка або текст примітки, якщо рядок займає всю ширину таблиці.
func parseRow(raw string) (cells []string, note string) {
	for _, cell := range splitLatex(raw, "&") {
		cell = strings.TrimSpace(ruler.ReplaceAllString(cell, ""))
		span := spanCell.FindStringSubmatch(cell)
		switch {
		case span == nil:
			cells = append(cells, cellText(cell))
		case span[1] == "6" && len(cells) == 0:
			return nil, cellText(span[2])
		default:
			cells = append(cells, cellText(span[2]))
			for range span[1][0] - '1' {
				cells = append(cells, "")
			}
		}
	}
	return cells, ""
}

func cellText(text string) string {
	text = rowSpan.ReplaceAllString(text, "$1")
	text = styled.ReplaceAllString(text, "$1")
	text = lineBreak.ReplaceAllString(ruler.ReplaceAllString(text, ""), " ")
	return strings.Join(strings.Fields(strings.ReplaceAll(text, `\&`, "&")), " ")
}

// splitLatex ділить текст лише поза фігурними дужками, щоб не розірвати об'єднані клітинки.
func splitLatex(text, delimiter string) []string {
	var parts []string
	start, depth := 0, 0
	for i := 0; i < len(text); i++ {
		switch {
		case depth == 0 && strings.HasPrefix(text[i:], delimiter):
			parts = append(parts, text[start:i])
			i += len(delimiter) - 1
			start = i + 1
		case text[i] == '\\':
			i++ // Екранований символ не є дужкою чи роздільником.
		case text[i] == '{':
			depth++
		case text[i] == '}':
			depth--
		}
	}
	return append(parts, text[start:])
}
