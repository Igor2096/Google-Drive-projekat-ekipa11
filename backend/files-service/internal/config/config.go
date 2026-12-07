// Package config cita konfiguraciju iz environment promenljivih (zahtev 2.4).
// Nista od ovoga nije zakucano u kod - samo podrazumevane vrednosti za lokalni rad.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port            string        // port na kom servis slusa
	MongoURI        string        // npr. mongodb://mongodb:27017
	MongoDB         string        // ime baze za files servis
	AllowedOrigins  []string      // CORS (Angular dev server dok nema gateway-a)
	DBTimeout       time.Duration // timeout za pojedinacnu operaciju nad bazom
	StoragePath     string        // gde se cuva sadrzaj datoteka
	MaxUploadSize   int64         // najveca dozvoljena velicina jednog zahteva za otpremanje
	UsersServiceURL string        // adresa Users servisa (provera kvote, T-23)
	UsersTimeout    time.Duration // koliko se ceka odgovor Users servisa
	UsersTLSCAFile  string        // CA/sertifikat Users servisa za internu HTTPS vezu
	AllowedTypes    []string      // bela lista MIME tipova; prazno = podrazumevana lista u kodu

	// Skladiste sadrzaja (2.7): "minio" (podrazumevano) ili "local" (disk).
	StorageBackend string
	MinIOEndpoint  string
	MinIOAccessKey string
	MinIOSecretKey string
	MinIOBucket    string
	MinIOUseSSL    bool

	// HTTPS za sam Files servis (2.19 - HTTPS izmedju servisa).
	TLSEnabled  bool
	TLSCertFile string
	TLSKeyFile  string

	// Otpornost poziva ka Users servisu (2.6.1 - 2.6.4).
	UsersRequestTimeout   time.Duration // 2.6.2 - timeout jednog poziva
	UsersBreakerFailures  uint32        // 2.6.4 - posle koliko uzastopnih gresaka se breaker otvara
	UsersBreakerOpenFor   time.Duration // 2.6.4 - koliko dugo je otvoren pre probnog poziva
	UsersQuotaFallbackTTL time.Duration // 2.6.3 - koliko stara poslednja poznata kvota sme da se koristi
}

func Load() Config {
	return Config{
		Port:           getEnv("FILES_SERVICE_PORT", "8082"),
		MongoURI:       getEnv("MONGO_URI", "mongodb://localhost:27017"),
		MongoDB:        getEnv("FILES_DB_NAME", "files_db"),
		AllowedOrigins: strings.Split(getEnv("CORS_ALLOWED_ORIGINS", "http://localhost:4200"), ","),
		DBTimeout:      getDuration("DB_TIMEOUT", 5*time.Second),
		StoragePath:    getEnv("STORAGE_PATH", "./data/files"),
		MaxUploadSize:  getBytes("MAX_UPLOAD_SIZE", 50<<20), // 50 MB
		// Servis-ka-servisu se ide direktno, ne kroz gateway: gateway trazi
		// JWT korisnika, a Files servis nema korisnikov token.
		UsersServiceURL: getEnv("USERS_SERVICE_URL", "http://localhost:8081"),
		UsersTimeout:    getDuration("USERS_TIMEOUT", 3*time.Second),
		UsersTLSCAFile:  getEnv("USERS_TLS_CA_FILE", ""),
		AllowedTypes:    splitNonEmpty(getEnv("ALLOWED_FILE_TYPES", "")),

		StorageBackend: getEnv("STORAGE_BACKEND", "minio"),
		MinIOEndpoint:  getEnv("MINIO_ENDPOINT", "localhost:9000"),
		MinIOAccessKey: getEnv("MINIO_ACCESS_KEY", ""),
		MinIOSecretKey: getEnv("MINIO_SECRET_KEY", ""),
		MinIOBucket:    getEnv("MINIO_BUCKET", "files"),
		MinIOUseSSL:    getEnv("MINIO_USE_SSL", "false") == "true",

		TLSEnabled:  getEnv("TLS_ENABLED", "false") == "true",
		TLSCertFile: getEnv("TLS_CERT_FILE", "certs/files.crt"),
		TLSKeyFile:  getEnv("TLS_KEY_FILE", "certs/files.key"),

		UsersRequestTimeout:   getDuration("USERS_REQUEST_TIMEOUT", 2*time.Second),
		UsersBreakerFailures:  uint32(getBytes("USERS_BREAKER_FAILURES", 3)),
		UsersBreakerOpenFor:   getDuration("USERS_BREAKER_OPEN_FOR", 15*time.Second),
		UsersQuotaFallbackTTL: getDuration("USERS_QUOTA_FALLBACK_TTL", 5*time.Minute),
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
