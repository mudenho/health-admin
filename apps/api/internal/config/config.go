package config

import (
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Port               string
	MySQLDSN           string
	S3Endpoint         string
	S3AccessKey        string
	S3SecretKey        string
	S3Bucket           string
	S3UseSSL           bool
	IntelligenceURL    string
	MaxUploadBytes     int64
	RequireAuth        bool
	CORSAllowedOrigins []string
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

	origins := []string{"http://localhost:7000", "http://127.0.0.1:7000"}
	if raw := strings.TrimSpace(os.Getenv("CORS_ALLOWED_ORIGINS")); raw != "" {
		origins = origins[:0]
		for _, origin := range strings.Split(raw, ",") {
			if trimmed := strings.TrimSpace(origin); trimmed != "" {
				origins = append(origins, trimmed)
			}
		}
	}

	return Config{
		Port:               env("PORT", "7001"),
		MySQLDSN:           env("MYSQL_DSN", "healthadmin:Healthadmin_dev1@tcp(localhost:3306)/health_admin?parseTime=true&multiStatements=true"),
		S3Endpoint:         env("S3_ENDPOINT", "localhost:7003"),
		S3AccessKey:        env("S3_ACCESS_KEY", "healthadmin"),
		S3SecretKey:        env("S3_SECRET_KEY", "healthadmin-local-secret"),
		S3Bucket:           env("S3_BUCKET", "health-admin-documents"),
		S3UseSSL:           useSSL,
		IntelligenceURL:    env("INTELLIGENCE_URL", "http://localhost:7002"),
		MaxUploadBytes:     maxMB * 1024 * 1024,
		RequireAuth:        requireAuth,
		CORSAllowedOrigins: origins,
	}
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
