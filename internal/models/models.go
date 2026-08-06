package models

import "time"

type LocalizedString struct {
	UzLatn string `json:"uz-latn"`
	UzCyrl string `json:"uz-cyrl"`
	Ru     string `json:"ru"`
}

type Product struct {
	ID              string          `json:"id"`
	Name            LocalizedString `json:"name"`
	Description     LocalizedString `json:"description"`
	Price           int64           `json:"price"`
	DiscountPercent int             `json:"discountPercent,omitempty"`
	Audience        string          `json:"audience"`
	Category        string          `json:"category"`
	Image           string          `json:"image"`
	ImagesJSON      string          `json:"-"`
	Images          []string        `json:"images,omitempty"`
	SizesJSON       string          `json:"-"`
	Sizes           []string        `json:"sizes"`
	ColorsJSON      string          `json:"-"`
	Colors          []string        `json:"colors,omitempty"`
	InStock         bool            `json:"inStock"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
}

type User struct {
	ID         string `json:"id"`
	TelegramID string `json:"telegramId"`
	Name       string `json:"name"`
	Username   string `json:"username,omitempty"`
	Phone      string `json:"phone,omitempty"`
	IsAdmin    bool   `json:"isAdmin,omitempty"`
}

type Address struct {
	FullName  string `json:"fullName"`
	Phone     string `json:"phone"`
	ViloyatID string `json:"viloyatId"`
	ZoneID    string `json:"zoneId"`
	City      string `json:"city"`
	Street    string `json:"street"`
	Landmark  string `json:"landmark,omitempty"`
}

type OrderItem struct {
	ProductID string `json:"productId"`
	Name      string `json:"name"`
	Size      string `json:"size"`
	Quantity  int    `json:"quantity"`
	UnitPrice int64  `json:"unitPrice"`
	Image     string `json:"image"`
}

type Order struct {
	ID             string      `json:"id"`
	UserID         string      `json:"userId,omitempty"`
	CreatedAt      time.Time   `json:"createdAt"`
	Status         string      `json:"status"`
	Items          []OrderItem `json:"items"`
	Address        Address     `json:"address"`
	SubtotalUzs    int64       `json:"subtotalUzs"`
	DeliveryFeeUzs int64       `json:"deliveryFeeUzs"`
	TotalUzs       int64       `json:"totalUzs"`
}

type DeliveryZone struct {
	ID        string          `json:"id"`
	ViloyatID string          `json:"viloyatId"`
	Name      LocalizedString `json:"name"`
	FeeUzs    int64           `json:"feeUzs"`
	EtaDays   string          `json:"etaDays"`
}

type ProductFilters struct {
	Audience  string
	Category  string
	Query     string
	MinPrice  *int64
	MaxPrice  *int64
	OnSale    bool
	Sizes     []string
	Colors    []string
	Sort      string
	Limit     int
	Offset    int
}

type CreateOrderRequest struct {
	Items          []OrderItem `json:"items"`
	Address        Address     `json:"address"`
	SubtotalUzs    int64       `json:"subtotalUzs"`
	DeliveryFeeUzs int64       `json:"deliveryFeeUzs"`
}

type UpsertProductRequest struct {
	ID              string          `json:"id"`
	Name            LocalizedString `json:"name"`
	Description     LocalizedString `json:"description"`
	Price           int64           `json:"price"`
	DiscountPercent int             `json:"discountPercent"`
	Audience        string          `json:"audience"`
	Category        string          `json:"category"`
	Image           string          `json:"image"`
	Images          []string        `json:"images"`
	Sizes           []string        `json:"sizes"`
	Colors          []string        `json:"colors"`
	InStock         *bool           `json:"inStock"`
}

type TelegramAuthRequest struct {
	ID        int64  `json:"id"`
	FirstName string `json:"first_name"`
	LastName  string `json:"last_name"`
	Username  string `json:"username"`
	PhotoURL  string `json:"photo_url"`
	AuthDate  int64  `json:"auth_date"`
	Hash      string `json:"hash"`
}

type AdminLoginRequest struct {
	Password string `json:"password"`
}

type AuthResponse struct {
	Token string `json:"token"`
	User  *User  `json:"user,omitempty"`
	OK    bool   `json:"ok"`
}
