package notifications

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

type fakeSender struct {
	mutex sync.Mutex
	sent  []Message
	err   error
}

func (f *fakeSender) Send(_ context.Context, message Message) error {
	f.mutex.Lock()
	defer f.mutex.Unlock()
	if f.err == nil {
		f.sent = append(f.sent, message)
	}
	return f.err
}

func status(t *testing.T, base *database.DB) (state string, attempts int, wait time.Duration) {
	t.Helper()
	var seconds float64
	err := base.Pool.QueryRow(t.Context(), "SELECT status, attempts, extract(epoch FROM send_after - now()) FROM notifications").Scan(&state, &attempts, &seconds)
	if err != nil {
		t.Fatal(err)
	}
	return state, attempts, time.Duration(seconds * float64(time.Second))
}

func enqueue(t *testing.T, base *database.DB, id int64) {
	t.Helper()
	message := Message{TelegramID: id, Key: "test", Body: "Текст", Buttons: [][]Button{{{Text: "Відкрити", Data: "q:1"}}}}
	if err := Queue(t.Context(), base.Queries, message); err != nil {
		t.Fatal(err)
	}
}

func TestDeliverOnce(t *testing.T) {
	base := testdb.New(t)
	enqueue(t, base, 7)
	enqueue(t, base, 7) // Той самий ключ.
	enqueue(t, base, -1)
	sender := &fakeSender{}
	var group sync.WaitGroup
	for range 4 { // Кілька процесів не надсилають повідомлення двічі.
		group.Go(func() {
			if err := NewWorker(base, sender).Deliver(context.Background()); err != nil {
				t.Error(err)
			}
		})
	}
	group.Wait()
	if len(sender.sent) != 1 || sender.sent[0].Buttons[0][0].Data != "q:1" {
		t.Fatalf("unexpected messages: %+v", sender.sent)
	}
	if state, _, _ := status(t, base); state != "sent" {
		t.Errorf("status = %s", state)
	}
}

func TestDeliveryErrors(t *testing.T) {
	cases := []struct {
		name     string
		err      error
		state    string
		min, max time.Duration
	}{
		{"retry after", Delay{time.Minute}, "pending", 59 * time.Second, 62 * time.Second},
		{"temporary", errors.New("timeout"), "pending", 28 * time.Second, 31 * time.Second},
		{"blocked bot", ErrUnreachable, "failed", 0, 3 * time.Minute},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := testdb.New(t)
			enqueue(t, base, 7)
			if err := NewWorker(base, &fakeSender{err: tc.err}).Deliver(t.Context()); err != nil {
				t.Fatal(err)
			}
			state, attempts, wait := status(t, base)
			if state != tc.state || attempts != 1 || wait < tc.min || wait > tc.max {
				t.Errorf("got %s after %d attempts, next in %s", state, attempts, wait)
			}
		})
	}
}

func TestGivesUpAfterManyAttempts(t *testing.T) {
	base := testdb.New(t)
	enqueue(t, base, 7)
	worker := NewWorker(base, &fakeSender{err: errors.New("timeout")})
	for range maxAttempts {
		if _, err := base.Pool.Exec(t.Context(), "UPDATE notifications SET send_after = now()"); err != nil {
			t.Fatal(err)
		}
		if err := worker.Deliver(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	if state, attempts, _ := status(t, base); state != "failed" || attempts != maxAttempts {
		t.Errorf("got %s after %d attempts", state, attempts)
	}
}

func TestOldMessagesAreNotSent(t *testing.T) {
	base := testdb.New(t)
	enqueue(t, base, 7)
	if _, err := base.Pool.Exec(t.Context(), "UPDATE notifications SET created_at = now() - interval '13 hours'"); err != nil {
		t.Fatal(err)
	}
	sender := &fakeSender{}
	if err := NewWorker(base, sender).Deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 0 {
		t.Error("a call from yesterday was delivered today")
	}
}

func TestMuteLeavesOnlyTheOwner(t *testing.T) {
	base := testdb.New(t)
	for _, message := range []Message{
		{TelegramID: 7, Key: "student", Body: "Текст"},
		{TelegramID: -5, Key: "group", Body: "Текст", Group: true},
		{TelegramID: 100, Key: "owner", Body: "Текст"},
	} {
		if err := Queue(t.Context(), base.Queries, message); err != nil {
			t.Fatal(err)
		}
	}
	sender := &fakeSender{}
	if err := NewWorker(base, Mute(sender, 100)).Deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	// Після вмикання сповіщень старі повідомлення не мають надійти.
	if err := NewWorker(base, sender).Deliver(t.Context()); err != nil {
		t.Fatal(err)
	}
	if len(sender.sent) != 1 || sender.sent[0].TelegramID != 100 {
		t.Errorf("unexpected messages: %+v", sender.sent)
	}
}
