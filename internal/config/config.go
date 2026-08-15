package config

import (
	"os"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port             string
	DatabasePath     string
	TursoURL         string
	TursoAuthToken   string
	AdminPassword    string
	JWTSecret        string
	CORSOrigin       string
	CloudinaryCloud  string
	CloudinaryKey    string
	CloudinarySecret string
	CloudinaryPreset string
	TelegramBotToken string
	TelegramBotName  string
	TelegramAdminID  string // comma-separated Telegram user ids
	TelegramSecret   string // optional webhook secret (derived from the token when empty)
	PublicURL        string
	FrontendURL      string
}

func Load() Config {
	_ = godotenv.Load()
	_ = godotenv.Load(".env.local")

	return Config{
		Port:             getEnv("PORT", "8080"),
		DatabasePath:     getEnv("DATABASE_PATH", "./data/atelier.db"),
		TursoURL:         firstNonEmpty(os.Getenv("TURSO_DATABASE_URL"), os.Getenv("LIBSQL_URL")),
		TursoAuthToken:   firstNonEmpty(os.Getenv("TURSO_AUTH_TOKEN"), os.Getenv("LIBSQL_AUTH_TOKEN")),
		AdminPassword:    getEnv("ADMIN_PASSWORD", "change-me"),
		JWTSecret:        getEnv("JWT_SECRET", "dev-jwt-secret-change-me"),
		CORSOrigin:       getEnv("CORS_ORIGIN", "http://localhost:3000"),
		CloudinaryCloud:  os.Getenv("CLOUDINARY_CLOUD_NAME"),
		CloudinaryKey:    os.Getenv("CLOUDINARY_API_KEY"),
		CloudinarySecret: os.Getenv("CLOUDINARY_API_SECRET"),
		CloudinaryPreset: os.Getenv("CLOUDINARY_UPLOAD_PRESET"),
		TelegramBotToken: os.Getenv("TELEGRAM_BOT_TOKEN"),
		TelegramBotName:  strings.TrimPrefix(os.Getenv("TELEGRAM_BOT_USERNAME"), "@"),
		TelegramAdminID:  firstNonEmpty(os.Getenv("TELEGRAM_ADMIN_ID"), os.Getenv("TELEGRAM_ADMIN_CHAT_ID")),
		TelegramSecret:   os.Getenv("TELEGRAM_WEBHOOK_SECRET"),
		PublicURL: strings.TrimRight(firstNonEmpty(
			os.Getenv("PUBLIC_URL"),
			os.Getenv("RENDER_EXTERNAL_URL"),
		), "/"),
		FrontendURL: strings.TrimRight(firstNonEmpty(
			os.Getenv("FRONTEND_URL"),
			"https://atelier-delta-ten.vercel.app",
		), "/"),
	}
}

func (c Config) UseTurso() bool {
	return c.TursoURL != ""
}

// CORSOrigins parses CORS_ORIGIN (comma-separated) and always includes local + Vercel defaults.
func (c Config) CORSOrigins() []string {
	defaults := []string{
		"http://localhost:3000",
		"http://127.0.0.1:3000",
		"https://atelier-delta-ten.vercel.app",
	}
	seen := map[string]bool{}
	var out []string
	add := func(o string) {
		o = strings.TrimSpace(o)
		if o == "" || seen[o] {
			return
		}
		seen[o] = true
		out = append(out, o)
	}
	for _, part := range strings.Split(c.CORSOrigin, ",") {
		add(part)
	}
	for _, d := range defaults {
		add(d)
	}
	return out
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
