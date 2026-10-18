package httpapi

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"testing"
)

func TestTwilioClientFindsFirstVoiceCapableNumber(t *testing.T) {
	requests := 0
	client := &twilioClient{accountSID: "AC123", authToken: "token", baseURL: "https://twilio.test", http: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		requests++
		user, password, ok := r.BasicAuth()
		if !ok || user != "AC123" || password != "token" {
			t.Errorf("expected Twilio basic authentication")
		}
		if r.URL.Path != "/2010-04-01/Accounts/AC123/IncomingPhoneNumbers.json" {
			t.Fatalf("path=%q", r.URL.Path)
		}
		body := `{"incoming_phone_numbers":[{"sid":"PNvoice","phoneNumber":"+12045550123","friendlyName":"Primary","capabilities":{"voice":true}}],"next_page_uri":null}`
		if requests == 1 {
			body = `{"incoming_phone_numbers":[{"sid":"PNno","phoneNumber":"+12045550124","friendlyName":"SMS","capabilities":{"voice":false}}],"next_page_uri":"/2010-04-01/Accounts/AC123/IncomingPhoneNumbers.json?PageToken=next"}`
		}
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewBufferString(body)), Request: r}, nil
	})}}

	number, err := client.firstVoiceNumber(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if number.SID != "PNvoice" || number.PhoneNumber != "+12045550123" || requests != 2 {
		t.Fatalf("number=%+v requests=%d", number, requests)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestTwilioClientRequiresConfiguration(t *testing.T) {
	if _, err := (*twilioClient)(nil).firstVoiceNumber(context.Background()); err == nil {
		t.Fatal("expected configuration error")
	}
}
