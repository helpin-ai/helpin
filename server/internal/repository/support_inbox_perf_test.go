package repository

import (
	"context"
	"testing"
	"time"

	"github.com/alicebob/miniredis/v2"
	"github.com/redis/go-redis/v9"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func setupWidgetActivityTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	schema := []string{
		`CREATE TABLE support_conversations (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			crm_contact_id TEXT,
			anonymous_id TEXT
		)`,
		`CREATE TABLE support_widget_sessions (
			id TEXT PRIMARY KEY,
			workspace_id TEXT NOT NULL,
			session_token TEXT NOT NULL,
			anonymous_id TEXT,
			conversation_id TEXT,
			revoked_at DATETIME,
			last_active_at DATETIME,
			updated_at DATETIME
		)`,
	}
	for _, stmt := range schema {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatalf("create schema: %v", err)
		}
	}
	return db
}

func TestTouchActivityByTokenThrottlesRecentWrites(t *testing.T) {
	db := setupWidgetActivityTestDB(t)
	repo := NewSupportInboxSessionRepository(db)
	ctx := context.Background()

	if err := db.Exec(`INSERT INTO support_widget_sessions (id, workspace_id, session_token) VALUES ('s1', 'ws1', 'tok1')`).Error; err != nil {
		t.Fatal(err)
	}

	// First touch on NULL last_active_at must populate it.
	if err := repo.TouchActivityByToken(ctx, "tok1"); err != nil {
		t.Fatalf("first touch: %v", err)
	}
	var first time.Time
	if err := db.Raw(`SELECT last_active_at FROM support_widget_sessions WHERE id = 's1'`).Scan(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first.IsZero() {
		t.Fatal("expected first touch to set last_active_at")
	}

	// Second touch within widgetActivityTouchMinInterval must be a no-op.
	recent := time.Now().UTC().Add(-10 * time.Second).Truncate(time.Second)
	if err := db.Exec(`UPDATE support_widget_sessions SET last_active_at = ? WHERE id = 's1'`, recent).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.TouchActivityByToken(ctx, "tok1"); err != nil {
		t.Fatalf("recent touch: %v", err)
	}
	var afterRecent time.Time
	if err := db.Raw(`SELECT last_active_at FROM support_widget_sessions WHERE id = 's1'`).Scan(&afterRecent).Error; err != nil {
		t.Fatal(err)
	}
	if !afterRecent.Equal(recent) {
		t.Fatalf("expected recent touch to be throttled: got %v, want %v", afterRecent, recent)
	}

	// Touch after last_active_at is older than widgetActivityTouchMinInterval must advance it.
	stale := time.Now().UTC().Add(-2 * widgetActivityTouchMinInterval).Truncate(time.Second)
	if err := db.Exec(`UPDATE support_widget_sessions SET last_active_at = ? WHERE id = 's1'`, stale).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.TouchActivityByToken(ctx, "tok1"); err != nil {
		t.Fatalf("stale touch: %v", err)
	}
	var afterStale time.Time
	if err := db.Raw(`SELECT last_active_at FROM support_widget_sessions WHERE id = 's1'`).Scan(&afterStale).Error; err != nil {
		t.Fatal(err)
	}
	if !afterStale.After(stale) {
		t.Fatalf("expected stale touch to advance last_active_at: got %v, stale %v", afterStale, stale)
	}
}

func TestGetLatestActivityByContactIDMatchesConversationAndAnonymousID(t *testing.T) {
	db := setupWidgetActivityTestDB(t)
	repo := NewSupportInboxSessionRepository(db)
	ctx := context.Background()

	older := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	newer := time.Date(2026, 12, 15, 12, 30, 0, 0, time.UTC)
	otherWorkspace := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)

	if err := db.Exec(`INSERT INTO support_conversations (id, workspace_id, crm_contact_id, anonymous_id) VALUES
		('c1', 'ws1', 'contact1', 'anon1'),
		('c2', 'ws2', 'contact1', 'anon1')`).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`INSERT INTO support_widget_sessions (id, workspace_id, session_token, anonymous_id, conversation_id, last_active_at) VALUES
		('s-conv', 'ws1', 't1', 'other-anon', 'c1', ?),
		('s-anon', 'ws1', 't2', 'anon1', NULL, ?),
		('s-other-ws', 'ws2', 't3', 'anon1', 'c2', ?)`, older, newer, otherWorkspace).Error; err != nil {
		t.Fatal(err)
	}

	got, err := repo.GetLatestActivityByContactID(ctx, "ws1", "contact1")
	if err != nil {
		t.Fatalf("GetLatestActivityByContactID: %v", err)
	}
	if got == nil || !got.Equal(newer) {
		t.Fatalf("GetLatestActivityByContactID = %v, want %v", got, newer)
	}
}

func TestTouchActivityForSessionUsesRedisWriteBehind(t *testing.T) {
	mr := miniredis.RunT(t)
	rdb := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	defer rdb.Close()

	db := setupWidgetActivityTestDB(t)
	repo := NewSupportInboxSessionRepository(db)
	repo.SetRedisClient(rdb)
	ctx := context.Background()

	if err := db.Exec(`INSERT INTO support_widget_sessions (id, workspace_id, session_token, anonymous_id) VALUES ('s1', 'ws1', 'tok1', 'anon1')`).Error; err != nil {
		t.Fatal(err)
	}

	// First touch writes to Redis AND flushes to SQL (SetNX succeeds).
	if err := repo.TouchActivityForSession(ctx, "tok1", "ws1", "anon1"); err != nil {
		t.Fatalf("first touch: %v", err)
	}
	var flushed time.Time
	if err := db.Raw(`SELECT last_active_at FROM support_widget_sessions WHERE id = 's1'`).Scan(&flushed).Error; err != nil {
		t.Fatal(err)
	}
	if flushed.IsZero() {
		t.Fatal("expected first touch to flush last_active_at to SQL")
	}

	// Overwrite SQL with an older timestamp; second touch within 5m must NOT hit SQL
	// because Redis SetNX throttle key is held, yet GetLatestActivityByAnonymousID returns Redis value.
	oldSQL := time.Now().UTC().Add(-2 * time.Hour).Truncate(time.Second)
	if err := db.Exec(`UPDATE support_widget_sessions SET last_active_at = ? WHERE id = 's1'`, oldSQL).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.TouchActivityForSession(ctx, "tok1", "ws1", "anon1"); err != nil {
		t.Fatalf("second touch: %v", err)
	}
	var stillOld time.Time
	if err := db.Raw(`SELECT last_active_at FROM support_widget_sessions WHERE id = 's1'`).Scan(&stillOld).Error; err != nil {
		t.Fatal(err)
	}
	if !stillOld.Equal(oldSQL) {
		t.Fatalf("expected second touch to skip SQL flush via Redis throttle: got %v, want %v", stillOld, oldSQL)
	}

	got, err := repo.GetLatestActivityByAnonymousID(ctx, "ws1", "anon1")
	if err != nil {
		t.Fatalf("GetLatestActivityByAnonymousID: %v", err)
	}
	if got == nil || !got.After(oldSQL) {
		t.Fatalf("expected GetLatestActivityByAnonymousID to return fresher Redis timestamp, got %v (oldSQL=%v)", got, oldSQL)
	}
}
