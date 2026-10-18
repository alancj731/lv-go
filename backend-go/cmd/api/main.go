package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/auth"
	"github.com/alancj731/lv-go/backend-go/internal/config"
	"github.com/alancj731/lv-go/backend-go/internal/database"
	"github.com/alancj731/lv-go/backend-go/internal/dispatcher"
	"github.com/alancj731/lv-go/backend-go/internal/httpapi"
	"github.com/alancj731/lv-go/backend-go/internal/recording"
	"github.com/alancj731/lv-go/backend-go/internal/storage"
	"github.com/alancj731/lv-go/backend-go/internal/supabaseadmin"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, e := config.Load()
	if e != nil {
		log.Error("invalid configuration", "error", e)
		os.Exit(1)
	}
	if e = cfg.ValidateAPI(); e != nil {
		log.Error("invalid API configuration", "error", e)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	pool, e := database.Open(ctx, cfg.DatabaseURL)
	if e != nil {
		log.Error("database unavailable", "error", e)
		os.Exit(1)
	}
	defer pool.Close()
	// Recording is optional: without LiveKit or the bucket's S3 credentials, recording.New
	// returns nil and calls simply are not recorded.
	var egress *recording.Egress
	var dialer *dispatcher.LiveKitDialer
	livekitAPI, e := lksdk.NewLiveKitAPI(lksdk.WithURL(cfg.LiveKitURL), lksdk.WithAPIKey(cfg.LiveKitAPIKey, cfg.LiveKitAPISecret))
	if e != nil {
		// The agent cannot dial without this, so every call would stall in "starting".
		log.Error("LiveKit configuration unavailable", "error", e)
		os.Exit(1)
	}
	dialer = dispatcher.NewLiveKitDialer(livekitAPI)
	egress = recording.New(livekitAPI.Egress(), cfg.RecordingsBucket, cfg.RecordingsS3Endpoint,
		cfg.RecordingsS3Region, cfg.RecordingsS3AccessKeyID, cfg.RecordingsS3SecretAccessKey)
	if !egress.Configured() {
		log.Warn("call recording disabled: set RECORDINGS_S3_* to record calls")
	}
	srv := &http.Server{Addr: cfg.APIAddr, Handler: httpapi.New(
		pool, auth.New(cfg.SupabaseURL, cfg.SupabaseAnonKey),
		storage.New(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey, cfg.RecordingsBucket),
		supabaseadmin.New(cfg.SupabaseURL, cfg.SupabaseServiceRoleKey), egress,
		dialer, cfg.LiveKitSIPOutboundTrunkID, cfg.InternalAPIToken,
		cfg.LiveKitAPIKey, cfg.LiveKitAPISecret, cfg.OpenRouterAPIKey,
		cfg.TwilioAccountSID, cfg.TwilioAuthToken, cfg.StripeSecretKey,
		cfg.StripeWebhookSecret, cfg.WebAppURL,
		cfg.CallRateCentsPerMinute, cfg.CORSOrigins, log,
	), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second}
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()
	log.Info("api listening", "address", cfg.APIAddr)
	if e = srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Error("api stopped", "error", e)
		os.Exit(1)
	}
}
