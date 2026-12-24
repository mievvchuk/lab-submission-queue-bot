package notifications

import "context"

type muted struct {
	Sender
	ownerID int64
}

// Mute лишає фонові повідомлення тільки власнику. Решта вважаються надісланими, тому не надійдуть і пізніше.
func Mute(sender Sender, ownerID int64) Sender { return muted{sender, ownerID} }

func (m muted) Send(ctx context.Context, message Message) error {
	if message.TelegramID != m.ownerID {
		return nil
	}
	return m.Sender.Send(ctx, message)
}
