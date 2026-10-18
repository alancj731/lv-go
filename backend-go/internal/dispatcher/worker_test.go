package dispatcher

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"

	"github.com/alancj731/lv-go/backend-go/internal/queue"
)

type fakeMessageQueue struct {
	deleted []string
}

func (q *fakeMessageQueue) Receive(context.Context) ([]queue.Message, error) { return nil, nil }
func (q *fakeMessageQueue) Delete(_ context.Context, receipt string) error {
	q.deleted = append(q.deleted, receipt)
	return nil
}

type fakeMessageProcessor struct {
	remove bool
	err    error
}

func (p *fakeMessageProcessor) Process(context.Context, string) (bool, error) {
	return p.remove, p.err
}

func TestWorkerLogsReceivedAndCompletedMessage(t *testing.T) {
	messageQueue := &fakeMessageQueue{}
	var logs bytes.Buffer
	worker := NewWorker(messageQueue, &fakeMessageProcessor{remove: true}, slog.New(slog.NewTextHandler(&logs, nil)))

	worker.handle(context.Background(), queue.Message{
		Body: `{"call_id":"123E4567-E89B-42D3-A456-426614174000"}`, ReceiptHandle: "receipt", ReceiveCount: 1,
	})

	if len(messageQueue.deleted) != 1 || messageQueue.deleted[0] != "receipt" {
		t.Fatalf("unexpected deletes: %v", messageQueue.deleted)
	}
	for _, expected := range []string{"call dispatch message received", "call dispatch message completed", "call_id=123e4567-e89b-42d3-a456-426614174000", "receive_count=1"} {
		if !strings.Contains(logs.String(), expected) {
			t.Fatalf("missing %q in logs:\n%s", expected, logs.String())
		}
	}
}

func TestWorkerLogsMessageRetainedAfterFailure(t *testing.T) {
	messageQueue := &fakeMessageQueue{}
	var logs bytes.Buffer
	worker := NewWorker(messageQueue, &fakeMessageProcessor{err: errors.New("LiveKit unavailable")}, slog.New(slog.NewTextHandler(&logs, nil)))

	worker.handle(context.Background(), queue.Message{
		Body: `{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`, ReceiptHandle: "receipt", ReceiveCount: 3,
	})

	if len(messageQueue.deleted) != 0 {
		t.Fatalf("message was deleted: %v", messageQueue.deleted)
	}
	for _, expected := range []string{"call dispatch failed; message retained for retry", "LiveKit unavailable", "receive_count=3"} {
		if !strings.Contains(logs.String(), expected) {
			t.Fatalf("missing %q in logs:\n%s", expected, logs.String())
		}
	}
}
