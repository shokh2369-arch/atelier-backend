package telegram

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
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
		HTTP:    &http.Client{Timeout: 12 * time.Second},
	}
}

func (c *Client) Enabled() bool {
	return c != nil && c.Token != "" && c.AdminID != 0
}

func (c *Client) IsAdmin(telegramUserID int64) bool {
	return c.Enabled() && telegramUserID == c.AdminID
}

// SendToAdmin sends a message only to TELEGRAM_ADMIN_ID. Never to other chats.
func (c *Client) SendToAdmin(text string) error {
	if !c.Enabled() {
		return nil
	}
	return c.sendMessage(c.AdminID, text)
}

func (c *Client) NotifyNewOrder(order *models.Order) {
	if c == nil || order == nil || !c.Enabled() {
		return
	}
	var b strings.Builder
	b.WriteString("🛒 Yangi buyurtma\n")
	b.WriteString(fmt.Sprintf("ID: %s\n", order.ID))
	b.WriteString(fmt.Sprintf("Status: %s\n", order.Status))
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
	_ = c.SendToAdmin(b.String())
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
	ChatID    int64  `json:"chat_id"`
	Text      string `json:"text"`
	ParseMode string `json:"parse_mode,omitempty"`
}

func (c *Client) sendMessage(chatID int64, text string) error {
	// Hard guard: never message anyone except the configured admin.
	if chatID != c.AdminID {
		return fmt.Errorf("refusing to send to non-admin chat %d", chatID)
	}
	payload, err := json.Marshal(sendBody{ChatID: chatID, Text: text})
	if err != nil {
		return err
	}
	url := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", c.Token)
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
		return fmt.Errorf("telegram sendMessage: %s — %s", res.Status, string(body))
	}
	return nil
}

// Update is a minimal Telegram Bot API update.
type Update struct {
	UpdateID int64    `json:"update_id"`
	Message  *Message `json:"message"`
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
