package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/joho/godotenv"

	"github.com/mjb-group/mjb-connect/internal/platform/database"
)

const (
	migrationsDir = "migrations"
	initialSchema = "202612250001_initial_schema"
)

type Migration struct {
	Version  string
	UpFile   string
	DownFile string
}

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Migration error:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) < 2 {
		return errors.New("usage: go run ./cmd/migrate [baseline|up|down|status]")
	}
	_ = godotenv.Load()
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return errors.New("DATABASE_URL is required")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	pool, err := database.Connect(ctx, databaseURL)
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := ensureMigrationTable(ctx, pool); err != nil {
		return err
	}
	switch os.Args[1] {
	case "baseline":
		return baseline(ctx, pool)
	case "up":
		return migrateUp(ctx, pool)
	case "down":
		return migrateDown(ctx, pool)
	case "status":
		return migrationStatus(ctx, pool)
	default:
		return fmt.Errorf("unknown command %q: use baseline, up, down or status", os.Args[1])
	}
}

func ensureMigrationTable(ctx context.Context, pool *pgxpool.Pool) error {
	_, err := pool.Exec(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version VARCHAR(150) PRIMARY KEY,
			applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
		)
	`)
	return err
}

func loadMigrations() ([]Migration, error) {
	files, err := filepath.Glob(filepath.Join(migrationsDir, "*.up.sql"))
	if err != nil {
		return nil, err
	}
	var migrations []Migration
	for _, file := range files {
		name := filepath.Base(file)
		version := strings.TrimSuffix(name, ".up.sql")
		downFile := filepath.Join(migrationsDir, version+".down.sql")
		if _, err := os.Stat(downFile); err != nil {
			return nil, fmt.Errorf("missing down migration for %s", version)
		}
		migrations = append(migrations, Migration{Version: version, UpFile: file, DownFile: downFile})
	}
	sort.Slice(migrations, func(i, j int) bool { return migrations[i].Version < migrations[j].Version })
	return migrations, nil
}

func baseline(ctx context.Context, pool *pgxpool.Pool) error {
	var exists bool
	err := pool.QueryRow(ctx, `SELECT to_regclass('public.organizations') IS NOT NULL`).Scan(&exists)
	if err != nil {
		return err
	}
	if !exists {
		return errors.New("organizations table not found; cannot baseline initial schema")
	}
	_, err = pool.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1) ON CONFLICT (version) DO NOTHING`, initialSchema)
	if err != nil {
		return err
	}
	fmt.Println("Baseline recorded:", initialSchema)
	return nil
}

func isApplied(ctx context.Context, pool *pgxpool.Pool, version string) (bool, error) {
	var exists bool
	err := pool.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM schema_migrations WHERE version = $1)`, version).Scan(&exists)
	return exists, err
}

func executeSQL(ctx context.Context, tx pgx.Tx, file string) error {
	content, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	_, err = tx.Conn().PgConn().Exec(ctx, string(content)).ReadAll()
	return err
}

func migrateUp(ctx context.Context, pool *pgxpool.Pool) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	appliedCount := 0
	for _, migration := range migrations {
		applied, err := isApplied(ctx, pool, migration.Version)
		if err != nil {
			return err
		}
		if applied {
			fmt.Println("Already applied:", migration.Version)
			continue
		}
		tx, err := pool.Begin(ctx)
		if err != nil {
			return err
		}
		if err := executeSQL(ctx, tx, migration.UpFile); err != nil {
			_ = tx.Rollback(ctx)
			return fmt.Errorf("apply %s: %w", migration.Version, err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES ($1)`, migration.Version)
		if err != nil {
			_ = tx.Rollback(ctx)
			return err
		}
		if err := tx.Commit(ctx); err != nil {
			return err
		}
		fmt.Println("Applied:", migration.Version)
		appliedCount++
	}
	if appliedCount == 0 {
		fmt.Println("Database is up to date.")
	}
	return nil
}

func migrateDown(ctx context.Context, pool *pgxpool.Pool) error {
	var version string
	err := pool.QueryRow(ctx, `
		SELECT version FROM schema_migrations
		ORDER BY applied_at DESC, version DESC LIMIT 1
	`).Scan(&version)
	if errors.Is(err, pgx.ErrNoRows) {
		fmt.Println("No migrations to reverse.")
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.HasPrefix(version, "202612250001") &&
		!strings.HasPrefix(version, "202612250002") &&
		!strings.HasPrefix(version, "202612250003") &&
		!strings.HasPrefix(version, "202612250004") &&
		!strings.HasPrefix(version, "202612250005") &&
		!strings.HasPrefix(version, "202612250006") &&
		!strings.HasPrefix(version, "202612250007") &&
		!strings.HasPrefix(version, "202612250008") &&
		!strings.HasPrefix(version, "202612250009") &&
		!strings.HasPrefix(version, "202612250010") &&
		!strings.HasPrefix(version, "202612250011") &&
		!strings.HasPrefix(version, "202612250012") {
		return fmt.Errorf("unexpected migration version: %s", version)
	}
	file := filepath.Join(migrationsDir, version+".down.sql")
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	if err := executeSQL(ctx, tx, file); err != nil {
		_ = tx.Rollback(ctx)
		return fmt.Errorf("reverse %s: %w", version, err)
	}
	_, err = tx.Exec(ctx, `DELETE FROM schema_migrations WHERE version = $1`, version)
	if err != nil {
		_ = tx.Rollback(ctx)
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return err
	}
	fmt.Println("Reversed:", version)
	return nil
}

func migrationStatus(ctx context.Context, pool *pgxpool.Pool) error {
	migrations, err := loadMigrations()
	if err != nil {
		return err
	}
	for _, migration := range migrations {
		applied, err := isApplied(ctx, pool, migration.Version)
		if err != nil {
			return err
		}
		status := "PENDING"
		if applied {
			status = "APPLIED"
		}
		fmt.Printf("%-45s %s\n", migration.Version, status)
	}
	return nil
}
