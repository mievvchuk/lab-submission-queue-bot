package recognition

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	geminiURL   = "https://generativelanguage.googleapis.com/v1beta/models/gemini-3.5-flash-lite:generateContent"
	parseModel  = "nvidia/nemotron-3.5-parse"
	parseURL    = "https://ai.api.nvidia.com/v1/retrieval/" + parseModel + "/parse"
	maxResponse = 8 << 20
)

// Паузи між повторами після тимчасового збою.
var pauses = []time.Duration{2 * time.Second, 4 * time.Second}

type object = map[string]any

func (r *Reader) askGemini(ctx context.Context, prompt string, photos [][]byte, maxTokens int) ([]byte, error) {
	parts := []object{{"text": prompt}}
	for _, photo := range photos {
		parts = append(parts, object{"inlineData": object{"mimeType": http.DetectContentType(photo), "data": base64.StdEncoding.EncodeToString(photo)}})
	}
	body, err := json.Marshal(object{
		"contents": []object{{"role": "user", "parts": parts}},
		"generationConfig": object{"responseMimeType": "application/json", "maxOutputTokens": maxTokens,
			"thinkingConfig": object{"thinkingLevel": "MINIMAL"}},
	})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Candidates []struct {
			FinishReason string `json:"finishReason"`
			Content      struct {
				Parts []struct {
					Text    string `json:"text"`
					Thought bool   `json:"thought"`
				} `json:"parts"`
			} `json:"content"`
		} `json:"candidates"`
	}
	header := http.Header{"X-Goog-Api-Key": {r.Key}, "Content-Type": {"application/json"}}
	if err := r.post(ctx, "Gemini", r.geminiURL, header, body, &answer); err != nil {
		return nil, err
	}
	if len(answer.Candidates) == 0 || answer.Candidates[0].FinishReason != "STOP" {
		return nil, unreadable("Gemini не завершив читання таблиці. Перевірте фото вручну.")
	}
	var text strings.Builder
	for _, part := range answer.Candidates[0].Content.Parts {
		if !part.Thought {
			text.WriteString(part.Text)
		}
	}
	return []byte(text.String()), nil
}

// Без режиму JSON деякі моделі загортають відповідь у ```json.
var fenced = regexp.MustCompile("(?s)^\\s*```(?:json)?\\s*(.*?)\\s*```\\s*$")

func (r *Reader) askNVIDIA(ctx context.Context, prompt string, photos [][]byte, maxTokens int) ([]byte, error) {
	content := []object{{"type": "text", "text": prompt}}
	for _, photo := range photos {
		url := "data:" + http.DetectContentType(photo) + ";base64," + base64.StdEncoding.EncodeToString(photo)
		content = append(content, object{"type": "image_url", "image_url": object{"url": url}})
	}
	body, err := json.Marshal(object{
		"model": r.Model, "messages": []object{{"role": "user", "content": content}}, "max_tokens": maxTokens, "temperature": 0.1,
		// Інакше модель витрачає весь ліміт на міркування й повертає порожню відповідь.
		"chat_template_kwargs": object{"enable_thinking": false},
	})
	if err != nil {
		return nil, err
	}
	var answer struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := r.post(ctx, "NVIDIA", r.URL, r.bearer("application/json"), body, &answer); err != nil {
		return nil, err
	}
	switch {
	case len(answer.Choices) == 0 || answer.Choices[0].Message.Content == "":
		return nil, unavailable("NVIDIA повернув порожню відповідь. Збільште RECOGNITION_MAX_TOKENS або оберіть іншу модель.")
	case answer.Choices[0].FinishReason == "length":
		return nil, unreadable("NVIDIA обірвав таблицю на ліміті відповіді. Збільште RECOGNITION_MAX_TOKENS.")
	}
	text := answer.Choices[0].Message.Content
	if parts := fenced.FindStringSubmatch(text); parts != nil {
		text = parts[1]
	}
	return []byte(text), nil
}

func (r *Reader) askParse(ctx context.Context, photo []byte) (string, error) {
	kind := http.DetectContentType(photo)
	if kind != "image/png" && kind != "image/jpeg" {
		return "", unreadable("Nemotron Parse читає лише JPEG і PNG.")
	}
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	options, err := json.Marshal(object{"decoding": object{"max_output_tokens": r.MaxTokens}})
	if err != nil {
		return "", err
	}
	for _, part := range []struct {
		disposition, kind string
		data              []byte
	}{
		{`form-data; name="document"; filename="page.` + strings.TrimPrefix(kind, "image/") + `"`, kind, photo},
		{`form-data; name="options"`, "application/json", options},
	} {
		field, err := form.CreatePart(textproto.MIMEHeader{"Content-Disposition": {part.disposition}, "Content-Type": {part.kind}})
		if err != nil {
			return "", err
		}
		if _, err := field.Write(part.data); err != nil {
			return "", err
		}
	}
	if err := form.Close(); err != nil {
		return "", err
	}
	var answer struct {
		Content      string `json:"content"`
		FinishReason string `json:"finish_reason"`
	}
	if err := r.post(ctx, "Nemotron Parse", r.parseURL, r.bearer(form.FormDataContentType()), body.Bytes(), &answer); err != nil {
		return "", err
	}
	if answer.FinishReason != "stop" || strings.TrimSpace(answer.Content) == "" {
		return "", unreadable("Nemotron Parse повернув порожню або неповну таблицю.")
	}
	return answer.Content, nil
}

func (r *Reader) bearer(contentType string) http.Header {
	return http.Header{"Authorization": {"Bearer " + r.Key}, "Accept": {"application/json"}, "Content-Type": {contentType}}
}

// post повторює запит лише після тимчасового збою сервісу. Тіло відповіді з помилкою не потрапляє ні в журнал, ні в чат.
func (r *Reader) post(ctx context.Context, name, url string, header http.Header, body []byte, answer any) error {
	for attempt := 0; ; attempt++ {
		status, err := r.send(ctx, url, header, body, answer)
		if err == nil && status == http.StatusOK {
			return nil
		}
		slog.WarnContext(ctx, "recognition request failed", "provider", name, "status", status, "error", err)
		var syntax *json.SyntaxError
		switch {
		case errors.As(err, &syntax):
			return unavailable("%s повернув незрозумілу відповідь. Спробуйте пізніше.", name)
		case err != nil:
			return unavailable("Не вдалося отримати відповідь від %s. Спробуйте пізніше.", name)
		case attempt == len(pauses) || !slices.Contains([]int{500, 502, 503, 504}, status):
			return unavailable("%s: %s.", name, reason(status))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(pauses[attempt]):
		}
	}
}

func (r *Reader) send(ctx context.Context, url string, header http.Header, body []byte, answer any) (int, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	request.Header = header
	response, err := r.client.Do(request)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return response.StatusCode, nil
	}
	return response.StatusCode, json.NewDecoder(io.LimitReader(response.Body, maxResponse)).Decode(answer)
}

func reason(status int) string {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return "ключ недійсний або не має доступу до моделі"
	case http.StatusNotFound, http.StatusGone:
		return "модель не знайдено, перевірте налаштування"
	case http.StatusTooManyRequests:
		return "перевищено ліміт запитів, спробуйте пізніше"
	default:
		return fmt.Sprintf("сервіс недоступний (HTTP %d), спробуйте пізніше", status)
	}
}
