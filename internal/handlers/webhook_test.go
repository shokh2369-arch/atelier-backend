package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/shokh2369-arch/atelier/backend/internal/auth"
	"github.com/shokh2369-arch/atelier/backend/internal/db"
	"github.com/shokh2369-arch/atelier/backend/internal/models"
	"github.com/shokh2369-arch/atelier/backend/internal/store"
	"github.com/shokh2369-arch/atelier/backend/internal/telegram"
)

// fakeTelegram records every Bot API call the handler makes.
type fakeTelegram struct {
	mu    sync.Mutex
	calls []map[string]any
	srv   *httptest.Server
}

func newFakeTelegram() *fakeTelegram {
	f := &fakeTelegram{}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body == nil {
			body = map[string]any{}
		}
		body["_method"] = r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
		f.mu.Lock()
		f.calls = append(f.calls, body)
		f.mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"ok": true, "result": true})
	}))
	return f
}

func (f *fakeTelegram) reset() { f.mu.Lock(); f.calls = nil; f.mu.Unlock() }

func (f *fakeTelegram) find(method string) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.calls {
		if c["_method"] == method {
			return c
		}
	}
	return nil
}

func (f *fakeTelegram) all(method string) []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []map[string]any
	for _, c := range f.calls {
		if c["_method"] == method {
			out = append(out, c)
		}
	}
	return out
}

const adminID int64 = 5001

func newTestAPI(t *testing.T) (*API, *fakeTelegram) {
	t.Helper()
	sqlDB, _, err := db.Open(db.Options{DatabasePath: filepath.Join(t.TempDir(), "t.db")})
	if err != nil {
		t.Fatalf("db: %v", err)
	}
	t.Cleanup(func() { _ = sqlDB.Close() })
	ft := newFakeTelegram()
	t.Cleanup(ft.srv.Close)
	tg := telegram.New("123:token", fmt.Sprint(adminID), "")
	tg.BaseURL = ft.srv.URL
	return &API{
		Store:    store.New(sqlDB),
		Auth:     auth.New("secret", "pw", ""),
		Telegram: tg,
		BotName:  "atelier_bot",
		SiteURL:  "https://shop.example",
	}, ft
}

func post(t *testing.T, api *API, secret string, update any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(update)
	req := httptest.NewRequest(http.MethodPost, "/api/telegram/webhook", bytes.NewReader(raw))
	if secret != "" {
		req.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
	}
	rr := httptest.NewRecorder()
	api.TelegramWebhook(rr, req)
	return rr
}

func msg(from int64, username, text string) map[string]any {
	return map[string]any{"message": map[string]any{
		"message_id": 1, "text": text,
		"from": map[string]any{"id": from, "first_name": "Ali", "username": username},
		"chat": map[string]any{"id": from, "type": "private"},
	}}
}

func callback(from int64, data string) map[string]any {
	return map[string]any{"callback_query": map[string]any{
		"id": "cb1", "data": data,
		"from":    map[string]any{"id": from, "first_name": "Ali"},
		"message": map[string]any{"message_id": 77, "chat": map[string]any{"id": from, "type": "private"}},
	}}
}

func seedOrder(t *testing.T, api *API) *models.Order {
	t.Helper()
	u := models.User{ID: "tg-42", TelegramID: "42", Name: "Mijoz", Username: "mijoz"}
	if err := api.Store.UpsertUser(u); err != nil {
		t.Fatal(err)
	}
	o, err := api.Store.CreateOrder(u.ID, models.CreateOrderRequest{
		Items:       []models.OrderItem{{ProductID: "m-cloth-01", Name: "Koʻylak", Size: "M", Quantity: 1, UnitPrice: 100000}},
		Address:     models.Address{FullName: "Mijoz", Phone: "+998901234567", ViloyatID: "toshkent", ZoneID: "toshkent-city", City: "Toshkent", Street: "Chilonzor 1"},
		SubtotalUzs: 100000, DeliveryFeeUzs: 15000,
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func TestWebhookRejectsBadSecret(t *testing.T) {
	api, _ := newTestAPI(t)
	if rr := post(t, api, "", msg(1, "x", "/whoami")); rr.Code != http.StatusUnauthorized {
		t.Fatalf("no secret → want 401, got %d", rr.Code)
	}
	if rr := post(t, api, "wrong", msg(1, "x", "/whoami")); rr.Code != http.StatusUnauthorized {
		t.Fatalf("wrong secret → want 401, got %d", rr.Code)
	}
	if rr := post(t, api, api.Telegram.Secret, msg(1, "x", "/whoami")); rr.Code != http.StatusOK {
		t.Fatalf("good secret → want 200, got %d", rr.Code)
	}
}

func TestWhoamiAndCustomerStart(t *testing.T) {
	api, ft := newTestAPI(t)
	post(t, api, api.Telegram.Secret, msg(999, "guest", "/whoami"))
	c := ft.find("sendMessage")
	if c == nil || !strings.Contains(fmt.Sprint(c["text"]), "999") {
		t.Fatalf("/whoami should echo the id, got %v", c)
	}
	ft.reset()
	post(t, api, api.Telegram.Secret, msg(999, "guest", "/start"))
	c = ft.find("sendMessage")
	if c == nil || !strings.Contains(fmt.Sprint(c["text"]), "https://shop.example") {
		t.Fatalf("customer /start should link to the site, got %v", c)
	}
	ft.reset()
	// Non-admins never receive admin data.
	post(t, api, api.Telegram.Secret, msg(999, "guest", "/pending"))
	c = ft.find("sendMessage")
	if c == nil || strings.Contains(fmt.Sprint(c["text"]), "Buyurtma №") {
		t.Fatalf("non-admin /pending must not list orders, got %v", c)
	}
}

func TestAdminCommands(t *testing.T) {
	api, ft := newTestAPI(t)
	o := seedOrder(t, api)

	post(t, api, api.Telegram.Secret, msg(adminID, "boss", "/pending"))
	c := ft.find("sendMessage")
	if c == nil {
		t.Fatal("/pending sent nothing")
	}
	text := fmt.Sprint(c["text"])
	if !strings.Contains(text, "Buyurtma №"+telegram.ShortID(o.ID)) || !strings.Contains(text, "Toshkent shahri") {
		t.Fatalf("/pending card missing id/zone name: %s", text)
	}
	kb, _ := json.Marshal(c["reply_markup"])
	if !strings.Contains(string(kb), "ord:"+o.ID+":confirmed") || !strings.Contains(string(kb), "/admin/orders?q="+o.ID) {
		t.Fatalf("/pending keyboard wrong: %s", kb)
	}

	ft.reset()
	post(t, api, api.Telegram.Secret, msg(adminID, "boss", "/orders"))
	if c = ft.find("sendMessage"); c == nil || !strings.Contains(fmt.Sprint(c["text"]), "Oxirgi buyurtmalar") {
		t.Fatalf("/orders summary missing: %v", c)
	}

	ft.reset()
	post(t, api, api.Telegram.Secret, msg(adminID, "boss", "/order "+strings.ToLower(telegram.ShortID(o.ID))))
	if c = ft.find("sendMessage"); c == nil || !strings.Contains(fmt.Sprint(c["text"]), o.ID) {
		t.Fatalf("/order <short id> should open the order: %v", c)
	}

	ft.reset()
	post(t, api, api.Telegram.Secret, msg(adminID, "boss", "/stats"))
	if c = ft.find("sendMessage"); c == nil || !strings.Contains(fmt.Sprint(c["text"]), "Kutilmoqda: <b>1</b>") {
		t.Fatalf("/stats wrong: %v", c)
	}

	ft.reset()
	post(t, api, api.Telegram.Secret, msg(adminID, "boss", "/help@atelier_bot"))
	if c = ft.find("sendMessage"); c == nil || !strings.Contains(fmt.Sprint(c["text"]), "/pending") {
		t.Fatalf("/help@bot should still work: %v", c)
	}
}

func TestCallbackButtonsAdvanceStatusAndKeepKeyboard(t *testing.T) {
	api, ft := newTestAPI(t)
	o := seedOrder(t, api)

	// Non-admin presses a button → refused, status unchanged.
	post(t, api, api.Telegram.Secret, callback(999, "ord:"+o.ID+":confirmed"))
	if c := ft.find("answerCallbackQuery"); c == nil || !strings.Contains(fmt.Sprint(c["text"]), "Ruxsat") {
		t.Fatalf("non-admin callback should be refused: %v", c)
	}
	if got, _ := api.Store.GetOrder(o.ID); got.Status != "pending" {
		t.Fatalf("status changed by non-admin: %s", got.Status)
	}
	ft.reset()

	// Admin confirms → status updated, message re-rendered with the *next* actions,
	// customer notified.
	post(t, api, api.Telegram.Secret, callback(adminID, "ord:"+o.ID+":confirmed"))
	got, _ := api.Store.GetOrder(o.ID)
	if got.Status != "confirmed" {
		t.Fatalf("want confirmed, got %s", got.Status)
	}
	edit := ft.find("editMessageText")
	if edit == nil {
		t.Fatal("message was not edited")
	}
	kb, _ := json.Marshal(edit["reply_markup"])
	if !strings.Contains(string(kb), ":shipping") || strings.Contains(string(kb), ":confirmed") {
		t.Fatalf("keyboard should now offer shipping (not confirmed): %s", kb)
	}
	if !strings.Contains(fmt.Sprint(edit["text"]), "Tasdiqlangan") {
		t.Fatalf("edited text should show new status: %v", edit["text"])
	}
	// Customer notification goes to chat 42 (the order's Telegram id).
	notified := false
	for _, c := range ft.all("sendMessage") {
		if fmt.Sprint(c["chat_id"]) == "42" && strings.Contains(fmt.Sprint(c["text"]), "Tasdiqlangan") {
			notified = true
		}
	}
	if !notified {
		t.Fatalf("customer was not notified: %v", ft.all("sendMessage"))
	}

	// Same button twice is a no-op but still answers.
	ft.reset()
	post(t, api, api.Telegram.Secret, callback(adminID, "ord:"+o.ID+":confirmed"))
	if c := ft.find("answerCallbackQuery"); c == nil {
		t.Fatal("repeat press should still answer the callback")
	}
}

func TestNewOrderAlertGoesToAllAdmins(t *testing.T) {
	api, ft := newTestAPI(t)
	tg := telegram.New("123:token", "5001, 5002", "")
	tg.BaseURL = ft.srv.URL
	api.Telegram = tg
	o := seedOrder(t, api)
	tg.NotifyNewOrder(o, "Toshkent shahri", api.SiteURL)
	sent := ft.all("sendMessage")
	if len(sent) != 2 {
		t.Fatalf("want alerts to 2 admins, got %d", len(sent))
	}
	if !strings.Contains(fmt.Sprint(sent[0]["text"]), "Yangi buyurtma") {
		t.Fatalf("alert text: %v", sent[0]["text"])
	}
}
