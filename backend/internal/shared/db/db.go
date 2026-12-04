package db

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"bossdesk/migrations"
)

// Dialect represents the active SQL database engine.
type Dialect string

const (
	DialectSQLite   Dialect = "sqlite"
	DialectPostgres Dialect = "postgres"
)

// Executor abstracts *sql.DB and *sql.Tx so repositories operate identically inside or outside transactions.
type Executor interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type txCtxKey struct{}
type postCommitCtxKey struct{}

type postCommitHooks struct {
	fns []func()
}

// RegisterPostCommit registers a callback to run only after the surrounding WithTx commits.
// When called outside a transaction, fn runs immediately.
func RegisterPostCommit(ctx context.Context, fn func()) {
	if fn == nil {
		return
	}
	if hooks, ok := ctx.Value(postCommitCtxKey{}).(*postCommitHooks); ok && hooks != nil {
		hooks.fns = append(hooks.fns, fn)
		return
	}
	fn()
}

// Database wraps the underlying connection pool and dialect metadata.
type Database struct {
	SQL     *sql.DB
	Dialect Dialect
}

// Open initializes either a PostgreSQL (Neon/Supabase compatible) or SQLite database connection.
func Open(driver, dsn string) (*Database, error) {
	switch Dialect(driver) {
	case DialectPostgres:
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			return nil, fmt.Errorf("parse postgres dsn: %w", err)
		}
		// Simple protocol avoids prepared-statement conflicts under PgBouncer transaction pooling (Neon/Supabase).
		cfg.DefaultQueryExecMode = pgx.QueryExecModeSimpleProtocol
		sqlDB := stdlib.OpenDB(*cfg)
		sqlDB.SetMaxOpenConns(20)
		sqlDB.SetMaxIdleConns(5)
		sqlDB.SetConnMaxLifetime(30 * time.Minute)
		if err := sqlDB.Ping(); err != nil {
			_ = sqlDB.Close()
			return nil, fmt.Errorf("ping postgres: %w", err)
		}
		return &Database{SQL: sqlDB, Dialect: DialectPostgres}, nil

	case DialectSQLite:
		if dsn != ":memory:" && !strings.HasPrefix(dsn, "file:") {
			if dir := filepath.Dir(dsn); dir != "" && dir != "." {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					return nil, fmt.Errorf("create sqlite dir: %w", err)
				}
			}
		}
		sqlDB, err := sql.Open("sqlite", dsn)
		if err != nil {
			return nil, fmt.Errorf("open sqlite: %w", err)
		}
		// SQLite supports one writer at a time; single connection + busy_timeout prevents SQLITE_BUSY under concurrency.
		sqlDB.SetMaxOpenConns(1)
		pragmas := []string{
			"PRAGMA foreign_keys = ON;",
			"PRAGMA journal_mode = WAL;",
			"PRAGMA busy_timeout = 5000;",
			"PRAGMA synchronous = NORMAL;",
		}
		for _, p := range pragmas {
			if _, err := sqlDB.Exec(p); err != nil {
				_ = sqlDB.Close()
				return nil, fmt.Errorf("apply sqlite pragma %q: %w", p, err)
			}
		}
		return &Database{SQL: sqlDB, Dialect: DialectSQLite}, nil

	default:
		return nil, fmt.Errorf("unsupported database driver: %s", driver)
	}
}

// Close closes the underlying database pool.
func (d *Database) Close() error {
	if d == nil || d.SQL == nil {
		return nil
	}
	return d.SQL.Close()
}

// Migrate runs embedded goose migrations for the active dialect.
func (d *Database) Migrate() error {
	goose.SetBaseFS(migrations.FS)
	var gooseDialect, subDir string
	switch d.Dialect {
	case DialectPostgres:
		gooseDialect = "postgres"
		subDir = "postgres"
	case DialectSQLite:
		gooseDialect = "sqlite3"
		subDir = "sqlite"
	default:
		return fmt.Errorf("unsupported migration dialect: %s", d.Dialect)
	}
	if err := goose.SetDialect(gooseDialect); err != nil {
		return fmt.Errorf("set goose dialect: %w", err)
	}
	if err := goose.Up(d.SQL, subDir); err != nil {
		return fmt.Errorf("run migrations (%s): %w", subDir, err)
	}
	return nil
}

// Executor returns the active *sql.Tx from context if present, otherwise the *sql.DB pool.
func (d *Database) Executor(ctx context.Context) Executor {
	if tx, ok := ctx.Value(txCtxKey{}).(*sql.Tx); ok && tx != nil {
		return tx
	}
	return d.SQL
}

// WithTx executes fn inside a database transaction, reusing any ambient transaction in ctx.
func (d *Database) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	if existing, ok := ctx.Value(txCtxKey{}).(*sql.Tx); ok && existing != nil {
		return fn(ctx)
	}
	tx, err := d.SQL.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	hooks := &postCommitHooks{}
	txCtx := context.WithValue(ctx, txCtxKey{}, tx)
	txCtx = context.WithValue(txCtx, postCommitCtxKey{}, hooks)
	if err := fn(txCtx); err != nil {
		_ = tx.Rollback()
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit tx: %w", err)
	}
	for _, hook := range hooks.fns {
		hook()
	}
	return nil
}

// Rebind converts '?' placeholders into '$1, $2, ...' when running against PostgreSQL.
func (d *Database) Rebind(query string) string {
	if d.Dialect != DialectPostgres {
		return query
	}
	var b strings.Builder
	b.Grow(len(query) + 16)
	argIdx := 1
	inSingleQuote := false
	for i := 0; i < len(query); i++ {
		ch := query[i]
		if ch == '\'' {
			inSingleQuote = !inSingleQuote
			b.WriteByte(ch)
			continue
		}
		if ch == '?' && !inSingleQuote {
			b.WriteByte('$')
			b.WriteString(strconv.Itoa(argIdx))
			argIdx++
			continue
		}
		b.WriteByte(ch)
	}
	return b.String()
}

// NewID generates a time-ordered UUIDv7 string suitable for both PostgreSQL and SQLite primary keys.
func NewID() string {
	id, err := uuid.NewV7()
	if err != nil {
		return uuid.NewString()
	}
	return id.String()
}

// NowMs returns the current UTC time in Unix milliseconds.
func NowMs() int64 {
	return time.Now().UTC().UnixMilli()
}
