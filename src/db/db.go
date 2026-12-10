// Package db opens the existing www database.
//
// The binary is a low-memory single process, so the pool is capped at db.pool.maxSize (30 by default,
// Play's setting) and idle connections are kept rather than churned. Nothing here runs DDL: the schema
// belongs to the legacy database and the production dump owns the data. AutoMigrate would add columns,
// rename nothing back, and can drop what it considers stale — so Open never calls it, and db_test.go
// pins the schema fingerprint so an accidental migration cannot slip in.
package db

import (
	"context"
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"time"

	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlog "gorm.io/gorm/logger"

	"strategyboard/src/config"
)

// Open connects with the DSN from the configuration.
func Open(c config.Config) (*gorm.DB, error) {
	dsn, err := c.DSN()
	if err != nil {
		return nil, err
	}
	g, err := gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: gormlog.New(log.New(os.Stderr, "", log.LstdFlags), gormlog.Config{
			SlowThreshold:             500 * time.Millisecond,
			LogLevel:                  gormlog.Warn,
			IgnoreRecordNotFoundError: true,
		}),
	})
	if err != nil {
		return nil, fmt.Errorf("db: open %s: %w", c.DB, err)
	}
	sqlDB, err := g.DB()
	if err != nil {
		return nil, fmt.Errorf("db: pool: %w", err)
	}
	size := c.DBPoolSize
	if size < 1 {
		size = 1
	}
	sqlDB.SetMaxOpenConns(size)
	sqlDB.SetMaxIdleConns(size / 2)
	sqlDB.SetConnMaxLifetime(time.Hour)
	return g, nil
}

// Transaction runs fn in one transaction, rolling back on any error. Handlers use this instead of
// nesting transactions: Play's JPA.withTransaction rebinds and closes the outer EntityManager, and the
// Go equivalent (a nested gorm.Transaction) commits the inner one and leaves the outer open.
func Transaction(g *gorm.DB, fn func(tx *gorm.DB) error) error {
	tx := g.Begin()
	if tx.Error != nil {
		return tx.Error
	}
	err := fn(tx)
	if err != nil {
		if rb := tx.Rollback(); rb.Error != nil {
			return fmt.Errorf("db: %w (rollback: %v)", err, rb.Error)
		}
		return err
	}
	return tx.Commit().Error
}

// SchemaFingerprint hashes the column set of every table in the database (name, type, default). It is
// a guard, not a migration: a handler that changes the schema changes this hash, which is what the
// no-DDL test asserts. Column-level facts are enough — AutoMigrate's damage is added or dropped columns.
func SchemaFingerprint(ctx context.Context, g *gorm.DB) (string, error) {
	var columns []string
	if err := g.WithContext(ctx).Raw(
		`SELECT CONCAT(table_name, '.', column_name, '.', data_type, '.', IFNULL(column_default, ''))
		   FROM information_schema.columns
		  WHERE table_schema = DATABASE()
		  ORDER BY table_name, ordinal_position`,
	).Scan(&columns).Error; err != nil {
		return "", fmt.Errorf("db: schema: %w", err)
	}
	h := sha256.New()
	for _, column := range columns {
		// The hash of a schema is the answer, not the write: sha256 never fails.
		_, _ = fmt.Fprintf(h, "%s\n", column)
	}
	return fmt.Sprintf("%x", h.Sum(nil)), nil
}
