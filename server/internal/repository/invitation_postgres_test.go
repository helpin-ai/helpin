package repository

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestInvitationAttemptConcurrency(t *testing.T) {
	dsn := os.Getenv("INVITATION_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires a fresh disposable PostgreSQL database")
	}
	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	pool.SetMaxOpenConns(8)
	sql, err := os.ReadFile("../dbmigrate/sql/202612140001_invitation_attempts.sql")
	if err != nil {
		t.Fatal(err)
	}
	id := uuid.NewString()
	for _, stmt := range []string{"CREATE TABLE users (id uuid PRIMARY KEY)", string(sql)} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Exec("INSERT INTO users (id) VALUES (?)", id).Error; err != nil {
		t.Fatal(err)
	}
	var admitted atomic.Int32
	var wg sync.WaitGroup
	for range 32 {
		wg.Go(func() {
			ok, err := NewInvitationRepository(db).ReserveAttempt(context.Background(), id, 10, 25)
			if err != nil {
				t.Error(err)
			} else if ok {
				admitted.Add(1)
			}
		})
	}
	wg.Wait()
	if admitted.Load() != 10 {
		t.Fatalf("admitted %d requests, want 10", admitted.Load())
	}
}
