package main

import (
	"backend-toko-buku/config"
	"backend-toko-buku/database"
	"log"
	"os"

	"backend-toko-buku/internal/cache"
	"backend-toko-buku/internal/controllers"
	"backend-toko-buku/internal/models"
	"backend-toko-buku/internal/repository"
	"backend-toko-buku/internal/routes"
	"backend-toko-buku/internal/services/auth"
	"backend-toko-buku/internal/services/email"
	"backend-toko-buku/internal/services/hash"
	"backend-toko-buku/internal/services/otp"
)

func main() {
	config.LoadEnv()

	db := database.InitDB()
	rdb, err := config.InitRedis()
	if err != nil {
		log.Fatal("failed to init redis:", err)
	}

	cache := cache.NewRedisCache(rdb)
	emailService := email.NewEmailService(
		os.Getenv("SMTP_HOST"),
		587,
		os.Getenv("SMTP_EMAIL"),
		os.Getenv("SMTP_PASSWORD"),
	)
	db.AutoMigrate(&models.User{})
	hasher := &hash.BcryptHasher{}
	userRepo := repository.NewUserRepository(db)

	OtpService := otp.NewOTPService(cache, emailService)
	registerService := auth.NewRegisterService(userRepo, hasher, cache, OtpService)

	registerController := controllers.NewRegisterController(registerService)

	r := routes.SetupRouter(registerController)

	r.Run(":" + config.GetEnv("APP_PORT", "3000"))
}
