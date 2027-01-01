package postgres

import (
	"context"
	"testing"
)

func TestOpenPoolRejectsEmptyURL(t *testing.T) {
	pool, err := OpenPool(context.Background(), "   ")
	if err == nil {
		t.Fatal("OpenPool() error = nil, want an error for an empty URL")
	}
	if pool != nil {
		t.Fatal("OpenPool() returned a non-nil pool for an empty URL")
	}
}

func TestOpenPoolRejectsMalformedURL(t *testing.T) {
	pool, err := OpenPool(context.Background(), "postgres://user:pass@%zz/db")
	if err == nil {
		t.Fatal("OpenPool() error = nil, want an error for a malformed URL")
	}
	if pool != nil {
		t.Fatal("OpenPool() returned a non-nil pool for a malformed URL")
	}
}

func TestRunMigrationsRejectsEmptyURL(t *testing.T) {
	if err := RunMigrations(context.Background(), " "); err == nil {
		t.Fatal("RunMigrations() error = nil, want an error for an empty URL")
	}
}

func TestNewReturnsStore(t *testing.T) {
	if store := New(nil); store == nil {
		t.Fatal("New(nil) returned nil")
	}
}
