package repository

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestTaskActivityReadableLabels(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:activity_labels_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, sql := range []string{
		`CREATE TABLE pm_activity_log (id text PRIMARY KEY, workspace_id text, entity_type text, entity_id text, actor_id text, event_type text, action text, field_name text, old_value text, new_value text, metadata text, created_at datetime)`,
		`CREATE TABLE pm_labels (id text, workspace_id text, name text)`,
		`CREATE TABLE workspace_members (id text, user_id text, workspace_id text, display_name text, email text)`,
		`CREATE TABLE pm_workflows (id text, workspace_id text)`,
		`CREATE TABLE pm_workflow_states (id text, workflow_id text, name text)`,
		`INSERT INTO pm_workflows VALUES ('flow','ws'),('foreign','other')`,
		`INSERT INTO pm_workflow_states VALUES ('00000000-0000-4000-8000-000000000001','flow','Review'),('00000000-0000-4000-8000-000000000002','foreign','Private state')`,
		`INSERT INTO pm_labels VALUES ('label-1','ws','Bug'),('foreign-label','other','Secret')`,
		`INSERT INTO workspace_members VALUES ('member-1','user-1','ws','Alex','alex@example.com')`,
	} {
		if err := db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewPMActivityRepository(db)
	field, value := "label", "label-1"
	entry := model.PMActivityLog{ID: "new", WorkspaceID: "ws", EntityType: "task", EntityID: "task", Action: "label_added", FieldName: &field, NewValue: &value}
	if err := repo.Create(context.Background(), &entry); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`UPDATE pm_labels SET name='Renamed' WHERE id='label-1'`).Error; err != nil {
		t.Fatal(err)
	}
	for _, row := range []struct{ id, field, value string }{{"legacy", "label", "label-1"}, {"owner", "owner", "member-1"}, {"follower", "follower", "user-1"}, {"foreign", "label", "foreign-label"}} {
		if err := db.Exec(`INSERT INTO pm_activity_log (id, workspace_id, entity_type, entity_id, action, field_name, new_value, metadata) VALUES (?, 'ws', 'task', 'task', 'updated', ?, ?, CAST('{}' AS BLOB))`, row.id, row.field, row.value).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range []string{"00000000-0000-4000-8000-000000000001", "00000000-0000-4000-8000-000000000002"} {
		if err := db.Exec("INSERT INTO pm_activity_log (id,workspace_id,entity_type,entity_id,action) VALUES (?, 'ws', 'task', 'task', ?)", id, "moved this task to "+id).Error; err != nil {
			t.Fatal(err)
		}
	}
	rows, _, err := repo.List(context.Background(), "task", "task", model.PMPagination{})
	if err != nil {
		t.Fatal(err)
	}
	expected := map[string]string{"new": "Bug", "legacy": "Renamed", "owner": "Alex", "follower": "Alex", "foreign": "", "00000000-0000-4000-8000-000000000001": "Review", "00000000-0000-4000-8000-000000000002": ""}
	for _, row := range rows {
		meta := map[string]any{}
		_ = json.Unmarshal(row.Activity.Metadata, &meta)
		actual, _ := meta["new_label"].(string)
		if row.Activity.ID == "00000000-0000-4000-8000-000000000002" && row.Activity.Action != "changed the task state" {
			t.Fatalf("unresolved legacy state exposed in action %q", row.Activity.Action)
		}
		if actual != expected[row.Activity.ID] {
			t.Errorf("%s label=%q want %q", row.Activity.ID, actual, expected[row.Activity.ID])
		}
	}
	if len(rows) != len(expected) {
		t.Fatalf("unexpected activity count %d", len(rows))
	}
}

func TestTaskChangePagesAndActors(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:change_pages_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		"CREATE TABLE pm_activity_log (id text, workspace_id text, entity_type text, entity_id text, actor_id text, action text, created_at datetime)",
		"CREATE TABLE users (id text, full_name text, avatar_url text)",
		"INSERT INTO users VALUES ('u', 'Morgan', '/avatar/morgan')",
	} {
		if err := db.Exec(query).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	stamp := time.Now().UTC().Truncate(time.Second)
	for i := range 106 {
		action := "created"
		if i >= 103 {
			action = []string{"comment_created", "comment_updated", "block_commented"}[i-103]
		}
		if err := db.Exec("INSERT INTO pm_activity_log VALUES (?, 'ws', 'task', 'task', 'u', ?, ?)", fmt.Sprintf("%03d", i), action, stamp).Error; err != nil {
			t.Fatal(err)
		}
	}
	repo := NewPMActivityRepository(db)
	var ids []string
	var before time.Time
	var beforeID string
	for {
		rows, err := repo.ListTaskChanges(ctx, "ws", "task", before, beforeID, 50)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.Actor == nil || row.Actor.FullName != "Morgan" || row.Actor.AvatarURL == nil {
				t.Fatalf("missing actor: %+v", row.Actor)
			}
			ids = append(ids, row.Activity.ID)
			before, beforeID = row.Activity.CreatedAt, "activity:"+row.Activity.ID
		}
		if len(rows) < 50 || len(ids) > 103 {
			break
		}
	}
	if len(ids) != 103 {
		t.Fatalf("got %d entries", len(ids))
	}
	for i, id := range ids {
		if want := fmt.Sprintf("%03d", 102-i); id != want {
			t.Fatalf("entry %d = %s, want %s", i, id, want)
		}
	}
	read := &model.PMTaskUpdateRead{SeenThrough: stamp.Add(-time.Hour)}
	for user, want := range map[string]int{"u": 0, "viewer": 103} {
		latest, count, err := repo.TaskChangeSummary(ctx, "ws", "task", user, read)
		if err != nil || !latest.Equal(stamp) || count != want {
			t.Fatalf("summary for %s: %v, %d, %v", user, latest, count, err)
		}
	}
}
