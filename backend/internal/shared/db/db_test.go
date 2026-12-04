package db_test

import (
	"context"
	"testing"

	"bossdesk/internal/shared/db"
)

func TestSQLiteOpenAndMigrate(t *testing.T) {
	database, err := db.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer database.Close()

	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate sqlite: %v", err)
	}

	var seq int64
	err = database.WithTx(context.Background(), func(ctx context.Context) error {
		q := database.Rebind("UPDATE seq_counters SET val = val + 1 WHERE name = ? RETURNING val")
		return database.Executor(ctx).QueryRowContext(ctx, q, "task_seq").Scan(&seq)
	})
	if err != nil {
		t.Fatalf("increment seq_counters: %v", err)
	}
	if seq != 1 {
		t.Fatalf("expected seq=1, got %d", seq)
	}
}

func TestRebindPostgres(t *testing.T) {
	d := &db.Database{Dialect: db.DialectPostgres}
	got := d.Rebind("SELECT * FROM tasks WHERE id = ? AND title <> '?' AND status = ?")
	want := "SELECT * FROM tasks WHERE id = $1 AND title <> '?' AND status = $2"
	if got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
}
