package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newEmailLoginApp(t *testing.T, employeeHandler http.HandlerFunc) *App {
	t.Helper()

	employeeSrv := httptest.NewServer(employeeHandler)
	t.Cleanup(employeeSrv.Close)

	app := testApp()
	app.cfg.Provider = "email"
	app.cfg.BaseURL = "https://app.example"
	app.cfg.EmployeeDirectoryURL = employeeSrv.URL
	app.cfg.Email = EmailConfig{
		LinkTTL:        10 * time.Minute,
		ResendInterval: time.Minute,
		Subject:        "Вход в Дисциплинарную комиссию",
		From:           "no-reply@test.local",
		DevLog:         true,
	}
	return app
}

func employeeEmailHandler(email string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]any{{
				"id":      42,
				"dnumber": "СК-0000000042",
				"name":    "Иванов Иван",
				"email":   email,
				"status":  1,
			}},
		})
	}
}

func emailLoginRequest(t *testing.T, app *App, state, email string) *http.Request {
	t.Helper()

	st := stateData{
		State:     state,
		Redirect:  "/table/7",
		ExpiresAt: time.Now().Add(time.Minute).Unix(),
	}
	rec := httptest.NewRecorder()
	if err := app.setState(rec, st); err != nil {
		t.Fatal(err)
	}

	form := url.Values{"state": {state}, "email": {email}}
	req := httptest.NewRequest(http.MethodPost, "/auth/email/login", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	return req
}

func emailVerifyRequest(t *testing.T, app *App, state, challenge, code string) *http.Request {
	t.Helper()
	return emailVerifyRequestWithCookieState(t, app, state, state, challenge, code)
}

func emailVerifyRequestWithCookieState(t *testing.T, app *App, cookieState, formState, challenge, code string) *http.Request {
	t.Helper()

	st := stateData{
		State:     cookieState,
		Redirect:  "/table/7",
		ExpiresAt: time.Now().Add(time.Minute).Unix(),
	}
	rec := httptest.NewRecorder()
	if err := app.setState(rec, st); err != nil {
		t.Fatal(err)
	}

	form := url.Values{
		"state":     {formState},
		"challenge": {challenge},
		"code":      {code},
	}
	req := httptest.NewRequest(http.MethodPost, "/auth/email/verify", strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range rec.Result().Cookies() {
		req.AddCookie(c)
	}
	return req
}

func emailCodeFromLog(t *testing.T, output string) string {
	t.Helper()

	re := regexp.MustCompile(`email login code for [^:]+: (\d{6})`)
	matches := re.FindAllStringSubmatch(output, -1)
	if len(matches) == 0 {
		t.Fatalf("email login code not found in log: %s", output)
	}
	return matches[len(matches)-1][1]
}

func emailChallengeFromBody(t *testing.T, body string) string {
	t.Helper()

	re := regexp.MustCompile(`name="challenge" value="([^"]+)"`)
	m := re.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("challenge not found in body: %s", body)
	}
	return m[1]
}

func TestLookupEmployeeByEmail(t *testing.T) {
	type capturedRequest struct {
		path  string
		query url.Values
	}
	requests := make(chan capturedRequest, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests <- capturedRequest{path: r.URL.Path, query: r.URL.Query()}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":7,"name":"Другой","email":"other@discom.local","status":1},{"id":42,"name":"Иванов Иван","email":"Admin@Discom.Local","status":1}]}`))
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	entry, err := app.lookupEmployeeByEmail(t.Context(), "  ADMIN@discom.local ")
	if err != nil {
		t.Fatal(err)
	}
	got := <-requests
	if got.path != "/api/employee_directory" {
		t.Errorf("path = %q", got.path)
	}
	for key, want := range map[string]string{
		"e_mail__like": "admin@discom.local",
		"status":       "1",
		"limit":        "100",
	} {
		if value := got.query.Get(key); value != want {
			t.Errorf("query %s = %q, want %q", key, value, want)
		}
	}
	if entry.ID != 42 || entry.Name != "Иванов Иван" {
		t.Fatalf("unexpected entry: %+v", entry)
	}
}

func TestLookupEmployeeByEmailDuplicate(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"A","email":"admin@discom.local","status":1},{"id":2,"name":"B","email":"ADMIN@discom.local","status":1}]}`))
	}))
	defer srv.Close()

	app := testApp()
	app.cfg.EmployeeDirectoryURL = srv.URL

	_, err := app.lookupEmployeeByEmail(t.Context(), "admin@discom.local")
	if err == nil || !strings.Contains(err.Error(), "matched 2 employees") {
		t.Fatalf("error = %v, want duplicate error", err)
	}
}

func TestEmailLoginSendsCodeAndVerifyCreatesSession(t *testing.T) {
	var logs bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldWriter) })

	app := newEmailLoginApp(t, employeeEmailHandler("Admin@Discom.Local"))

	rec := httptest.NewRecorder()
	app.emailLogin(rec, emailLoginRequest(t, app, "state-value", " Admin@Discom.Local "))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Введите код") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	challenge := emailChallengeFromBody(t, rec.Body.String())
	code := emailCodeFromLog(t, logs.String())
	if !validEmailCode(code) {
		t.Fatalf("invalid code in log: %q", code)
	}

	verifyRec := httptest.NewRecorder()
	app.emailVerify(verifyRec, emailVerifyRequest(t, app, "state-value", challenge, code))

	if verifyRec.Code != http.StatusFound {
		t.Fatalf("status = %d, body=%s", verifyRec.Code, verifyRec.Body.String())
	}
	if got := verifyRec.Header().Get("Location"); got != "/table/7" {
		t.Fatalf("Location = %q", got)
	}

	var sessionCookie *http.Cookie
	for _, c := range verifyRec.Result().Cookies() {
		if c.Name == sessionCookieName && c.Value != "" {
			sessionCookie = c
		}
	}
	if sessionCookie == nil {
		t.Fatal("session cookie not set")
	}

	var s session
	if err := app.unsign(sessionCookie.Value, &s); err != nil {
		t.Fatal(err)
	}
	if s.User.ID != "email:admin@discom.local" {
		t.Errorf("ID = %q", s.User.ID)
	}
	if s.User.Email != "admin@discom.local" {
		t.Errorf("Email = %q", s.User.Email)
	}
	if s.User.EmployeeID != 42 {
		t.Errorf("EmployeeID = %d, want 42", s.User.EmployeeID)
	}
	if s.User.Name != "Иванов Иван" {
		t.Errorf("Name = %q, want directory name", s.User.Name)
	}

	verifyReq := httptest.NewRequest(http.MethodGet, "/auth/verify", nil)
	verifyReq.Header.Set("X-Forwarded-Uri", "/api/test")
	verifyReq.AddCookie(sessionCookie)
	verifyVerifyRec := httptest.NewRecorder()
	app.verify(verifyVerifyRec, verifyReq)
	if verifyVerifyRec.Code != http.StatusOK {
		t.Fatalf("verify status = %d", verifyVerifyRec.Code)
	}
	if got := verifyVerifyRec.Header().Get("X-Forwarded-Employee-Id"); got != "42" {
		t.Fatalf("X-Forwarded-Employee-Id = %q", got)
	}

	replay := httptest.NewRecorder()
	app.emailVerify(replay, emailVerifyRequest(t, app, "state-value", challenge, code))
	if replay.Code != http.StatusBadRequest {
		t.Fatalf("replay status = %d, want 400", replay.Code)
	}
	if !strings.Contains(replay.Body.String(), "Неверный или истёкший код") {
		t.Fatalf("unexpected replay body: %s", replay.Body.String())
	}
}

func TestEmailLoginUnknownEmailIsIndistinguishable(t *testing.T) {
	var logs bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldWriter) })

	app := newEmailLoginApp(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	})

	rec := httptest.NewRecorder()
	app.emailLogin(rec, emailLoginRequest(t, app, "state-value", "missing@discom.local"))

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Проверьте почту") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if strings.Contains(logs.String(), "email login code for") {
		t.Fatalf("code must not be generated for unknown email: %s", logs.String())
	}
}

func TestEmailLoginInvalidEmailKeepsFormUsable(t *testing.T) {
	app := newEmailLoginApp(t, employeeEmailHandler("admin@discom.local"))

	rec := httptest.NewRecorder()
	app.emailLogin(rec, emailLoginRequest(t, app, "state-value", "not-an-email"))

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Введите корректный email") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), `name="state" value="state-value"`) {
		t.Fatalf("form state must be preserved: %s", rec.Body.String())
	}
}

func TestEmailCodeRejectsExpiredAndTamperedChallenge(t *testing.T) {
	app := newEmailLoginApp(t, employeeEmailHandler("admin@discom.local"))

	expired, err := app.sign(emailChallenge{
		Email:     "admin@discom.local",
		Nonce:     "nonce",
		ExpiresAt: time.Now().Add(-time.Minute).Unix(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	app.emailVerify(rec, emailVerifyRequest(t, app, "state-value", expired, "123456"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expired challenge status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Код истёк") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}

	loginRec := httptest.NewRecorder()
	app.emailLogin(loginRec, emailLoginRequest(t, app, "state-value", "admin@discom.local"))
	challenge := emailChallengeFromBody(t, loginRec.Body.String())
	tampered := "A" + challenge[1:]
	if tampered == challenge {
		tampered = "B" + challenge[1:]
	}
	rec = httptest.NewRecorder()
	app.emailVerify(rec, emailVerifyRequest(t, app, "state-value", tampered, "123456"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("tampered challenge status = %d, want 400", rec.Code)
	}
}

func TestEmailCodeAttemptLimit(t *testing.T) {
	app := newEmailLoginApp(t, employeeEmailHandler("admin@discom.local"))

	loginRec := httptest.NewRecorder()
	app.emailLogin(loginRec, emailLoginRequest(t, app, "state-value", "admin@discom.local"))
	challenge := emailChallengeFromBody(t, loginRec.Body.String())

	wrong := "000000"
	for i := 0; i < maxEmailCodeAttempts; i++ {
		rec := httptest.NewRecorder()
		app.emailVerify(rec, emailVerifyRequest(t, app, "state-value", challenge, wrong))
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("attempt %d status = %d, want 400", i+1, rec.Code)
		}
		if !strings.Contains(rec.Body.String(), "Неверный или истёкший код") {
			t.Fatalf("attempt %d unexpected body: %s", i+1, rec.Body.String())
		}
	}

	rec := httptest.NewRecorder()
	app.emailVerify(rec, emailVerifyRequest(t, app, "state-value", challenge, "123456"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status after attempt limit = %d, want 400", rec.Code)
	}
}

func TestEmailCodeRejectsWrongState(t *testing.T) {
	app := newEmailLoginApp(t, employeeEmailHandler("admin@discom.local"))

	loginRec := httptest.NewRecorder()
	app.emailLogin(loginRec, emailLoginRequest(t, app, "state-value", "admin@discom.local"))
	challenge := emailChallengeFromBody(t, loginRec.Body.String())

	rec := httptest.NewRecorder()
	app.emailVerify(rec, emailVerifyRequestWithCookieState(t, app, "state-value", "other-state", challenge, "123456"))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), "Некорректная сессия входа") {
		t.Fatalf("unexpected body: %s", rec.Body.String())
	}
}

func TestEmailLoginRateLimit(t *testing.T) {
	var logs bytes.Buffer
	oldWriter := log.Writer()
	log.SetOutput(&logs)
	t.Cleanup(func() { log.SetOutput(oldWriter) })

	app := newEmailLoginApp(t, employeeEmailHandler("admin@discom.local"))

	for _, state := range []string{"state-1", "state-2"} {
		rec := httptest.NewRecorder()
		app.emailLogin(rec, emailLoginRequest(t, app, state, "admin@discom.local"))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body=%s", rec.Code, rec.Body.String())
		}
	}

	codes := regexp.MustCompile(`email login code for [^:]+: \d{6}`).FindAllString(logs.String(), -1)
	if len(codes) != 1 {
		t.Fatalf("sent %d codes, want 1: %s", len(codes), logs.String())
	}
}

func TestEmailMessageContainsCodeAndSanitizesHeaders(t *testing.T) {
	msg := emailMessage("No Reply <no-reply@test.local>\r\nBcc: evil@test.local", "admin@discom.local", "Вход\r\nBcc: evil@test.local", "123456", 10*time.Minute)

	if !strings.Contains(msg, "123456") {
		t.Fatalf("message has no code: %s", msg)
	}
	if strings.Contains(msg, "\r\nBcc:") {
		t.Fatalf("message contains injected header: %s", msg)
	}
	if !strings.Contains(msg, "Content-Type: text/plain; charset=UTF-8") {
		t.Fatalf("message has no text content type: %s", msg)
	}
	if !strings.Contains(msg, "Reply-To: ") {
		t.Fatalf("message has no reply-to header: %s", msg)
	}
	if !regexp.MustCompile(`Message-ID: <[^>\r\n]+@[^>\r\n]+>`).MatchString(msg) {
		t.Fatalf("message has no valid message-id header: %s", msg)
	}
}

func TestSendEmailSMTP(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	messages := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()

		r := bufio.NewReader(conn)
		w := bufio.NewWriter(conn)
		writeLine := func(line string) {
			_, _ = w.WriteString(line + "\r\n")
			_ = w.Flush()
		}
		writeLine("220 test ESMTP")

		for {
			line, err := r.ReadString('\n')
			if err != nil {
				return
			}
			cmd := strings.ToUpper(strings.TrimSpace(line))
			switch {
			case strings.HasPrefix(cmd, "EHLO"):
				_, _ = w.WriteString("250-test\r\n250 OK\r\n")
				_ = w.Flush()
			case strings.HasPrefix(cmd, "MAIL FROM:"), strings.HasPrefix(cmd, "RCPT TO:"):
				writeLine("250 OK")
			case cmd == "DATA":
				writeLine("354 End data with <CR><LF>.<CR><LF>")
				var data strings.Builder
				for {
					line, err := r.ReadString('\n')
					if err != nil {
						return
					}
					if line == ".\r\n" {
						break
					}
					data.WriteString(line)
				}
				messages <- data.String()
				writeLine("250 OK")
			case cmd == "QUIT":
				writeLine("221 Bye")
				return
			default:
				writeLine("250 OK")
			}
		}
	}()

	host, portText, err := net.SplitHostPort(ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatal(err)
	}

	app := testApp()
	app.cfg.Email = EmailConfig{
		LinkTTL:  10 * time.Minute,
		Subject:  "Вход в Дисциплинарную комиссию",
		From:     "no-reply@test.local",
		SMTPHost: host,
		SMTPPort: port,
		SMTPTLS:  false,
	}
	if err := app.sendEmail(t.Context(), "admin@discom.local", "123456"); err != nil {
		t.Fatal(err)
	}

	select {
	case msg := <-messages:
		for _, want := range []string{"To: admin@discom.local", "Subject: ", "123456", "Content-Type: text/plain; charset=UTF-8"} {
			if !strings.Contains(msg, want) {
				t.Errorf("message does not contain %q:\n%s", want, msg)
			}
		}
	case <-time.After(2 * time.Second):
		t.Fatal("SMTP message was not received")
	}
}

func TestValidEmail(t *testing.T) {
	for _, email := range []string{"admin@discom.local", "A.B+tag@example.co.uk"} {
		if !validEmail(normalizeEmail(" " + email + " ")) {
			t.Errorf("validEmail(%q) = false", email)
		}
	}
	for _, email := range []string{"", "not-an-email", "Name <admin@discom.local>", "admin@discom.local\r\nBcc: evil@test.local", strings.Repeat("a", 250) + "@example.com"} {
		if validEmail(email) {
			t.Errorf("validEmail(%q) = true", email)
		}
	}
}

func TestValidEmailCode(t *testing.T) {
	for _, code := range []string{"000000", "123456", "999999"} {
		if !validEmailCode(code) {
			t.Errorf("validEmailCode(%q) = false", code)
		}
	}
	for _, code := range []string{"", "12345", "1234567", "12345a", "abcdef", " 123456 "} {
		if validEmailCode(code) {
			t.Errorf("validEmailCode(%q) = true", code)
		}
	}
}
