package handlers

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/shokh2369-arch/atelier/backend/internal/auth"
	"github.com/shokh2369-arch/atelier/backend/internal/cloudinary"
	"github.com/shokh2369-arch/atelier/backend/internal/middleware"
	"github.com/shokh2369-arch/atelier/backend/internal/models"
	"github.com/shokh2369-arch/atelier/backend/internal/store"
	"github.com/shokh2369-arch/atelier/backend/internal/telegram"
)

type API struct {
	Store      *store.Store
	Auth       *auth.Service
	Cloudinary *cloudinary.Client
	Telegram   *telegram.Client
	BotName    string
	SiteURL    string
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (a *API) Health(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) PublicConfig(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"telegramBotUsername":  a.BotName,
		"telegramLoginEnabled": a.BotName != "",
		"loginMode":            "bot",
	})
}

// StartBotLogin creates a one-time login session and returns a t.me deep link.
func (a *API) StartBotLogin(w http.ResponseWriter, r *http.Request) {
	if a.BotName == "" || a.Telegram == nil || a.Telegram.Token == "" {
		writeError(w, http.StatusServiceUnavailable, "telegram bot not configured")
		return
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		writeError(w, http.StatusInternalServerError, "nonce error")
		return
	}
	nonce := hex.EncodeToString(b[:])
	if err := a.Store.CreateLoginSession(nonce); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	go a.Store.CleanupLoginSessions()
	writeJSON(w, http.StatusOK, map[string]string{
		"nonce":    nonce,
		"deepLink": fmt.Sprintf("https://t.me/%s?start=lg_%s", a.BotName, nonce),
	})
}

// PollBotLogin returns token once the user pressed Start in Telegram.
func (a *API) PollBotLogin(w http.ResponseWriter, r *http.Request) {
	nonce := strings.TrimSpace(r.URL.Query().Get("nonce"))
	if nonce == "" {
		writeError(w, http.StatusBadRequest, "nonce required")
		return
	}
	session, err := a.Store.GetLoginSession(nonce)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if session == nil {
		writeError(w, http.StatusNotFound, "session expired")
		return
	}
	if !session.Completed || session.Token == "" || session.User == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "pending": true})
		return
	}
	writeJSON(w, http.StatusOK, models.AuthResponse{
		OK:    true,
		Token: session.Token,
		User:  session.User,
	})
}

func (a *API) ListProducts(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := models.ProductFilters{
		Audience: q.Get("audience"),
		Category: q.Get("category"),
		Query:    q.Get("q"),
		Sort:     q.Get("sort"),
		OnSale:   q.Get("onSale") == "1" || q.Get("onSale") == "true",
	}
	if v := q.Get("minPrice"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.MinPrice = &n
		}
	}
	if v := q.Get("maxPrice"); v != "" {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil {
			f.MaxPrice = &n
		}
	}
	if v := q.Get("sizes"); v != "" {
		f.Sizes = splitCSV(v)
	}
	if v := q.Get("colors"); v != "" {
		f.Colors = splitCSV(v)
	}
	if v := q.Get("limit"); v != "" {
		f.Limit, _ = strconv.Atoi(v)
	}
	products, err := a.Store.ListProducts(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if products == nil {
		products = []models.Product{}
	}
	writeJSON(w, http.StatusOK, products)
}

func (a *API) GetProduct(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(chi.URLParam(r, "id"))
	p, err := a.Store.GetProduct(id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if p == nil {
		// Shared links sometimes arrive with text glued on ("p-123 300 000 soʻm").
		if token := strings.FieldsFunc(id, func(r rune) bool {
			return r == ' ' || r == '\u00a0' || r == '\u202f' || r == '\n' || r == '\t'
		}); len(token) > 1 {
			p, err = a.Store.GetProduct(token[0])
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
		}
	}
	if p == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (a *API) UpsertProduct(w http.ResponseWriter, r *http.Request) {
	var req models.UpsertProductRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if id := chi.URLParam(r, "id"); id != "" {
		req.ID = id
	}
	if req.ID == "" {
		req.ID = fmt.Sprintf("p-%d", time.Now().UnixNano())
	}
	inStock := true
	if req.InStock != nil {
		inStock = *req.InStock
	}
	p := models.Product{
		ID:              req.ID,
		Name:            req.Name,
		Description:     req.Description,
		Price:           req.Price,
		DiscountPercent: req.DiscountPercent,
		Audience:        req.Audience,
		Category:        req.Category,
		Image:           req.Image,
		Images:          req.Images,
		Sizes:           req.Sizes,
		Colors:          req.Colors,
		InStock:         inStock,
	}
	if err := a.Store.UpsertProduct(p); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	saved, _ := a.Store.GetProduct(p.ID)
	writeJSON(w, http.StatusOK, saved)
}

func (a *API) DeleteProduct(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := a.Store.DeleteProduct(id); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) ListZones(w http.ResponseWriter, r *http.Request) {
	zones, err := a.Store.ListZones(r.URL.Query().Get("viloyatId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if zones == nil {
		zones = []models.DeliveryZone{}
	}
	writeJSON(w, http.StatusOK, zones)
}

func (a *API) AdminLogin(w http.ResponseWriter, r *http.Request) {
	var req models.AdminLoginRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !a.Auth.VerifyAdminPassword(req.Password) {
		writeError(w, http.StatusUnauthorized, "Wrong password")
		return
	}
	token, err := a.Auth.IssueAdminToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "atelier_admin",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   7 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, models.AuthResponse{OK: true, Token: token})
}

func (a *API) AdminLogout(w http.ResponseWriter, r *http.Request) {
	http.SetCookie(w, &http.Cookie{
		Name:     "atelier_admin",
		Value:    "",
		Path:     "/",
		HttpOnly: true,
		MaxAge:   -1,
	})
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) AdminMe(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	ok := claims != nil && claims.Role == "admin"
	writeJSON(w, http.StatusOK, map[string]bool{"authenticated": ok})
}

func (a *API) TelegramLogin(w http.ResponseWriter, r *http.Request) {
	var req models.TelegramAuthRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !a.Auth.VerifyTelegramLogin(req) {
		writeError(w, http.StatusUnauthorized, "invalid telegram auth")
		return
	}

	tgID := strconv.FormatInt(req.ID, 10)
	user, err := a.Store.GetUserByTelegram(tgID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	name := strings.TrimSpace(req.FirstName + " " + req.LastName)
	if user == nil {
		user = &models.User{
			ID:         fmt.Sprintf("tg-%s", tgID),
			TelegramID: tgID,
			Name:       name,
			Username:   req.Username,
		}
		if err := a.Store.UpsertUser(*user); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	} else {
		user.Name = name
		user.Username = req.Username
		_ = a.Store.UpsertUser(*user)
	}

	token, err := a.Auth.IssueUserToken(*user)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name:     "atelier_token",
		Value:    token,
		Path:     "/",
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   30 * 24 * 3600,
	})
	writeJSON(w, http.StatusOK, models.AuthResponse{OK: true, Token: token, User: user})
}

func (a *API) Me(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil || claims.Role != "user" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	user, err := a.Store.GetUser(claims.UserID)
	if err != nil || user == nil {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	writeJSON(w, http.StatusOK, user)
}

func (a *API) ToggleWishlist(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil || claims.Role != "user" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	productID := chi.URLParam(r, "productId")
	added, err := a.Store.ToggleWishlist(claims.UserID, productID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"wishlisted": added})
}

func (a *API) GetWishlist(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil || claims.Role != "user" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	items, err := a.Store.ListWishlist(claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if items == nil {
		items = []models.Product{}
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) CreateOrder(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil || claims.Role != "user" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	var req models.CreateOrderRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if len(req.Items) == 0 {
		writeError(w, http.StatusBadRequest, "empty cart")
		return
	}
	if strings.TrimSpace(req.Address.FullName) == "" || strings.TrimSpace(req.Address.Phone) == "" ||
		strings.TrimSpace(req.Address.City) == "" || strings.TrimSpace(req.Address.Street) == "" {
		writeError(w, http.StatusBadRequest, "address incomplete")
		return
	}
	zone, err := a.Store.GetZone(req.Address.ZoneID)
	if err != nil || zone == nil {
		writeError(w, http.StatusBadRequest, "invalid delivery zone")
		return
	}
	// Never trust client-side prices: re-price every line from the catalog.
	var subtotal int64
	for i := range req.Items {
		it := &req.Items[i]
		if it.Quantity <= 0 {
			writeError(w, http.StatusBadRequest, "invalid quantity")
			return
		}
		if it.Quantity > 50 {
			it.Quantity = 50
		}
		p, err := a.Store.GetProduct(it.ProductID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
		if p == nil {
			writeError(w, http.StatusBadRequest, "product not found: "+it.ProductID)
			return
		}
		if !p.InStock {
			writeError(w, http.StatusConflict, "product sold out: "+it.ProductID)
			return
		}
		it.UnitPrice = finalPrice(p.Price, p.DiscountPercent)
		if strings.TrimSpace(it.Name) == "" {
			it.Name = p.Name.UzLatn
		}
		if strings.TrimSpace(it.Image) == "" {
			it.Image = p.Image
		}
		subtotal += it.UnitPrice * int64(it.Quantity)
	}
	req.SubtotalUzs = subtotal
	req.DeliveryFeeUzs = zone.FeeUzs
	order, err := a.Store.CreateOrder(claims.UserID, req)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	go a.Telegram.NotifyNewOrder(order)
	go a.Telegram.NotifyCustomerNewOrder(a.customerChatID(order), order, a.SiteURL)
	// The customer's own view doesn't need their Telegram identity echoed back.
	order.Customer = nil
	writeJSON(w, http.StatusCreated, order)
}

// customerChatID resolves the Telegram chat for the order's user (private chats
// share the user's Telegram id). Zero when unknown.
func (a *API) customerChatID(order *models.Order) int64 {
	if order == nil {
		return 0
	}
	tg := ""
	if order.Customer != nil {
		tg = order.Customer.TelegramID
	}
	if tg == "" && order.UserID != "" {
		if u, err := a.Store.GetUser(order.UserID); err == nil && u != nil {
			tg = u.TelegramID
		}
	}
	id, _ := strconv.ParseInt(strings.TrimSpace(tg), 10, 64)
	return id
}

// setOrderStatus updates the status and fans out notifications. Shared by the
// admin API and the Telegram inline buttons.
func (a *API) setOrderStatus(id, status string) (*models.Order, error) {
	if !models.ValidOrderStatus(status) {
		return nil, fmt.Errorf("invalid status")
	}
	before, err := a.Store.GetOrder(id)
	if err != nil {
		return nil, err
	}
	if before == nil {
		return nil, sql.ErrNoRows
	}
	if before.Status == status {
		return before, nil
	}
	if err := a.Store.UpdateOrderStatus(id, status); err != nil {
		return nil, err
	}
	order, err := a.Store.GetOrder(id)
	if err != nil {
		return nil, err
	}
	go a.Telegram.NotifyCustomerStatus(a.customerChatID(order), order, a.SiteURL)
	return order, nil
}

// ---- Admin: orders -------------------------------------------------------

func (a *API) AdminListOrders(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := models.OrderFilters{
		Status: strings.TrimSpace(q.Get("status")),
		Query:  strings.TrimSpace(q.Get("q")),
	}
	if f.Status != "" && !models.ValidOrderStatus(f.Status) {
		writeError(w, http.StatusBadRequest, "invalid status")
		return
	}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Offset, _ = strconv.Atoi(q.Get("offset"))
	page, err := a.Store.ListAllOrders(f)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *API) AdminGetOrder(w http.ResponseWriter, r *http.Request) {
	order, err := a.Store.GetOrder(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if order == nil {
		writeError(w, http.StatusNotFound, "not found")
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (a *API) AdminStats(w http.ResponseWriter, r *http.Request) {
	st, err := a.Store.OrderStats()
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (a *API) ListOrders(w http.ResponseWriter, r *http.Request) {
	claims := claimsFrom(r)
	if claims == nil || claims.Role != "user" {
		writeError(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	orders, err := a.Store.ListOrders(claims.UserID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if orders == nil {
		orders = []models.Order{}
	}
	for i := range orders {
		orders[i].Customer = nil
	}
	writeJSON(w, http.StatusOK, orders)
}

func (a *API) UpdateOrderStatus(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var body struct {
		Status string `json:"status"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}
	if !models.ValidOrderStatus(body.Status) {
		writeError(w, http.StatusBadRequest, "invalid status")
		return
	}
	order, err := a.setOrderStatus(id, body.Status)
	if err == sql.ErrNoRows {
		writeError(w, http.StatusNotFound, "order not found")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, order)
}

func (a *API) Upload(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseMultipartForm(10 << 20); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart")
		return
	}
	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "file required")
		return
	}
	defer file.Close()
	if !strings.HasPrefix(header.Header.Get("Content-Type"), "image/") &&
		!strings.HasPrefix(http.DetectContentType(nil), "image/") {
		// still allow if filename looks like image
		name := strings.ToLower(header.Filename)
		ok := strings.HasSuffix(name, ".jpg") || strings.HasSuffix(name, ".jpeg") ||
			strings.HasSuffix(name, ".png") || strings.HasSuffix(name, ".webp")
		if !ok && header.Header.Get("Content-Type") != "" && !strings.HasPrefix(header.Header.Get("Content-Type"), "image/") {
			writeError(w, http.StatusBadRequest, "not an image")
			return
		}
	}
	res, err := a.Cloudinary.Upload(header.Filename, file, header.Header.Get("Content-Type"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

// TelegramWebhook: login deep-links for any user; admin-only for orders/commands.
func (a *API) TelegramWebhook(w http.ResponseWriter, r *http.Request) {
	var update telegram.Update
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if update.CallbackQuery != nil {
		a.handleAdminCallback(update.CallbackQuery)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	if update.Message == nil || update.Message.From == nil {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	from := update.Message.From
	text := strings.TrimSpace(update.Message.Text)
	chatID := from.ID
	if update.Message.Chat != nil {
		chatID = update.Message.Chat.ID
	}

	// Website login: /start lg_<nonce> — allowed for every user
	if strings.HasPrefix(text, "/start lg_") {
		nonce := strings.TrimSpace(strings.TrimPrefix(text, "/start lg_"))
		a.completeBotLogin(chatID, from, nonce)
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}

	isAdmin := a.Telegram != nil && a.Telegram.IsAdmin(from.ID)
	if !isAdmin {
		// Non-admin, non-login traffic — ignore (no reply).
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true, "ignored": true})
		return
	}

	switch {
	case text == "/start", strings.HasPrefix(text, "/start "):
		_ = a.Telegram.SendToAdmin(
			"ATELIER admin bot tayyor ✅\nYangi buyurtmalar shu chatga keladi.\nTugmalar orqali statusni o‘zgartiring.",
		)
	case text == "/help":
		_ = a.Telegram.SendToAdmin(
			"Buyruqlar:\n/start — status\n/help — yordam\n\nBuyurtma tugmalari faqat sizga yuboriladi.",
		)
	default:
		_ = a.Telegram.SendToAdmin(
			"Buyurtma bildirishnomalari avtomatik keladi. /help",
		)
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (a *API) completeBotLogin(chatID int64, from *telegram.User, nonce string) {
	if nonce == "" || from == nil || a.Telegram == nil {
		return
	}
	tgID := strconv.FormatInt(from.ID, 10)
	name := strings.TrimSpace(from.FirstName)
	user, err := a.Store.GetUserByTelegram(tgID)
	if err != nil {
		_ = a.Telegram.SendToChat(chatID, "Xato: "+err.Error())
		return
	}
	if user == nil {
		user = &models.User{
			ID:         fmt.Sprintf("tg-%s", tgID),
			TelegramID: tgID,
			Name:       name,
			Username:   from.Username,
		}
	} else {
		user.Name = name
		user.Username = from.Username
	}
	if err := a.Store.UpsertUser(*user); err != nil {
		_ = a.Telegram.SendToChat(chatID, "Xato: "+err.Error())
		return
	}
	token, err := a.Auth.IssueUserToken(*user)
	if err != nil {
		_ = a.Telegram.SendToChat(chatID, "Xato: "+err.Error())
		return
	}
	if err := a.Store.CompleteLoginSession(nonce, token, *user); err != nil {
		_ = a.Telegram.SendToChat(chatID, "Sessiya topilmadi yoki muddati o‘tgan. Saytdan qayta urinib ko‘ring.")
		return
	}
	site := a.SiteURL
	if site == "" {
		site = "https://atelier-delta-ten.vercel.app"
	}
	_ = a.Telegram.SendToChat(chatID, "✅ Kirish muvaffaqiyatli!\nSaytga qayting — akkauntingiz ochiladi.\n\n"+site+"/account")
}

func (a *API) handleAdminCallback(cb *telegram.CallbackQuery) {
	if cb == nil || cb.From == nil || a.Telegram == nil {
		return
	}
	if !a.Telegram.IsAdmin(cb.From.ID) {
		_ = a.Telegram.AnswerCallback(cb.ID, "Ruxsat yo‘q")
		return
	}
	orderID, status, ok := telegram.ParseOrderCallback(cb.Data)
	if !ok {
		_ = a.Telegram.AnswerCallback(cb.ID, "Noto‘g‘ri ma’lumot")
		return
	}
	if status == "pending" || !models.ValidOrderStatus(status) {
		_ = a.Telegram.AnswerCallback(cb.ID, "Noto‘g‘ri status")
		return
	}
	order, err := a.setOrderStatus(orderID, status)
	if err != nil {
		_ = a.Telegram.AnswerCallback(cb.ID, "Xato: "+err.Error())
		return
	}
	_ = a.Telegram.AnswerCallback(cb.ID, "Status: "+telegram.StatusLabel(status))
	if order != nil && cb.Message != nil && cb.Message.Chat != nil {
		text := telegram.FormatOrderMessage(order)
		_ = a.Telegram.EditMessage(cb.Message.Chat.ID, cb.Message.MessageID, text, nil)
	}
}

// finalPrice mirrors the storefront: price minus percentage, rounded.
func finalPrice(price int64, discount int) int64 {
	if discount <= 0 {
		return price
	}
	if discount > 100 {
		discount = 100
	}
	return (price*int64(100-discount) + 50) / 100
}

func splitCSV(s string) []string {
	parts := strings.Split(s, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

func claimsFrom(r *http.Request) *auth.Claims {
	v, _ := r.Context().Value(middleware.ClaimsKey).(*auth.Claims)
	return v
}
