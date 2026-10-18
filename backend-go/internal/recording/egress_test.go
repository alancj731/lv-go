package recording

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/livekit/protocol/livekit"
)

type fakeEgressClient struct {
	calls   int
	request *livekit.RoomCompositeEgressRequest
	info    *livekit.EgressInfo
	err     error
	listed  []*livekit.EgressInfo
	listErr error
}

func (c *fakeEgressClient) ListEgress(_ context.Context, _ *livekit.ListEgressRequest) (*livekit.ListEgressResponse, error) {
	if c.listErr != nil {
		return nil, c.listErr
	}
	return &livekit.ListEgressResponse{Items: c.listed}, nil
}

func (c *fakeEgressClient) StartRoomCompositeEgress(_ context.Context, request *livekit.RoomCompositeEgressRequest) (*livekit.EgressInfo, error) {
	c.calls++
	c.request = request
	if c.info == nil {
		c.info = &livekit.EgressInfo{EgressId: "EG_test"}
	}
	return c.info, c.err
}

func TestNewRequiresCompleteCredentials(t *testing.T) {
	client := &fakeEgressClient{}
	for name, egress := range map[string]*Egress{
		"no endpoint":   New(client, "call-recordings", "", "us-east-1", "key", "secret"),
		"no access key": New(client, "call-recordings", "https://x.storage.supabase.co/storage/v1/s3", "us-east-1", "", "secret"),
		"no secret":     New(client, "call-recordings", "https://x.storage.supabase.co/storage/v1/s3", "us-east-1", "key", ""),
		"no bucket":     New(client, "", "https://x.storage.supabase.co/storage/v1/s3", "us-east-1", "key", "secret"),
		"no client":     New(nil, "call-recordings", "https://x.storage.supabase.co/storage/v1/s3", "us-east-1", "key", "secret"),
	} {
		if egress.Configured() {
			t.Fatalf("%s should leave recording unconfigured", name)
		}
	}
}

// A nil *Egress is the "recording not configured" case and must stay safe to call.
func TestNilEgressIsInert(t *testing.T) {
	var egress *Egress
	if egress.Configured() {
		t.Fatal("nil egress reported as configured")
	}
	if _, err := egress.Start(context.Background(), "call-x", "key.ogg"); err == nil {
		t.Fatal("expected an error from an unconfigured egress")
	}
}

func TestStartRequestsAudioOnlyUploadToBucket(t *testing.T) {
	client := &fakeEgressClient{}
	egress := New(client, "call-recordings", "https://ref.storage.supabase.co/storage/v1/s3/", "us-east-2", "key", "secret")

	id, err := egress.Start(context.Background(), "call-abc", "user/2026/08/call.ogg")
	if err != nil {
		t.Fatal(err)
	}
	if id != "EG_test" || client.calls != 1 {
		t.Fatalf("id=%q calls=%d", id, client.calls)
	}
	if client.request.RoomName != "call-abc" || !client.request.AudioOnly {
		t.Fatalf("unexpected egress request: %+v", client.request)
	}
	if len(client.request.FileOutputs) != 1 {
		t.Fatalf("expected one file output, got %d", len(client.request.FileOutputs))
	}
	output := client.request.FileOutputs[0]
	if output.FileType != livekit.EncodedFileType_OGG || output.Filepath != "user/2026/08/call.ogg" {
		t.Fatalf("unexpected file output: %+v", output)
	}
	s3 := output.GetS3()
	// Trailing slashes on the endpoint break signing, and Supabase needs path-style URLs.
	if s3.Endpoint != "https://ref.storage.supabase.co/storage/v1/s3" || !s3.ForcePathStyle {
		t.Fatalf("unexpected S3 upload target: %+v", s3)
	}
	if s3.Bucket != "call-recordings" || s3.Region != "us-east-2" {
		t.Fatalf("unexpected S3 bucket or region: %+v", s3)
	}
}

func TestStartRejectsEmptyEgressID(t *testing.T) {
	client := &fakeEgressClient{info: &livekit.EgressInfo{}}
	egress := New(client, "bucket", "https://ref/s3", "us-east-1", "key", "secret")
	if _, err := egress.Start(context.Background(), "call-abc", "key.ogg"); err == nil {
		t.Fatal("expected an error for an empty egress ID")
	}
}

func TestStartWrapsClientFailure(t *testing.T) {
	client := &fakeEgressClient{err: errors.New("egress unavailable")}
	egress := New(client, "bucket", "https://ref/s3", "us-east-1", "key", "secret")
	if _, err := egress.Start(context.Background(), "call-abc", "key.ogg"); err == nil {
		t.Fatal("expected the client failure to surface")
	}
}

// The bucket's RLS policy matches the first path segment against the caller's user ID,
// so the owner prefix is load-bearing, not cosmetic.
func TestObjectKeyIsNamespacedByOwner(t *testing.T) {
	at := time.Date(2026, time.August, 16, 23, 30, 0, 0, time.FixedZone("ahead", 2*60*60))
	got := ObjectKey("user-1", "call-1", at)
	if got != "user-1/2026/08/call-1.ogg" {
		t.Fatalf("unexpected object key: %q", got)
	}
}

func TestDescribeReadsCompletedEgress(t *testing.T) {
	result, ok := Describe(&livekit.EgressInfo{
		RoomName: "call-abc", Status: livekit.EgressStatus_EGRESS_COMPLETE,
		FileResults: []*livekit.FileInfo{{Size: 4096, Duration: int64(90 * time.Second)}},
	})
	if !ok || !result.Succeeded || result.Room != "call-abc" {
		t.Fatalf("unexpected result: %+v ok=%v", result, ok)
	}
	if result.SizeBytes == nil || *result.SizeBytes != 4096 {
		t.Fatalf("unexpected size: %+v", result.SizeBytes)
	}
	if result.DurationSeconds == nil || *result.DurationSeconds != 90 {
		t.Fatalf("unexpected duration: %+v", result.DurationSeconds)
	}
}

func TestDescribeMarksFailedEgress(t *testing.T) {
	result, ok := Describe(&livekit.EgressInfo{RoomName: "call-abc", Status: livekit.EgressStatus_EGRESS_FAILED})
	if !ok || result.Succeeded {
		t.Fatalf("unexpected result: %+v ok=%v", result, ok)
	}
	if result.SizeBytes != nil || result.DurationSeconds != nil {
		t.Fatal("a failed egress reported file metadata")
	}
}

func TestDescribeRejectsUnusableEvents(t *testing.T) {
	if _, ok := Describe(nil); ok {
		t.Fatal("accepted a nil egress info")
	}
	if _, ok := Describe(&livekit.EgressInfo{Status: livekit.EgressStatus_EGRESS_COMPLETE}); ok {
		t.Fatal("accepted an egress info without a room")
	}
}

// Settling from the call's own lifecycle removes the dependency on LiveKit being able to
// reach this API, which a tunnelled deployment cannot guarantee.
func TestLookupReturnsFinishedEgress(t *testing.T) {
	client := &fakeEgressClient{listed: []*livekit.EgressInfo{{
		RoomName: "call-abc", Status: livekit.EgressStatus_EGRESS_COMPLETE,
		FileResults: []*livekit.FileInfo{{Size: 2048, Duration: int64(30 * time.Second)}},
	}}}
	egress := New(client, "bucket", "https://ref/s3", "us-east-1", "key", "secret")

	result, ok, err := egress.Lookup(context.Background(), "call-abc")
	if err != nil || !ok || !result.Succeeded {
		t.Fatalf("result=%+v ok=%v err=%v", result, ok, err)
	}
	if result.SizeBytes == nil || *result.SizeBytes != 2048 {
		t.Fatalf("unexpected size: %+v", result.SizeBytes)
	}
}

// A still-running egress must leave the recording pending rather than settle it early.
func TestLookupIgnoresRunningEgress(t *testing.T) {
	client := &fakeEgressClient{listed: []*livekit.EgressInfo{
		{RoomName: "call-abc", Status: livekit.EgressStatus_EGRESS_ACTIVE},
	}}
	egress := New(client, "bucket", "https://ref/s3", "us-east-1", "key", "secret")

	if _, ok, err := egress.Lookup(context.Background(), "call-abc"); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}

func TestLookupReportsFailedEgress(t *testing.T) {
	client := &fakeEgressClient{listed: []*livekit.EgressInfo{
		{RoomName: "call-abc", Status: livekit.EgressStatus_EGRESS_FAILED},
	}}
	egress := New(client, "bucket", "https://ref/s3", "us-east-1", "key", "secret")

	result, ok, err := egress.Lookup(context.Background(), "call-abc")
	if err != nil || !ok || result.Succeeded {
		t.Fatalf("result=%+v ok=%v err=%v", result, ok, err)
	}
}

func TestNilEgressLookupIsInert(t *testing.T) {
	var egress *Egress
	if _, ok, err := egress.Lookup(context.Background(), "call-abc"); ok || err != nil {
		t.Fatalf("ok=%v err=%v", ok, err)
	}
}
