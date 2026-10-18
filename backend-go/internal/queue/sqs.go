package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/sqs"
	"github.com/aws/aws-sdk-go-v2/service/sqs/types"
)

type sqsSender interface {
	SendMessage(context.Context, *sqs.SendMessageInput, ...func(*sqs.Options)) (*sqs.SendMessageOutput, error)
}

type sqsReceiver interface {
	ReceiveMessage(context.Context, *sqs.ReceiveMessageInput, ...func(*sqs.Options)) (*sqs.ReceiveMessageOutput, error)
	DeleteMessage(context.Context, *sqs.DeleteMessageInput, ...func(*sqs.Options)) (*sqs.DeleteMessageOutput, error)
}

type CallPublisher struct {
	client   sqsSender
	queueURL string
}

func NewCallPublisher(client sqsSender, queueURL string) *CallPublisher {
	return &CallPublisher{client: client, queueURL: queueURL}
}

func (p *CallPublisher) PublishCall(ctx context.Context, callID string) error {
	body, err := json.Marshal(struct {
		CallID string `json:"call_id"`
	}{CallID: callID})
	if err != nil {
		return fmt.Errorf("encode outbound call message: %w", err)
	}
	if _, err = p.client.SendMessage(ctx, &sqs.SendMessageInput{
		QueueUrl:    aws.String(p.queueURL),
		MessageBody: aws.String(string(body)),
	}); err != nil {
		return fmt.Errorf("send outbound call message: %w", err)
	}
	return nil
}

type Message struct {
	Body          string
	ReceiptHandle string
	ReceiveCount  int
}

type Consumer struct {
	client      sqsReceiver
	queueURL    string
	waitSeconds int32
}

func NewConsumer(client sqsReceiver, queueURL string, waitSeconds int32) *Consumer {
	return &Consumer{client: client, queueURL: queueURL, waitSeconds: waitSeconds}
}

func (c *Consumer) Receive(ctx context.Context) ([]Message, error) {
	out, err := c.client.ReceiveMessage(ctx, &sqs.ReceiveMessageInput{
		QueueUrl:            aws.String(c.queueURL),
		MaxNumberOfMessages: 1,
		WaitTimeSeconds:     c.waitSeconds,
		MessageSystemAttributeNames: []types.MessageSystemAttributeName{
			types.MessageSystemAttributeNameApproximateReceiveCount,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("receive outbound call message: %w", err)
	}
	messages := make([]Message, 0, len(out.Messages))
	for _, message := range out.Messages {
		count, _ := strconv.Atoi(message.Attributes[string(types.MessageSystemAttributeNameApproximateReceiveCount)])
		messages = append(messages, Message{
			Body: aws.ToString(message.Body), ReceiptHandle: aws.ToString(message.ReceiptHandle), ReceiveCount: count,
		})
	}
	return messages, nil
}

func (c *Consumer) Delete(ctx context.Context, receiptHandle string) error {
	_, err := c.client.DeleteMessage(ctx, &sqs.DeleteMessageInput{
		QueueUrl: aws.String(c.queueURL), ReceiptHandle: aws.String(receiptHandle),
	})
	if err != nil {
		return fmt.Errorf("delete outbound call message: %w", err)
	}
	return nil
}
