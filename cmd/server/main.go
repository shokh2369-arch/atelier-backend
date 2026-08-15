package main

import (
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"
	"github.com/go-chi/cors"
	"github.com/shokh2369-arch/atelier/backend/internal/auth"
	"github.com/shokh2369-arch/atelier/backend/internal/cloudinary"
	"github.com/shokh2369-arch/atelier/backend/internal/config"
	"github.com/shokh2369-arch/atelier/backend/internal/db"
	"github.com/shokh2369-arch/atelier/backend/internal/handlers"
	mw "github.com/shokh2369-arch/atelier/backend/internal/middleware"
	"github.com/shokh2369-arch/atelier/backend/internal/store"
	"github.com/shokh2369-arch/atelier/backend/internal/telegram"
)

func main() {
	cfg := config.Load()

	sqlDB, label, err := db.Open(db.Options{
		TursoURL:       cfg.TursoURL,
		TursoAuthToken: cfg.TursoAuthToken,
		DatabasePath:   cfg.DatabasePath,
	})
	if err != nil {
		log.Fatalf("db: %v", err)
	}
	defer sqlDB.Close()

	authSvc := auth.New(cfg.JWTSecret, cfg.AdminPassword, cfg.TelegramBotToken)
	st := store.New(sqlDB)
	tg := telegram.New(cfg.TelegramBotToken, cfg.TelegramAdminID, cfg.TelegramSecret)

	uploadDir := filepath.Join(".", "uploads")
	_ = os.MkdirAll(uploadDir, 0o755)

	api := &handlers.API{
		Store: st,
		Auth:  authSvc,
		Cloudinary: &cloudinary.Client{
			Cloud:     cfg.CloudinaryCloud,
			Key:       cfg.CloudinaryKey,
			Secret:    cfg.CloudinarySecret,
			Preset:    cfg.CloudinaryPreset,
			UploadDir: uploadDir,
		},
		Telegram: tg,
		BotName:  cfg.TelegramBotName,
		SiteURL:  cfg.FrontendURL,
	}

	r := chi.NewRouter()
	r.Use(chimw.RequestID)
	r.Use(chimw.RealIP)
	r.Use(chimw.Logger)
	r.Use(chimw.Recoverer)
	r.Use(cors.Handler(cors.Options{
		AllowedOrigins:   cfg.CORSOrigins(),
		AllowedMethods:   []string{"GET", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"},
		AllowedHeaders:   []string{"Accept", "Authorization", "Content-Type"},
		AllowCredentials: true,
		MaxAge:           300,
	}))
	r.Use(mw.OptionalAuth(authSvc))

	r.Get("/health", api.Health)

	r.Route("/api", func(r chi.Router) {
		r.Get("/config", api.PublicConfig)
		r.Get("/products", api.ListProducts)
		r.Get("/products/{id}", api.GetProduct)
		r.Get("/delivery-zones", api.ListZones)

		r.Post("/auth/telegram", api.TelegramLogin)
		r.Post("/auth/telegram/start", api.StartBotLogin)
		r.Get("/auth/telegram/status", api.PollBotLogin)
		r.Get("/auth/me", api.Me)
		r.Post("/telegram/webhook", api.TelegramWebhook)

		r.Post("/admin/login", api.AdminLogin)
		r.Delete("/admin/logout", api.AdminLogout)
		r.Get("/admin/me", api.AdminMe)

		r.Group(func(r chi.Router) {
			r.Use(mw.RequireUser(authSvc))
			r.Get("/wishlist", api.GetWishlist)
			r.Post("/wishlist/{productId}", api.ToggleWishlist)
			r.Post("/orders", api.CreateOrder)
			r.Get("/orders", api.ListOrders)
		})

		r.Group(func(r chi.Router) {
			r.Use(mw.RequireAdmin(authSvc))
			r.Post("/products", api.UpsertProduct)
			r.Put("/products/{id}", api.UpsertProduct)
			r.Delete("/products/{id}", api.DeleteProduct)
			r.Post("/upload", api.Upload)
			r.Patch("/orders/{id}/status", api.UpdateOrderStatus)
			r.Get("/admin/orders", api.AdminListOrders)
			r.Get("/admin/orders/{id}", api.AdminGetOrder)
			r.Patch("/admin/orders/{id}/status", api.UpdateOrderStatus)
			r.Get("/admin/stats", api.AdminStats)
		})
	})

	fs := http.FileServer(http.Dir(uploadDir))
	r.Handle("/uploads/*", http.StripPrefix("/uploads/", fs))

	if cfg.TelegramBotToken != "" && cfg.PublicURL != "" {
		webhook := cfg.PublicURL + "/api/telegram/webhook"
		go func() {
			if err := tg.SetWebhook(webhook); err != nil {
				log.Printf("telegram setWebhook: %v", err)
				return
			}
			tg.SetCommands()
			if tg.Enabled() {
				_ = tg.SendToAdmin("🤖 <b>ATELIER bot ulandi</b>\nYangi buyurtmalar shu yerga keladi. Buyruqlar: /pending, /orders, /stats, /help")
			}
		}()
	}

	addr := ":" + cfg.Port
	fmt.Printf("ATELIER API listening on http://localhost%s\n", addr)
	fmt.Printf("Database: %s\n", label)
	if cfg.TelegramBotToken != "" {
		fmt.Printf("Telegram bot: @%s\n", cfg.TelegramBotName)
		if tg.Enabled() {
			fmt.Printf("Telegram admins → %v\n", tg.AdminIDs)
		} else {
			fmt.Printf("Telegram admins: none (set TELEGRAM_ADMIN_ID; send /whoami to the bot to find your id)\n")
		}
		if cfg.PublicURL != "" {
			fmt.Printf("Telegram webhook → %s/api/telegram/webhook\n", cfg.PublicURL)
		}
	} else {
		fmt.Printf("Telegram: disabled (set TELEGRAM_BOT_TOKEN)\n")
	}
	log.Fatal(http.ListenAndServe(addr, r))
}
