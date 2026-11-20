package db

import (
	"database/sql"
	"embed"
	"fmt"
	"sort"
	"strings"
	"time"

	_ "github.com/go-sql-driver/mysql"
)

//go:embed migrations/*.sql
var migrations embed.FS

func Open(dsn string) (*sql.DB, error) {
	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetConnMaxLifetime(5 * time.Minute)
	db.SetMaxOpenConns(15)
	db.SetMaxIdleConns(5)
	for i := 0; i < 30; i++ {
		if err = db.Ping(); err == nil {
			break
		}
		time.Sleep(time.Second)
	}
	if err != nil {
		return nil, fmt.Errorf("mysql ping: %w", err)
	}
	if err := migrate(db); err != nil {
		return nil, err
	}
	return db, nil
}

func migrate(db *sql.DB) error {
	if _, err := db.Exec(`
CREATE TABLE IF NOT EXISTS schema_migrations (
    migration_name VARCHAR(255) PRIMARY KEY,
    applied_at TIMESTAMP(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6)
)`); err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	// Versions before schema_migrations existed were executed on every startup.
	// Bootstrap their history from the schema that is already present so an
	// existing development database is not asked to ADD the same columns again.
	if err := bootstrapLegacyMigrationHistory(db); err != nil {
		return err
	}

	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return err
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })

	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".sql") {
			continue
		}

		var applied int
		if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE migration_name=?`, e.Name()).Scan(&applied); err != nil {
			return fmt.Errorf("check migration %s: %w", e.Name(), err)
		}
		if applied > 0 {
			continue
		}

		b, err := migrations.ReadFile("migrations/" + e.Name())
		if err != nil {
			return err
		}
		if _, err := db.Exec(string(b)); err != nil {
			return fmt.Errorf("migration %s: %w", e.Name(), err)
		}
		if _, err := db.Exec(`INSERT INTO schema_migrations (migration_name) VALUES (?)`, e.Name()); err != nil {
			return fmt.Errorf("record migration %s: %w", e.Name(), err)
		}
	}
	return nil
}

func bootstrapLegacyMigrationHistory(db *sql.DB) error {
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM schema_migrations`).Scan(&count); err != nil {
		return fmt.Errorf("count schema migrations: %w", err)
	}
	if count > 0 {
		return nil
	}

	// A fresh database has no legacy schema; normal migration execution should
	// start at 001. An existing database created by older builds has users.
	usersExists, err := tableExists(db, "users")
	if err != nil {
		return err
	}
	if !usersExists {
		return nil
	}

	for _, name := range []string{
		"001_init.sql",
		"002_research_auth.sql",
		"003_document_layout.sql",
		"004_classification_experiments.sql",
		"005_corpus_intake.sql",
		"006_page_extraction_diagnostics.sql",
	} {
		if _, err := db.Exec(`INSERT IGNORE INTO schema_migrations (migration_name) VALUES (?)`, name); err != nil {
			return fmt.Errorf("bootstrap migration %s: %w", name, err)
		}
	}

	jobsExists, err := tableExists(db, "multimodal_experiment_jobs")
	if err != nil {
		return err
	}
	if jobsExists {
		if _, err := db.Exec(`INSERT IGNORE INTO schema_migrations (migration_name) VALUES ('007_multimodal_async_jobs.sql')`); err != nil {
			return fmt.Errorf("bootstrap migration 007: %w", err)
		}
	}

	nextRetryExists, err := columnExists(db, "multimodal_experiment_jobs", "next_retry_at")
	if err != nil {
		return err
	}
	if nextRetryExists {
		if _, err := db.Exec(`INSERT IGNORE INTO schema_migrations (migration_name) VALUES ('008_multimodal_quota_pause.sql')`); err != nil {
			return fmt.Errorf("bootstrap migration 008: %w", err)
		}
	}

	geminiFileExists, err := columnExists(db, "multimodal_experiment_jobs", "gemini_file_name")
	if err != nil {
		return err
	}
	if geminiFileExists {
		if _, err := db.Exec(`INSERT IGNORE INTO schema_migrations (migration_name) VALUES ('009_multimodal_transient_backoff.sql')`); err != nil {
			return fmt.Errorf("bootstrap migration 009: %w", err)
		}
	}

	return nil
}

func tableExists(db *sql.DB, table string) (bool, error) {
	var count int
	err := db.QueryRow(`
SELECT COUNT(*)
FROM information_schema.tables
WHERE table_schema = DATABASE() AND table_name = ?`, table).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check table %s: %w", table, err)
	}
	return count > 0, nil
}

func columnExists(db *sql.DB, table, column string) (bool, error) {
	var count int
	err := db.QueryRow(`
SELECT COUNT(*)
FROM information_schema.columns
WHERE table_schema = DATABASE() AND table_name = ? AND column_name = ?`, table, column).Scan(&count)
	if err != nil {
		return false, fmt.Errorf("check column %s.%s: %w", table, column, err)
	}
	return count > 0, nil
}
