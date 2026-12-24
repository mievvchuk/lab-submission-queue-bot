-- +goose Up
-- Лише нові таблиці: попередня версія їх не бачить, тому повернення до неї не потребує відкату схеми.

-- Telegram може доставити те саме оновлення повторно.
CREATE TABLE telegram_updates (
    update_id BIGINT PRIMARY KEY,
    received_at TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX ix_telegram_updates_received ON telegram_updates (received_at);

-- Незавершений діалог із ботом. Зберігається, щоб перезапуск не губив введення.
CREATE TABLE bot_dialogs (
    telegram_id BIGINT PRIMARY KEY,
    step TEXT NOT NULL,
    data JSONB NOT NULL DEFAULT '{}',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- Повідомлення записуються в тій самій транзакції, що й зміна, а надсилаються окремо.
CREATE TABLE notifications (
    id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    telegram_id BIGINT NOT NULL,
    dedupe_key TEXT NOT NULL UNIQUE,
    body TEXT NOT NULL,
    buttons JSONB,
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'sent', 'failed')),
    attempts INTEGER NOT NULL DEFAULT 0,
    send_after TIMESTAMPTZ NOT NULL DEFAULT now(),
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    sent_at TIMESTAMPTZ
);
CREATE INDEX ix_notifications_pending ON notifications (send_after, id) WHERE status = 'pending';

CREATE INDEX ix_queue_entries_user ON queue_entries (user_id, session_id);
CREATE INDEX ix_queue_entries_session ON queue_entries (session_id, status);

-- +goose Down
DROP INDEX ix_queue_entries_session;
DROP INDEX ix_queue_entries_user;
DROP TABLE notifications;
DROP TABLE bot_dialogs;
DROP TABLE telegram_updates;
