package bot

import (
	"context"
	"fmt"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/catalog"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/queue"
)

const lessonMinutes = 90

// manage — пульт координатора. Права щоразу перевіряє сервіс черги.
func (b *Bot) manage(ctx context.Context, r *request) error {
	return b.showManage(ctx, r, r.id(1))
}

func (b *Bot) showManage(ctx context.Context, r *request, id int32) error {
	if err := r.student.RequireAdmin(); err != nil {
		return err
	}
	item, err := b.Queues.Get(ctx, r.student, id)
	if err != nil {
		return err
	}
	rows := buttons{{button("🔔 Викликати наступного", "mn", id)}}
	if item.Lesson == nil {
		rows = append(rows, []Button{button("▶️ Почати здачу", "ml", id, lessonMinutes)})
		if item.Planned != nil {
			rows = append(rows, []Button{button("❌ Скасувати призначений час", "ml", id, 0)})
		} else if item.Type == catalog.Consultation {
			rows = append(rows, []Button{app("🕒 Призначити час", fmt.Sprintf("queues/%d", id))})
		}
	} else {
		rows = append(rows, []Button{button("⏹ Завершити здачу", "ml", id, 0)})
	}
	if item.State == queue.Open {
		rows = append(rows, []Button{button("⏸ Пауза", "mt", id, queue.Pause), button("🔒 Закрити запис", "mt", id, queue.Close)})
	} else {
		rows = append(rows, []Button{button("🔓 Відновити", "mt", id, queue.Resume)})
	}
	shown := 0
	for _, entry := range item.Entries {
		if entry.Name != "" && shown < shownEntries {
			shown++
			rows = append(rows, []Button{button(fmt.Sprintf("%d. %s", entry.Position, entry.Name), "me", id, entry.ID)})
		}
	}
	rows = append(rows, []Button{button("🔄 Нова черга", "ask", "mr", id), button("🗄 Архів", "ask", "mt", id, queue.Archive)},
		[]Button{button("⬅️ До черги", "q", id)})
	return b.show(ctx, r, "🛡 <b>Керування чергою</b>\n"+b.queueText(item), rows)
}

func (b *Bot) managed(ctx context.Context, r *request, err error, done string) error {
	if err != nil && apperr.CodeOf(err) != "stale" {
		return err
	}
	if err != nil {
		b.answer(ctx, r, "⚠️ "+err.Error(), true)
	}
	b.answer(ctx, r, done, false)
	return b.showManage(ctx, r, r.id(1))
}

func (b *Bot) next(ctx context.Context, r *request) error {
	return b.managed(ctx, r, b.Queues.Next(ctx, r.student, r.id(1)), "Студента викликано")
}

func (b *Bot) lesson(ctx context.Context, r *request) error {
	if minutes := int(r.id(2)); minutes > 0 {
		return b.managed(ctx, r, b.Queues.StartLesson(ctx, r.student, r.id(1), minutes), "Здачу розпочато")
	}
	return b.managed(ctx, r, b.Queues.StopLesson(ctx, r.student, r.id(1)), "Здачу завершено")
}

func (b *Bot) state(ctx context.Context, r *request) error {
	action := queue.Action(r.arg(2))
	if err := b.Queues.SetState(ctx, r.student, r.id(1), action); err != nil {
		return err
	}
	if action == queue.Archive {
		b.answer(ctx, r, "Чергу архівовано", false)
		return b.queueList(ctx, r)
	}
	return b.managed(ctx, r, nil, "Збережено")
}

func (b *Bot) restart(ctx context.Context, r *request) error {
	id, err := b.Queues.Restart(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	b.answer(ctx, r, "Нову чергу відкрито", false)
	return b.showManage(ctx, r, id)
}

// managedEntry показує дії над одним записом: me:черга:запис.
func (b *Bot) managedEntry(ctx context.Context, r *request) error {
	if err := r.student.RequireAdmin(); err != nil {
		return err
	}
	item, err := b.Queues.Get(ctx, r.student, r.id(1))
	if err != nil {
		return err
	}
	for _, entry := range item.Entries {
		if entry.ID != r.id(2) || entry.Name == "" {
			continue
		}
		act := func(text, command string) Button {
			return button(text, "mc", item.ID, entry.ID, entry.Revision, command)
		}
		remove := act("🗑 Вилучити", queue.CommandRemove)
		remove.Data = "ask:" + remove.Data
		return b.show(ctx, r, fmt.Sprintf("👤 <b>№%d</b> · %s", entry.Position, entryText(entry)), buttons{
			{act("🔔 Викликати", queue.CommandCall), act("⏭ Пропустити", queue.CommandSkip)},
			{act("↩️ Повернути", queue.CommandReturn), act("🔚 У кінець", queue.CommandEnd)},
			{act("✅ Зарахувати все", queue.CommandComplete), remove},
			{button("⬅️ Назад", "m", item.ID)},
		})
	}
	return apperr.New(apperr.NotFound, "Цього студента вже немає в черзі.")
}

func (b *Bot) manageEntry(ctx context.Context, r *request) error {
	return b.managed(ctx, r, b.Queues.Command(ctx, r.student, r.id(1), r.ref(2), r.arg(4), 0), "Виконано")
}
