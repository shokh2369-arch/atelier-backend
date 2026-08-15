package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/shokh2369-arch/atelier/backend/internal/models"
)

type Client struct {
	Token   string
	AdminID int64
	HTTP    *http.Client
}

func New(token, adminID string) *Client {
	id, _ := strconv.ParseInt(strings.TrimSpace(adminID), 10, 64)
	return &Client{
		Token:   strings.TrimSpace(token),
		AdminID: id,
		HTTP:    &http.Client{Timeout: 15 * time.Second},
	}
}

func (c *Client) Enabled() bool {
	return c != nil && c.Token != "" && c.AdminID != 0
}

func (c *Client) IsAdmin(telegramUserID int64) bool {
	return c.Enabled() && telegramUserID == c.AdminID
}

func (c *Client) SendToAdmin(text string) error {
	if !c.Enabled() {
		return nil
	}
	return c.sendMessage(c.AdminID, text, nil)
}

// SendToChat sends a message to any chat (used for user login confirmation).
func (c *Client) SendToChat(chatID int64, text string) error {
	if c == nil || c.Token == "" {
		return nil
	}
	return c.sendMessageAny(chatID, text, nil)
}

func (c *Client) sendMessage(chatID int64, text string, kb *InlineKeyboardMarkup) error {
	if chatID != c.AdminID {
		return fmt.Errorf("refusing to send to non-admin chat %d", chatID)
	}
	return c.sendMessageAny(chatID, text, kb)
}

func (c *Client) sendMessageAny(chatID int64, text string, kb *InlineKeyboardMarkup) error {
	payload, err := json.Marshal(sendBody{
		ChatID:      chatID,
		Text:        text,
		ReplyMarkup: kb,
	})
	if err != nil {
		return err
	}
	return c.apiPOST("sendMessage", payload)
}

func (c *Client) NotifyNewOrder(order *models.Order) {
	if c == nil || order == nil || !c.Enabled() {
		return
	}
	text := formatOrderMessage(order)
	kb := orderStatusKeyboard(order.ID)
	if err := c.sendMessage(c.AdminID, text, kb); err != nil {
		log.Printf("telegram notify order: %v", err)
	}
}

func FormatOrderMessage(order *models.Order) string {
	return formatOrderMessage(order)
}

// StatusLabel is the customer-facing status text (Uzbek Latin — the store's default).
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

func shortOrderID(id string) string {
	if len(id) <= 6 {
		return strings.ToUpper(id)
	}
	return strings.ToUpper(id[len(id)-6:])
}

// NotifyCustomerNewOrder confirms a new order to the customer in their bot chat.
func (c *Client) NotifyCustomerNewOrder(chatID int64, order *models.Order, siteURL string) {
	if c == nil || c.Token == "" || chatID == 0 || order == nil {
		return
	}
	var b strings.Builder
	b.WriteString("✅ Buyurtmangiz qabul qilindi!\n")
	b.WriteString(fmt.Sprintf("Buyurtma № %s\n", shortOrderID(order.ID)))
	b.WriteString(fmt.Sprintf("Jami: %s soʻm (yetkazish %s soʻm)\n\n", formatUzs(order.TotalUzs), formatUzs(order.DeliveryFeeUzs)))
	for _, it := range order.Items {
		b.WriteString(fmt.Sprintf("• %s ×%d (%s)\n", it.Name, it.Quantity, it.Size))
	}
	b.WriteString("\n24 soat ichida siz bilan bogʻlanamiz. Holatni shu yerda va saytda kuzatib boring")
	if siteURL != "" {
		b.WriteString(":\n" + siteURL + "/orders")
	} else {
		b.WriteString(".")
	}
	if err := c.SendToChat(chatID, b.String()); err != nil {
		log.Printf("telegram notify customer (new order): %v", err)
	}
}

// NotifyCustomerStatus tells the customer their order moved to a new status.
func (c *Client) NotifyCustomerStatus(chatID int64, order *models.Order, siteURL string) {
	if c == nil || c.Token == "" || chatID == 0 || order == nil {
		return
	}
	icon := "ℹ️"
	hint := ""
	switch order.Status {
	case "confirmed":
		icon, hint = "✅", "Buyurtmangiz tasdiqlandi va tayyorlanmoqda."
	case "shipping":
		icon, hint = "🚚", "Buyurtmangiz yoʻlga chiqdi."
	case "delivered":
		icon, hint = "📦", "Buyurtmangiz yetkazildi. Xaridingiz uchun rahmat!"
	case "cancelled":
		icon, hint = "❌", "Buyurtmangiz bekor qilindi. Savollar boʻlsa, biz bilan bogʻlaning."
	case "pending":
		icon, hint = "⏳", "Buyurtmangiz koʻrib chiqilmoqda."
	}
	text := fmt.Sprintf("%s Buyurtma № %s — %s\n%s", icon, shortOrderID(order.ID), StatusLabel(order.Status), hint)
	if siteURL != "" {
		text += "\n\n" + siteURL + "/orders"
	}
	if err := c.SendToChat(chatID, text); err != nil {
		log.Printf("telegram notify customer (status): %v", err)
	}
}

func formatOrderMessage(order *models.Order) string {
	var b strings.Builder
	b.WriteString("🛒 Buyurtma № " + shortOrderID(order.ID) + "\n")
	b.WriteString(fmt.Sprintf("ID: %s\n", order.ID))
	b.WriteString(fmt.Sprintf("Status: %s\n", StatusLabel(order.Status)))
	if order.Customer != nil && order.Customer.Username != "" {
		b.WriteString(fmt.Sprintf("Telegram: @%s\n", order.Customer.Username))
	}
	b.WriteString(fmt.Sprintf("Jami: %s soʻm\n", formatUzs(order.TotalUzs)))
	b.WriteString(fmt.Sprintf("Yetkazish: %s soʻm\n", formatUzs(order.DeliveryFeeUzs)))
	b.WriteString("\n👤 Mijoz\n")
	b.WriteString(fmt.Sprintf("%s\n%s\n", order.Address.FullName, order.Address.Phone))
	b.WriteString(fmt.Sprintf("%s, %s\n%s\n", order.Address.City, order.Address.ViloyatID, order.Address.Street))
	if order.Address.Landmark != "" {
		b.WriteString(fmt.Sprintf("Moʻljal: %s\n", order.Address.Landmark))
	}
	b.WriteString("\n📦 Mahsulotlar\n")
	for _, it := range order.Items {
		b.WriteString(fmt.Sprintf(
			"• %s ×%d (%s) — %s\n",
			it.Name, it.Quantity, it.Size, formatUzs(it.UnitPrice*int64(it.Quantity)),
		))
	}
	return b.String()
}

func orderStatusKeyboard(orderID string) *InlineKeyboardMarkup {
	mk := func(label, status string) InlineKeyboardButton {
		return InlineKeyboardButton{
			Text:         label,
			CallbackData: "ord:" + orderID + ":" + status,
		}
	}
	return &InlineKeyboardMarkup{
		InlineKeyboard: [][]InlineKeyboardButton{
			{mk("✅ Tasdiqlash", "confirmed"), mk("🚚 Yetkazish", "shipping")},
			{mk("📦 Yetkazildi", "delivered"), mk("❌ Bekor", "cancelled")},
		},
	}
}

func formatUzs(n int64) string {
	s := strconv.FormatInt(n, 10)
	if len(s) <= 3 {
		return s
	}
	var parts []string
	for len(s) > 3 {
		parts = append([]string{s[len(s)-3:]}, parts...)
		s = s[:len(s)-3]
	}
	parts = append([]string{s}, parts...)
	return strings.Join(parts, " ")
}

type sendBody struct {
	ChatID      int64                 `json:"chat_id"`
	Text        string                `json:"text"`
	ReplyMarkup *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

type InlineKeyboardButton struct {
	Text         string `json:"text"`
	CallbackData string `json:"callback_data,omitempty"`
}

type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

func (c *Client) AnswerCallback(callbackID, text string) error {
	if !c.Enabled() {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{
		"callback_query_id": callbackID,
		"text":              text,
		"show_alert":        false,
	})
	return c.apiPOST("answerCallbackQuery", payload)
}

func (c *Client) EditMessage(chatID int64, messageID int64, text string, kb *InlineKeyboardMarkup) error {
	if chatID != c.AdminID {
		return fmt.Errorf("refusing to edit non-admin chat")
	}
	body := map[string]any{
		"chat_id":    chatID,
		"message_id": messageID,
		"text":       text,
	}
	if kb != nil {
		body["reply_markup"] = kb
	}
	payload, _ := json.Marshal(body)
	return c.apiPOST("editMessageText", payload)
}

func (c *Client) SetWebhook(webhookURL string) error {
	if c == nil || c.Token == "" || webhookURL == "" {
		return nil
	}
	payload, _ := json.Marshal(map[string]any{
		"url":                  webhookURL,
		"allowed_updates":      []string{"message", "callback_query"},
		"drop_pending_updates": true,
	})
	if err := c.apiPOST("setWebhook", payload); err != nil {
		return err
	}
	log.Printf("telegram webhook set: %s", webhookURL)
	return nil
}

func (c *Client) apiPOST(method string, payload []byte) error {
	url := fmt.Sprintf("https://api.telegram.org/bot%s/%s", c.Token, method)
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
	if res.StatusCode >= 300 {
		return fmt.Errorf("telegram %s: %s — %s", method, res.Status, string(body))
	}
	var parsed struct {
		OK          bool   `json:"ok"`
		Description string `json:"description"`
	}
	_ = json.Unmarshal(body, &parsed)
	if !parsed.OK && parsed.Description != "" {
		return fmt.Errorf("telegram %s: %s", method, parsed.Description)
	}
	return nil
}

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
