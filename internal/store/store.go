package store

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/shokh2369-arch/atelier/backend/internal/models"
)

type Store struct {
	DB *sql.DB
}

func New(db *sql.DB) *Store {
	return &Store{DB: db}
}

func scanProduct(scanner interface {
	Scan(dest ...any) error
}) (models.Product, error) {
	var p models.Product
	var inStock int
	var created, updated string
	err := scanner.Scan(
		&p.ID,
		&p.Name.UzLatn, &p.Name.UzCyrl, &p.Name.Ru,
		&p.Description.UzLatn, &p.Description.UzCyrl, &p.Description.Ru,
		&p.Price, &p.DiscountPercent, &p.Audience, &p.Category, &p.Image,
		&p.ImagesJSON, &p.SizesJSON, &p.ColorsJSON, &inStock, &created, &updated,
	)
	if err != nil {
		return p, err
	}
	p.InStock = inStock == 1
	_ = json.Unmarshal([]byte(p.ImagesJSON), &p.Images)
	_ = json.Unmarshal([]byte(p.SizesJSON), &p.Sizes)
	_ = json.Unmarshal([]byte(p.ColorsJSON), &p.Colors)
	p.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)
	p.UpdatedAt, _ = time.Parse("2006-01-02 15:04:05", updated)
	return p, nil
}

const productCols = `id, name_uz_latn, name_uz_cyrl, name_ru,
	desc_uz_latn, desc_uz_cyrl, desc_ru,
	price, discount_percent, audience, category, image,
	images_json, sizes_json, colors_json, in_stock, created_at, updated_at`

func (s *Store) ListProducts(f models.ProductFilters) ([]models.Product, error) {
	where := []string{"1=1"}
	args := []any{}

	if f.Audience != "" {
		where = append(where, "audience = ?")
		args = append(args, f.Audience)
	}
	if f.Category != "" {
		where = append(where, "category = ?")
		args = append(args, f.Category)
	}
	if f.Query != "" {
		q := "%" + strings.ToLower(f.Query) + "%"
		where = append(where, `(lower(name_uz_latn) LIKE ? OR lower(name_uz_cyrl) LIKE ? OR lower(name_ru) LIKE ?
			OR lower(desc_uz_latn) LIKE ? OR lower(colors_json) LIKE ?)`)
		args = append(args, q, q, q, q, q)
	}
	if f.MinPrice != nil {
		where = append(where, "CAST(price * (100 - discount_percent) / 100 AS INTEGER) >= ?")
		args = append(args, *f.MinPrice)
	}
	if f.MaxPrice != nil {
		where = append(where, "CAST(price * (100 - discount_percent) / 100 AS INTEGER) <= ?")
		args = append(args, *f.MaxPrice)
	}
	if f.OnSale {
		where = append(where, "discount_percent > 0")
	}

	order := "created_at DESC"
	switch f.Sort {
	case "price-asc":
		order = "CAST(price * (100 - discount_percent) / 100 AS INTEGER) ASC"
	case "price-desc":
		order = "CAST(price * (100 - discount_percent) / 100 AS INTEGER) DESC"
	}

	limit := f.Limit
	if limit <= 0 {
		limit = 100
	}
	offset := f.Offset
	if offset < 0 {
		offset = 0
	}

	query := fmt.Sprintf(`SELECT %s FROM products WHERE %s ORDER BY %s LIMIT ? OFFSET ?`,
		productCols, strings.Join(where, " AND "), order)
	args = append(args, limit, offset)

	rows, err := s.DB.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []models.Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		if len(f.Sizes) > 0 && !intersects(p.Sizes, f.Sizes) {
			continue
		}
		if len(f.Colors) > 0 && !intersects(p.Colors, f.Colors) {
			continue
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func intersects(a, b []string) bool {
	set := map[string]struct{}{}
	for _, x := range a {
		set[x] = struct{}{}
	}
	for _, y := range b {
		if _, ok := set[y]; ok {
			return true
		}
	}
	return false
}

func (s *Store) GetProduct(id string) (*models.Product, error) {
	row := s.DB.QueryRow(`SELECT `+productCols+` FROM products WHERE id = ?`, id)
	p, err := scanProduct(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) UpsertProduct(p models.Product) error {
	images, _ := json.Marshal(p.Images)
	if len(p.Images) == 0 && p.Image != "" {
		images, _ = json.Marshal([]string{p.Image})
	}
	sizes, _ := json.Marshal(p.Sizes)
	colors, _ := json.Marshal(p.Colors)
	now := time.Now().UTC().Format("2006-01-02 15:04:05")

	_, err := s.DB.Exec(`
INSERT INTO products (
  id, name_uz_latn, name_uz_cyrl, name_ru,
  desc_uz_latn, desc_uz_cyrl, desc_ru,
  price, discount_percent, audience, category, image,
  images_json, sizes_json, colors_json, in_stock, created_at, updated_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
  name_uz_latn=excluded.name_uz_latn,
  name_uz_cyrl=excluded.name_uz_cyrl,
  name_ru=excluded.name_ru,
  desc_uz_latn=excluded.desc_uz_latn,
  desc_uz_cyrl=excluded.desc_uz_cyrl,
  desc_ru=excluded.desc_ru,
  price=excluded.price,
  discount_percent=excluded.discount_percent,
  audience=excluded.audience,
  category=excluded.category,
  image=excluded.image,
  images_json=excluded.images_json,
  sizes_json=excluded.sizes_json,
  colors_json=excluded.colors_json,
  in_stock=excluded.in_stock,
  updated_at=excluded.updated_at
`, p.ID, p.Name.UzLatn, p.Name.UzCyrl, p.Name.Ru,
		p.Description.UzLatn, p.Description.UzCyrl, p.Description.Ru,
		p.Price, p.DiscountPercent, p.Audience, p.Category, p.Image,
		string(images), string(sizes), string(colors), boolToInt(p.InStock), now, now)
	return err
}

func (s *Store) DeleteProduct(id string) error {
	_, err := s.DB.Exec(`DELETE FROM products WHERE id = ?`, id)
	return err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) UpsertUser(u models.User) error {
	_, err := s.DB.Exec(`
INSERT INTO users (id, telegram_id, name, username, phone)
VALUES (?, ?, ?, ?, ?)
ON CONFLICT(telegram_id) DO UPDATE SET
  name=excluded.name,
  username=excluded.username,
  phone=COALESCE(excluded.phone, users.phone)
`, u.ID, u.TelegramID, u.Name, nullStr(u.Username), nullStr(u.Phone))
	return err
}

func nullStr(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func (s *Store) GetUserByTelegram(telegramID string) (*models.User, error) {
	var u models.User
	var username, phone sql.NullString
	err := s.DB.QueryRow(`
SELECT id, telegram_id, name, username, phone FROM users WHERE telegram_id = ?`, telegramID,
	).Scan(&u.ID, &u.TelegramID, &u.Name, &username, &phone)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.Username = username.String
	u.Phone = phone.String
	return &u, nil
}

func (s *Store) GetUser(id string) (*models.User, error) {
	var u models.User
	var username, phone sql.NullString
	err := s.DB.QueryRow(`
SELECT id, telegram_id, name, username, phone FROM users WHERE id = ?`, id,
	).Scan(&u.ID, &u.TelegramID, &u.Name, &username, &phone)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	u.Username = username.String
	u.Phone = phone.String
	return &u, nil
}

func (s *Store) ListZones(viloyatID string) ([]models.DeliveryZone, error) {
	q := `SELECT id, viloyat_id, name_uz_latn, name_uz_cyrl, name_ru, fee_uzs, eta_days FROM delivery_zones`
	args := []any{}
	if viloyatID != "" {
		q += ` WHERE viloyat_id = ?`
		args = append(args, viloyatID)
	}
	q += ` ORDER BY viloyat_id, fee_uzs`
	rows, err := s.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.DeliveryZone
	for rows.Next() {
		var z models.DeliveryZone
		if err := rows.Scan(&z.ID, &z.ViloyatID, &z.Name.UzLatn, &z.Name.UzCyrl, &z.Name.Ru, &z.FeeUzs, &z.EtaDays); err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

func (s *Store) GetZone(id string) (*models.DeliveryZone, error) {
	var z models.DeliveryZone
	err := s.DB.QueryRow(`
SELECT id, viloyat_id, name_uz_latn, name_uz_cyrl, name_ru, fee_uzs, eta_days
FROM delivery_zones WHERE id = ?`, id,
	).Scan(&z.ID, &z.ViloyatID, &z.Name.UzLatn, &z.Name.UzCyrl, &z.Name.Ru, &z.FeeUzs, &z.EtaDays)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &z, nil
}

func (s *Store) ToggleWishlist(userID, productID string) (bool, error) {
	res, err := s.DB.Exec(`DELETE FROM wishlist WHERE user_id = ? AND product_id = ?`, userID, productID)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	if n > 0 {
		return false, nil
	}
	_, err = s.DB.Exec(`INSERT INTO wishlist (user_id, product_id) VALUES (?, ?)`, userID, productID)
	return true, err
}

func (s *Store) ListWishlist(userID string) ([]models.Product, error) {
	rows, err := s.DB.Query(`
SELECT p.id, p.name_uz_latn, p.name_uz_cyrl, p.name_ru,
  p.desc_uz_latn, p.desc_uz_cyrl, p.desc_ru,
  p.price, p.discount_percent, p.audience, p.category, p.image,
  p.images_json, p.sizes_json, p.colors_json, p.in_stock, p.created_at, p.updated_at
FROM wishlist w
JOIN products p ON p.id = w.product_id
WHERE w.user_id = ?
ORDER BY w.created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Product
	for rows.Next() {
		p, err := scanProduct(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) WishlistIDs(userID string) ([]string, error) {
	rows, err := s.DB.Query(`SELECT product_id FROM wishlist WHERE user_id = ?`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (s *Store) CreateOrder(userID string, req models.CreateOrderRequest) (*models.Order, error) {
	id := fmt.Sprintf("ORD-%d", time.Now().UnixNano())
	total := req.SubtotalUzs + req.DeliveryFeeUzs
	now := time.Now().UTC()

	tx, err := s.DB.Begin()
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()

	_, err = tx.Exec(`
INSERT INTO orders (
  id, user_id, status, full_name, phone, viloyat_id, zone_id, city, street, landmark,
  subtotal_uzs, delivery_fee_uzs, total_uzs, created_at
) VALUES (?, ?, 'pending', ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, userID, req.Address.FullName, req.Address.Phone, req.Address.ViloyatID, req.Address.ZoneID,
		req.Address.City, req.Address.Street, nullStr(req.Address.Landmark),
		req.SubtotalUzs, req.DeliveryFeeUzs, total, now.Format("2006-01-02 15:04:05"),
	)
	if err != nil {
		return nil, err
	}

	stmt, err := tx.Prepare(`
INSERT INTO order_items (order_id, product_id, name, size, quantity, unit_price, image)
VALUES (?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return nil, err
	}
	defer stmt.Close()

	for _, it := range req.Items {
		if _, err := stmt.Exec(id, it.ProductID, it.Name, it.Size, it.Quantity, it.UnitPrice, it.Image); err != nil {
			return nil, err
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}

	return s.GetOrder(id)
}

func (s *Store) GetOrder(id string) (*models.Order, error) {
	var o models.Order
	var landmark sql.NullString
	var created string
	err := s.DB.QueryRow(`
SELECT id, user_id, status, full_name, phone, viloyat_id, zone_id, city, street, landmark,
  subtotal_uzs, delivery_fee_uzs, total_uzs, created_at
FROM orders WHERE id = ?`, id).Scan(
		&o.ID, &o.UserID, &o.Status,
		&o.Address.FullName, &o.Address.Phone, &o.Address.ViloyatID, &o.Address.ZoneID,
		&o.Address.City, &o.Address.Street, &landmark,
		&o.SubtotalUzs, &o.DeliveryFeeUzs, &o.TotalUzs, &created,
	)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	o.Address.Landmark = landmark.String
	o.CreatedAt, _ = time.Parse("2006-01-02 15:04:05", created)

	rows, err := s.DB.Query(`
SELECT product_id, name, size, quantity, unit_price, image FROM order_items WHERE order_id = ?`, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var it models.OrderItem
		if err := rows.Scan(&it.ProductID, &it.Name, &it.Size, &it.Quantity, &it.UnitPrice, &it.Image); err != nil {
			return nil, err
		}
		o.Items = append(o.Items, it)
	}
	return &o, rows.Err()
}

func (s *Store) ListOrders(userID string) ([]models.Order, error) {
	rows, err := s.DB.Query(`SELECT id FROM orders WHERE user_id = ? ORDER BY created_at DESC`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []models.Order
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		o, err := s.GetOrder(id)
		if err != nil {
			return nil, err
		}
		if o != nil {
			out = append(out, *o)
		}
	}
	return out, rows.Err()
}

func (s *Store) UpdateOrderStatus(id, status string) error {
	_, err := s.DB.Exec(`UPDATE orders SET status = ? WHERE id = ?`, status, id)
	return err
}

func (s *Store) CreateLoginSession(nonce string) error {
	_, err := s.DB.Exec(`INSERT INTO login_sessions (nonce) VALUES (?)`, nonce)
	return err
}

func (s *Store) CompleteLoginSession(nonce, token string, user models.User) error {
	raw, err := json.Marshal(user)
	if err != nil {
		return err
	}
	res, err := s.DB.Exec(`
UPDATE login_sessions
SET token = ?, user_json = ?, completed_at = datetime('now')
WHERE nonce = ? AND completed_at IS NULL`, token, string(raw), nonce)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return fmt.Errorf("login session not found or already used")
	}
	return nil
}

type LoginSession struct {
	Nonce     string
	Token     string
	User      *models.User
	Completed bool
}

func (s *Store) GetLoginSession(nonce string) (*LoginSession, error) {
	var token, userJSON sql.NullString
	var completed sql.NullString
	err := s.DB.QueryRow(`
SELECT token, user_json, completed_at FROM login_sessions
WHERE nonce = ? AND created_at > datetime('now', '-10 minutes')`, nonce,
	).Scan(&token, &userJSON, &completed)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out := &LoginSession{Nonce: nonce, Completed: completed.Valid}
	if token.Valid {
		out.Token = token.String
	}
	if userJSON.Valid && userJSON.String != "" {
		var u models.User
		if err := json.Unmarshal([]byte(userJSON.String), &u); err == nil {
			out.User = &u
		}
	}
	return out, nil
}

func (s *Store) CleanupLoginSessions() {
	_, _ = s.DB.Exec(`DELETE FROM login_sessions WHERE created_at < datetime('now', '-1 day')`)
}
