package bot

import (
	"context"
	"log/slog"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/polls"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/students"
)

func (b *Bot) linkGroup(ctx context.Context, r *request) error {
	if err := b.identify(ctx, r); err != nil {
		return err
	}
	if err := b.Polls.LinkGroup(ctx, r.student, r.groupID); err != nil {
		return err
	}
	return b.send(ctx, r.groupID, "✅ Чат прив'язано. Сюди надходитимуть опитування групи.", nil)
}

func (b *Bot) pollList(ctx context.Context, r *request) error {
	list, err := b.Polls.List(ctx, r.student)
	if err != nil {
		return err
	}
	text := "🗳 <b>Опитування</b>\nОберіть опитування, щоб проголосувати або побачити підсумки."
	if len(list) == 0 {
		text = "🗳 <b>Опитування</b>\nПоки що їх немає."
	}
	var rows buttons
	for _, poll := range list[:min(len(list), 8)] {
		mark := "🟢 "
		if !poll.Active {
			mark = "⚪️ "
		}
		rows = append(rows, []Button{button(mark+poll.Question, "vo", poll.ID)})
	}
	return b.show(ctx, r, text, rows)
}

func (b *Bot) pollCard(ctx context.Context, r *request) error {
	poll, err := b.Polls.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	return b.showPoll(ctx, r, poll)
}

func (b *Bot) showPoll(ctx context.Context, r *request, poll polls.Poll) error {
	return b.show(ctx, r, b.Polls.HTML(poll), append(polls.Buttons(poll), []Button{button("⬅️ Усі опитування", "vl")}))
}

func (b *Bot) vote(ctx context.Context, r *request) error {
	poll, err := b.Polls.Vote(ctx, r.student, r.id(1), int(r.id(2)))
	if err != nil {
		return err
	}
	toast := "Голос скасовано"
	if poll.Options[r.id(2)].Mine {
		toast = "Голос прийнято"
	}
	b.answer(ctx, r, toast, false)
	if r.groupID == 0 {
		return b.showPoll(ctx, r, poll)
	}
	shared, err := b.Polls.Get(ctx, students.Student{}, poll.ID)
	if err != nil {
		return err
	}
	if err := b.show(ctx, r, b.Polls.HTML(shared), polls.Buttons(shared)); err != nil {
		// Голос уже збережено, а лічильник у чаті оновить наступне натискання.
		slog.WarnContext(ctx, "group poll was not refreshed", "error", b.clean(err))
	}
	return nil
}
