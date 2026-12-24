package api

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strconv"
	"sync"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
)

const maxBody = 64 << 10

type errorBody struct {
	Error errorInfo `json:"error"`
}

type errorInfo struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

var statuses = map[apperr.Kind]struct {
	status int
	code   string
}{
	apperr.Invalid:      {http.StatusBadRequest, "invalid"},
	apperr.Unauthorized: {http.StatusUnauthorized, "unauthorized"},
	apperr.Forbidden:    {http.StatusForbidden, "forbidden"},
	apperr.NotFound:     {http.StatusNotFound, "not_found"},
	apperr.Conflict:     {http.StatusConflict, "conflict"},
	apperr.Unavailable:  {http.StatusServiceUnavailable, "unavailable"},
}

func notFound() error { return apperr.New(apperr.NotFound, "Такої адреси немає.") }

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		slog.Warn("response was not written", "error", err)
	}
}

// writeError показує користувачу лише очікувані помилки. Подробиці внутрішніх лишаються в журналі.
func writeError(w http.ResponseWriter, err error) {
	var expected *apperr.Error
	if !errors.As(err, &expected) {
		slog.Error("request failed", "error", err)
		writeJSON(w, http.StatusInternalServerError, errorBody{errorInfo{"internal", "Щось пішло не так. Спробуйте ще раз."}})
		return
	}
	info := statuses[expected.Kind]
	if expected.Code != "" {
		info.code = expected.Code
	}
	writeJSON(w, info.status, errorBody{errorInfo{info.code, expected.Message}})
}

// decode читає тіло запиту й відхиляє невідомі поля, щоб описки в клієнті було видно одразу.
func decode(r *http.Request, target any) error {
	decoder := json.NewDecoder(http.MaxBytesReader(nil, r.Body, maxBody))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		return apperr.New(apperr.Invalid, "Некоректний запит.")
	}
	if _, err := decoder.Token(); !errors.Is(err, io.EOF) {
		return apperr.New(apperr.Invalid, "Некоректний запит.")
	}
	return nil
}

func pathID(r *http.Request, name string) (int32, error) {
	id, err := strconv.ParseInt(r.PathValue(name), 10, 32)
	if err != nil || id <= 0 {
		return 0, notFound()
	}
	return int32(id), nil
}

func queryInt(r *http.Request, name string, fallback int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback, nil
	}
	number, err := strconv.Atoi(raw)
	if err != nil {
		return 0, apperr.New(apperr.Invalid, "Некоректний параметр %s.", name)
	}
	return number, nil
}

// limiter обмежує кількість запитів одного користувача за хвилину.
type limiter struct {
	limit  int
	mutex  sync.Mutex
	minute int64
	counts map[string]int
}

func newLimiter(limit int) *limiter { return &limiter{limit: limit, counts: map[string]int{}} }

func (l *limiter) allow(key string) bool {
	minute := time.Now().Unix() / 60
	l.mutex.Lock()
	defer l.mutex.Unlock()
	if minute != l.minute {
		l.minute = minute
		clear(l.counts)
	}
	l.counts[key]++
	return l.counts[key] <= l.limit
}

func tooMany(w http.ResponseWriter) {
	w.Header().Set("Retry-After", "60")
	writeJSON(w, http.StatusTooManyRequests, errorBody{errorInfo{"too_many_requests", "Забагато запитів. Спробуйте за хвилину."}})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *recorder) Write(body []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(body)
}

// Unwrap потрібен http.ResponseController для потокових подій.
func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// observe записує результат запиту. Параметри, заголовки й тіло не логуються: у них особисті дані.
func observe(next *http.ServeMux) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started, response := time.Now(), &recorder{ResponseWriter: w}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		defer func() {
			if failure := recover(); failure != nil {
				if failure == http.ErrAbortHandler {
					panic(failure)
				}
				slog.Error("handler panicked", "panic", failure, "stack", string(debug.Stack()))
				if response.status == 0 {
					writeError(response, errors.New("panic"))
				}
			}
			slog.Info("request", "route", r.Pattern, "method", r.Method, "status", response.status, "duration_ms", time.Since(started).Milliseconds())
		}()
		next.ServeHTTP(response, r)
	})
}
