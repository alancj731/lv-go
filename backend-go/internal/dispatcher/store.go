package dispatcher

import (
	"context"

	database "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/jackc/pgx/v5/pgtype"
)

type PostgresStore struct {
	queries *database.Queries
}

func NewPostgresStore(queries *database.Queries) *PostgresStore {
	return &PostgresStore{queries: queries}
}

func (s *PostgresStore) GetCall(ctx context.Context, id pgtype.UUID) (Call, error) {
	row, err := s.queries.GetCallForDispatch(ctx, id)
	if err != nil {
		return Call{}, err
	}
	return Call{
		ID: row.ID, AgentVersionID: row.AgentVersionID, Status: row.Status,
		ToPhoneE164: row.ToPhoneE164, FromPhoneE164: row.FromPhoneE164,
		LiveKitRoom: value(row.LivekitRoom), SIPParticipantID: value(row.SipParticipantID),
	}, nil
}

func (s *PostgresStore) ClaimCall(ctx context.Context, id pgtype.UUID, room string, reclaimSeconds int32) (Call, error) {
	row, err := s.queries.ClaimCallForDispatch(ctx, database.ClaimCallForDispatchParams{
		ID: id, LivekitRoom: &room, ReclaimSeconds: reclaimSeconds,
	})
	if err != nil {
		return Call{}, err
	}
	return Call{
		ID: row.ID, AgentVersionID: row.AgentVersionID, Status: row.Status,
		ToPhoneE164: row.ToPhoneE164, FromPhoneE164: row.FromPhoneE164,
		LiveKitRoom: value(row.LivekitRoom), SIPParticipantID: value(row.SipParticipantID),
	}, nil
}

func value(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}
