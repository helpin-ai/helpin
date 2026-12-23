//go:build integration

package repository

import (
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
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
	t.Run("widget email challenge", func(t *testing.T) { checkVerificationReservations(t, db) })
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

func checkVerificationReservations(t *testing.T, db *gorm.DB) {
	t.Helper()
	workspace, id, session := uuid.NewString(), uuid.NewString(), uuid.NewString()
	for _, sql := range []string{
		"CREATE TABLE workspaces(id uuid PRIMARY KEY)",
		"CREATE TABLE ai_message_processing(id uuid PRIMARY KEY, workspace_id uuid, conversation_id uuid, source_message_id uuid, reply_message_id uuid, status text, attempts integer, updated_at timestamptz)",
		"CREATE TABLE support_conversations(id uuid PRIMARY KEY, workspace_id uuid, channel text, merged_into_id uuid, anonymized_at timestamptz, deleted_at timestamptz, customer_email text, anonymous_id text)",
		"CREATE TABLE support_widget_sessions(id uuid PRIMARY KEY, workspace_id uuid, conversation_id uuid, created_at timestamptz, customer_email text, anonymous_id text, session_token text, revoked_at timestamptz)",
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	var err error
	for range 2 {
		for _, name := range []string{"20261223190000000000_widget_email_verification.sql", "20261223220000000000_support_ai_email_verification.sql"} {
			raw, err := os.ReadFile("../dbmigrate/sql/" + name)
			if err != nil {
				t.Fatal(err)
			}
			if err = db.Exec(string(raw)).Error; err != nil {
				t.Fatal(err)
			}
		}
	}
	if err = db.Exec("INSERT INTO workspaces VALUES (?)", workspace).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO support_conversations (id,workspace_id,channel) VALUES (?,?,'widget')", id, workspace).Error; err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("INSERT INTO support_widget_sessions (id,workspace_id,conversation_id,created_at) VALUES (?,?,?,now())", session, workspace, id).Error; err != nil {
		t.Fatal(err)
	}
	r := NewSupportConversationRepository(db)
	now := time.Now().UTC()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := r.ChangeVerification(t.Context(), workspace, id, func(tx *gorm.DB, v *VerificationContext) error {
				ok, err := ReserveVerificationSend(tx, workspace, "one-address", now)
				if err != nil {
					return err
				}
				if ok {
					v.Proof = model.SupportEmailVerification{ConversationID: id, WorkspaceID: workspace, SessionID: session, RequestID: uuid.NewString(), RecipientKey: "one-address", State: "sent", Sends: 1, RequestedAt: now, ExpiresAt: now.Add(time.Minute)}
				}
				v.Proof.Attempts++
				return nil
			})
			if err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	var n int64
	if err := db.Model(&model.SupportVerificationSend{}).Count(&n).Error; err != nil || n != 1 {
		t.Fatalf("expected one reservation: %d %v", n, err)
	}
	v, err := r.VerificationForConversation(t.Context(), workspace, id, false)
	if err != nil || v.Proof.Attempts != 8 {
		t.Fatalf("lost an attempt: %v", err)
	}
	t.Run("one continuation across replicas", func(t *testing.T) {
		run, source := uuid.NewString(), uuid.NewString()
		c, p := v.Conversation, v.Proof
		c.AIActiveRunID, c.LastPublicMessageID = &run, &source
		c.Status = "open"
		p.AIRunID, p.AISourceMessageID, p.VerifiedAt, p.State = &run, &source, &now, "verified"
		if err := db.Save(&p).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("INSERT INTO ai_message_processing(id,workspace_id,conversation_id,source_message_id,status) VALUES(?,?,?,?,'completed')", uuid.NewString(), workspace, id, source).Error; err != nil {
			t.Fatal(err)
		}
		queue := NewAIMessageProcessingRepository(db)
		if ok, err := queue.QueueVerificationResult(t.Context(), &c, p); err != nil || !ok {
			t.Fatalf("queue: %v / %v", ok, err)
		}
		var claimed atomic.Int32
		for range 8 {
			wg.Go(func() {
				row, err := queue.ClaimVerifiedQuestion(t.Context(), workspace, id, source)
				if err != nil {
					t.Error(err)
				}
				if row != nil && row.SourceMessageID == source && row.Status == "processing" {
					claimed.Add(1)
				}
			})
		}
		wg.Wait()
		if claimed.Load() != 1 {
			t.Fatalf("claimed %d times", claimed.Load())
		}
	})
	for _, table := range []string{"support_conversations", "support_widget_sessions"} {
		if err := db.Save(&v.Proof).Error; err != nil {
			t.Fatal(err)
		}
		for _, address := range []any{"changed@recipient.test", nil} {
			if err := db.Table(table).Where("workspace_id = ?", workspace).Update("customer_email", address).Error; err != nil {
				t.Fatal(err)
			}
		}
		if err := db.Model(&model.SupportEmailVerification{}).Count(&n).Error; err != nil || n != 0 {
			t.Fatalf("restoring an address on %s restored its old proof: %d %v", table, n, err)
		}
		if err := db.Model(&model.SupportVerificationSend{}).Count(&n).Error; err != nil || n != 1 {
			t.Fatalf("identity edit cleared the rate limit: %d %v", n, err)
		}
	}
}
