package dbmigrate

import (
	"testing"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestExistingSlackMemberNotificationDefaults(t *testing.T) {
	migrations, err := loadMigrations()
	if err != nil {
		t.Fatal(err)
	}
	var migrationSQL string
	for _, migration := range migrations {
		if migration.Name == "slack_existing_member_notification_defaults" {
			migrationSQL = migration.SQL
		}
	}
	if migrationSQL == "" {
		t.Fatal("missing existing Slack member defaults migration")
	}
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	connection, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := connection.Close(); err != nil {
			t.Error(err)
		}
	})
	if err := db.Exec(`CREATE TABLE slack_members (
		account_id text, user_id text, notify_assignments boolean,
		notify_mentions boolean, notify_categories text
	)`).Error; err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name        string
		account     string
		assignments bool
		mentions    bool
		overrides   string
	}{
		{"legacy defaults", "workspace-a-install", false, false, `{}`},
		{"mixed defaults", "workspace-b-install", true, false, `{}`},
		{"current defaults", "workspace-b-install", true, true, `{}`},
		{"explicit opt-outs", "workspace-c-install", false, false, `{"support.assignments":false,"support.mentions":false}`},
		{"other preferences", "workspace-c-install", false, true, `{"support.replies":true,"projects.comments":false}`},
	}
	for _, tc := range tests {
		if err := db.Exec("INSERT INTO slack_members VALUES (?, ?, ?, ?, ?)", tc.account, tc.name, tc.assignments, tc.mentions, tc.overrides).Error; err != nil {
			t.Fatal(err)
		}
	}
	// Exercise the actual portable UPDATE twice to verify safe retries. The
	// PostgreSQL column defaults are owned by the earlier category migration.
	for range 2 {
		if err := db.Exec(migrationSQL).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var row struct {
				Assignments bool   `gorm:"column:notify_assignments"`
				Mentions    bool   `gorm:"column:notify_mentions"`
				Overrides   string `gorm:"column:notify_categories"`
			}
			if err := db.Table("slack_members").Where("account_id = ? AND user_id = ?", tc.account, tc.name).Take(&row).Error; err != nil {
				t.Fatal(err)
			}
			if !row.Assignments || !row.Mentions || row.Overrides != tc.overrides {
				t.Fatalf("unexpected migrated preferences: %+v", row)
			}
			var overrides model.JSONB
			if err := overrides.Scan(row.Overrides); err != nil {
				t.Fatal(err)
			}
			pref := model.SlackNotificationPreferences{Linked: true, Assignments: row.Assignments, Mentions: row.Mentions, Overrides: overrides}
			for _, key := range []string{"projects.assignments", "projects.mentions", "docs.mentions", "support.assignments", "support.mentions", "crm.assignments", "crm.mentions", "agents.attention", "automation.attention", "automation.failures", "integrations.connection"} {
				want := true
				if override, ok := overrides[key].(bool); ok {
					want = override
				}
				if got := pref.CategoryEnabled(key); got != want {
					t.Errorf("%s enabled = %t, want %t", key, got, want)
				}
			}
			for _, key := range []string{"support.replies", "projects.status_changes", "projects.comments", "projects.subscriptions", "projects.sprints", "docs.updates", "crm.signals", "crm.updates", "agents.activity", "automation.activity"} {
				want, _ := overrides[key].(bool)
				if got := pref.CategoryEnabled(key); got != want {
					t.Errorf("%s enabled = %t, want %t", key, got, want)
				}
			}
		})
	}
}
