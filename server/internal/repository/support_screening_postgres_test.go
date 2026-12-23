//go:build integration

package repository

import (
	"net/url"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/dbmigrate"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// This check only needs a disposable PostgreSQL schema. It exercises the real
// concurrent indexes and the transaction lock without requiring any provider.
func TestScreeningPostgresBurst(t *testing.T) {
	dsn := os.Getenv("SUPPORT_SCREENING_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set SUPPORT_SCREENING_TEST_DATABASE_URL to a disposable database with CREATE SCHEMA")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := admin.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	schema := "screening_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := admin.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := admin.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
	}()
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	query := u.Query()
	query.Set("search_path", schema)
	u.RawQuery = query.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	sqlDB, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer sqlDB.Close()
	run := func(sql string) {
		t.Helper()
		if _, err := sqlDB.ExecContext(t.Context(), sql); err != nil {
			t.Fatal(err)
		}
	}
	run("CREATE TABLE jev_decision_attempts(feature TEXT)")
	run("CREATE TABLE support_messages(id uuid PRIMARY KEY DEFAULT gen_random_uuid(), workspace_id uuid, conversation_id uuid, sender_type text, metadata jsonb, created_at timestamptz, deleted_at timestamptz, is_internal boolean DEFAULT false)")
	for range 2 {
		for _, file := range []string{"20261223170000000000_support_screening.sql", "20261223170100000000_support_screening_indexes.sql"} {
			raw, err := os.ReadFile("../dbmigrate/sql/" + file)
			if err != nil {
				t.Fatal(err)
			}
			migration := dbmigrate.Migration{SQL: string(raw)}
			if !migration.NoTransaction() {
				run(migration.SQL)
				continue
			}
			statements, err := migration.NonTransactionalStatements()
			if err != nil {
				t.Fatal(err)
			}
			for _, statement := range statements {
				run(statement)
			}
		}
	}
	run("INSERT INTO jev_decision_attempts VALUES ('icon_selection'), ('support_screening')")
	workspace, conv := uuid.NewString(), uuid.NewString()
	ctx := t.Context()
	start := make(chan struct{})
	var workers sync.WaitGroup
	const count = 8
	results := make(chan error, count)
	for range count {
		workers.Add(1)
		go func() {
			defer workers.Done()
			<-start
			results <- db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				d := model.SupportScreeningDecision{Action: model.ScreeningReview, Reason: "restricted_request", Version: 1, Bucket: "same-chat"}
				if err := CheckSubmissionBurst(ctx, tx, workspace, &d, 1); err != nil {
					return err
				}
				m := model.SupportMessage{}
				if err := m.SetScreeningDecision(d); err != nil {
					return err
				}
				return tx.Exec("INSERT INTO support_messages(workspace_id,conversation_id,sender_type,metadata,created_at) VALUES (?,?,'customer',?::jsonb,clock_timestamp())", workspace, conv, m.Metadata).Error
			})
		}()
	}
	close(start)
	workers.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Fatal(err)
		}
	}
	var repeated int
	if err := sqlDB.QueryRowContext(ctx, "SELECT COUNT(*) FROM support_messages WHERE metadata->'support_screening'->>'reason'='repeated_submission'").Scan(&repeated); err != nil || repeated != count-1 {
		t.Fatalf("concurrent repeats=%d: %v", repeated, err)
	}
	for _, test := range []struct {
		ws   string
		want bool
	}{{workspace, true}, {uuid.NewString(), false}} {
		source := &model.SupportMessage{WorkspaceID: test.ws, ConversationID: conv, CreatedAt: time.Now().UTC().Add(-time.Hour)}
		if got, err := NewSupportMessageRepository(db).ScreeningInterrupted(ctx, source); err != nil || got != test.want {
			t.Fatalf("want interrupted=%t, got %t: %v", test.want, got, err)
		}
	}
}
