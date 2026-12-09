package uccalendar

import (
	"fmt"

	"github.com/codigos-cruzados/chatisimo/internal/platform/db"
	"github.com/codigos-cruzados/chatisimo/internal/uccalendar/internal/store"
)

// MigrationSource returns the goose source of schema uccalendar for db.Migrate and pgtest.
func MigrationSource() (*db.GooseSource, error) {
	files, err := store.Migrations()
	if err != nil {
		return nil, fmt.Errorf("uccalendar migrations: %w", err)
	}

	source, err := db.NewGooseSource("uccalendar", files)
	if err != nil {
		return nil, fmt.Errorf("uccalendar migrations: %w", err)
	}

	return source, nil
}
