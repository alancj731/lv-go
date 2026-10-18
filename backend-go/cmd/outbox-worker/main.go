package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/alancj731/lv-go/backend-go/internal/config"
	"github.com/alancj731/lv-go/backend-go/internal/database"
	"github.com/alancj731/lv-go/backend-go/internal/outbox"
	"github.com/alancj731/lv-go/backend-go/internal/queue"
	"github.com/alancj731/lv-go/backend-go/internal/scheduling"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	awsscheduler "github.com/aws/aws-sdk-go-v2/service/scheduler"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

func main() {
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, e := config.Load()
	if e != nil {
		log.Error("invalid configuration", "error", e)
		os.Exit(1)
	}
	if e = cfg.ValidateOutbox(); e != nil {
		log.Error("invalid outbox configuration", "error", e)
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
	aws, e := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(cfg.AWSRegion))
	if e != nil {
		log.Error("AWS configuration unavailable", "error", e)
		os.Exit(1)
	}
	calls := queue.NewCallPublisher(sqs.NewFromConfig(aws), cfg.OutboundCallsQueueURL)
	schedules := scheduling.NewEventBridge(awsscheduler.NewFromConfig(aws), cfg.OutboundCallsQueueARN, cfg.EventBridgeSchedulerRoleARN, cfg.EventBridgeScheduleGroup)
	log.Info("outbox worker started")
	if e = outbox.New(pool, calls, schedules, cfg.DefaultCallingTemplateVoiceID, cfg.OutboxPollInterval, cfg.OutboxBatchSize, cfg.OutboxLeaseSeconds, log).Run(ctx); e != nil {
		log.Error("worker stopped", "error", e)
		os.Exit(1)
	}
}
