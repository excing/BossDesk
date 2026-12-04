package db_test

import (
	"context"
	"testing"

	"github.com/pressly/goose/v3"

	"bossdesk/internal/shared/db"
	"bossdesk/migrations"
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

func TestSQLiteMigrate00002BackfillsMultiLevelRootTaskID(t *testing.T) {
	database, err := db.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer database.Close()

	goose.SetBaseFS(migrations.FS)
	if err := goose.SetDialect("sqlite3"); err != nil {
		t.Fatalf("set goose dialect: %v", err)
	}
	if err := goose.UpTo(database.SQL, "sqlite", 1); err != nil {
		t.Fatalf("migrate up to v1: %v", err)
	}

	now := db.NowMs()
	insertSQL := `INSERT INTO tasks (id, seq_no, parent_task_id, title, description, priority, status, creator_id, assigner_id, dispatch_mode, created_at, updated_at) VALUES (?, ?, ?, ?, ?, 'medium', 'ready', 'admin', 'admin', 'manual', ?, ?)`
	if _, err := database.SQL.Exec(insertSQL, "root-1", 1, nil, "Root", "r", now, now); err != nil {
		t.Fatalf("insert root: %v", err)
	}
	if _, err := database.SQL.Exec(insertSQL, "mid-1", 2, "root-1", "Mid", "m", now, now); err != nil {
		t.Fatalf("insert mid: %v", err)
	}
	if _, err := database.SQL.Exec(insertSQL, "leaf-1", 3, "mid-1", "Leaf", "l", now, now); err != nil {
		t.Fatalf("insert leaf: %v", err)
	}

	if err := database.Migrate(); err != nil {
		t.Fatalf("migrate v1->v2: %v", err)
	}

	for _, tc := range []struct {
		id       string
		wantRoot string
	}{
		{"root-1", "root-1"},
		{"mid-1", "root-1"},
		{"leaf-1", "root-1"},
	} {
		var got string
		if err := database.SQL.QueryRow("SELECT root_task_id FROM tasks WHERE id = ?", tc.id).Scan(&got); err != nil {
			t.Fatalf("query root_task_id for %s: %v", tc.id, err)
		}
		if got != tc.wantRoot {
			t.Fatalf("task %s root_task_id = %q, want %q", tc.id, got, tc.wantRoot)
		}
	}
}
