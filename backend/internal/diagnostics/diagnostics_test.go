package diagnostics

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"
	"testing/synctest"
	"time"
)

var quietLog = slog.NewTextHandler(io.Discard, nil)

func TestOwnerGetsErrorsWithoutSecrets(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var bodies []string
		report := func(_ context.Context, _, body string) error {
			bodies = append(bodies, body)
			return nil
		}
		log := slog.New(New(quietLog, report, "very-private-key")).With("part", "<bot>")
		fail := func() {
			log.Error("failed", "error", errors.New("GET very-private-key postgresql://user:pass@host/db 123456:ABCDEFGHIJKLMNOPQRSTUVWXYZ"))
			synctest.Wait()
		}
		log.Warn("nothing special")
		fail()
		fail()
		if len(bodies) != 1 {
			t.Fatalf("the owner got %d messages", len(bodies))
		}
		for _, secret := range []string{"very-private", "user:pass", "ABCDEF"} {
			if strings.Contains(bodies[0], secret) {
				t.Errorf("%q leaked: %s", secret, bodies[0])
			}
		}
		if !strings.Contains(bodies[0], "part: &lt;bot&gt;") {
			t.Errorf("no context: %s", bodies[0])
		}
		time.Sleep(quiet)
		fail()
		if len(bodies) != 2 {
			t.Errorf("a repeated error was lost: %d", len(bodies))
		}
	})
}

func TestFailedReportDoesNotLoop(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		calls := 0
		log := slog.New(New(quietLog, func(context.Context, string, string) error { calls++; return errors.New("no database") }))
		log.Error("failed")
		synctest.Wait()
		if calls != 1 {
			t.Errorf("%d attempts", calls)
		}
	})
}
