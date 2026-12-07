package service

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type quickOptionsTestEnv struct {
	db                      *gorm.DB
	svc                     *SupportInboxService
	sales, archived, others *model.SupportMailbox
	tag, deletedTag         *model.SupportTag
}

const quickOptionsWorkspaceID = "ws-quick-options"

func setupQuickOptionsTest(t *testing.T) quickOptionsTestEnv {
	t.Helper()
	ctx := context.Background()
	db := newTestDB(t)
	seedWorkspace(t, db, quickOptionsWorkspaceID, "Quick Options", "quick-options", "user-owner")
	seedWorkspace(t, db, "ws-other", "Other", "other", "user-owner")
	seedSupportInstallationSettings(t, db, quickOptionsWorkspaceID, nil)

	mailboxRepo := repository.NewSupportMailboxRepository(db)
	newMailbox := func(workspaceID, handle string, active bool) *model.SupportMailbox {
		mailbox := &model.SupportMailbox{WorkspaceID: workspaceID, Name: handle, Handle: handle, Icon: "inbox", AssignmentMode: "manual", Active: true, CreatedByID: "user-owner"}
		if err := mailboxRepo.Create(ctx, mailbox); err != nil {
			t.Fatalf("create mailbox: %v", err)
		}
		if !active {
			if err := db.Model(mailbox).Update("active", false).Error; err != nil {
				t.Fatalf("archive mailbox: %v", err)
			}
		}
		return mailbox
	}
	tagRepo := repository.NewSupportTagRepository(db)
	newTag := func(name string) *model.SupportTag {
		tag := &model.SupportTag{WorkspaceID: quickOptionsWorkspaceID, Name: name}
		if err := tagRepo.Create(ctx, tag); err != nil {
			t.Fatalf("create tag: %v", err)
		}
		return tag
	}
	svc := NewSupportInboxService(
		repository.NewSupportConversationRepository(db), mailboxRepo,
		repository.NewSupportMessageRepository(db), nil, nil,
		repository.NewSupportInboxInstallationRepository(db),
		repository.NewSupportInboxSessionRepository(db),
		nil, nil, nil, nil, nil, nil, nil, nil,
	).SetSupportTagRepo(tagRepo)
	return quickOptionsTestEnv{
		db: db, svc: svc,
		sales:    newMailbox(quickOptionsWorkspaceID, "sales", true),
		archived: newMailbox(quickOptionsWorkspaceID, "old", false),
		others:   newMailbox("ws-other", "theirs", true),
		tag:      newTag("sales-lead"), deletedTag: newTag("gone"),
	}
}

func TestQuickOptionSettingsValidation(t *testing.T) {
	env := setupQuickOptionsTest(t)
	option := func(label string, mailbox *model.SupportMailbox, tagIDs ...string) model.SupportWidgetQuickOption {
		o := model.SupportWidgetQuickOption{Label: label, TagIDs: tagIDs}
		if mailbox != nil {
			o.MailboxID = &mailbox.ID
		}
		return o
	}
	for _, tc := range []struct {
		name    string
		options []model.SupportWidgetQuickOption
	}{
		{name: "more than four", options: []model.SupportWidgetQuickOption{option("a", nil), option("b", nil), option("c", nil), option("d", nil), option("e", nil)}},
		{name: "empty label", options: []model.SupportWidgetQuickOption{option("   ", nil)}},
		{name: "label over 40 characters", options: []model.SupportWidgetQuickOption{option(strings.Repeat("a", 41), nil)}},
		{name: "another workspace's inbox", options: []model.SupportWidgetQuickOption{option("Sales", env.others)}},
		{name: "archived inbox", options: []model.SupportWidgetQuickOption{option("Sales", env.archived)}},
		{name: "unknown tag", options: []model.SupportWidgetQuickOption{option("Sales", nil, "missing-tag")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, _, err := env.svc.UpdateInstallationSettings(context.Background(), quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &tc.options}); err == nil {
				t.Fatal("expected a validation error")
			}
		})
	}

	t.Run("IDs are kept across saves", func(t *testing.T) {
		options := []model.SupportWidgetQuickOption{option(" Talk to sales ", env.sales, env.tag.ID), option("Partnerships", nil), option("Press", nil)}
		options[0].ID = "8f9c6f0e-2c1d-4c55-9a43-3f1f8b8f3d10" // created by the editor
		options[1].ID = "client-chosen"
		options[2].ID = options[0].ID
		_, saved, err := env.svc.UpdateInstallationSettings(context.Background(), quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &options})
		if err != nil {
			t.Fatalf("save options: %v", err)
		}
		first := saved.QuickOptions
		if first[0].ID != options[0].ID || first[1].ID == "client-chosen" || first[2].ID == first[0].ID || first[0].Label != "Talk to sales" {
			t.Fatalf("saved options = %+v", first)
		}
		resave := []model.SupportWidgetQuickOption{first[1], first[0], option("New", nil)}
		_, saved, err = env.svc.UpdateInstallationSettings(context.Background(), quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &resave})
		if err != nil {
			t.Fatalf("resave options: %v", err)
		}
		if saved.QuickOptions[0].ID != first[1].ID || saved.QuickOptions[1].ID != first[0].ID || saved.QuickOptions[2].ID == "" {
			t.Fatalf("IDs changed on resave: %+v", saved.QuickOptions)
		}
	})

	t.Run("a tag deleted after saving doesn't block the next save", func(t *testing.T) {
		options := []model.SupportWidgetQuickOption{option("Sales", env.sales, env.deletedTag.ID)}
		_, saved, err := env.svc.UpdateInstallationSettings(context.Background(), quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &options})
		if err != nil {
			t.Fatalf("save options: %v", err)
		}
		if err := env.db.Delete(env.deletedTag).Error; err != nil {
			t.Fatalf("delete tag: %v", err)
		}
		if _, _, err := env.svc.UpdateInstallationSettings(context.Background(), quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &saved.QuickOptions}); err != nil {
			t.Fatalf("resave with a deleted tag: %v", err)
		}
	})
}

func TestWidgetQuickOptionRoutesNewConversation(t *testing.T) {
	for _, tc := range []struct {
		name        string
		optionID    string // empty means the saved option
		archiveSale bool
		wantMailbox bool
		wantTags    int
	}{
		{name: "known option routes and tags", wantMailbox: true, wantTags: 1},
		{name: "unknown option gets default routing", optionID: "opt-deleted"},
		{name: "archived inbox falls back but keeps tags", archiveSale: true, wantTags: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			env := setupQuickOptionsTest(t)
			options := []model.SupportWidgetQuickOption{{
				Label: "Talk to sales", MailboxID: &env.sales.ID, TagIDs: []string{env.tag.ID, env.deletedTag.ID},
			}}
			_, saved, err := env.svc.UpdateInstallationSettings(ctx, quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &options})
			if err != nil {
				t.Fatalf("save options: %v", err)
			}
			optionID := tc.optionID
			if optionID == "" {
				optionID = saved.QuickOptions[0].ID
			}
			if err := env.db.Delete(env.deletedTag).Error; err != nil {
				t.Fatalf("delete tag: %v", err)
			}
			if tc.archiveSale {
				if err := env.db.Model(env.sales).Update("active", false).Error; err != nil {
					t.Fatalf("archive mailbox: %v", err)
				}
			}
			session := &model.SupportWidgetSession{
				WorkspaceID: quickOptionsWorkspaceID, SessionToken: "quick-option-token",
				AnonymousID: "anon-quick-option", IsAnonymous: true, ExpiresAt: time.Now().Add(time.Hour),
			}
			if err := repository.NewSupportInboxSessionRepository(env.db).Create(ctx, session); err != nil {
				t.Fatalf("create session: %v", err)
			}

			message, err := env.svc.WidgetCreateMessage(ctx, session.SessionToken, "Talk to sales", nil, optionID)
			if err != nil {
				t.Fatalf("WidgetCreateMessage: %v", err)
			}
			conv, err := repository.NewSupportConversationRepository(env.db).GetByID(ctx, quickOptionsWorkspaceID, message.ConversationID, "", model.RoleOwner)
			if err != nil {
				t.Fatalf("get conversation: %v", err)
			}
			if routed := conv.MailboxID != nil && *conv.MailboxID == env.sales.ID; routed != tc.wantMailbox {
				t.Errorf("routed to sales = %v, want %v (mailbox %v)", routed, tc.wantMailbox, conv.MailboxID)
			}
			tags, err := repository.NewSupportTagRepository(env.db).ListByConversationIDs(ctx, quickOptionsWorkspaceID, []string{conv.ID})
			if err != nil {
				t.Fatalf("list tags: %v", err)
			}
			if got := len(tags[conv.ID]); got != tc.wantTags {
				t.Errorf("tags = %d, want %d", got, tc.wantTags)
			}
		})
	}
}

func TestWidgetQuickOptionMailboxControlsAIOwnership(t *testing.T) {
	for _, disabled := range []bool{false, true} {
		name := "AI enabled"
		if disabled {
			name = "AI disabled"
		}
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			env := setupQuickOptionsTest(t)
			if err := env.db.Model(env.sales).Update("ai_replies_disabled", disabled).Error; err != nil {
				t.Fatal(err)
			}
			settings := model.DefaultSupportInboxSettings()
			settings.AIEnabled = true
			settings.AIAgentID = strPtr("ai-agent")
			settings.AIResponseMode = "ai_first"
			raw, err := json.Marshal(settings)
			if err != nil {
				t.Fatal(err)
			}
			mustExec(t, env.db, "UPDATE support_widget_installations SET settings = ? WHERE workspace_id = ?", string(raw), quickOptionsWorkspaceID)
			session := &model.SupportWidgetSession{WorkspaceID: quickOptionsWorkspaceID, SessionToken: "quick-ai", AnonymousID: "anon", IsAnonymous: true, ExpiresAt: time.Now().Add(time.Hour)}
			if err := env.svc.sessionRepo.Create(ctx, session); err != nil {
				t.Fatal(err)
			}
			_, message, err := env.svc.createWidgetConversation(ctx, session, "Sales", "Sales", &model.SupportWidgetQuickOption{MailboxID: &env.sales.ID})
			if err != nil {
				t.Fatal(err)
			}
			recorder := &emailAIRequestRecorder{}
			env.svc.supportAIService = &SupportAIService{js: recorder}
			env.svc.runWidgetPostMessageAutomation(ctx, quickOptionsWorkspaceID, message.ConversationID, message.ID, message.Content)
			conv, err := env.svc.conversationRepo.GetByID(ctx, quickOptionsWorkspaceID, message.ConversationID, "", model.RoleOwner)
			if err != nil {
				t.Fatal(err)
			}
			if disabled {
				if len(recorder.events) != 0 || conv.AssignedAgentID != nil || derefString(conv.FlowState) != model.SupportConversationFlowStateWaitingForHuman {
					t.Fatalf("disabled inbox dispatched %d AI requests, agent %v, flow %s", len(recorder.events), conv.AssignedAgentID, derefString(conv.FlowState))
				}
			} else if len(recorder.events) != 1 || derefString(conv.AssignedAgentID) != "ai-agent" || derefString(conv.FlowState) != model.SupportConversationFlowStateAIHandling {
				t.Fatalf("enabled inbox dispatched %d AI requests, agent %v, flow %s", len(recorder.events), conv.AssignedAgentID, derefString(conv.FlowState))
			}
		})
	}
}

func TestWidgetQuickOptionLookupErrorsLeaveSessionUnattached(t *testing.T) {
	for _, table := range []string{"support_widget_installations", "support_mailboxes"} {
		t.Run(table, func(t *testing.T) {
			ctx := context.Background()
			env := setupQuickOptionsTest(t)
			options := []model.SupportWidgetQuickOption{{Label: "Sales", MailboxID: &env.sales.ID}}
			_, settings, err := env.svc.UpdateInstallationSettings(ctx, quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{QuickOptions: &options})
			if err != nil {
				t.Fatal(err)
			}
			session := &model.SupportWidgetSession{WorkspaceID: quickOptionsWorkspaceID, SessionToken: "quick-fail", AnonymousID: "anon", IsAnonymous: true, ExpiresAt: time.Now().Add(time.Hour)}
			if err := env.svc.sessionRepo.Create(ctx, session); err != nil {
				t.Fatal(err)
			}
			lookupErr := errors.New("temporary lookup failure")
			failed := false
			if err := env.db.Callback().Query().Before("gorm:query").Register("fail_quick_option_lookup", func(tx *gorm.DB) {
				if !failed && tx.Statement.Schema != nil && tx.Statement.Schema.Table == table {
					failed = true
					tx.AddError(lookupErr)
				}
			}); err != nil {
				t.Fatal(err)
			}
			_, err = env.svc.WidgetCreateMessage(ctx, session.SessionToken, "Sales", nil, settings.QuickOptions[0].ID)
			if !errors.Is(err, lookupErr) {
				t.Fatalf("expected lookup error, got %v", err)
			}
			current, err := env.svc.sessionRepo.GetByToken(ctx, session.SessionToken)
			if err != nil || current.ConversationID != nil {
				t.Fatalf("session changed after lookup error: %+v, %v", current, err)
			}
		})
	}
}

func TestQuickOptionConcurrentSettingsPatchPreservesNewOptions(t *testing.T) {
	env := setupQuickOptionsTest(t)
	ctx := context.Background()
	// Commit another tab's option after the service has read its settings snapshot.
	injected := false
	if err := env.db.Callback().Query().After("gorm:query").Register("save_concurrent_quick_option", func(tx *gorm.DB) {
		inst, ok := tx.Statement.Dest.(*model.SupportWidgetInstallation)
		if injected || !ok {
			return
		}
		injected = true
		other := parseSettings(inst.Settings)
		other.QuickOptions = []model.SupportWidgetQuickOption{{ID: "sales", Label: "Sales"}}
		raw, err := json.Marshal(other)
		if err != nil {
			t.Fatal(err)
		}
		mustExec(t, env.db, "UPDATE support_widget_installations SET settings = ? WHERE id = ?", string(raw), inst.ID)
	}); err != nil {
		t.Fatal(err)
	}
	_, saved, err := env.svc.UpdateInstallationSettings(ctx, quickOptionsWorkspaceID, model.UpdateInstallationSettingsRequest{WelcomeMessage: strPtr("Welcome!")})
	if err != nil {
		t.Fatal(err)
	}
	if saved.WelcomeMessage != "Welcome!" || len(saved.QuickOptions) != 1 || saved.QuickOptions[0].Label != "Sales" {
		t.Fatal("concurrent option and greeting edits must both be saved")
	}
}
