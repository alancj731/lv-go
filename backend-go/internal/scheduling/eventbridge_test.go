package scheduling

import (
	"context"
	"testing"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awsscheduler "github.com/aws/aws-sdk-go-v2/service/scheduler"
	"github.com/aws/aws-sdk-go-v2/service/scheduler/types"
)

type fakeScheduler struct {
	input     *awsscheduler.CreateScheduleInput
	err       error
	getInput  *awsscheduler.GetScheduleInput
	getOutput *awsscheduler.GetScheduleOutput
	getErr    error
}

func (s *fakeScheduler) CreateSchedule(_ context.Context, input *awsscheduler.CreateScheduleInput, _ ...func(*awsscheduler.Options)) (*awsscheduler.CreateScheduleOutput, error) {
	s.input = input
	return &awsscheduler.CreateScheduleOutput{ScheduleArn: aws.String("arn:aws:scheduler:ca-central-1:123:schedule/default/call")}, s.err
}

func (s *fakeScheduler) GetSchedule(_ context.Context, input *awsscheduler.GetScheduleInput, _ ...func(*awsscheduler.Options)) (*awsscheduler.GetScheduleOutput, error) {
	s.getInput = input
	return s.getOutput, s.getErr
}

func TestEventBridgeSchedulesCanonicalCallMessage(t *testing.T) {
	api := &fakeScheduler{}
	scheduler := NewEventBridge(api, "arn:aws:sqs:ca-central-1:123:outbound", "arn:aws:iam::123:role/scheduler", "calls")
	at := time.Date(2026, 8, 23, 8, 55, 47, 0, time.FixedZone("CDT", -5*60*60))

	name, err := scheduler.ScheduleCall(context.Background(), "123E4567-E89B-42D3-A456-426614174000", at)
	if err != nil {
		t.Fatal(err)
	}
	if name != "call-123e4567-e89b-42d3-a456-426614174000" {
		t.Fatalf("unexpected schedule name %q", name)
	}
	input := api.input
	if input == nil || aws.ToString(input.Name) != name || aws.ToString(input.ClientToken) != name || aws.ToString(input.GroupName) != "calls" {
		t.Fatalf("unexpected identity fields: %+v", input)
	}
	if aws.ToString(input.ScheduleExpression) != "at(2026-08-23T13:55:47)" || aws.ToString(input.ScheduleExpressionTimezone) != "UTC" {
		t.Fatalf("unexpected schedule expression %q timezone %q", aws.ToString(input.ScheduleExpression), aws.ToString(input.ScheduleExpressionTimezone))
	}
	if input.ActionAfterCompletion != types.ActionAfterCompletionDelete || input.State != types.ScheduleStateEnabled || input.FlexibleTimeWindow.Mode != types.FlexibleTimeWindowModeOff {
		t.Fatalf("unexpected schedule behavior: %+v", input)
	}
	if aws.ToString(input.Target.Arn) != "arn:aws:sqs:ca-central-1:123:outbound" || aws.ToString(input.Target.RoleArn) != "arn:aws:iam::123:role/scheduler" || aws.ToString(input.Target.Input) != `{"call_id":"123e4567-e89b-42d3-a456-426614174000"}` {
		t.Fatalf("unexpected target: %+v", input.Target)
	}
}

func TestEventBridgeAcceptsMatchingScheduleAfterConflict(t *testing.T) {
	api := &fakeScheduler{err: &types.ConflictException{}}
	scheduler := NewEventBridge(api, "arn:aws:sqs:ca-central-1:123:outbound", "arn:aws:iam::123:role/scheduler", "calls")
	at := time.Date(2026, 8, 23, 13, 55, 0, 0, time.UTC)
	name := "call-123e4567-e89b-42d3-a456-426614174000"
	api.getOutput = &awsscheduler.GetScheduleOutput{
		ActionAfterCompletion:      types.ActionAfterCompletionDelete,
		FlexibleTimeWindow:         &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
		GroupName:                  aws.String("calls"),
		Name:                       aws.String(name),
		ScheduleExpression:         aws.String("at(2026-08-23T13:55:00)"),
		ScheduleExpressionTimezone: aws.String("UTC"),
		State:                      types.ScheduleStateEnabled,
		Target: &types.Target{
			Arn: aws.String("arn:aws:sqs:ca-central-1:123:outbound"), Input: aws.String(`{"call_id":"123e4567-e89b-42d3-a456-426614174000"}`),
			RoleArn: aws.String("arn:aws:iam::123:role/scheduler"),
		},
	}

	got, err := scheduler.ScheduleCall(context.Background(), "123e4567-e89b-42d3-a456-426614174000", at)
	if err != nil || got != name {
		t.Fatalf("name=%q err=%v", got, err)
	}
	if api.getInput == nil || aws.ToString(api.getInput.Name) != name || aws.ToString(api.getInput.GroupName) != "calls" {
		t.Fatalf("unexpected get input: %+v", api.getInput)
	}
}
