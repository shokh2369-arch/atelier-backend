package config

import (
	"os"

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
		TelegramBotName:  os.Getenv("TELEGRAM_BOT_USERNAME"),
	}
}

func (c Config) UseTurso() bool {
	return c.TursoURL != ""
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
