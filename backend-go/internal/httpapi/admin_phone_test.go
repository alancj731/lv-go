package httpapi

import (
	"encoding/json"
	"testing"
)

func TestNormalizePhoneRegistration(t *testing.T) {
	in := phoneRegistrationInput{
		Carrier:         "twilio",
		CarrierNumberID: "PN123",
		PhoneE164:       "+12045550123",
	}
	if message := normalizePhoneRegistration(&in); message != "" {
		t.Fatal(message)
	}
	if in.Status != "pending" {
		t.Fatalf("status=%q", in.Status)
	}
	var capabilities map[string]bool
	if err := json.Unmarshal(in.Capabilities, &capabilities); err != nil || !capabilities["outbound"] || !capabilities["voice"] {
		t.Fatalf("capabilities=%s error=%v", in.Capabilities, err)
	}
}

func TestNormalizePhoneRegistrationRejectsInvalidInput(t *testing.T) {
	for _, test := range []struct {
		name string
		in   phoneRegistrationInput
	}{
		{name: "invalid number", in: phoneRegistrationInput{Carrier: "twilio", CarrierNumberID: "PN123", PhoneE164: "2045550123"}},
		{name: "invalid status", in: phoneRegistrationInput{Carrier: "twilio", CarrierNumberID: "PN123", PhoneE164: "+12045550123", Status: "deleted"}},
		{name: "invalid capabilities", in: phoneRegistrationInput{Carrier: "twilio", CarrierNumberID: "PN123", PhoneE164: "+12045550123", Capabilities: json.RawMessage(`[]`)}},
	} {
		t.Run(test.name, func(t *testing.T) {
			if message := normalizePhoneRegistration(&test.in); message == "" {
				t.Fatal("expected validation failure")
			}
		})
	}
}
