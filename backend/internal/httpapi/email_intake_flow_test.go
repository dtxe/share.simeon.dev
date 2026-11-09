package httpapi

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strings"
	"testing"

	"share/backend/internal/auth"
	"share/backend/internal/config"
	"share/backend/internal/db"
	"share/backend/internal/email"
	"share/backend/internal/intake"
	"share/backend/internal/llm"
	"share/backend/internal/store"
)

type intakeFlowMail struct{ messages []email.Message }

func (m *intakeFlowMail) Send(_ context.Context, msg email.Message) error {
	m.messages = append(m.messages, msg)
	return nil
}
func (m *intakeFlowMail) SendOTP(context.Context, string, string) error { return nil }

// This test uses a disposable DB and fake delivery/model boundaries, but the
// production signed webhook, durable worker/outbox, magic-login, owner API and
// cookie-free public share routes. No real email or paid provider is called.
func TestEmailIntakeAccountLoginAndPublicShare(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to a disposable database")
	}
	if err := db.Migrate(url); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	pool, err := db.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	cfg := &config.Config{
		EmailIntakeEnabled: true, AnonAccountsEnabled: true,
		AnonIdentityTransport: "cookie", AnonSessionCookieName: "share_sid",
		AnonSessionTTLDays: 30, SessionTouchMinIntervalHr: 24,
		PublicBaseURL: "http://localhost:5173", CORSAllowedOrigin: "http://localhost:5173",
	}
	manager, err := auth.NewManager(pool, cfg)
	if err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	mail := &intakeFlowMail{}
	key := strings.Repeat("s", 32)
	var ownerID, mailbox string
	if err := pool.QueryRow(ctx, `INSERT INTO users(email) VALUES (gen_random_uuid()::text || '@example.org') RETURNING id::text,email`).Scan(&ownerID, &mailbox); err != nil {
		t.Fatal(err)
	}
	history, err := st.CreateSession(ctx, ownerID)
	if err != nil {
		t.Fatal(err)
	}
	processed := 0
	service := intake.New(pool, intake.Options{
		Enabled: true, Recipient: "receipts@share.test", WebhookKey: key,
		PublicBaseURL: cfg.PublicBaseURL, From: "Share <noreply@share.test>",
	}, manager, mail,
		func(_ context.Context, _ string, text string, _ []byte, _ string) (llm.ReceiptInput, string, error) {
			return llm.ReceiptInput{Text: text}, "", nil
		},
		func(ctx context.Context, id, owner string, input llm.ReceiptInput) error {
			processed++
			if !strings.Contains(input.Text, "Lunch") {
				return fmt.Errorf("missing body receipt")
			}
			dishes, err := st.ReplaceDishes(ctx, id, owner, []store.NewDish{{Name: "Lunch", UnitPriceCents: 1234, Source: "llm_extracted"}})
			if err != nil {
				return err
			}
			person, err := st.AddPerson(ctx, id, owner, "Alice")
			if err != nil {
				return err
			}
			if err := st.UpsertPortion(ctx, dishes[0].ID, person.ID, owner, 1); err != nil {
				return err
			}
			total := int64(1234)
			return st.UpdateSession(ctx, id, owner, store.SessionPatch{TotalPaidCents: &total})
		})
	router := NewRouter(&Server{Pool: pool, Cfg: cfg, Auth: manager, Email: mail, Store: st, Inbound: http.HandlerFunc(service.HandleWebhook)})
	request := func(method, path string, body []byte, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, bytes.NewReader(body))
		r.Header.Set("Origin", cfg.CORSAllowedOrigin)
		r.Header.Set("X-Requested-With", "fetch")
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		return w
	}
	payload, _ := json.Marshal(map[string]any{
		"from":       map[string]any{"value": []map[string]string{{"address": mailbox}}},
		"recipients": []string{"receipts@share.test"}, "messageId": "<" + ownerID + "@example.org>",
		"text": "Lunch restaurant\nLunch $12.34\nTotal $12.34", "html": false,
		"headers": map[string]string{"from": mailbox}, "session": map[string]string{"sender": mailbox},
		"dmarc": map[string]any{"status": map[string]any{"result": "pass", "header": map[string]string{"from": "example.org"}}},
	})
	mac := hmac.New(sha256.New, []byte(key))
	_, _ = mac.Write(payload)
	for i := 0; i < 2; i++ {
		r := httptest.NewRequest(http.MethodPost, "/api/inbound/forwardemail?raw=false", bytes.NewReader(payload))
		r.Header.Set("X-Webhook-Signature", hex.EncodeToString(mac.Sum(nil)))
		w := httptest.NewRecorder()
		router.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("webhook: %d %s", w.Code, w.Body.String())
		}
	}
	if err := service.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if err := service.ProcessOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if processed != 1 || len(mail.messages) != 1 {
		t.Fatalf("processed=%d replies=%d", processed, len(mail.messages))
	}
	msg := mail.messages[0]
	matches := regexp.MustCompile(`#token=([A-Za-z0-9_-]{43})`).FindStringSubmatch(msg.Text)
	if len(matches) != 2 || msg.To != mailbox || !msg.AutoSubmitted {
		t.Fatalf("reply missing valid private login/recipient/loop marker")
	}
	// A plain landing GET (such as a mail scanner) cannot consume a token.
	request(http.MethodGet, "/email-link", nil, nil)
	loginBody, _ := json.Marshal(map[string]string{"token": matches[1]})
	login := request(http.MethodPost, "/api/auth/email-link/verify", loginBody, nil)
	if login.Code != 200 || len(login.Result().Cookies()) != 1 {
		t.Fatalf("login: %d %s", login.Code, login.Body.String())
	}
	var destination struct {
		BillID string `json:"billId"`
	}
	if err := json.Unmarshal(login.Body.Bytes(), &destination); err != nil || destination.BillID == "" {
		t.Fatalf("login destination: %v %s", err, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	for _, billID := range []string{history.ID, destination.BillID} {
		if w := request(http.MethodGet, "/api/sessions/"+billID, nil, cookie); w.Code != 200 {
			t.Fatalf("account history access: %d %s", w.Code, w.Body.String())
		}
	}
	if w := request(http.MethodPost, "/api/auth/email-link/verify", loginBody, nil); w.Code != 400 {
		t.Fatalf("used token status=%d", w.Code)
	}
	if w := request(http.MethodGet, "/api/sessions/"+destination.BillID, nil, nil); w.Code != 404 {
		t.Fatalf("stranger owner access status=%d", w.Code)
	}
	share := request(http.MethodPost, "/api/sessions/"+destination.BillID+"/share", []byte(`{}`), cookie)
	var link struct {
		Token string `json:"viewToken"`
	}
	if share.Code != 200 || json.Unmarshal(share.Body.Bytes(), &link) != nil || link.Token == "" {
		t.Fatalf("share: %d %s", share.Code, share.Body.String())
	}
	public := request(http.MethodGet, "/api/view/"+link.Token, nil, nil)
	if public.Code != 200 || !strings.Contains(public.Body.String(), "Alice") || strings.Contains(public.Body.String(), ownerID) || strings.Contains(public.Body.String(), destination.BillID) || len(public.Result().Cookies()) != 0 {
		t.Fatalf("public isolation: %d %s", public.Code, public.Body.String())
	}
}
