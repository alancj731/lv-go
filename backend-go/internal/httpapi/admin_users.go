package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/alancj731/lv-go/backend-go/internal/auth"
	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/supabaseadmin"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
)

// userDeletionInput carries the confirmation the administrator typed. Requiring
// the target's own address makes deleting the wrong row from a search result a
// deliberate act rather than a misclick.
type userDeletionInput struct {
	Email string `json:"email"`
}

const (
	userSearchMinLength = 2
	userSearchMaxLength = 100
)

// validateUserSearch bounds the email filter the way the model search does, so a
// single character cannot be used to page through the whole user table under the
// guise of a search. An absent filter is valid and lists every account.
func validateUserSearch(raw string) (*string, map[string]string) {
	query := strings.TrimSpace(raw)
	if query == "" {
		return nil, nil
	}
	if len(query) < userSearchMinLength || len(query) > userSearchMaxLength {
		return nil, map[string]string{"q": "must be between 2 and 100 characters"}
	}
	return &query, nil
}

// emailConfirmed compares the typed confirmation with the stored address.
// Addresses are compared case-insensitively because Supabase stores them as
// entered while treating them as case-insensitive.
func emailConfirmed(typed, stored string) bool {
	typed = strings.TrimSpace(typed)
	if typed == "" {
		return false
	}
	return strings.EqualFold(typed, strings.TrimSpace(stored))
}

func (s *Server) searchUsers(w http.ResponseWriter, r *http.Request) {
	limit, offset := page(r)
	query, fields := validateUserSearch(r.URL.Query().Get("q"))
	if fields != nil {
		fail(w, 422, "validation_error", "user search is invalid", fields)
		return
	}
	v, e := s.q.ListUsers(r.Context(), database.ListUsersParams{Search: query, PageSize: limit + 1, PageOffset: offset})
	if e != nil {
		dbFail(w, e)
		return
	}
	// One extra row reports whether a next page exists without counting the table.
	hasMore := len(v) > int(limit)
	if hasMore {
		v = v[:limit]
	}
	writeJSON(w, 200, map[string]any{
		"items":      v,
		"pagination": map[string]any{"limit": limit, "offset": offset, "has_more": hasMore},
	})
}

// deleteUser permanently removes an account: every owned row, the recording
// objects, and the Supabase Auth identity. It is irreversible, so the guards
// below run before anything is destroyed.
func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	id, ok := pathUUID(w, r)
	if !ok {
		return
	}
	var in userDeletionInput
	if !decodeJSON(w, r, &in) {
		return
	}
	if id == userID(r) {
		fail(w, http.StatusConflict, "self_delete", "You cannot delete your own administrator account.", nil)
		return
	}
	if s.authAdmin == nil {
		fail(w, http.StatusServiceUnavailable, "auth_admin_unavailable", "Supabase auth administration is not configured.", nil)
		return
	}
	target, e := s.q.GetUser(r.Context(), id)
	if e != nil {
		dbFail(w, e)
		return
	}
	if !emailConfirmed(in.Email, target.Email) {
		fail(w, 422, "email_mismatch", "The confirmation email does not match this account.", map[string]string{
			"email": "must match the account's email address",
		})
		return
	}
	// Administrators own the shared platform resources, so removing one would
	// take the whole platform down with it.
	authUser, e := s.authAdmin.GetUser(r.Context(), uuidx.String(id))
	if e != nil && !errors.Is(e, supabaseadmin.ErrNotFound) {
		fail(w, http.StatusBadGateway, "auth_lookup_failed", "The Supabase auth identity could not be read, so nothing was deleted.", nil)
		return
	}
	if e == nil && auth.IsAdminMetadata(authUser.AppMetadata) {
		fail(w, http.StatusConflict, "admin_user", "Administrator accounts cannot be deleted through this endpoint.", nil)
		return
	}

	// The database purge runs first: it is the step most likely to fail, and it
	// is the only one that can be rolled back.
	keys, e := s.purgeUserData(r.Context(), id)
	if e != nil {
		if isForeignKeyViolation(e) {
			fail(w, http.StatusConflict, "user_has_shared_resources", "This account owns records another account still references, such as a shared outbound line. Nothing was deleted.", nil)
			return
		}
		dbFail(w, e)
		return
	}
	// Deleting the auth identity cascades away the now-childless public.users
	// row. Leaving it until after the commit keeps the account searchable, so a
	// failure here can simply be retried.
	if e = s.authAdmin.DeleteUser(r.Context(), uuidx.String(id)); e != nil {
		s.log.Error("auth user deletion failed after data purge", "user_id", uuidx.String(id), "error", e)
		fail(w, http.StatusBadGateway, "auth_delete_failed", "The account's data was deleted, but its sign-in identity was not. Retry this request.", nil)
		return
	}
	if e = s.removeRecordingObjects(r.Context(), keys); e != nil {
		s.log.Error("recording object cleanup failed after account deletion", "user_id", uuidx.String(id), "error", e)
		fail(w, http.StatusBadGateway, "recording_cleanup_failed", "The account was deleted, but its recording files were not removed. Retry this request.", nil)
		return
	}
	w.WriteHeader(204)
}

// purgeUserData deletes every row the account owns in one transaction and
// returns the recording object keys collected before the rows went away.
//
// The order below is forced by the foreign key graph: every user-reachable
// foreign key is ON DELETE RESTRICT, so each parent runs only after its
// children. public.users itself is left in place and removed by the auth
// cascade, which keeps a failed auth deletion recoverable.
func (s *Server) purgeUserData(ctx context.Context, id pgtype.UUID) ([]string, error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	if _, err = q.GetUserForPurge(ctx, id); err != nil {
		return nil, err
	}
	keys, err := q.ListUserRecordingKeys(ctx, id)
	if err != nil {
		return nil, err
	}
	for _, step := range []func(context.Context, pgtype.UUID) error{
		q.DeleteUserUsageRecords,
		q.DeleteUserCouponRedemptions,
		q.DeleteUserCreditLedgerEntries,
		q.DeleteUserCreditReservations,
		q.DeleteUserCreditPurchases,
		q.DeleteUserCallTranscripts,
		q.DeleteUserCallAnalysis,
		q.DeleteUserRecordings,
		q.DeleteUserNotifications,
		q.DeleteUserCallOutboxEvents,
		q.DeleteUserCalls,
		q.DeleteUserScheduledCalls,
		q.DeleteUserNotificationEndpoints,
		q.DeleteUserConsents,
		q.ClearUserAgentActiveVersions,
		q.DeleteUserAgentVersions,
		q.DeleteUserAgents,
		q.DeleteUserCallerProfiles,
		q.DeleteUserContacts,
		q.DeleteUserAddresses,
		q.DeleteUserPhoneNumbers,
		q.DeleteUserCreditAccount,
		q.DeleteUserOutboxEvents,
	} {
		if err = step(ctx, id); err != nil {
			return nil, err
		}
	}
	if err = tx.Commit(ctx); err != nil {
		return nil, err
	}
	return keys, nil
}

// removeRecordingObjects clears the account's audio from Supabase Storage.
// Storage being unconfigured is not an error: there is nothing stored to remove.
func (s *Server) removeRecordingObjects(ctx context.Context, keys []string) error {
	if s.recordings == nil || len(keys) == 0 {
		return nil
	}
	return s.recordings.Remove(ctx, keys)
}

// isForeignKeyViolation reports a RESTRICT breach, which means the account still
// owns something another account references.
func isForeignKeyViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23503"
}
