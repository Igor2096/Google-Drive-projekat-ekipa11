// Package config cita konfiguraciju iz environment promenljivih.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port            string
	MongoURI        string
	MongoDB         string
	AllowedOrigins  []string
	DBTimeout       time.Duration
	StoragePath     string
	MaxUploadSize   int64
	UsersServiceURL string
	UsersTimeout    time.Duration
	AllowedTypes    []string

	// TLS konfiguracija
	TLSEnabled  bool
	TLSCertFile string
	TLSKeyFile  string
	TLSCAFile   string
}

func Load() Config {
	return Config{
		Port:           getEnv("FILES_SERVICE_PORT", "8082"),
		MongoURI:       getEnv("MONGO_URI", "mongodb://localhost:27017"),
		MongoDB:        getEnv("FILES_DB_NAME", "files_db"),
		AllowedOrigins: strings.Split(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:4200"), ","),
		DBTimeout:      getDuration("DB_TIMEOUT", 5*time.Second),
		StoragePath:    getEnv("STORAGE_PATH", "./data/files"),
		MaxUploadSize:  getBytes("MAX_UPLOAD_SIZE", 50<<20),

		UsersServiceURL: getEnv("USERS_SERVICE_URL", "http://localhost:8081"),
		UsersTimeout:    getDuration("USERS_TIMEOUT", 3*time.Second),
		AllowedTypes:    splitNonEmpty(getEnv("ALLOWED_FILE_TYPES", "")),

		// TLS vrednosti
		TLSEnabled:  getEnv("TLS_ENABLED", "false") == "true",
		TLSCertFile: getEnv("TLS_CERT_FILE", "/certs/files.crt"),
		TLSKeyFile:  getEnv("TLS_KEY_FILE", "/certs/files.key"),
		TLSCAFile:   getEnv("TLS_CA_FILE", "/certs/ca.crt"),
	}
}

func getEnv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}

func getBytes(key string, fallback int64) int64 {
	if v, ok := os.LookupEnv(key); ok {
		if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 0 {
			return n
		}
	}
	return fallback
}

func getDuration(key string, fallback time.Duration) time.Duration {
	if v, ok := os.LookupEnv(key); ok {
		if d, err := time.ParseDuration(v); err == nil {
			return d
		}
	}
	return fallback
}

func splitNonEmpty(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
