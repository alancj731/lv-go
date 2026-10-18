package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/alancj731/lv-go/backend-go/internal/config"
	"github.com/alancj731/lv-go/backend-go/internal/database"
	dbgen "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/dispatcher"
	"github.com/alancj731/lv-go/backend-go/internal/queue"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	lksdk "github.com/livekit/server-sdk-go/v2"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := config.Load()
	if err != nil {
		log.Error("invalid configuration", "error", err)
		os.Exit(1)
	}
	if err = cfg.ValidateDispatcher(); err != nil {
		log.Error("invalid dispatcher configuration", "error", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		log.Error("database unavailable", "error", err)
		os.Exit(1)
	}
	defer pool.Close()
	aws, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(cfg.AWSRegion))
	if err != nil {
		log.Error("AWS configuration unavailable", "error", err)
		os.Exit(1)
	}
	livekitAPI, err := lksdk.NewLiveKitAPI(lksdk.WithURL(cfg.LiveKitURL), lksdk.WithAPIKey(cfg.LiveKitAPIKey, cfg.LiveKitAPISecret))
	if err != nil {
		log.Error("LiveKit configuration unavailable", "error", err)
		os.Exit(1)
	}

	consumer := queue.NewConsumer(sqs.NewFromConfig(aws), cfg.OutboundCallsQueueURL, cfg.CallDispatcherWaitSeconds)
	store := dispatcher.NewPostgresStore(dbgen.New(pool))
	processor := dispatcher.NewProcessor(store, dispatcher.NewLiveKitDialer(livekitAPI), cfg.LiveKitAgentName, cfg.CallDispatchReclaimSeconds)
	log.Info("call dispatcher started")
	if err = dispatcher.NewWorker(consumer, processor, log).Run(ctx); err != nil {
		log.Error("call dispatcher stopped", "error", err)
		os.Exit(1)
	}
}
