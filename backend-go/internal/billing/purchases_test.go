package billing

import "testing"

func TestCreditAmountBoundsAreServerControlled(t *testing.T) {
	for _, amount := range []int64{500, 1500, 5000, 10000, 50000} {
		if !ValidCreditAmount(amount) {
			t.Fatalf("expected %d to be valid", amount)
		}
	}
	for _, amount := range []int64{-1, 0, 1, 499, 550, 1550, 50001, 100000} {
		if ValidCreditAmount(amount) {
			t.Fatalf("expected %d to be rejected", amount)
		}
	}
}

func TestCheckoutReturnURLsAreServerControlled(t *testing.T) {
	success, cancel, err := checkoutReturnURLs("https://calls.example/app?untrusted=value#fragment")
	if err != nil {
		t.Fatal(err)
	}
	if success != "https://calls.example/app?billing=success&session_id={CHECKOUT_SESSION_ID}" {
		t.Fatalf("success URL = %q", success)
	}
	if cancel != "https://calls.example/app?billing=canceled" {
		t.Fatalf("cancel URL = %q", cancel)
	}
	if _, _, err = checkoutReturnURLs("javascript:alert(1)"); err == nil {
		t.Fatal("expected a non-HTTP app URL to be rejected")
	}
}
