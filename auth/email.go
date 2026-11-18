package main

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"fmt"
	"html/template"
	"log"
	"math/big"
	"mime"
	"net"
	"net/http"
	"net/mail"
	"net/smtp"
	"strconv"
	"strings"
	"time"
)

const (
	maxEmailCodeAttempts = 5
	emailCodeLength      = 6
)

type emailChallenge struct {
	Email     string `json:"email"`
	Redirect  string `json:"rd"`
	Nonce     string `json:"nonce"`
	ExpiresAt int64  `json:"exp"`
}

type issuedEmailCode struct {
	Token string
	Code  string
	Nonce string
}

type emailCodeRecord struct {
	CodeHash  [sha256.Size]byte
	ExpiresAt time.Time
	Attempts  int
}

type emailLoginData struct {
	State string
	Error string
}

type emailCodeData struct {
	State     string
	Challenge string
	Email     string
	Error     string
}

var emailLoginTemplate = template.Must(template.New("email-login").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Вход — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf;--accent-hover:#2459b8}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff;--accent-hover:#6aa2ff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 6px}
p{color:var(--muted);margin:0 0 20px}
label{display:block;font-size:13px;font-weight:600;margin-bottom:6px}
input{width:100%;border:1px solid var(--line);border-radius:10px;padding:11px 12px;background:var(--card);color:var(--text);font:inherit}
input:focus{outline:2px solid color-mix(in srgb,var(--accent) 35%,transparent);border-color:var(--accent)}
button{width:100%;margin-top:14px;border:0;border-radius:10px;padding:11px 14px;background:var(--accent);color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--accent-hover)}
.note{margin-top:16px;font-size:12px;color:var(--muted)}
.error{margin:0 0 16px;padding:10px 12px;border-radius:10px;background:#fde8e8;color:#a40000;font-size:13px}
@media (prefers-color-scheme:dark){.error{background:#3a1d1d;color:#ffb4b4}}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Вход по email</h1>
<p>Введите рабочий email — мы отправим код для входа без пароля.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/auth/email/login">
<input type="hidden" name="state" value="{{.State}}">
<label for="email">Email</label>
<input id="email" type="email" name="email" autocomplete="email" required autofocus placeholder="name@example.com">
<button type="submit">Отправить код</button>
</form>
<div class="note">Код действует ограниченное время. Если адрес не найден в справочнике сотрудников, письмо не отправится.</div>
</main>
</body>
</html>
`))

var emailSentTemplate = template.Must(template.New("email-sent").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Проверьте почту — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 8px}
p{color:var(--muted);margin:0 0 20px}
a{display:inline-block;border-radius:10px;padding:10px 16px;background:var(--accent);color:#fff;text-decoration:none;font-weight:600}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Проверьте почту</h1>
<p>Если адрес зарегистрирован в справочнике сотрудников, мы отправили код для входа.</p>
<a href="/auth/login">Вернуться ко входу</a>
</main>
</body>
</html>
`))

var emailCodeTemplate = template.Must(template.New("email-code").Parse(`<!doctype html>
<html lang="ru">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Введите код — Дисциплинарная комиссия</title>
<style>
:root{color-scheme:light dark;--bg:#f5f6f8;--card:#fff;--text:#1c1e21;--muted:#65676b;--line:#e4e6eb;--accent:#2d6cdf;--accent-hover:#2459b8}
@media (prefers-color-scheme:dark){:root{--bg:#18191a;--card:#242526;--text:#e4e6eb;--muted:#b0b3b8;--line:#3e4042;--accent:#4a8cff;--accent-hover:#6aa2ff}}
*{box-sizing:border-box}
body{margin:0;min-height:100vh;display:flex;align-items:center;justify-content:center;background:var(--bg);color:var(--text);font:15px/1.45 system-ui,-apple-system,"Segoe UI",Roboto,sans-serif;padding:24px}
.card{width:100%;max-width:460px;background:var(--card);border:1px solid var(--line);border-radius:16px;padding:28px;box-shadow:0 18px 50px rgba(0,0,0,.12)}
.logo{font-size:12px;letter-spacing:.12em;text-transform:uppercase;color:var(--muted);margin-bottom:10px}
h1{font-size:22px;line-height:1.2;margin:0 0 6px}
p{color:var(--muted);margin:0 0 20px}
label{display:block;font-size:13px;font-weight:600;margin-bottom:6px}
input{width:100%;border:1px solid var(--line);border-radius:10px;padding:11px 12px;background:var(--card);color:var(--text);font:inherit}
input:focus{outline:2px solid color-mix(in srgb,var(--accent) 35%,transparent);border-color:var(--accent)}
button{width:100%;margin-top:14px;border:0;border-radius:10px;padding:11px 14px;background:var(--accent);color:#fff;font:inherit;font-weight:600;cursor:pointer}
button:hover{background:var(--accent-hover)}
.note{margin-top:16px;font-size:12px;color:var(--muted)}
.error{margin:0 0 16px;padding:10px 12px;border-radius:10px;background:#fde8e8;color:#a40000;font-size:13px}
@media (prefers-color-scheme:dark){.error{background:#3a1d1d;color:#ffb4b4}}
</style>
</head>
<body>
<main class="card">
<div class="logo">Дисциплинарная комиссия</div>
<h1>Введите код</h1>
<p>Мы отправили код на <strong>{{.Email}}</strong>.</p>
{{if .Error}}<p class="error">{{.Error}}</p>{{end}}
<form method="post" action="/auth/email/verify">
<input type="hidden" name="state" value="{{.State}}">
<input type="hidden" name="challenge" value="{{.Challenge}}">
<label for="code">Код из письма</label>
<input id="code" name="code" type="text" inputmode="numeric" autocomplete="one-time-code" pattern="[0-9]{6}" maxlength="6" required autofocus placeholder="000000">
<button type="submit">Войти</button>
</form>
<div class="note">Код действует ограниченное время и используется один раз. <a href="/auth/login">Запросить новый код</a></div>
</main>
</body>
</html>
`))

func (a *App) emailLogin(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "email" {
		a.renderError(w, http.StatusNotFound, "Вход по email отключён.")
		return
	}
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.renderError(w, http.StatusBadRequest, "Некорректная форма входа.")
		return
	}

	st, ok := a.currentState(r)
	if !ok {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(r.FormValue("state"))) != 1 {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Некорректная сессия входа. Попробуйте войти снова.")
		return
	}

	email := normalizeEmail(r.FormValue("email"))
	if !validEmail(email) {
		a.renderEmailLoginError(w, *st, "Введите корректный email.")
		return
	}
	if _, err := a.lookupEmployeeByEmail(r.Context(), email); err != nil {
		if errors.Is(err, errEmployeeNotFound) {
			a.clearState(w)
			a.renderEmailSent(w)
			return
		}
		log.Printf("employee_directory email lookup failed: %v", err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить сотрудника. Попробуйте позже.")
		return
	}

	if !a.canSendEmail(email) {
		a.clearState(w)
		a.renderEmailSent(w)
		return
	}

	issued, err := a.issueEmailCode(email, st.Redirect)
	if err != nil {
		log.Printf("create email login code failed: %v", err)
		a.clearState(w)
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать код входа.")
		return
	}
	if err := a.sendEmail(r.Context(), email, issued.Code); err != nil {
		a.deleteEmailCode(issued.Nonce)
		log.Printf("send email login code failed: %v", err)
		a.clearState(w)
		a.renderError(w, http.StatusBadGateway, "Не удалось отправить письмо. Попробуйте позже.")
		return
	}
	a.markEmailSent(email)
	a.renderEmailCode(w, st.State, issued.Token, email, "", http.StatusOK)
}

func (a *App) emailVerify(w http.ResponseWriter, r *http.Request) {
	if a.cfg.Provider != "email" {
		a.renderError(w, http.StatusNotFound, "Вход по email отключён.")
		return
	}
	if r.Method != http.MethodPost {
		http.Redirect(w, r, "/auth/login", http.StatusFound)
		return
	}
	if err := r.ParseForm(); err != nil {
		a.renderError(w, http.StatusBadRequest, "Некорректная форма входа.")
		return
	}

	st, ok := a.currentState(r)
	if !ok {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	if subtle.ConstantTimeCompare([]byte(st.State), []byte(r.FormValue("state"))) != 1 {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Некорректная сессия входа. Попробуйте войти снова.")
		return
	}

	challengeToken := strings.TrimSpace(r.FormValue("challenge"))
	var ch emailChallenge
	if challengeToken == "" || a.unsign(challengeToken, &ch) != nil {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Сессия входа истекла. Попробуйте войти снова.")
		return
	}
	ch.Email = normalizeEmail(ch.Email)
	if ch.ExpiresAt <= time.Now().Unix() || ch.Nonce == "" || !validEmail(ch.Email) {
		a.clearState(w)
		a.renderError(w, http.StatusBadRequest, "Код истёк. Запросите новый код.")
		return
	}

	code := strings.TrimSpace(r.FormValue("code"))
	if !validEmailCode(code) {
		a.renderEmailCode(w, st.State, challengeToken, ch.Email, "Введите 6-значный код из письма.", http.StatusBadRequest)
		return
	}

	entry, err := a.lookupEmployeeByEmail(r.Context(), ch.Email)
	if err != nil {
		a.clearState(w)
		if errors.Is(err, errEmployeeNotFound) {
			log.Printf("email user %s is not linked to employee_directory", ch.Email)
			a.renderError(w, http.StatusForbidden, "Ваш email не привязан к сотруднику. Обратитесь к администратору.")
			return
		}
		log.Printf("employee_directory email lookup failed for %s: %v", ch.Email, err)
		a.renderError(w, http.StatusBadGateway, "Не удалось проверить сотрудника. Попробуйте позже.")
		return
	}

	if !a.consumeEmailCode(ch.Nonce, code) {
		a.renderEmailCode(w, st.State, challengeToken, ch.Email, "Неверный или истёкший код. Запросите новый код.", http.StatusBadRequest)
		return
	}

	name := strings.TrimSpace(entry.Name)
	if name == "" {
		name = ch.Email
	}
	user := User{
		ID:         "email:" + ch.Email,
		Name:       name,
		Email:      ch.Email,
		EmployeeID: entry.ID,
	}
	if err := a.setSession(w, user); err != nil {
		log.Printf("set session failed: %v", err)
		a.renderError(w, http.StatusInternalServerError, "Не удалось создать сессию.")
		return
	}
	a.clearState(w)
	http.Redirect(w, r, sanitizeRedirect(ch.Redirect), http.StatusFound)
}

func (a *App) issueEmailCode(email, redirect string) (issuedEmailCode, error) {
	nonce, err := randomToken(24)
	if err != nil {
		return issuedEmailCode{}, err
	}
	code, err := newEmailCode()
	if err != nil {
		return issuedEmailCode{}, err
	}
	ttl := a.cfg.Email.LinkTTL
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	expires := time.Now().Add(ttl)
	token, err := a.sign(emailChallenge{
		Email:     normalizeEmail(email),
		Redirect:  sanitizeRedirect(redirect),
		Nonce:     nonce,
		ExpiresAt: expires.Unix(),
	})
	if err != nil {
		return issuedEmailCode{}, err
	}

	a.emailMu.Lock()
	if a.emailCodes == nil {
		a.emailCodes = make(map[string]emailCodeRecord)
	}
	a.cleanupEmailCodesLocked(time.Now())
	a.emailCodes[nonce] = emailCodeRecord{
		CodeHash:  sha256.Sum256([]byte(code)),
		ExpiresAt: expires,
	}
	a.emailMu.Unlock()

	return issuedEmailCode{Token: token, Code: code, Nonce: nonce}, nil
}

func (a *App) consumeEmailCode(nonce, code string) bool {
	a.emailMu.Lock()
	defer a.emailMu.Unlock()
	a.cleanupEmailCodesLocked(time.Now())

	rec, ok := a.emailCodes[nonce]
	if !ok || rec.ExpiresAt.Before(time.Now()) || rec.Attempts >= maxEmailCodeAttempts {
		delete(a.emailCodes, nonce)
		return false
	}

	got := sha256.Sum256([]byte(code))
	if subtle.ConstantTimeCompare(got[:], rec.CodeHash[:]) != 1 {
		rec.Attempts++
		if rec.Attempts >= maxEmailCodeAttempts {
			delete(a.emailCodes, nonce)
		} else {
			a.emailCodes[nonce] = rec
		}
		return false
	}

	delete(a.emailCodes, nonce)
	return true
}

func (a *App) deleteEmailCode(nonce string) {
	a.emailMu.Lock()
	defer a.emailMu.Unlock()
	delete(a.emailCodes, nonce)
}

func (a *App) cleanupEmailCodesLocked(now time.Time) {
	for nonce, rec := range a.emailCodes {
		if rec.ExpiresAt.Before(now) {
			delete(a.emailCodes, nonce)
		}
	}
}

func (a *App) sendEmail(ctx context.Context, to, code string) error {
	if a.cfg.Email.DevLog {
		log.Printf("email login code for %s: %s", to, code)
		return nil
	}

	cfg := a.cfg.Email
	if cfg.SMTPHost == "" {
		return fmt.Errorf("SMTP host is not configured")
	}

	from := cfg.From
	addrFrom, err := mail.ParseAddress(from)
	if err != nil {
		return fmt.Errorf("invalid AUTH_SMTP_FROM: %w", err)
	}
	from = addrFrom.Address
	msg := emailMessage(cfg.From, to, cfg.Subject, code, cfg.LinkTTL)

	addr := net.JoinHostPort(cfg.SMTPHost, strconv.Itoa(cfg.SMTPPort))
	dialer := net.Dialer{Timeout: 10 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp", addr)
	if err != nil {
		return err
	}
	defer conn.Close()

	tlsConfig := &tls.Config{ServerName: cfg.SMTPHost, MinVersion: tls.VersionTLS12}
	if cfg.SMTPImplicitTLS {
		tlsConn := tls.Client(conn, tlsConfig)
		if err := tlsConn.HandshakeContext(ctx); err != nil {
			return err
		}
		conn = tlsConn
	}

	client, err := smtp.NewClient(conn, cfg.SMTPHost)
	if err != nil {
		return err
	}
	defer client.Close()

	if !cfg.SMTPImplicitTLS && cfg.SMTPTLS {
		if ok, _ := client.Extension("STARTTLS"); !ok {
			return fmt.Errorf("SMTP server does not support STARTTLS")
		}
		if err := client.StartTLS(tlsConfig); err != nil {
			return err
		}
	}

	if cfg.SMTPUsername != "" {
		auth := smtp.PlainAuth("", cfg.SMTPUsername, cfg.SMTPPassword, cfg.SMTPHost)
		if err := client.Auth(auth); err != nil {
			return err
		}
	}

	if err := client.Mail(from); err != nil {
		return err
	}
	if err := client.Rcpt(to); err != nil {
		return err
	}
	w, err := client.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write([]byte(msg)); err != nil {
		_ = w.Close()
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return client.Quit()
}

func emailMessage(from, to, subject, code string, ttl time.Duration) string {
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	body := "Здравствуйте!\r\n\r\n" +
		"Ваш код для входа в «Дисциплинарную комиссию»:\r\n\r\n" +
		code + "\r\n\r\n" +
		"Код действует " + ttl.String() + ". Если вы не запрашивали вход, проигнорируйте это письмо.\r\n"
	header := func(value string) string {
		return strings.NewReplacer("\r", "", "\n", "").Replace(value)
	}

	messageID := ""
	if id, err := randomToken(18); err == nil {
		domain := "localhost"
		if addr, err := mail.ParseAddress(from); err == nil {
			if at := strings.LastIndex(addr.Address, "@"); at >= 0 && at+1 < len(addr.Address) {
				domain = addr.Address[at+1:]
			}
		}
		messageID = "<" + id + "@" + domain + ">"
	}

	msg := "From: " + header(from) + "\r\n" +
		"To: " + header(to) + "\r\n" +
		"Reply-To: " + header(from) + "\r\n"
	if messageID != "" {
		msg += "Message-ID: " + header(messageID) + "\r\n"
	}
	return msg +
		"Subject: " + mime.QEncoding.Encode("UTF-8", header(subject)) + "\r\n" +
		"Date: " + time.Now().Format(time.RFC1123Z) + "\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: text/plain; charset=UTF-8\r\n" +
		"Content-Transfer-Encoding: 8bit\r\n" +
		"\r\n" + body
}

func (a *App) renderEmailLogin(w http.ResponseWriter, st stateData) {
	a.renderEmailLoginStatus(w, st, "", http.StatusOK)
}

func (a *App) renderEmailLoginError(w http.ResponseWriter, st stateData, message string) {
	a.renderEmailLoginStatus(w, st, message, http.StatusBadRequest)
}

func (a *App) renderEmailLoginStatus(w http.ResponseWriter, st stateData, message string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := emailLoginTemplate.Execute(w, emailLoginData{State: st.State, Error: message}); err != nil {
		log.Printf("render email login: %v", err)
	}
}

func (a *App) renderEmailSent(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if err := emailSentTemplate.Execute(w, nil); err != nil {
		log.Printf("render email sent: %v", err)
	}
}

func (a *App) renderEmailCode(w http.ResponseWriter, state, challenge, email, message string, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	data := emailCodeData{
		State:     state,
		Challenge: challenge,
		Email:     email,
		Error:     message,
	}
	if err := emailCodeTemplate.Execute(w, data); err != nil {
		log.Printf("render email code: %v", err)
	}
}

func newEmailCode() (string, error) {
	limit := new(big.Int).Exp(big.NewInt(10), big.NewInt(emailCodeLength), nil)
	n, err := rand.Int(rand.Reader, limit)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%0*d", emailCodeLength, n.Int64()), nil
}

func validEmailCode(code string) bool {
	if len(code) != emailCodeLength {
		return false
	}
	for _, c := range code {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

func (a *App) canSendEmail(email string) bool {
	interval := a.cfg.Email.ResendInterval
	if interval <= 0 {
		return true
	}
	a.emailMu.Lock()
	defer a.emailMu.Unlock()
	if a.emailLastSent == nil {
		a.emailLastSent = make(map[string]time.Time)
	}
	now := time.Now()
	for key, sent := range a.emailLastSent {
		if now.Sub(sent) > 10*interval {
			delete(a.emailLastSent, key)
		}
	}
	if last, ok := a.emailLastSent[email]; ok && now.Sub(last) < interval {
		return false
	}
	return true
}

func (a *App) markEmailSent(email string) {
	a.emailMu.Lock()
	defer a.emailMu.Unlock()
	if a.emailLastSent == nil {
		a.emailLastSent = make(map[string]time.Time)
	}
	a.emailLastSent[email] = time.Now()
}

func normalizeEmail(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

func validEmail(email string) bool {
	if email == "" || len(email) > 254 || strings.ContainsAny(email, " \t\r\n") {
		return false
	}
	addr, err := mail.ParseAddress(email)
	return err == nil && addr.Name == "" && addr.Address == email
}
