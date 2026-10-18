// Package recording starts LiveKit room recordings and turns egress results into
// storage object keys. Recordings are written straight into the private Supabase
// Storage bucket over its S3-compatible endpoint; nothing is stored on AWS.
package recording

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/livekit/protocol/livekit"
)

// MimeType matches the container LiveKit egress produces for an audio-only room
// composite, and is one of the types the call-recordings bucket allows.
const MimeType = "audio/ogg"

type egressClient interface {
	StartRoomCompositeEgress(context.Context, *livekit.RoomCompositeEgressRequest) (*livekit.EgressInfo, error)
	ListEgress(context.Context, *livekit.ListEgressRequest) (*livekit.ListEgressResponse, error)
}

// Egress records a call into Supabase Storage. A nil *Egress means recording is not
// configured, and every method is a documented no-op, so callers never have to branch
// on configuration.
type Egress struct {
	client    egressClient
	bucket    string
	endpoint  string
	region    string
	accessKey string
	secretKey string
}

// New returns nil unless the S3-compatible credentials for the bucket are complete.
func New(client egressClient, bucket, endpoint, region, accessKey, secretKey string) *Egress {
	endpoint = strings.TrimRight(strings.TrimSpace(endpoint), "/")
	bucket, region = strings.TrimSpace(bucket), strings.TrimSpace(region)
	accessKey, secretKey = strings.TrimSpace(accessKey), strings.TrimSpace(secretKey)
	if client == nil || bucket == "" || endpoint == "" || accessKey == "" || secretKey == "" {
		return nil
	}
	return &Egress{
		client: client, bucket: bucket, endpoint: endpoint, region: region,
		accessKey: accessKey, secretKey: secretKey,
	}
}

func (e *Egress) Configured() bool { return e != nil }

// ObjectKey namespaces every recording under its owner, which is what the bucket's
// row-level security policy matches on: <user_id>/<yyyy>/<mm>/<call_id>.ogg
func ObjectKey(userID, callID string, at time.Time) string {
	return fmt.Sprintf("%s/%04d/%02d/%s.ogg", userID, at.UTC().Year(), int(at.UTC().Month()), callID)
}

// Start begins an audio-only recording of the room and returns the egress ID. The
// callee is on the SIP leg and the agent publishes its own track, so a room composite
// captures both sides of the conversation in one file.
func (e *Egress) Start(ctx context.Context, room, objectKey string) (string, error) {
	if e == nil {
		return "", fmt.Errorf("call recording is not configured")
	}
	info, err := e.client.StartRoomCompositeEgress(ctx, &livekit.RoomCompositeEgressRequest{
		RoomName:  room,
		AudioOnly: true,
		FileOutputs: []*livekit.EncodedFileOutput{{
			FileType: livekit.EncodedFileType_OGG,
			Filepath: objectKey,
			Output: &livekit.EncodedFileOutput_S3{S3: &livekit.S3Upload{
				AccessKey: e.accessKey,
				Secret:    e.secretKey,
				Bucket:    e.bucket,
				Endpoint:  e.endpoint,
				Region:    e.region,
				// Supabase addresses buckets by path, not by subdomain.
				ForcePathStyle: true,
			}},
		}},
	})
	if err != nil {
		return "", fmt.Errorf("start room composite egress: %w", err)
	}
	if info.GetEgressId() == "" {
		return "", fmt.Errorf("LiveKit returned an empty egress ID")
	}
	return info.EgressId, nil
}

// Result summarizes a finished egress for the recordings row.
type Result struct {
	Room            string
	Succeeded       bool
	SizeBytes       *int64
	DurationSeconds *int32
}

// Lookup finds the finished recording for a room by asking LiveKit directly, so a
// recording can be settled without waiting to be told. The egress_ended webhook is the
// faster path but depends on LiveKit being able to reach this API, which a tunnelled or
// firewalled deployment cannot guarantee; the call's own lifecycle event always arrives.
// Returns ok=false while an egress is still running, so the caller leaves it pending.
func (e *Egress) Lookup(ctx context.Context, room string) (Result, bool, error) {
	if e == nil {
		return Result{}, false, nil
	}
	list, err := e.client.ListEgress(ctx, &livekit.ListEgressRequest{RoomName: room})
	if err != nil {
		return Result{}, false, fmt.Errorf("list egress for room: %w", err)
	}
	for _, info := range list.GetItems() {
		if !terminalEgress(info.GetStatus()) {
			continue
		}
		if result, ok := Describe(info); ok {
			return result, true, nil
		}
	}
	return Result{}, false, nil
}

func terminalEgress(status livekit.EgressStatus) bool {
	switch status {
	case livekit.EgressStatus_EGRESS_COMPLETE, livekit.EgressStatus_EGRESS_FAILED,
		livekit.EgressStatus_EGRESS_ABORTED, livekit.EgressStatus_EGRESS_LIMIT_REACHED:
		return true
	}
	return false
}

// Describe reads a terminal egress webhook. Egress reports duration in nanoseconds.
func Describe(info *livekit.EgressInfo) (Result, bool) {
	if info == nil || strings.TrimSpace(info.RoomName) == "" {
		return Result{}, false
	}
	result := Result{Room: info.RoomName, Succeeded: info.Status == livekit.EgressStatus_EGRESS_COMPLETE}
	for _, file := range info.FileResults {
		if file.Size > 0 {
			size := file.Size
			result.SizeBytes = &size
		}
		if file.Duration > 0 {
			seconds := int32(time.Duration(file.Duration).Round(time.Second) / time.Second)
			result.DurationSeconds = &seconds
		}
		break
	}
	return result, true
}
