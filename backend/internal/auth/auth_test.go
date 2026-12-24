package auth

import (
	"encoding/hex"
	"net/url"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/apperr"
	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

func TestMain(m *testing.M) {
	code := m.Run()
	testdb.Cleanup()
	os.Exit(code)
}

// Вектор обчислено незалежно від цього коду та звірено з перевіркою aiogram. Токен і користувач вигадані.
const (
	vectorToken = "123456:SYNTHETIC-TEST-TOKEN"
	vector      = "query_id=AAE&user=%7B%22id%22%3A4242%2C%22first_name%22%3A%22%D0%A2%D0%B5%D1%81%D1%82%22%2C%22username%22%3A%22synthetic%22%7D" +
		"&auth_date=1798113600&signature=c2lnbmF0dXJl&hash=791c235a3965abf55470d11b51846734ebb334235b124a1511f9cd56c0133afd"
)

var issued = time.Unix(1798113600, 0)

// signed підписує довільні поля, щоб окремо перевірити те, що йде після підпису.
func signed(fields map[string]string) string {
	values := url.Values{}
	var lines []string
	for key, value := range fields {
		values.Set(key, value)
		lines = append(lines, key+"="+value)
	}
	slices.Sort(lines)
	values.Set("hash", hex.EncodeToString(sign([]byte(strings.Join(lines, "\n")), sign([]byte(vectorToken), []byte("WebAppData")))))
	return values.Encode()
}

func TestVerifyInitData(t *testing.T) {
	if id, err := VerifyInitData(vector, vectorToken, issued.Add(time.Minute)); err != nil || id != 4242 {
		t.Fatalf("a valid signature was rejected: %d, %v", id, err)
	}
	cases := []struct {
		name, raw, token string
		now              time.Time
	}{
		{"empty", "", vectorToken, issued},
		{"another bot", vector, "1:OTHER", issued},
		{"changed user", strings.Replace(vector, "4242", "4243", 1), vectorToken, issued},
		{"no hash", strings.Split(vector, "&hash")[0], vectorToken, issued},
		{"broken hash", strings.Replace(vector, "hash=79", "hash=zz", 1), vectorToken, issued},
		{"extra field", vector + "&admin=1", vectorToken, issued},
		{"repeated field", vector + "&auth_date=1798113600", vectorToken, issued},
		{"expired", vector, vectorToken, issued.Add(time.Hour + time.Second)},
		{"from the future", vector, vectorToken, issued.Add(-time.Minute)},
		{"too long", vector + "&x=" + strings.Repeat("a", maxInitData), vectorToken, issued},
		{"bad encoding", vector + "&x=%zz", vectorToken, issued},
	}
	for _, tc := range cases {
		if _, err := VerifyInitData(tc.raw, tc.token, tc.now); !apperr.Is(err, apperr.Unauthorized) {
			t.Errorf("%s: got %v", tc.name, err)
		}
	}
	for name, user := range map[string]string{
		"bot": `{"id":5,"is_bot":true}`, "zero": `{"id":0}`, "negative": `{"id":-5}`, "text": `{"id":"5"}`, "missing": ``, "huge": `{"id":4503599627370496}`,
	} {
		raw := signed(map[string]string{"auth_date": "1798113600", "user": user})
		if _, err := VerifyInitData(raw, vectorToken, issued); !apperr.Is(err, apperr.Unauthorized) {
			t.Errorf("user %s: got %v", name, err)
		}
	}
}

func TestSession(t *testing.T) {
	base := testdb.New(t)
	s := NewService(base, vectorToken)
	now := issued
	s.now = func() time.Time { return now }
	ctx := t.Context()
	session, err := s.Login(ctx, vector)
	if err != nil {
		t.Fatal(err)
	}
	var stored string
	if err := base.Pool.QueryRow(ctx, "SELECT token_hash FROM browser_sessions").Scan(&stored); err != nil || stored == session.Token {
		t.Fatalf("the session key must be stored as a hash: %v", err)
	}
	if id, err := s.Check(ctx, session.Token, "", false); err != nil || id != 4242 {
		t.Errorf("reading: %d, %v", id, err)
	}
	if _, err := s.Check(ctx, session.Token, "wrong", true); !apperr.Is(err, apperr.Forbidden) {
		t.Errorf("a change without the CSRF key: %v", err)
	}
	if _, err := s.Check(ctx, session.Token, session.CSRF, true); err != nil {
		t.Errorf("a valid change: %v", err)
	}
	now = issued.Add(SessionLifetime + time.Second)
	if _, err := s.Check(ctx, session.Token, session.CSRF, true); !apperr.Is(err, apperr.Unauthorized) {
		t.Errorf("an expired session: %v", err)
	}
	now = issued
	if err := s.Logout(ctx, session.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Check(ctx, session.Token, "", false); !apperr.Is(err, apperr.Unauthorized) {
		t.Errorf("a closed session: %v", err)
	}
}
