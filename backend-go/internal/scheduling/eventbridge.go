package scheduling

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/aws/aws-sdk-go-v2/aws"
	awsscheduler "github.com/aws/aws-sdk-go-v2/service/scheduler"
	"github.com/aws/aws-sdk-go-v2/service/scheduler/types"
)

type createScheduleAPI interface {
	CreateSchedule(context.Context, *awsscheduler.CreateScheduleInput, ...func(*awsscheduler.Options)) (*awsscheduler.CreateScheduleOutput, error)
	GetSchedule(context.Context, *awsscheduler.GetScheduleInput, ...func(*awsscheduler.Options)) (*awsscheduler.GetScheduleOutput, error)
}

type EventBridge struct {
	api                      createScheduleAPI
	queueARN, roleARN, group string
}

func NewEventBridge(api createScheduleAPI, queueARN, roleARN, group string) *EventBridge {
	return &EventBridge{api: api, queueARN: queueARN, roleARN: roleARN, group: group}
}

// ScheduleCall creates the same one-time schedule on every retry. The deterministic
// name and client token make a successful AWS request safe to repeat if the worker
// crashes before recording the schedule name in PostgreSQL.
func (s *EventBridge) ScheduleCall(ctx context.Context, callID string, scheduledFor time.Time) (string, error) {
	id, err := uuidx.Parse(callID)
	if err != nil {
		return "", fmt.Errorf("invalid scheduled call ID: %w", err)
	}
	canonicalID := uuidx.String(id)
	name := "call-" + canonicalID
	body, err := json.Marshal(struct {
		CallID string `json:"call_id"`
	}{CallID: canonicalID})
	if err != nil {
		return "", fmt.Errorf("encode scheduled call message: %w", err)
	}
	input := &awsscheduler.CreateScheduleInput{
		ActionAfterCompletion:      types.ActionAfterCompletionDelete,
		ClientToken:                aws.String(name),
		FlexibleTimeWindow:         &types.FlexibleTimeWindow{Mode: types.FlexibleTimeWindowModeOff},
		GroupName:                  aws.String(s.group),
		Name:                       aws.String(name),
		ScheduleExpression:         aws.String("at(" + scheduledFor.UTC().Format("2006-01-02T15:04:05") + ")"),
		ScheduleExpressionTimezone: aws.String("UTC"),
		State:                      types.ScheduleStateEnabled,
		Target: &types.Target{
			Arn:     aws.String(s.queueARN),
			Input:   aws.String(string(body)),
			RoleArn: aws.String(s.roleARN),
		},
	}
	_, err = s.api.CreateSchedule(ctx, input)
	if err != nil {
		var conflict *types.ConflictException
		if !errors.As(err, &conflict) {
			return "", fmt.Errorf("create EventBridge schedule: %w", err)
		}
		existing, getErr := s.api.GetSchedule(ctx, &awsscheduler.GetScheduleInput{Name: aws.String(name), GroupName: aws.String(s.group)})
		if getErr != nil {
			return "", fmt.Errorf("verify existing EventBridge schedule: %w", getErr)
		}
		if !sameSchedule(input, existing) {
			return "", fmt.Errorf("EventBridge schedule %q already exists with different configuration", name)
		}
	}
	return name, nil
}

func sameSchedule(expected *awsscheduler.CreateScheduleInput, actual *awsscheduler.GetScheduleOutput) bool {
	return actual != nil && actual.FlexibleTimeWindow != nil && actual.Target != nil &&
		aws.ToString(actual.Name) == aws.ToString(expected.Name) &&
		aws.ToString(actual.GroupName) == aws.ToString(expected.GroupName) &&
		aws.ToString(actual.ScheduleExpression) == aws.ToString(expected.ScheduleExpression) &&
		aws.ToString(actual.ScheduleExpressionTimezone) == aws.ToString(expected.ScheduleExpressionTimezone) &&
		actual.ActionAfterCompletion == expected.ActionAfterCompletion &&
		actual.State == expected.State &&
		actual.FlexibleTimeWindow.Mode == expected.FlexibleTimeWindow.Mode &&
		aws.ToString(actual.Target.Arn) == aws.ToString(expected.Target.Arn) &&
		aws.ToString(actual.Target.RoleArn) == aws.ToString(expected.Target.RoleArn) &&
		aws.ToString(actual.Target.Input) == aws.ToString(expected.Target.Input)
}
