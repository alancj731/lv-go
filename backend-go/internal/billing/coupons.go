package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrInvalidCoupon = errors.New("coupon is invalid or unavailable")

func RedeemCode(ctx context.Context, pool *pgxpool.Pool, user pgtype.UUID, code string) (database.CreditAccount, error) {
	return redeem(ctx, pool, user, "code", code)
}
func RedeemAutomatic(ctx context.Context, pool *pgxpool.Pool, user pgtype.UUID) (database.CreditAccount, error) {
	return redeem(ctx, pool, user, "automatic", "")
}
func redeem(ctx context.Context, pool *pgxpool.Pool, user pgtype.UUID, source, code string) (database.CreditAccount, error) {
	tx, e := pool.Begin(ctx)
	if e != nil {
		return database.CreditAccount{}, e
	}
	defer tx.Rollback(ctx)
	q := database.New(tx)
	var c database.Coupon
	if source == "automatic" {
		c, e = q.GetAutomaticOnboardingCouponForUpdate(ctx)
	} else {
		c, e = q.GetCouponByCodeForUpdate(ctx, code)
	}
	if errors.Is(e, pgx.ErrNoRows) && source == "automatic" {
		a, ae := q.GetCreditAccount(ctx, user)
		if ae != nil {
			return a, ae
		}
		_ = tx.Commit(ctx)
		return a, nil
	}
	if e != nil {
		return database.CreditAccount{}, ErrInvalidCoupon
	}
	now := time.Now()
	if c.Status != "active" || c.StartsAt.Time.After(now) || (c.EndsAt.Valid && !c.EndsAt.Time.After(now)) || c.RedemptionMode != source {
		return database.CreditAccount{}, ErrInvalidCoupon
	}
	if _, e = q.GetCouponRedemption(ctx, database.GetCouponRedemptionParams{CouponID: c.ID, UserID: user}); e == nil {
		a, e := q.GetCreditAccount(ctx, user)
		if e != nil {
			return a, e
		}
		_ = tx.Commit(ctx)
		return a, nil
	} else if !errors.Is(e, pgx.ErrNoRows) {
		return database.CreditAccount{}, e
	}
	if c.Eligibility == "new_user" {
		ok, e := q.IsNewCouponUser(ctx, user)
		if e != nil {
			return database.CreditAccount{}, e
		}
		if ok == nil || !*ok {
			return database.CreditAccount{}, ErrInvalidCoupon
		}
	}
	if _, e = q.IncrementCouponRedemptionCount(ctx, c.ID); e != nil {
		return database.CreditAccount{}, ErrInvalidCoupon
	}
	before, e := q.GetCreditAccountForUpdate(ctx, user)
	if e != nil {
		return before, e
	}
	after, e := q.AddCreditBalance(ctx, database.AddCreditBalanceParams{AmountCents: c.CreditAmountCents, UserID: user})
	if e != nil {
		return after, e
	}
	ledgerID, _ := uuidx.New()
	key := fmt.Sprintf("coupon:%s:user:%s", uuidx.String(c.ID), uuidx.String(user))
	ledger, e := q.CreateLedgerEntry(ctx, database.CreateLedgerEntryParams{ID: ledgerID, UserID: user, EntryType: "coupon_grant", AmountCents: c.CreditAmountCents, BalanceAfterCents: before.BalanceCents + c.CreditAmountCents, CouponID: c.ID, IdempotencyKey: key, Metadata: []byte(`{}`)})
	if e != nil {
		return after, e
	}
	redemptionID, _ := uuidx.New()
	if _, e = q.CreateCouponRedemption(ctx, database.CreateCouponRedemptionParams{ID: redemptionID, CouponID: c.ID, UserID: user, LedgerEntryID: ledger.ID, RedemptionSource: source, IdempotencyKey: key}); e != nil {
		return after, e
	}
	if e = tx.Commit(ctx); e != nil {
		return after, e
	}
	return after, nil
}
