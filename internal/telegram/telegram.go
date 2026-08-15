package telegram

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"html"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shokh2369-arch/atelier/backend/internal/models"
)

// Client is a minimal Telegram Bot API client for the ATELIER admin bot.
//
//   - Any user: bot login deep-links, /start, /whoami, /buyurtmalarim
//   - Admins (TELEGRAM_ADMIN_ID, comma-separated): order alerts with inline
//     status buttons, /orders, /pending, /order <id>, /stats
type Client struct {
	Token    string
	AdminIDs []int64
	// Secret is sent by Telegram in X-Telegram-Bot-Api-Secret-Token so the
	// webhook can reject forged updates.
	Secret string
	HTTP   *http.Client
	// BaseURL lets tests point the client at a fake Bot API server.
	BaseURL string
}

func New(token, adminIDs, webhookSecret string) *Client {
	c := &Client{
		Token: strings.TrimSpace(token),
		HTTP:  &http.Client{Timeout: 15 * time.Second},
	}
	for _, part := range strings.Split(adminIDs, ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && id != 0 {
			c.AdminIDs = append(c.AdminIDs, id)
		}
	}
	secret := strings.TrimSpace(webhookSecret)
	if secret == "" && c.Token != "" {
		sum := sha256.Sum256([]byte("atelier-webhook:" + c.Token))
		secret = hex.EncodeToString(sum[:])[:40]
	}
	c.Secret = secret
	return c
}

// Enabled reports whether the bot can talk to at least one admin.
func (c *Client) Enabled() bool {
	return c != nil && c.Token != "" && len(c.AdminIDs) > 0
}

// Configured reports whether the bot token is present (login + customer messages).
func (c *Client) Configured() bool {
	return c != nil && c.Token != ""
}

func (c *Client) IsAdmin(telegramUserID int64) bool {
	if c == nil {
		return false
	}
	for _, id := range c.AdminIDs {
		if id == telegramUserID {
			return true
		}
	}
	return false
}

// PrimaryAdminID is kept for logging only.
func (c *Client) PrimaryAdminID() int64 {
	if c == nil || len(c.AdminIDs) == 0 {
		return 0
	}
	return c.AdminIDs[0]
}

/* ------------------------------------------------------------------ */
/* Sending                                                             */
/* ------------------------------------------------------------------ */

// SendToAdmin broadcasts an HTML message to every admin.
func (c *Client) SendToAdmin(text string) error {
	return c.SendToAdminWithKeyboard(text, nil)
}

func (c *Client) SendToAdminWithKeyboard(text string, kb *InlineKeyboardMarkup) error {
	if !c.Enabled() {
		return nil
	}
	var firstErr error
	for _, id := range c.AdminIDs {
		if err := c.sendMessageAny(id, text, kb); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

// SendToAdminChat sends a keyboard message to one admin chat (command replies).
func (c *Client) SendToAdminChat(chatID int64, text string, kb *InlineKeyboardMarkup) error {
	if !c.Configured() || !c.IsAdmin(chatID) {
		return fmt.Errorf("refusing to send admin content to non-admin chat %d", chatID)
	}
	return c.sendMessageAny(chatID, text, kb)
}

// SendToChat sends an HTML message to any chat (customers, login confirmations).
func (c *Client) SendToChat(chatID int64, text string) error {
	if !c.Configured() || chatID == 0 {
		return nil
	}
	return c.sendMessageAny(chatID, text, nil)
}

func (c *Client) sendMessageAny(chatID int64, text string, kb *InlineKeyboardMarkup) error {
	payload, err := json.Marshal(sendBody{
		ChatID:                chatID,
		Text:                  text,
		ParseMode:             "HTML",
		DisableWebPagePreview: true,
		ReplyMarkup:           kb,
	})
	if err != nil {
		return err
	}
	return c.apiPOST("sendMessage", payload)
}

// EditMessage rewrites one of the bot's own messages (admin chats only).
func (c *Client) EditMessage(chatID int64, messageID int64, text string, kb *InlineKeyboardMarkup) error {
	if !c.IsAdmin(chatID) {
		return fmt.Errorf("refusing to edit non-admin chat")
	}
	body := map[string]any{
		"chat_id":                  chatID,
		"message_id":               messageID,
		"text":                     text,
		"parse_mode":               "HTML",
		"disable_web_page_preview": true,
	}
	if kb != nil {
		body["reply_markup"] = kb
	}
	payload, _ := json.Marshal(body)
	return c.apiPOST("editMessageText", payload)
}

func (c *Client) AnswerCallback(callbackID, text string) error {
	if !c.Configured() {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{
		"callback_query_id": callbackID,
		"text":              text,
		"show_alert":        false,
	})
	return c.apiPOST("answerCallbackQuery", payload)
}

/* ------------------------------------------------------------------ */
/* Order messages                                                      */
/* ------------------------------------------------------------------ */

// StatusLabel is the human status text (Uzbek Latin — the store's default).
func StatusLabel(status string) string {
	switch status {
	case "pending":
		return "Kutilmoqda"
	case "confirmed":
		return "Tasdiqlangan"
	case "shipping":
		return "Yoʻlda"
	case "delivered":
		return "Yetkazilgan"
	case "cancelled":
		return "Bekor qilingan"
	}
	return status
}

func statusIcon(status string) string {
	switch status {
	case "pending":
		return "⏳"
	case "confirmed":
		return "✅"
	case "shipping":
		return "🚚"
	case "delivered":
		return "📦"
	case "cancelled":
		return "❌"
	}
	return "•"
}

// ShortID is the last 6 characters of an order id, upper-cased ("№873000").
func ShortID(id string) string {
	if len(id) <= 6 {
		return strings.ToUpper(id)
	}
	return strings.ToUpper(id[len(id)-6:])
}

func esc(s string) string { return html.EscapeString(s) }

// OrderMessage renders the admin card for an order (HTML).
// zoneName is optional; when empty the raw zone id is used.
func OrderMessage(order *models.Order, zoneName string) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s <b>Buyurtma №%s</b> — %s\n", statusIcon(order.Status), ShortID(order.ID), StatusLabel(order.Status))
	fmt.Fprintf(&b, "<code>%s</code>\n", esc(order.ID))
	if !order.CreatedAt.IsZero() {
		fmt.Fprintf(&b, "📅 %s\n", order.CreatedAt.Local().Format("02.01.2006 15:04"))
	}
	b.WriteString("\n👤 <b>Mijoz</b>\n")
	fmt.Fprintf(&b, "%s · %s\n", esc(order.Address.FullName), esc(order.Address.Phone))
	if order.Customer != nil && order.Customer.Username != "" {
		fmt.Fprintf(&b, "@%s\n", esc(order.Customer.Username))
	}
	place := zoneName
	if place == "" {
		place = order.Address.ZoneID
	}
	fmt.Fprintf(&b, "📍 %s · %s, %s", esc(place), esc(order.Address.City), esc(order.Address.Street))
	if order.Address.Landmark != "" {
		fmt.Fprintf(&b, " (%s)", esc(order.Address.Landmark))
	}
	b.WriteString("\n\n📦 <b>Mahsulotlar</b>\n")
	for _, it := range order.Items {
		fmt.Fprintf(&b, "• %s ×%d (%s) — %s\n", esc(it.Name), it.Quantity, esc(it.Size), formatUzs(it.UnitPrice*int64(it.Quantity)))
	}
	fmt.Fprintf(&b, "Yetkazish: %s\n", formatUzs(order.DeliveryFeeUzs))
	fmt.Fprintf(&b, "<b>Jami: %s soʻm</b>", formatUzs(order.TotalUzs))
	return b.String()
}

// OrderKeyboard offers only the transitions that make sense for the current
// status, plus a deep link into the web admin.
func OrderKeyboard(order *models.Order, adminURL string) *InlineKeyboardMarkup {
	mk := func(label, status string) InlineKeyboardButton {
		return InlineKeyboardButton{Text: label, CallbackData: "ord:" + order.ID + ":" + status}
	}
	var rows [][]InlineKeyboardButton
	switch order.Status {
	case "pending":
		rows = append(rows, []InlineKeyboardButton{mk("✅ Tasdiqlash", "confirmed"), mk("❌ Bekor qilish", "cancelled")})
	case "confirmed":
		rows = append(rows, []InlineKeyboardButton{mk("🚚 Yoʻlga chiqdi", "shipping"), mk("❌ Bekor qilish", "cancelled")})
	case "shipping":
		rows = append(rows, []InlineKeyboardButton{mk("📦 Yetkazildi", "delivered"), mk("❌ Bekor qilish", "cancelled")})
	case "cancelled":
		rows = append(rows, []InlineKeyboardButton{mk("↩️ Qayta ochish", "pending")})
	}
	if adminURL != "" {
		rows = append(rows, []InlineKeyboardButton{{
			Text: "🖥 Panelda ochish",
			URL:  strings.TrimRight(adminURL, "/") + "/admin/orders?q=" + order.ID,
		}})
	}
	if len(rows) == 0 {
		return nil
	}
	return &InlineKeyboardMarkup{InlineKeyboard: rows}
}

// NotifyNewOrder alerts every admin with the order card and action buttons.
func (c *Client) NotifyNewOrder(order *models.Order, zoneName, adminURL string) {
	if c == nil || order == nil || !c.Enabled() {
		return
	}
	text := "🛒 <b>Yangi buyurtma!</b>\n\n" + OrderMessage(order, zoneName)
	if err := c.SendToAdminWithKeyboard(text, OrderKeyboard(order, adminURL)); err != nil {
		log.Printf("telegram notify order: %v", err)
	}
}

// NotifyCustomerNewOrder confirms a new order to the customer in their bot chat.
func (c *Client) NotifyCustomerNewOrder(chatID int64, order *models.Order, siteURL string) {
	if !c.Configured() || chatID == 0 || order == nil {
		return
	}
	var b strings.Builder
	fmt.Fprintf(&b, "✅ <b>Buyurtmangiz qabul qilindi!</b>\nBuyurtma №%s\n", ShortID(order.ID))
	fmt.Fprintf(&b, "Jami: %s soʻm (yetkazish %s soʻm)\n\n", formatUzs(order.TotalUzs), formatUzs(order.DeliveryFeeUzs))
	for _, it := range order.Items {
		fmt.Fprintf(&b, "• %s ×%d (%s)\n", esc(it.Name), it.Quantity, esc(it.Size))
	}
	b.WriteString("\n24 soat ichida siz bilan bogʻlanamiz. Holatni shu yerda (/buyurtmalarim) va saytda kuzatib boring")
	if siteURL != "" {
		fmt.Fprintf(&b, ":\n%s/orders", esc(strings.TrimRight(siteURL, "/")))
	} else {
		b.WriteString(".")
	}
	if err := c.SendToChat(chatID, b.String()); err != nil {
		log.Printf("telegram notify customer (new order): %v", err)
	}
}

// NotifyCustomerStatus tells the customer their order moved to a new status.
func (c *Client) NotifyCustomerStatus(chatID int64, order *models.Order, siteURL string) {
	if !c.Configured() || chatID == 0 || order == nil {
		return
	}
	hint := ""
	switch order.Status {
	case "confirmed":
		hint = "Buyurtmangiz tasdiqlandi va tayyorlanmoqda."
	case "shipping":
		hint = "Buyurtmangiz yoʻlga chiqdi."
	case "delivered":
		hint = "Buyurtmangiz yetkazildi. Xaridingiz uchun rahmat!"
	case "cancelled":
		hint = "Buyurtmangiz bekor qilindi. Savollar boʻlsa, biz bilan bogʻlaning."
	case "pending":
		hint = "Buyurtmangiz koʻrib chiqilmoqda."
	}
	text := fmt.Sprintf("%s <b>Buyurtma №%s — %s</b>\n%s", statusIcon(order.Status), ShortID(order.ID), StatusLabel(order.Status), hint)
	if siteURL != "" {
		text += "\n\n" + esc(strings.TrimRight(siteURL, "/")) + "/orders"
	}
	if err := c.SendToChat(chatID, text); err != nil {
		log.Printf("telegram notify customer (status): %v", err)
	}
}

// OrderLine is a one-line summary used by /orders and /buyurtmalarim.
func OrderLine(order *models.Order) string {
	return fmt.Sprintf("%s <b>№%s</b> · %s · %s soʻm · %s",
		statusIcon(order.Status), ShortID(order.ID), StatusLabel(order.Status),
		formatUzs(order.TotalUzs), esc(order.Address.FullName))
}

// StatsMessage renders /stats.
func StatsMessage(st *models.OrderStats) string {
	var b strings.Builder
	b.WriteString("📊 <b>Statistika</b>\n\n")
	fmt.Fprintf(&b, "⏳ Kutilmoqda: <b>%d</b>\n", st.Pending)
	fmt.Fprintf(&b, "✅ Tasdiqlangan: %d\n", st.Confirmed)
	fmt.Fprintf(&b, "🚚 Yoʻlda: %d\n", st.Shipping)
	fmt.Fprintf(&b, "📦 Yetkazilgan: %d\n", st.Delivered)
	fmt.Fprintf(&b, "❌ Bekor: %d\n\n", st.Cancelled)
	fmt.Fprintf(&b, "Bugun: %d ta buyurtma\n", st.Today)
	fmt.Fprintf(&b, "Jami: %d ta buyurtma · %d mijoz · %d mahsulot\n", st.Total, st.Customers, st.Products)
	fmt.Fprintf(&b, "Tushum (yetkazilgan): <b>%s soʻm</b>", formatUzs(st.RevenueUzs))
	return b.String()
}

func formatUzs(n int64) string {
	neg := n < 0
	if neg {
		n = -n
	}
	s := strconv.FormatInt(n, 10)
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	out := strings.Join(parts, " ")
	if neg {
		return "-" + out
	}
	return out
}

/* ------------------------------------------------------------------ */
/* Bot API plumbing                                                    */
/* ------------------------------------------------------------------ */

type sendBody struct {
	ChatID                int64                 `json:"chat_id"`
	Text                  string                `json:"text"`
	ParseMode             string                `json:"parse_mode,omitempty"`
	DisableWebPagePreview bool                  `json:"disable_web_page_preview,omitempty"`
	ReplyMarkup           *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

type InlineKeyboardButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
	URL          string `json:"url,omitempty"`
}

type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// SetWebhook registers the webhook with a secret token so forged updates
// can be rejected (see VerifyWebhook).
func (c *Client) SetWebhook(webhookURL string) error {
	if !c.Configured() || webhookURL == "" {
		return nil
	}
	body := map[string]any{
		"url":                  webhookURL,
		"allowed_updates":      []string{"message", "callback_query"},
		"drop_pending_updates": true,
	}
	if c.Secret != "" {
		body["secret_token"] = c.Secret
	}
	payload, _ := json.Marshal(body)
	if err := c.apiPOST("setWebhook", payload); err != nil {
		return err
	}
	log.Printf("telegram webhook set: %s", webhookURL)
	return nil
}

// VerifyWebhook checks Telegram's secret header on incoming updates.
func (c *Client) VerifyWebhook(r *http.Request) bool {
	if c == nil || c.Secret == "" {
		return true
	}
	return r.Header.Get("X-Telegram-Bot-Api-Secret-Token") == c.Secret
}

// SetCommands publishes the command menu: a general set for everyone and a
// richer set for each admin chat.
func (c *Client) SetCommands() {
	if !c.Configured() {
		return
	}
	general := []BotCommand{
		{"start", "Boshlash"},
		{"buyurtmalarim", "Mening buyurtmalarim"},
		{"whoami", "Telegram ID ni koʻrsatish"},
	}
	payload, _ := json.Marshal(map[string]any{"commands": general})
	if err := c.apiPOST("setMyCommands", payload); err != nil {
		log.Printf("telegram setMyCommands: %v", err)
	}
	admin := []BotCommand{
		{"pending", "Kutilayotgan buyurtmalar"},
		{"orders", "Oxirgi buyurtmalar"},
		{"order", "Buyurtma: /order 873000"},
		{"stats", "Statistika"},
		{"help", "Yordam"},
		{"whoami", "Telegram ID ni koʻrsatish"},
	}
	for _, id := range c.AdminIDs {
		payload, _ := json.Marshal(map[string]any{
			"commands": admin,
			"scope":    map[string]any{"type": "chat", "chat_id": id},
		})
		if err := c.apiPOST("setMyCommands", payload); err != nil {
			log.Printf("telegram setMyCommands (admin %d): %v", id, err)
		}
	}
}

func (c *Client) apiPOST(method string, payload []byte) error {
	base := c.BaseURL
	if base == "" {
		base = "https://api.telegram.org"
	}
	url := fmt.Sprintf("%s/bot%s/%s", strings.TrimRight(base, "/"), c.Token, method)
	req, err := http.NewRequest(http.MethodPost, url, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(res.Body, 4096))
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(body, &parsed)
	if res.StatusCode >= 300 || (!parsed.OK && parsed.Description != "") {
		return fmt.Errorf("telegram %s: %s — %s", method, res.Status, strings.TrimSpace(parsed.Description))
	}
	return nil
}

/* ------------------------------------------------------------------ */
/* Update types                                                        */
/* ------------------------------------------------------------------ */

// Update is a minimal Telegram Bot API update.
type Update struct {
	UpdateID      int64          `json:"update_id"`
	Message       *Message       `json:"message"`
	CallbackQuery *CallbackQuery `json:"callback_query"`
}

type CallbackQuery struct {
	ID      string   `json:"id"`
	From    *User    `json:"from"`
	Message *Message `json:"message"`
	Data    string   `json:"data"`
}

type Message struct {
	MessageID int64  `json:"message_id"`
	Text      string `json:"text"`
	From      *User  `json:"from"`
	Chat      *Chat  `json:"chat"`
}

type User struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
}

type Chat struct {
	ID   int64  `json:"id"`
	Type string `json:"type"`
}

// ParseOrderCallback parses "ord:{orderId}:{status}".
func ParseOrderCallback(data string) (orderID, status string, ok bool) {
	parts := strings.SplitN(data, ":", 3)
	if len(parts) != 3 || parts[0] != "ord" {
		return "", "", false
	}
	return parts[1], parts[2], true
}
