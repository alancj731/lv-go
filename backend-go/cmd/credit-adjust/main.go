package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/config"
	"github.com/alancj731/lv-go/backend-go/internal/database"
	generated "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	email := flag.String("email", "", "target account email")
	amountCents := flag.Int64("amount-cents", 0, "positive credit amount in cents")
	key := flag.String("idempotency-key", "", "unique adjustment key")
	reason := flag.String("reason", "manual credit adjustment", "audit reason")
	flag.Parse()
	if strings.TrimSpace(*email) == "" || *amountCents <= 0 || strings.TrimSpace(*key) == "" {
		return fmt.Errorf("usage: credit-adjust -email user@example.com -amount-cents 100000 -idempotency-key unique-key [-reason text]")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	q := generated.New(tx)
	userID, err := q.FindUserIDByEmail(ctx, *email)
	if err != nil {
		return fmt.Errorf("target account not found")
	}
	before, err := q.GetCreditAccountForUpdate(ctx, userID)
	if err != nil {
		return fmt.Errorf("credit account not found")
	}
	after, err := q.AddCreditBalance(ctx, generated.AddCreditBalanceParams{UserID: userID, AmountCents: *amountCents})
	if err != nil {
		return err
	}
	ledgerID, err := uuidx.New()
	if err != nil {
		return err
	}
	metadata, _ := json.Marshal(map[string]string{"reason": *reason, "operator": "credit-adjust"})
	if _, err = q.CreateLedgerEntry(ctx, generated.CreateLedgerEntryParams{
		ID: ledgerID, UserID: userID, EntryType: "adjustment", AmountCents: *amountCents,
		BalanceAfterCents: before.BalanceCents + *amountCents, IdempotencyKey: *key, Metadata: metadata,
	}); err != nil {
		return fmt.Errorf("adjustment was not applied: %w", err)
	}
	if err = tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Printf("Credited %s with %d cents. New balance: %d cents.\n", *email, *amountCents, after.BalanceCents)
	return nil
}
