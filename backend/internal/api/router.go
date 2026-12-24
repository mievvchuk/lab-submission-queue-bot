// Package api — HTTP-адаптер: перевіряє вхід і викликає сервіси. Бізнес-правил тут немає.
package api

import (
	"context"
	"io/fs"
	"net/http"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/admin"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/auth"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/grades"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/imports"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/schedule"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

type Dependencies struct {
	Ready    func(ctx context.Context) error
	Auth     *auth.Service
	Browser  *auth.Browser // Вхід поза Telegram; nil — вимкнено.
	Students *students.Service
	Queues   *queue.Service
	Grades   *grades.Service
	Schedule *schedule.Service
	Catalog  *catalog.Store
	Admin    *admin.Service
	Imports  *imports.Service
	Polls    *polls.Service
	Files    Files
	Events   *Hub
	Origin   string       // Адреса Mini App: зміни з інших сайтів відхиляються.
	Group    string       // Назва групи для показу.
	Web      fs.FS        // Зібраний Mini App; nil — сервер віддає лише API.
	Webhook  http.Handler // Оновлення Telegram; nil, якщо бот працює інакше.
}

// Files передає файли через чат Telegram.
type Files interface {
	SendFile(ctx context.Context, telegramID int64, name string, content []byte) error
	UploadPhoto(ctx context.Context, telegramID int64, content []byte) (message int, fileID string, err error)
}

type server struct {
	Dependencies
	reads, writes, logins *limiter
}

// NewRouter — повний перелік маршрутів. Він має збігатися з contracts/openapi.yaml (це перевіряє тест).
func NewRouter(deps Dependencies) http.Handler {
	s := &server{Dependencies: deps, reads: newLimiter(240), writes: newLimiter(120), logins: newLimiter(300)}
	mux := http.NewServeMux()
	for _, item := range s.routes() {
		mux.Handle(item.pattern, item.handler)
	}
	mux.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) { writeError(w, notFound()) })
	if deps.Webhook != nil {
		mux.Handle("POST /telegram/webhook", deps.Webhook)
	}
	if deps.Browser != nil {
		mux.HandleFunc("GET /auth/telegram/start", s.startBrowserLogin)
		mux.HandleFunc("GET /auth/telegram/callback", s.finishBrowserLogin)
	}
	if deps.Web != nil {
		mux.Handle("GET /app/", http.StripPrefix("/app/", webApp(deps.Web)))
		mux.Handle("GET /{$}", http.RedirectHandler("/app/", http.StatusFound))
	}
	return observe(mux)
}

type route struct {
	pattern string
	handler http.Handler
}

func (s *server) routes() []route {
	return []route{
		{"GET /api/health/live", http.HandlerFunc(live)},
		{"GET /api/health/ready", ready(s.Ready)},

		{"GET /api/auth", http.HandlerFunc(s.session)},
		{"POST /api/auth", http.HandlerFunc(s.login)},
		{"DELETE /api/auth", http.HandlerFunc(s.logout)},

		{"GET /api/me", s.student(s.profile)},
		{"POST /api/me", s.verified(s.register)},
		{"PATCH /api/me", s.student(s.updateProfile)},
		{"PATCH /api/settings", s.student(s.updateSettings)},
		{"GET /api/groups/me", s.student(s.group)},

		{"GET /api/subjects", s.student(s.subjects)},
		{"GET /api/schedule", s.student(s.schedule)},
		{"GET /api/schedule/remaining", s.student(s.remaining)},
		{"GET /api/labs", s.student(s.labs)},

		{"GET /api/grades", s.student(s.journal)},
		{"PUT /api/grades", s.student(s.saveGrade)},
		{"PUT /api/semesters/control", s.student(s.setControl)},

		{"GET /api/queues", s.student(s.queues)},
		{"POST /api/queues", s.student(s.createQueue)},
		{"GET /api/queues/{id}", s.student(s.queue)},
		{"PATCH /api/queues/{id}", s.student(s.updateQueue)},
		{"POST /api/queues/{id}/state", s.student(s.setQueueState)},
		{"POST /api/queues/{id}/restart", s.student(s.restartQueue)},
		{"POST /api/queues/{id}/next", s.student(s.callNext)},
		{"POST /api/queues/{id}/lesson", s.student(s.startLesson)},
		{"DELETE /api/queues/{id}/lesson", s.student(s.stopLesson)},
		{"POST /api/queues/{id}/entries", s.student(s.joinQueue)},
		{"POST /api/queues/{id}/students", s.student(s.addToQueue)},

		{"GET /api/queue-entries", s.student(s.history)},
		{"POST /api/queue-entries/{id}/plan", s.student(s.changePlan)},
		{"POST /api/queue-entries/{id}/leave", s.student(s.leaveQueue)},
		{"POST /api/queue-entries/{id}/complete", s.student(s.completeEntry)},
		{"POST /api/queue-entries/{id}/finish", s.student(s.finishAttempt)},
		{"POST /api/queue-entries/{id}/wish", s.student(s.setWish)},
		{"POST /api/queue-entries/{id}/swap", s.student(s.offerSwap)},
		{"POST /api/queue-entries/{id}/command", s.student(s.command)},
		{"POST /api/turns", s.student(s.respondTurn)},
		{"GET /api/swaps", s.student(s.swaps)},
		{"POST /api/swaps/{token}", s.student(s.answerSwap)},

		{"POST /api/reports", s.student(s.sendReport)},
		{"POST /api/proposals", s.student(s.propose)},
		{"GET /api/polls", s.student(s.polls)},
		{"POST /api/polls/{id}/vote", s.student(s.vote)},
		{"POST /api/admin/polls", s.student(s.createPoll)},
		{"POST /api/admin/polls/{id}/close", s.student(s.closePoll)},
		{"GET /api/events", http.HandlerFunc(s.events)},

		{"GET /api/admin/students", s.student(s.people)},
		{"POST /api/admin/students", s.student(s.addPerson)},
		{"PATCH /api/admin/students/{id}", s.student(s.renamePerson)},
		{"DELETE /api/admin/students/{id}", s.student(s.deletePerson)},
		{"POST /api/admin/students/{id}/ban", s.student(s.ban)},
		{"DELETE /api/admin/students/{id}/ban", s.student(s.unban)},
		{"PUT /api/admin/coordinators/{id}", s.student(s.setCoordinator)},
		{"PUT /api/admin/labs", s.student(s.saveLab)},
		{"DELETE /api/admin/labs/{subject}/{number}", s.student(s.deleteLab)},
		{"POST /api/admin/subjects", s.student(s.addSubject)},
		{"PATCH /api/admin/subjects/{id}", s.student(s.updateSubject)},
		{"DELETE /api/admin/subjects/{id}", s.student(s.deleteSubject)},
		{"POST /api/admin/subjects/{id}/teachers", s.student(s.addTeacher)},
		{"DELETE /api/admin/subjects/{id}/teachers/{teacher}", s.student(s.removeTeacher)},
		{"GET /api/admin/proposals", s.student(s.proposals)},
		{"POST /api/admin/proposals/{id}", s.student(s.decideProposal)},
		{"PUT /api/admin/remaining", s.student(s.saveRemaining)},
		{"GET /api/admin/timetable", s.student(s.timetable)},
		{"PUT /api/admin/timetable", s.student(s.saveSlot)},
		{"GET /api/admin/replacements", s.student(s.changedDays)},
		{"GET /api/admin/replacements/{date}", s.student(s.changes)},
		{"PUT /api/admin/replacements/{date}", s.student(s.saveChanges)},
		{"GET /api/admin/imports", s.student(s.importList)},
		{"PUT /api/admin/imports/{id}", s.student(s.saveImport)},
		{"POST /api/admin/imports/{id}/publish", s.student(s.publishImport)},
		{"POST /api/admin/imports/{id}/reject", s.student(s.rejectImport)},
		{"GET /api/admin/saturdays", s.student(s.saturdays)},
		{"PUT /api/admin/saturdays/{date}", s.student(s.saveSaturday)},
		{"POST /api/admin/schedule/{date}/announce", s.student(s.announceSchedule)},
		{"POST /api/admin/announcements", s.student(s.announce)},
		{"PUT /api/admin/timetable/file", s.student(s.saveTimetable)},
		{"POST /api/admin/timetable/file", s.student(s.sendTimetable)},
		{"POST /api/admin/imports/photos", s.student(s.uploadPhoto)},
		{"PUT /api/admin/maintenance", s.student(s.maintenance)},
		{"GET /api/admin/log", s.student(s.log)},
		{"GET /api/admin/reports", s.student(s.reports)},
		{"POST /api/admin/reports/{id}/close", s.student(s.closeReport)},
	}
}
