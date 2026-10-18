package uuidx

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgtype"
)

func New() (pgtype.UUID, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return pgtype.UUID{}, fmt.Errorf("generate uuid: %w", err)
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return pgtype.UUID{Bytes: b, Valid: true}, nil
}

func Parse(s string) (pgtype.UUID, error) {
	raw := strings.ReplaceAll(strings.TrimSpace(s), "-", "")
	if len(raw) != 32 {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid")
	}
	b, err := hex.DecodeString(raw)
	if err != nil {
		return pgtype.UUID{}, fmt.Errorf("invalid uuid")
	}
	var out [16]byte
	copy(out[:], b)
	return pgtype.UUID{Bytes: out, Valid: true}, nil
}

func String(id pgtype.UUID) string {
	if !id.Valid {
		return ""
	}
	b := id.Bytes
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
