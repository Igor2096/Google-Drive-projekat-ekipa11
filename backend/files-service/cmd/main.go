package main

import (
	"context"
	"crypto/tls"
	"errors"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"files-service/internal/config"
	"files-service/internal/db"
	"files-service/internal/handler"
	"files-service/internal/middleware"
	"files-service/internal/repository"
	"files-service/internal/service"
	"files-service/internal/storage"
	"files-service/internal/users"
)

func main() {
	cfg := config.Load()

	client, err := db.Connect(cfg.MongoURI)
	if err != nil {
		log.Fatalf("ne mogu da se povezem na MongoDB: %v", err)
	}
	defer func() { _ = client.Disconnect(context.Background()) }()
	log.Printf("povezan na MongoDB, baza %q", cfg.MongoDB)

	database := client.Database(cfg.MongoDB)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	if err := db.EnsureIndexes(ctx, database); err != nil {
		log.Fatalf("kreiranje indeksa: %v", err)
	}
	cancel()

	fileStore := openStorage(cfg)

	folderRepo := repository.NewFolderRepository(database, cfg.DBTimeout)
	fileRepo := repository.NewFileRepository(database, cfg.DBTimeout)
	// Klijent ka Users servisu sa mehanizmima otpornosti (2.6.1 - 2.6.4).
	usersClient, err := users.New(users.Options{
		BaseURL:          cfg.UsersServiceURL,
		CAFile:           cfg.UsersTLSCAFile,
		ClientTimeout:    cfg.UsersTimeout,
		RequestTimeout:   cfg.UsersRequestTimeout,
		BreakerFailures:  cfg.UsersBreakerFailures,
		BreakerOpenFor:   cfg.UsersBreakerOpenFor,
		QuotaFallbackTTL: cfg.UsersQuotaFallbackTTL,
	})
	if err != nil {
		log.Fatalf("klijent za Users servis: %v", err)
	}
	log.Printf("kvota se proverava kod Users servisa na %s (timeout poziva %s, breaker posle %d gresaka)",
		cfg.UsersServiceURL, cfg.UsersRequestTimeout, cfg.UsersBreakerFailures)
	// Promene zauzeca koje nisu stigle do Users servisa salju se kad on proradi.
	flushCtx, stopFlush := context.WithCancel(context.Background())
	defer stopFlush()
	usersClient.StartPendingFlusher(flushCtx, 10*time.Second)

	folderSvc := service.NewFolderService(folderRepo, fileRepo)
	fileSvc := service.NewFileService(folderRepo, fileRepo, fileStore, usersClient, cfg.AllowedTypes)

	// Rute koje zahtevaju korisnika
	api := http.NewServeMux()
	handler.NewFolderHandler(folderSvc).Register(api)
	handler.NewFileHandler(fileSvc, cfg.MaxUploadSize).Register(api)

	root := http.NewServeMux()
	root.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})
	root.Handle("/", middleware.Auth(api))

	srv := &http.Server{
		Addr:    ":" + cfg.Port,
		Handler: middleware.Logging(root), ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:  30 * time.Second,
		WriteTimeout: 30 * time.Second,
		IdleTimeout:  60 * time.Second,
	}

	go func() {
		var err error
		if cfg.TLSEnabled {
			// T-51: Files servis slusa preko HTTPS-a; gateway ga zove sa https://.
			if err := ensureTLSCertificate(cfg.TLSCertFile, cfg.TLSKeyFile); err != nil {
				log.Fatalf("TLS sertifikat: %v", err)
			}
			srv.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
			log.Printf("files-service slusa na portu %s (HTTPS)", cfg.Port)
			err = srv.ListenAndServeTLS(cfg.TLSCertFile, cfg.TLSKeyFile)
		} else {
			log.Printf("files-service slusa na portu %s (HTTP)", cfg.Port)
			err = srv.ListenAndServe()
		}
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("server: %v", err)
		}
	}()

	// Graceful shutdown (Ctrl+C / docker stop)
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	<-stop
	log.Println("gasim servis...")
	shutdownCtx, shutdownCancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer shutdownCancel()
	_ = srv.Shutdown(shutdownCtx)
}

// openStorage bira gde se cuva sadrzaj datoteka (zahtev 2.7).
// "minio" - object store (podrazumevano u Docker-u); "local" - disk, za rad bez Docker-a.
func openStorage(cfg config.Config) storage.Storage {
	if cfg.StorageBackend == "local" {
		local, err := storage.NewLocal(cfg.StoragePath)
		if err != nil {
			log.Fatalf("skladiste za datoteke: %v", err)
		}
		log.Printf("sadrzaj datoteka se cuva na disku, u %q", cfg.StoragePath)
		return local
	}

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	store, err := storage.NewMinIO(ctx, storage.MinIOConfig{
		Endpoint:  cfg.MinIOEndpoint,
		AccessKey: cfg.MinIOAccessKey,
		SecretKey: cfg.MinIOSecretKey,
		Bucket:    cfg.MinIOBucket,
		UseSSL:    cfg.MinIOUseSSL,
	})
	if err != nil {
		log.Fatalf("MinIO: %v", err)
	}
	log.Printf("sadrzaj datoteka se cuva u MinIO-u (%s, bucket %q)", cfg.MinIOEndpoint, cfg.MinIOBucket)

	// Datoteke otpremljene pre MinIO-a su na disku - prenose se jednom.
	moved, err := storage.MigrateLocalToMinIO(ctx, cfg.StoragePath, store)
	if err != nil {
		log.Printf("UPOZORENJE: prenos starog sadrzaja u MinIO nije zavrsen: %v", err)
	} else if moved > 0 {
		log.Printf("preneto %d starih datoteka sa diska u MinIO", moved)
	}
	return store
}
