package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/jackc/pgx/v5/pgtype"
)

func TestAdminMiddlewareRequiresAdminClaim(t *testing.T) {
	s := &Server{}
	called := false
	handler := s.admin(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	for _, test := range []struct {
		name       string
		identity   requestIdentity
		wantStatus int
		wantCalled bool
	}{
		{name: "regular user", identity: requestIdentity{UserID: pgtype.UUID{Valid: true}}, wantStatus: http.StatusForbidden},
		{name: "administrator", identity: requestIdentity{UserID: pgtype.UUID{Valid: true}, IsAdmin: true}, wantStatus: http.StatusNoContent, wantCalled: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			called = false
			req := httptest.NewRequest(http.MethodGet, "/v1/admin/agents", nil)
			req = req.WithContext(context.WithValue(req.Context(), identityKey{}, test.identity))
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != test.wantStatus || called != test.wantCalled {
				t.Fatalf("status=%d called=%v", response.Code, called)
			}
		})
	}
}
