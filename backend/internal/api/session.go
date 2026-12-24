package api

import (
	"net/http"
	"strconv"
	"strings"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/auth"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

const (
	cookieName = "__Host-lab-queue"
	csrfHeader = "X-CSRF-Token"
	tmaScheme  = "tma "
)

type loginRequest struct {
	InitData string `json:"initData"`
}

type loginResponse struct {
	CSRF string `json:"csrf"`
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !s.logins.allow(clientAddress(r)) {
		tooMany(w)
		return
	}
	var body loginRequest
	if err := s.checkOrigin(r); err != nil {
		writeError(w, err)
		return
	}
	if err := decode(r, &body); err != nil {
		writeError(w, err)
		return
	}
	session, err := s.Auth.Login(r.Context(), body.InitData)
	if err != nil {
		writeError(w, err)
		return
	}
	http.SetCookie(w, cookie(session.Token, int(auth.SessionLifetime.Seconds())))
	writeJSON(w, http.StatusOK, loginResponse{CSRF: session.CSRF})
}

// cookie: Telegram Web відкриває застосунок у вбудованому вікні, тому потрібні SameSite=None і Partitioned.
func cookie(token string, maxAge int) *http.Cookie {
	return &http.Cookie{Name: cookieName, Value: token, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: true,
		SameSite: http.SameSiteNoneMode, Partitioned: true}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if _, err := s.identify(r); err != nil {
		writeError(w, err)
		return
	}
	if saved, err := r.Cookie(cookieName); err == nil {
		if err := s.Auth.Logout(r.Context(), saved.Value); err != nil {
			writeError(w, err)
			return
		}
	}
	http.SetCookie(w, cookie("", -1))
	w.WriteHeader(http.StatusNoContent)
}

// identify повертає перевірений Telegram ID: із сесії або з підписаного initData в заголовку,
// якщо вбудоване вікно Telegram не зберігає cookie.
func (s *server) identify(r *http.Request) (int64, error) {
	if err := s.checkOrigin(r); err != nil {
		return 0, err
	}
	if initData, ok := strings.CutPrefix(r.Header.Get("Authorization"), tmaScheme); ok {
		return s.Auth.Verify(initData)
	}
	saved, err := r.Cookie(cookieName)
	if err != nil {
		return s.Auth.Verify("")
	}
	return s.Auth.Check(r.Context(), saved.Value, r.Header.Get(csrfHeader), changes(r))
}

func changes(r *http.Request) bool { return r.Method != http.MethodGet && r.Method != http.MethodHead }

func (s *server) checkOrigin(r *http.Request) error {
	origin := r.Header.Get("Origin")
	if !changes(r) || origin == "" || s.Origin == "" || origin == s.Origin {
		return nil
	}
	return apperr.WithCode(apperr.Forbidden, "origin", "Запит надійшов з іншого сайту.")
}

func clientAddress(r *http.Request) string {
	// Останню адресу додає власний проксі хостингу; попередні може підробити клієнт.
	forwarded := r.Header.Get("X-Forwarded-For")
	return strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
}

// verified пропускає перевіреного користувача Telegram, навіть якщо він ще не зареєстрований.
func (s *server) verified(handle func(r *http.Request, telegramID int64) (any, error)) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		telegramID, err := s.identify(r)
		if err != nil {
			writeError(w, err)
			return
		}
		limit := s.reads
		if changes(r) {
			limit = s.writes
		}
		if !limit.allow(strconv.FormatInt(telegramID, 10)) {
			tooMany(w)
			return
		}
		body, err := handle(r, telegramID)
		switch {
		case err != nil:
			writeError(w, err)
		case body == nil:
			w.WriteHeader(http.StatusNoContent)
		default:
			writeJSON(w, http.StatusOK, body)
		}
	})
}

// student додатково перевіряє реєстрацію, обмеження доступу та технічні роботи.
func (s *server) student(handle func(r *http.Request, student students.Student) (any, error)) http.Handler {
	return s.verified(func(r *http.Request, telegramID int64) (any, error) {
		student, err := s.Students.Viewer(r.Context(), telegramID)
		if err != nil {
			return nil, err
		}
		return handle(r, student)
	})
}
