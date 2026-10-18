package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

type twilioNumber struct {
	SID          string
	PhoneNumber  string
	FriendlyName string
	Voice        bool
}

type twilioClient struct {
	accountSID string
	authToken  string
	baseURL    string
	http       *http.Client
}

func newTwilioClient(accountSID, authToken string) *twilioClient {
	if strings.TrimSpace(accountSID) == "" || strings.TrimSpace(authToken) == "" {
		return nil
	}
	return &twilioClient{accountSID: accountSID, authToken: authToken, baseURL: "https://api.twilio.com", http: &http.Client{Timeout: 10 * time.Second}}
}

func (c *twilioClient) firstVoiceNumber(ctx context.Context) (twilioNumber, error) {
	if c == nil {
		return twilioNumber{}, fmt.Errorf("Twilio phone-number discovery is not configured")
	}
	next := fmt.Sprintf("/2010-04-01/Accounts/%s/IncomingPhoneNumbers.json?PageSize=100", url.PathEscape(c.accountSID))
	for pages := 0; next != "" && pages < 100; pages++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, strings.TrimRight(c.baseURL, "/")+next, nil)
		if err != nil {
			return twilioNumber{}, err
		}
		req.SetBasicAuth(c.accountSID, c.authToken)
		res, err := c.http.Do(req)
		if err != nil {
			return twilioNumber{}, fmt.Errorf("Twilio phone-number discovery failed")
		}
		var page struct {
			IncomingPhoneNumbers []struct {
				SID          string `json:"sid"`
				PhoneNumber  string `json:"phoneNumber"`
				FriendlyName string `json:"friendlyName"`
				Capabilities struct {
					Voice bool `json:"voice"`
				} `json:"capabilities"`
			} `json:"incoming_phone_numbers"`
			NextPageURI *string `json:"next_page_uri"`
		}
		decodeErr := json.NewDecoder(res.Body).Decode(&page)
		res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return twilioNumber{}, fmt.Errorf("Twilio phone-number discovery failed with status %d", res.StatusCode)
		}
		if decodeErr != nil {
			return twilioNumber{}, fmt.Errorf("Twilio returned an invalid phone-number response")
		}
		for _, number := range page.IncomingPhoneNumbers {
			if number.Capabilities.Voice && validPhone(number.PhoneNumber) && strings.TrimSpace(number.SID) != "" {
				return twilioNumber{SID: number.SID, PhoneNumber: number.PhoneNumber, FriendlyName: number.FriendlyName, Voice: true}, nil
			}
		}
		if page.NextPageURI == nil || !strings.HasPrefix(*page.NextPageURI, "/") {
			break
		}
		next = *page.NextPageURI
	}
	return twilioNumber{}, fmt.Errorf("no voice-capable Twilio phone number is available")
}
