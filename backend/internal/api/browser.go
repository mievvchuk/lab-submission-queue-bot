package api

import (
	"log/slog"
	"net/http"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/auth"
)

const flowCookie = "__Host-lab-queue-login"

type sessionResponse struct {
	CSRF         string `json:"csrf"`         // Порожній, якщо користувач не увійшов.
	BrowserLogin bool   `json:"browserLogin"` // Чи доступний вхід поза Telegram.
}

// session дає сторінці, відкритій поза Telegram, ключ для змін. Сам ключ сесії лишається в HttpOnly cookie.
func (s *server) session(w http.ResponseWriter, r *http.Request) {
	response := sessionResponse{BrowserLogin: s.Browser != nil}
	if saved, err := r.Cookie(cookieName); err == nil {
		response.CSRF, err = s.Auth.CSRF(r.Context(), saved.Value)
		if err != nil && !apperr.Is(err, apperr.Unauthorized) {
			writeError(w, err)
			return
		}
	}
	writeJSON(w, http.StatusOK, response)
}

func (s *server) startBrowserLogin(w http.ResponseWriter, r *http.Request) {
	if !s.logins.allow(clientAddress(r)) {
		tooMany(w)
		return
	}
	address, seed := s.Browser.Start()
	setFlow(w, seed, int(auth.FlowLifetime.Seconds()))
	redirect(w, r, address)
}

func (s *server) finishBrowserLogin(w http.ResponseWriter, r *http.Request) {
	if !s.logins.allow(clientAddress(r)) {
		tooMany(w)
		return
	}
	seed := ""
	if saved, err := r.Cookie(flowCookie); err == nil {
		seed = saved.Value
	}
	setFlow(w, "", -1)
	session, err := s.Browser.Finish(r.Context(), r.URL.Query(), seed)
	if err != nil {
		slog.WarnContext(r.Context(), "browser login failed", "error", err)
		redirect(w, r, "/app/?login="+auth.Reason(err))
		return
	}
	http.SetCookie(w, cookie(session.Token, int(auth.SessionLifetime.Seconds())))
	redirect(w, r, "/app/")
}

func redirect(w http.ResponseWriter, r *http.Request, address string) {
	w.Header().Set("Cache-Control", "no-store")
	http.Redirect(w, r, address, http.StatusFound)
}

// setFlow: Lax, бо Telegram повертає користувача звичайним переходом з іншого сайту.
func setFlow(w http.ResponseWriter, seed string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: flowCookie, Value: seed, Path: "/", MaxAge: maxAge, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}
