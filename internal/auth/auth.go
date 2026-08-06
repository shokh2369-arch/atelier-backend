package auth

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/shokh2369-arch/atelier/backend/internal/models"
)

type Claims struct {
	UserID     string `json:"uid"`
	TelegramID string `json:"tg"`
	Role       string `json:"role"` // user | admin
	jwt.RegisteredClaims
}

type Service struct {
	secret        []byte
	adminPassword string
	botToken      string
}

func New(jwtSecret, adminPassword, botToken string) *Service {
	return &Service{
		secret:        []byte(jwtSecret),
		adminPassword: adminPassword,
		botToken:      botToken,
	}
}

func (s *Service) IssueUserToken(u models.User) (string, error) {
	return s.issue(u.ID, u.TelegramID, "user", 30*24*time.Hour)
}

func (s *Service) IssueAdminToken() (string, error) {
	return s.issue("admin", "", "admin", 7*24*time.Hour)
}

func (s *Service) issue(userID, tgID, role string, ttl time.Duration) (string, error) {
	claims := Claims{
		UserID:     userID,
		TelegramID: tgID,
		Role:       role,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(ttl)),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
			Issuer:    "atelier",
		},
	}
	t := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return t.SignedString(s.secret)
}

func (s *Service) Parse(tokenStr string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (interface{}, error) {
		if t.Method != jwt.SigningMethodHS256 {
			return nil, fmt.Errorf("unexpected signing method")
		}
		return s.secret, nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}

func (s *Service) VerifyAdminPassword(password string) bool {
	if s.adminPassword == "" {
		return false
	}
	return hmac.Equal([]byte(password), []byte(s.adminPassword))
}

// VerifyTelegramLogin checks Telegram Login Widget hash.
// https://core.telegram.org/widgets/login#checking-authorization
func (s *Service) VerifyTelegramLogin(req models.TelegramAuthRequest) bool {
	if s.botToken == "" {
		// Dev mode: accept without hash when bot token not configured
		return req.ID > 0 && req.FirstName != ""
	}
	if req.Hash == "" || req.ID == 0 {
		return false
	}
	if time.Now().Unix()-req.AuthDate > 86400 {
		return false
	}

	data := map[string]string{
		"auth_date":  strconv.FormatInt(req.AuthDate, 10),
		"first_name": req.FirstName,
		"id":         strconv.FormatInt(req.ID, 10),
	}
	if req.LastName != "" {
		data["last_name"] = req.LastName
	}
	if req.Username != "" {
		data["username"] = req.Username
	}
	if req.PhotoURL != "" {
		data["photo_url"] = req.PhotoURL
	}

	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+data[k])
	}
	checkString := strings.Join(parts, "\n")

	secretKey := sha256.Sum256([]byte(s.botToken))
	mac := hmac.New(sha256.New, secretKey[:])
	mac.Write([]byte(checkString))
	expected := hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(req.Hash))
}

func BearerToken(r *http.Request) string {
	h := r.Header.Get("Authorization")
	if strings.HasPrefix(strings.ToLower(h), "bearer ") {
		return strings.TrimSpace(h[7:])
	}
	if c, err := r.Cookie("atelier_admin"); err == nil {
		return c.Value
	}
	if c, err := r.Cookie("atelier_token"); err == nil {
		return c.Value
	}
	return ""
}
