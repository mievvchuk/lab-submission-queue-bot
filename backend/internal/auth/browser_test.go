package auth

import (
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/mievvchuk/lab-submission-queue-bot/backend/internal/database/testdb"
)

type claims = map[string]any

// telegram — сервер входу з власним ключем. answer дозволяє зіпсувати відповідь.
type telegram struct {
	t          *testing.T
	key        *rsa.PrivateKey
	challenge  string
	nonce      string
	keyID      string
	algorithm  string
	change     func(claims)
	status     int
	failure    string
	keysServed int
}

func part(value any) string {
	raw, _ := json.Marshal(value)
	return base64.RawURLEncoding.EncodeToString(raw)
}

func (f *telegram) token(issuer string) string {
	body := claims{"iss": issuer, "aud": "42", "exp": issued.Add(time.Hour).Unix(), "iat": issued.Unix(), "nonce": f.nonce, "sub": "4242"}
	if f.change != nil {
		f.change(body)
	}
	text := part(claims{"alg": f.algorithm, "kid": f.keyID}) + "." + part(body)
	digest := sha256.Sum256([]byte(text))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.key, crypto.SHA256, digest[:])
	if err != nil {
		f.t.Fatal(err)
	}
	return text + "." + base64.RawURLEncoding.EncodeToString(signature)
}

func (f *telegram) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path == "/.well-known/jwks.json" {
		f.keysServed++
		exponent := big.NewInt(int64(f.key.E)).Bytes()
		_ = json.NewEncoder(w).Encode(claims{"keys": []claims{{"kid": "key", "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(f.key.N.Bytes()), "e": base64.RawURLEncoding.EncodeToString(exponent)}}})
		return
	}
	if f.failure != "" {
		w.WriteHeader(f.status)
		_ = json.NewEncoder(w).Encode(claims{"error": f.failure})
		return
	}
	id, secret, _ := r.BasicAuth()
	verifier := sha256.Sum256([]byte(r.FormValue("code_verifier")))
	if id != "42" || secret != "synthetic-secret" || r.FormValue("code") != "code" || base64.RawURLEncoding.EncodeToString(verifier[:]) != f.challenge ||
		r.FormValue("redirect_uri") != "https://queue.example/auth/telegram/callback" {
		f.t.Errorf("unexpected token request from %q", id)
	}
	_ = json.NewEncoder(w).Encode(claims{"id_token": f.token("http://" + r.Host)})
}

func TestBrowserLogin(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	service := NewService(testdb.New(t), vectorToken)
	service.now = func() time.Time { return issued }
	fake := &telegram{t: t, key: key, algorithm: "RS256", keyID: "key"}
	server := httptest.NewServer(fake)
	defer server.Close()
	browser := NewBrowser(service, "42", "synthetic-secret", "https://queue.example")
	browser.issuer = server.URL

	// start відкриває сторінку Telegram і повертає відповідь, з якою Telegram поверне користувача.
	start := func() (url.Values, string) {
		address, seed := browser.Start()
		target, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		query := target.Query()
		fake.challenge, fake.nonce = query.Get("code_challenge"), query.Get("nonce")
		if strings.Contains(address, seed) || strings.Contains(address, newFlow(seed).verifier) {
			t.Error("the address reveals the secret of the attempt")
		}
		return url.Values{"state": {query.Get("state")}, "code": {"code"}}, seed
	}

	for name, change := range map[string]func(claims){
		"sub": nil, "id": func(c claims) { c["id"], c["sub"] = 4242, "other" }, "list": func(c claims) { c["aud"] = []string{"7", "42"} },
	} {
		fake.change = change
		query, seed := start()
		session, err := browser.Finish(t.Context(), query, seed)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if id, err := service.Check(t.Context(), session.Token, session.CSRF, true); err != nil || id != 4242 {
			t.Errorf("%s: %d, %v", name, id, err)
		}
	}
	if fake.keysServed != 1 {
		t.Errorf("keys were requested %d times", fake.keysServed)
	}

	for name, change := range map[string]func(claims){
		"issuer": func(c claims) { c["iss"] = "https://evil.example" }, "audience": func(c claims) { c["aud"] = "7" },
		"nonce": func(c claims) { c["nonce"] = "other" }, "expired": func(c claims) { c["exp"] = issued.Add(-time.Minute).Unix() },
		"no expiry": func(c claims) { delete(c, "exp") }, "future": func(c claims) { c["iat"] = issued.Add(time.Hour).Unix() },
		"no user": func(c claims) { delete(c, "sub") }, "zero user": func(c claims) { c["id"] = 0 }, "padded user": func(c claims) { c["sub"] = "0042" },
	} {
		fake.change = change
		query, seed := start()
		if _, err := browser.Finish(t.Context(), query, seed); err != loginRejected {
			t.Errorf("%s: %v", name, err)
		}
	}
	fake.change = nil

	query, seed := start()
	for name, attempt := range map[string]struct {
		query url.Values
		seed  string
		want  LoginFailure
	}{
		"another browser": {query, "other", loginExpired}, "no cookie": {query, "", loginExpired},
		"cancelled": {url.Values{"state": query["state"], "error": {"access_denied"}}, seed, loginCancelled},
		"no code":   {url.Values{"state": query["state"]}, seed, loginRejected},
	} {
		if _, err := browser.Finish(t.Context(), attempt.query, attempt.seed); err != attempt.want {
			t.Errorf("%s: %v", name, err)
		}
	}

	fake.status = http.StatusBadRequest
	for failure, want := range map[string]LoginFailure{"invalid_grant": loginExpired, "invalid_client": loginSettings, "other": loginRejected} {
		fake.failure = failure
		if _, err := browser.Finish(t.Context(), query, seed); err != want {
			t.Errorf("%s: %v", failure, err)
		}
	}
	fake.failure, fake.status = "crash", http.StatusBadGateway
	if _, err := browser.Finish(t.Context(), query, seed); err != loginUnavailable {
		t.Errorf("a broken provider: %v", err)
	}
	fake.failure = ""

	fake.algorithm = "none"
	if _, err := browser.Finish(t.Context(), query, seed); err != loginRejected {
		t.Errorf("an unsigned token: %v", err)
	}
	fake.algorithm, fake.keyID = "RS256", "forged"
	for range 3 {
		if _, err := browser.Finish(t.Context(), query, seed); err != loginRejected {
			t.Errorf("an unknown key: %v", err)
		}
	}
	if fake.keysServed != 1 {
		t.Errorf("forged tokens made %d key requests", fake.keysServed)
	}
	fake.keyID = "key"
	if fake.key, err = rsa.GenerateKey(rand.Reader, 2048); err != nil {
		t.Fatal(err)
	}
	if _, err := browser.Finish(t.Context(), query, seed); err != loginRejected {
		t.Errorf("a token signed with another key: %v", err)
	}
}
