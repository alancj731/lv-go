// Command call-reap fails calls that are stuck in a non-terminal state and
// releases the credit still reserved against them. It exists for calls that
// predate the call.expiry_check outbox event or whose event was lost; new calls
// are covered automatically by the outbox worker.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/alancj731/lv-go/backend-go/internal/config"
	"github.com/alancj731/lv-go/backend-go/internal/database"
	generated "github.com/alancj731/lv-go/backend-go/internal/database/generated"
	"github.com/alancj731/lv-go/backend-go/internal/outbox"
	"github.com/alancj731/lv-go/backend-go/internal/uuidx"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run() error {
	olderThan := flag.Duration("older-than", 2*time.Hour, "only reap calls whose status has not changed for at least this long")
	dryRun := flag.Bool("dry-run", true, "list the stuck calls without changing anything")
	flag.Parse()

	if *olderThan <= 0 {
		return fmt.Errorf("-older-than must be positive")
	}

	cfg, err := config.Load()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := database.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()

	q := generated.New(pool)
	stuck, err := q.ListStuckCalls(ctx, int32(olderThan.Seconds()))
	if err != nil {
		return fmt.Errorf("list stuck calls: %w", err)
	}
	if len(stuck) == 0 {
		fmt.Printf("No calls stuck longer than %s.\n", *olderThan)
		return nil
	}

	fmt.Printf("Found %d call(s) stuck longer than %s:\n", len(stuck), *olderThan)
	for _, c := range stuck {
		fmt.Printf("  %s  status=%-8s  user=%s\n", uuidx.String(c.ID), c.Status, uuidx.String(c.UserID))
	}
	if *dryRun {
		fmt.Println("\nDry run: pass -dry-run=false to fail these calls and release their reservations.")
		return nil
	}

	expirer := outbox.NewPostgresCallExpirer(pool)
	var released, skipped int
	for _, c := range stuck {
		expired, err := expirer.ExpireStuckCall(ctx, c.ID, "manual reap of stuck call")
		if err != nil {
			return fmt.Errorf("expire call %s: %w", uuidx.String(c.ID), err)
		}
		if expired {
			released++
			fmt.Printf("  failed %s and released its reservation\n", uuidx.String(c.ID))
		} else {
			skipped++
			fmt.Printf("  skipped %s (already terminal)\n", uuidx.String(c.ID))
		}
	}
	fmt.Printf("\nDone. %d failed and released, %d skipped.\n", released, skipped)
	return nil
}
