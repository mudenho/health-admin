package config

import (
	"os"
	"strconv"
)

type Config struct {
	Port            string
	MySQLDSN        string
	S3Endpoint      string
	S3AccessKey     string
	S3SecretKey     string
	S3Bucket        string
	S3UseSSL        bool
	IntelligenceURL string
	MaxUploadBytes  int64
	RequireAuth     bool
}

func Load() Config {
	maxMB := int64(20)
	if raw := os.Getenv("MAX_UPLOAD_MB"); raw != "" {
		if v, err := strconv.ParseInt(raw, 10, 64); err == nil && v > 0 {
			maxMB = v
		}
	}
	useSSL, _ := strconv.ParseBool(os.Getenv("S3_USE_SSL"))
	requireAuth, _ := strconv.ParseBool(os.Getenv("REQUIRE_AUTH"))
	return Config{
		Port:            env("PORT", "8080"),
		MySQLDSN:        env("MYSQL_DSN", "healthadmin:healthadmin_dev@tcp(localhost:3306)/health_admin?parseTime=true&multiStatements=true"),
		S3Endpoint:      env("S3_ENDPOINT", "localhost:9000"),
		S3AccessKey:     env("S3_ACCESS_KEY", "minioadmin"),
		S3SecretKey:     env("S3_SECRET_KEY", "minioadmin123"),
		S3Bucket:        env("S3_BUCKET", "health-admin-documents"),
		S3UseSSL:        useSSL,
		IntelligenceURL: env("INTELLIGENCE_URL", "http://localhost:7000"),
		MaxUploadBytes:  maxMB * 1024 * 1024,
		RequireAuth:     requireAuth,
	}
}
func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
