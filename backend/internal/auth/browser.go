package auth

import (
	"context"
	"crypto"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	FlowLifetime    = 10 * time.Minute
	telegramIssuer  = "https://oauth.telegram.org"
	providerTimeout = 12 * time.Second
	maxAnswer       = 64 << 10
	maxCode         = 4096
	keysFresh       = time.Hour
	keysRetry       = time.Minute // Не частіше: інакше підроблені токени змушували б щоразу звертатися до Telegram.
)

// LoginFailure — причина невдалого входу. Її можна показати в адресі та журналі: відповіді Telegram тут немає.
type LoginFailure string

func (f LoginFailure) Error() string { return "browser login: " + string(f) }

const (
	loginExpired     LoginFailure = "expired"
	loginCancelled   LoginFailure = "cancelled"
	loginUnavailable LoginFailure = "unavailable"
	loginSettings    LoginFailure = "settings"
	loginRejected    LoginFailure = "rejected"
)

// Browser — вхід через Telegram поза застосунком Telegram: OpenID Connect, код авторизації та PKCE.
type Browser struct {
	service      *Service
	clientID     string
	clientSecret string
	redirect     string
	issuer       string
	client       *http.Client

	mutex     sync.Mutex
	keys      map[string]*rsa.PublicKey
	refreshed time.Time
}

// NewBrowser: origin — адреса сайту. Адресу origin/auth/telegram/callback реєструють у BotFather.
func NewBrowser(service *Service, clientID, clientSecret, origin string) *Browser {
	return &Browser{service: service, clientID: clientID, clientSecret: clientSecret, redirect: origin + "/auth/telegram/callback", issuer: telegramIssuer,
		client: &http.Client{Timeout: providerTimeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}}
}

// flow — таємниці однієї спроби входу. Усі вони похідні від seed із cookie, тому сервер нічого не зберігає,
// а завершити вхід може лише той браузер, який його почав.
type flow struct{ state, nonce, verifier string }

func newFlow(seed string) flow {
	return flow{state: hash("state" + seed), nonce: hash("nonce" + seed), verifier: hash("verifier" + seed)}
}

// Start повертає адресу сторінки входу Telegram і seed для cookie.
func (b *Browser) Start() (address, seed string) {
	seed = randomHex()
	attempt := newFlow(seed)
	challenge := sha256.Sum256([]byte(attempt.verifier))
	return b.issuer + "/auth?" + url.Values{
		"client_id": {b.clientID}, "redirect_uri": {b.redirect}, "response_type": {"code"}, "scope": {"openid profile"},
		"state": {attempt.state}, "nonce": {attempt.nonce},
		"code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"},
	}.Encode(), seed
}

// Finish обмінює код Telegram на сесію. query — параметри, з якими Telegram повернув користувача.
func (b *Browser) Finish(ctx context.Context, query url.Values, seed string) (Session, error) {
	attempt := newFlow(seed)
	if seed == "" || subtle.ConstantTimeCompare([]byte(query.Get("state")), []byte(attempt.state)) != 1 {
		return Session{}, loginExpired
	}
	if query.Get("error") == "access_denied" {
		return Session{}, loginCancelled
	}
	code := query.Get("code")
	if code == "" || len(code) > maxCode {
		return Session{}, loginRejected
	}
	token, err := b.exchange(ctx, code, attempt.verifier)
	if err != nil {
		return Session{}, err
	}
	telegramID, err := b.verify(ctx, token, attempt.nonce)
	if err != nil {
		return Session{}, err
	}
	return b.service.open(ctx, telegramID)
}

func (b *Browser) exchange(ctx context.Context, code, verifier string) (string, error) {
	form := url.Values{"grant_type": {"authorization_code"}, "code": {code}, "redirect_uri": {b.redirect}, "client_id": {b.clientID}, "code_verifier": {verifier}}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, b.issuer+"/token", strings.NewReader(form.Encode()))
	if err != nil {
		return "", err
	}
	request.SetBasicAuth(b.clientID, b.clientSecret)
	request.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	var answer struct {
		Token string `json:"id_token"`
		Error string `json:"error"`
	}
	status, err := b.ask(request, &answer)
	switch {
	case err != nil:
		return "", err
	case status == http.StatusOK && answer.Token != "":
		return answer.Token, nil
	case answer.Error == "invalid_grant":
		return "", loginExpired
	case status == http.StatusUnauthorized || status == http.StatusForbidden || slices.Contains([]string{"invalid_client", "invalid_scope", "unauthorized_client"}, answer.Error):
		return "", loginSettings
	}
	return "", loginRejected
}

func (b *Browser) ask(request *http.Request, answer any) (int, error) {
	response, err := b.client.Do(request)
	if err != nil {
		return 0, loginUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode >= 500 {
		return 0, loginUnavailable
	}
	if json.NewDecoder(io.LimitReader(response.Body, maxAnswer)).Decode(answer) != nil {
		return 0, loginRejected
	}
	return response.StatusCode, nil
}

// audience: стандарт дозволяє і рядок, і перелік.
type audience []string

func (a *audience) UnmarshalJSON(raw []byte) error {
	var one string
	if json.Unmarshal(raw, &one) == nil {
		*a = audience{one}
		return nil
	}
	return json.Unmarshal(raw, (*[]string)(a))
}

// verify перевіряє підпис і поля id_token та повертає Telegram ID.
func (b *Browser) verify(ctx context.Context, token, nonce string) (int64, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return 0, loginRejected
	}
	var header struct {
		Algorithm string `json:"alg"`
		KeyID     string `json:"kid"`
	}
	if decodePart(parts[0], &header) != nil || header.Algorithm != "RS256" {
		return 0, loginRejected
	}
	key, err := b.key(ctx, header.KeyID)
	if err != nil {
		return 0, err
	}
	signature, err := base64.RawURLEncoding.DecodeString(parts[2])
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if err != nil || rsa.VerifyPKCS1v15(key, crypto.SHA256, digest[:], signature) != nil {
		return 0, loginRejected
	}
	var claims struct {
		Issuer   string          `json:"iss"`
		Audience audience        `json:"aud"`
		Expires  int64           `json:"exp"`
		Issued   int64           `json:"iat"`
		Nonce    string          `json:"nonce"`
		Subject  string          `json:"sub"`
		ID       json.RawMessage `json:"id"`
	}
	if decodePart(parts[1], &claims) != nil {
		return 0, loginRejected
	}
	now := b.service.now()
	valid := claims.Issuer == b.issuer && slices.Contains(claims.Audience, b.clientID) &&
		subtle.ConstantTimeCompare([]byte(claims.Nonce), []byte(nonce)) == 1 &&
		now.Before(time.Unix(claims.Expires, 0).Add(maxClockSkew)) && !now.Add(maxClockSkew).Before(time.Unix(claims.Issued, 0))
	if !valid {
		return 0, loginRejected
	}
	// Telegram передає номер користувача в id або, у новіших відповідях, лише в sub.
	text := claims.Subject
	if claims.ID != nil {
		text = strings.Trim(string(claims.ID), `"`)
	}
	id, err := strconv.ParseInt(text, 10, 64)
	if err != nil || strconv.FormatInt(id, 10) != text || id <= 0 || id >= maxUserID {
		return 0, loginRejected
	}
	return id, nil
}

func decodePart(part string, target any) error {
	raw, err := base64.RawURLEncoding.DecodeString(part)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, target)
}

// key повертає відкритий ключ Telegram. Невідомий ключ міг з'явитися після заміни, тому перелік перечитуємо.
func (b *Browser) key(ctx context.Context, id string) (*rsa.PublicKey, error) {
	b.mutex.Lock()
	defer b.mutex.Unlock()
	age := b.service.now().Sub(b.refreshed)
	if age > keysFresh || b.keys[id] == nil && age > keysRetry {
		request, err := http.NewRequestWithContext(ctx, http.MethodGet, b.issuer+"/.well-known/jwks.json", nil)
		if err != nil {
			return nil, err
		}
		keys, err := b.readKeys(request)
		if err != nil {
			return nil, err
		}
		b.keys, b.refreshed = keys, b.service.now()
	}
	if key := b.keys[id]; key != nil {
		return key, nil
	}
	return nil, loginRejected
}

func (b *Browser) readKeys(request *http.Request) (map[string]*rsa.PublicKey, error) {
	var answer struct {
		Keys []struct {
			ID       string `json:"kid"`
			Type     string `json:"kty"`
			Modulus  string `json:"n"`
			Exponent string `json:"e"`
		} `json:"keys"`
	}
	if status, err := b.ask(request, &answer); err != nil || status != http.StatusOK {
		return nil, loginUnavailable
	}
	keys := map[string]*rsa.PublicKey{}
	for _, item := range answer.Keys {
		modulus, wrongModulus := base64.RawURLEncoding.DecodeString(item.Modulus)
		exponent, wrongExponent := base64.RawURLEncoding.DecodeString(item.Exponent)
		if item.Type != "RSA" || wrongModulus != nil || wrongExponent != nil || len(exponent) > 4 {
			continue
		}
		keys[item.ID] = &rsa.PublicKey{N: new(big.Int).SetBytes(modulus), E: int(new(big.Int).SetBytes(exponent).Int64())}
	}
	return keys, nil
}

// Reason повертає причину для адреси сторінки входу.
func Reason(err error) string {
	var failure LoginFailure
	if errors.As(err, &failure) {
		return string(failure)
	}
	return string(loginUnavailable)
}
