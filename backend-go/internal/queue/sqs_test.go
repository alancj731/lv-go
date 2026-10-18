package queue

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
)

type fakeSender struct {
	input *sqs.SendMessageInput
}

func (s *fakeSender) SendMessage(_ context.Context, input *sqs.SendMessageInput, _ ...func(*sqs.Options)) (*sqs.SendMessageOutput, error) {
	s.input = input
	return &sqs.SendMessageOutput{}, nil
}

func TestCallPublisherSendsSmallAuthoritativeMessage(t *testing.T) {
	sender := &fakeSender{}
	publisher := NewCallPublisher(sender, "https://sqs.example/outbound")
	if err := publisher.PublishCall(context.Background(), testCallID); err != nil {
		t.Fatal(err)
	}
	if got := aws.ToString(sender.input.QueueUrl); got != "https://sqs.example/outbound" {
		t.Fatalf("unexpected queue URL %q", got)
	}
	if got := aws.ToString(sender.input.MessageBody); got != `{"call_id":"`+testCallID+`"}` {
		t.Fatalf("unexpected message body %q", got)
	}
}

const testCallID = "123e4567-e89b-42d3-a456-426614174000"
