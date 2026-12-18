package config

import (
	"fmt"
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

type Config struct {
	Port                    string
	DBUrl                   string
	POSTGRES_DB             string
	POSTGRES_USER           string
	POSTGRES_PASSWORD       string
	POSTGRES_HOST           string
	POSTGRES_PORT           string
	JWT_SECRET              string
	FRONTEND_URL            string
	StorageDriver           string
	AWSRegion               string
	S3Bucket                string
	MediaPublicBaseURL      string
	EmailProvider           string
	EmailFrom               string
	AppPublicURL            string
	PasswordResetTTLMinutes int
}

func Load() Config {
	_ = godotenv.Load()

	frontendURL := getEnv("FRONTEND_URL", "http://localhost:4200")
	return Config{
		Port:                    getEnv("PORT", "8080"),
		DBUrl:                   getEnv("DATABASE_URL", ""),
		POSTGRES_DB:             getEnv("POSTGRES_DB", ""),
		POSTGRES_USER:           getEnv("POSTGRES_USER", ""),
		POSTGRES_PASSWORD:       getEnv("POSTGRES_PASSWORD", ""),
		POSTGRES_HOST:           getEnv("POSTGRES_HOST", "localhost"),
		POSTGRES_PORT:           getEnv("POSTGRES_PORT", "5432"),
		JWT_SECRET:              getEnv("JWT_SECRET", ""),
		FRONTEND_URL:            frontendURL,
		StorageDriver:           getEnv("STORAGE_DRIVER", "local"),
		AWSRegion:               getEnv("AWS_REGION", "us-west-2"),
		S3Bucket:                getEnv("S3_BUCKET", ""),
		MediaPublicBaseURL:      getEnv("MEDIA_PUBLIC_BASE_URL", ""),
		EmailProvider:           getEnv("EMAIL_PROVIDER", "mock"),
		EmailFrom:               getEnv("EMAIL_FROM", "no-reply@trycatch.tv"),
		AppPublicURL:            getEnv("APP_PUBLIC_URL", frontendURL),
		PasswordResetTTLMinutes: getEnvInt("PASSWORD_RESET_TTL_MINUTES", 30),
	}
}

func getEnvInt(key string, fallback int) int {
	val, exists := os.LookupEnv(key)
	if !exists {
		return fallback
	}
	parsed, err := strconv.Atoi(val)
	if err != nil || parsed <= 0 {
		return fallback
	}
	return parsed
}

func getEnv(key, fallback string) string {
	if value, exists := os.LookupEnv(key); exists {
		return value
	}
	return fallback
}

func InitGormDB(cfg Config) *gorm.DB {
	dbUrl := cfg.DBUrl
	if dbUrl == "" {
		dbUrl = fmt.Sprintf(
			"postgres://%s:%s@%s:%s/%s?sslmode=disable",
			cfg.POSTGRES_USER,
			cfg.POSTGRES_PASSWORD,
			cfg.POSTGRES_HOST,
			cfg.POSTGRES_PORT,
			cfg.POSTGRES_DB,
		)
	}

	db, err := gorm.Open(postgres.Open(dbUrl), &gorm.Config{})
	if err != nil {
		log.Fatal("Cannot connect to DB:", err)
	}
	return db
}
