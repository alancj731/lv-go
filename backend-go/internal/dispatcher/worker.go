package dispatcher

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/queue"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
)

type MessageQueue interface {
	Receive(context.Context) ([]queue.Message, error)
	Delete(context.Context, string) error
}

type MessageProcessor interface {
	Process(context.Context, string) (bool, error)
}

type Worker struct {
	queue     MessageQueue
	processor MessageProcessor
	log       *slog.Logger
}

func NewWorker(queue MessageQueue, processor MessageProcessor, log *slog.Logger) *Worker {
	return &Worker{queue: queue, processor: processor, log: log}
}

func (w *Worker) Run(ctx context.Context) error {
	for {
		messages, err := w.queue.Receive(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			w.log.Error("SQS receive failed", "error", err)
			if !wait(ctx, 2*time.Second) {
				return nil
			}
			continue
		}
		for _, message := range messages {
			w.handle(ctx, message)
		}
		if ctx.Err() != nil {
			return nil
		}
	}
}

func (w *Worker) handle(ctx context.Context, message queue.Message) {
	args := []any{"receive_count", message.ReceiveCount}
	if callID := dispatchCallID(message.Body); callID != "" {
		args = append(args, "call_id", callID)
	}
	w.log.Info("call dispatch message received", args...)
	remove, processErr := w.processor.Process(ctx, message.Body)
	if processErr != nil {
		w.log.Error("call dispatch failed; message retained for retry", append(args, "error", processErr)...)
	}
	if !remove {
		if processErr == nil {
			w.log.Info("call dispatch message retained for retry", args...)
		}
		return
	}
	if err := w.queue.Delete(ctx, message.ReceiptHandle); err != nil {
		w.log.Error("call dispatch completed but SQS delete failed", append(args, "error", err)...)
		return
	}
	w.log.Info("call dispatch message completed", args...)
}

func dispatchCallID(body string) string {
	var message struct {
		CallID string `json:"call_id"`
	}
	if err := json.Unmarshal([]byte(body), &message); err != nil {
		return ""
	}
	id, err := uuidx.Parse(message.CallID)
	if err != nil {
		return ""
	}
	return uuidx.String(id)
}

func wait(ctx context.Context, delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
