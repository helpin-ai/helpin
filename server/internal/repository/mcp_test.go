package repository

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
	"time"

	"gorm.io/driver/sqlite"
	"gorm.io/gorm"

	"github.com/helpin-ai/helpin/server/internal/model"
)

func TestMCPAuthorizationCodeIsSingleUse(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	now := time.Now()
	code := &model.MCPOAuthAuthorizationCode{
		ID: "code-1", CodeHash: "hash-1", ConnectionID: "connection-1", ClientID: "client-1",
		RedirectURI: "https://client.example/callback", CodeChallenge: "challenge",
		CodeChallengeMethod: "S256", ExpiresAt: now.Add(time.Minute),
	}
	if err := repo.CreateAuthorizationCode(ctx, code); err != nil {
		t.Fatalf("CreateAuthorizationCode() error = %v", err)
	}
	consumed, err := repo.ConsumeAuthorizationCode(ctx, code.CodeHash, now)
	if err != nil || consumed == nil {
		t.Fatalf("ConsumeAuthorizationCode() = %#v, %v", consumed, err)
	}
	replayed, err := repo.ConsumeAuthorizationCode(ctx, code.CodeHash, now)
	if err != nil {
		t.Fatalf("ConsumeAuthorizationCode() replay error = %v", err)
	}
	if replayed != nil {
		t.Fatalf("ConsumeAuthorizationCode() replay = %#v, want nil", replayed)
	}
}

func TestMCPRefreshRotationIsAtomic(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	now := time.Now()
	old := &model.MCPRefreshToken{
		ID: "refresh-1", TokenHash: "hash-1", FamilyID: "family-1",
		ConnectionID: "connection-1", ExpiresAt: now.Add(time.Hour),
	}
	if err := repo.CreateRefreshToken(ctx, old); err != nil {
		t.Fatalf("CreateRefreshToken() error = %v", err)
	}
	replacement := &model.MCPRefreshToken{
		ID: "refresh-2", TokenHash: "hash-2", FamilyID: old.FamilyID,
		ConnectionID: old.ConnectionID, ExpiresAt: now.Add(time.Hour),
	}
	if err := repo.RotateRefreshToken(ctx, old.ID, replacement, now); err != nil {
		t.Fatalf("RotateRefreshToken() error = %v", err)
	}
	if err := repo.RotateRefreshToken(ctx, old.ID, &model.MCPRefreshToken{
		ID: "refresh-3", TokenHash: "hash-3", FamilyID: old.FamilyID,
		ConnectionID: old.ConnectionID, ExpiresAt: now.Add(time.Hour),
	}, now); err == nil {
		t.Fatal("RotateRefreshToken() allowed a consumed token to rotate again")
	}
}

func TestMCPCreateConnectionPreservesWritableGrant(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	connection := &model.MCPConnection{
		ID: "connection-write", WorkspaceID: "workspace-1", UserID: "user-1",
		ClientID: "client-1", ClientName: "Test client",
		Scopes:   json.RawMessage(`["helpin.docs.read","helpin.docs.write"]`),
		Toolsets: json.RawMessage(`["docs"]`), ReadOnly: false,
		Status: model.MCPConnectionStatusActive, TokenVersion: 1,
	}
	if err := repo.CreateConnection(ctx, connection); err != nil {
		t.Fatalf("CreateConnection() error = %v", err)
	}
	stored, err := repo.GetConnection(ctx, connection.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetConnection() = %#v, %v", stored, err)
	}
	if stored.ReadOnly {
		t.Fatal("GetConnection().ReadOnly = true, want false for approved write grant")
	}
}

func TestMCPConnectionWorkspaceCheckUsesSuccessfulReadForSameConnection(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	for _, id := range []string{"mine", "other"} {
		if err := repo.CreateConnection(t.Context(), &model.MCPConnection{
			ID: id, WorkspaceID: "ws", UserID: id, Scopes: json.RawMessage(`[]`), Toolsets: json.RawMessage(`[]`),
		}); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	for index, event := range []struct {
		workspace, connection, tool, outcome string
		when                                 time.Time
	}{
		{"ws", "mine", "get_current_context", "success", now.Add(-time.Hour)},
		{"ws", "mine", "get_current_context", "success", now},
		{"ws", "mine", "get_current_context", "denied", now.Add(time.Second)},
		{"ws", "mine", "list_tasks", "success", now.Add(time.Second)},
		{"another", "mine", "get_current_context", "success", now.Add(time.Second)},
	} {
		if err := repo.db.Exec(`INSERT INTO mcp_audit_events(id, workspace_id, connection_id, tool_name, outcome, created_at, event_type) VALUES (?,?,?,?,?,?,'tool.call')`,
			fmt.Sprint(index), event.workspace, event.connection, event.tool, event.outcome, event.when).Error; err != nil {
			t.Fatal(err)
		}
	}
	mine, err := repo.ListConnections(t.Context(), "ws", "mine", false)
	if err != nil || len(mine) != 1 || mine[0].ID != "mine" || mine[0].LastContextCheckAt == nil || !mine[0].LastContextCheckAt.Equal(now) {
		t.Fatalf("unexpected user connections: %+v, %v", mine, err)
	}
	all, err := repo.ListConnections(t.Context(), "ws", "mine", true)
	if err != nil || len(all) != 2 {
		t.Fatalf("unexpected manager connections: %+v, %v", all, err)
	}
	for _, c := range all {
		if c.ID == "other" && c.LastContextCheckAt != nil {
			t.Fatalf("another connection inherited a check: %+v", c)
		}
	}
}

func TestMCPUpsertPolicyPreservesFalseFlagsOnFirstWrite(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	policy := &model.MCPWorkspacePolicy{
		WorkspaceID: "workspace-1", Enabled: false, EnforceReadOnly: false,
		AllowedToolsets: json.RawMessage(`["context","docs"]`),
		AllowedScopes:   json.RawMessage(`["helpin.context.read","helpin.docs.write"]`),
	}
	if err := repo.UpsertPolicy(ctx, policy); err != nil {
		t.Fatalf("UpsertPolicy() error = %v", err)
	}
	stored, err := repo.GetPolicy(ctx, policy.WorkspaceID)
	if err != nil || stored == nil {
		t.Fatalf("GetPolicy() = %#v, %v", stored, err)
	}
	if stored.Enabled || stored.EnforceReadOnly {
		t.Fatalf("GetPolicy() flags = enabled %v, enforce read-only %v; want false, false", stored.Enabled, stored.EnforceReadOnly)
	}
}

func TestMCPCreateServicePrincipalPreservesWritableGrant(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	principal := &model.MCPServicePrincipal{
		ID: "principal-write", WorkspaceID: "workspace-1", Name: "Writer",
		ActorUserID: "user-1", CreatedBy: "user-1",
		Scopes:   json.RawMessage(`["helpin.pm.read","helpin.pm.write"]`),
		Toolsets: json.RawMessage(`["pm"]`), ReadOnly: false,
		Status: model.MCPServicePrincipalStatusActive,
	}
	if err := repo.CreateServicePrincipal(ctx, principal); err != nil {
		t.Fatalf("CreateServicePrincipal() error = %v", err)
	}
	stored, err := repo.GetServicePrincipal(ctx, principal.ID)
	if err != nil || stored == nil {
		t.Fatalf("GetServicePrincipal() = %#v, %v", stored, err)
	}
	if stored.ReadOnly {
		t.Fatal("GetServicePrincipal().ReadOnly = true, want false for approved write grant")
	}
}

func TestMCPServiceAccessUpdateAndAttribution(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	principal := &model.MCPServicePrincipal{
		ID: "account", WorkspaceID: "workspace", Name: "Reports",
		CreatedBy: "creator", ActorUserID: "actor", ReadOnly: true,
	}
	if err := repo.db.Exec("INSERT INTO users (id, full_name, email) VALUES (?, ?, ?)", "creator", "Test Creator", "creator@example.test").Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateServicePrincipal(ctx, principal); err != nil {
		t.Fatal(err)
	}
	toolsets := json.RawMessage(`["pm"]`)
	scopes := json.RawMessage(`["helpin.pm.read","helpin.pm.write"]`)
	if err := repo.UpdateServiceAccess(ctx, "another-workspace", principal.ID, toolsets, scopes, false); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("cross-workspace edit returned %v", err)
	}
	if err := repo.UpdateServiceAccess(ctx, principal.WorkspaceID, principal.ID, toolsets, scopes, false); err != nil {
		t.Fatal(err)
	}
	accounts, err := repo.ListServicePrincipals(ctx, principal.WorkspaceID)
	if err != nil || len(accounts) != 1 {
		t.Fatalf("list accounts: %v, %v", accounts, err)
	}
	account := accounts[0]
	if account.ReadOnly || string(account.Scopes) != string(scopes) || string(account.Toolsets) != string(toolsets) || account.CreatedByName != "Test Creator" || account.ActorUserID != principal.ActorUserID {
		t.Fatalf("unexpected updated account: %+v", account)
	}
	if err := repo.db.Exec("UPDATE mcp_service_principals SET status = 'revoked' WHERE id = ?", account.ID).Error; err != nil {
		t.Fatal(err)
	}
	if err := repo.UpdateServiceAccess(ctx, principal.WorkspaceID, principal.ID, toolsets, scopes, false); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("revoked account edit returned %v", err)
	}
}

func TestMCPServiceTokenInventorySurvivesRevocation(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	account := model.MCPServicePrincipal{ID: "reports", WorkspaceID: "workspace", ActorUserID: "creator", CreatedBy: "creator"}
	if err := repo.CreateServicePrincipal(ctx, &account); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"first", "second"} {
		token := model.MCPServiceToken{ID: id, ServicePrincipalID: account.ID, TokenPrefix: "prefix-" + id, TokenHash: "hash-" + id, CreatedBy: account.CreatedBy}
		if err := repo.CreateServiceToken(ctx, &token); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.RevokeServiceToken(ctx, account.ID, "first"); err != nil {
		t.Fatal(err)
	}
	tokens, err := repo.ListServiceTokens(ctx, account.ID)
	if err != nil || len(tokens) != 2 || tokens[0].ID != "second" || tokens[0].RevokedAt != nil || tokens[1].RevokedAt == nil {
		t.Fatalf("expected newest token active and original token revoked, err = %v", err)
	}
	if err := repo.RevokeServicePrincipal(ctx, account.WorkspaceID, account.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.CreateServiceToken(ctx, &model.MCPServiceToken{ID: "third", ServicePrincipalID: account.ID}); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("token creation for revoked account returned %v", err)
	}
	tokens, err = repo.ListServiceTokens(ctx, account.ID)
	if err != nil || len(tokens) != 2 || tokens[0].RevokedAt == nil || tokens[1].RevokedAt == nil {
		t.Fatalf("expected both revoked tokens in inventory, err = %v", err)
	}
}

func TestMCPAgentRunSafetyCounts(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	db := repo.db
	now := time.Now()
	if err := db.Exec(`INSERT INTO mcp_audit_events (id, workspace_id, user_id, event_type, tool_name, outcome, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		"event-1", "workspace-1", "user-1", "tool.call", "start_agent_run", "success", now).Error; err != nil {
		t.Fatalf("insert audit event: %v", err)
	}
	count, err := repo.CountRecentToolCalls(ctx, "workspace-1", "user-1", "start_agent_run", now.Add(-time.Minute))
	if err != nil || count != 1 {
		t.Fatalf("CountRecentToolCalls() = %d, %v; want 1", count, err)
	}
	statements := []string{
		`INSERT INTO mcp_connections (id, user_id) VALUES ('connection-1', 'user-1')`,
		`INSERT INTO agent_runs (id, status) VALUES ('run-1', 'running')`,
		`INSERT INTO mcp_agent_run_attributions (run_id, workspace_id, connection_id) VALUES ('run-1', 'workspace-1', 'connection-1')`,
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("seed active run count: %v", err)
		}
	}
	userCount, workspaceCount, err := repo.CountActiveMCPAgentRuns(ctx, "workspace-1", "user-1")
	if err != nil || userCount != 1 || workspaceCount != 1 {
		t.Fatalf("CountActiveMCPAgentRuns() = %d, %d, %v; want 1, 1", userCount, workspaceCount, err)
	}
}

func TestMCPServiceLastUsedAcrossTokens(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	for _, sql := range []string{
		"INSERT INTO mcp_service_principals (id, actor_user_id, workspace_id, scopes, toolsets) VALUES ('account', 'user', 'ws', CAST('[]' AS BLOB), CAST('[]' AS BLOB))",
		"INSERT INTO mcp_service_tokens (id, service_principal_id, token_prefix, token_hash, created_by, created_at) VALUES ('first', 'account', 'one', 'hash-one', 'u', CURRENT_TIMESTAMP), ('second', 'account', 'two', 'hash-two', 'u', CURRENT_TIMESTAMP)",
	} {
		if err := repo.db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	accounts, err := repo.ListServicePrincipals(ctx, "ws")
	if err != nil || len(accounts) != 1 || accounts[0].LastUsedAt != nil {
		t.Fatalf("unused accounts = %+v, %v", accounts, err)
	}
	newer := time.Now().UTC().Truncate(time.Second)
	older := newer.Add(-time.Minute)
	for _, call := range []struct {
		token string
		at    time.Time
	}{{"first", newer}, {"second", older}, {"first", older}} {
		if err := repo.TouchServiceUse(ctx, call.token, "account", call.at); err != nil {
			t.Fatal(err)
		}
	}
	accounts, err = repo.ListServicePrincipals(ctx, "ws")
	if err != nil || len(accounts) != 1 || accounts[0].LastUsedAt == nil || !accounts[0].LastUsedAt.Equal(newer) {
		t.Fatalf("last used = %+v, %v", accounts, err)
	}
	for tokenID, want := range map[string]time.Time{"first": newer, "second": older} {
		var token model.MCPServiceToken
		if err := repo.db.First(&token, "id = ?", tokenID).Error; err != nil {
			t.Fatal(err)
		}
		if token.LastUsedAt == nil || !token.LastUsedAt.Equal(want) {
			t.Errorf("%s last used = %v, want %v", tokenID, token.LastUsedAt, want)
		}
	}
}

func TestMCPConnectionsShowAuthorizingWorkspaceMember(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	ctx := context.Background()
	for _, statement := range []string{
		"INSERT INTO users (id, full_name) VALUES ('u1', 'Profile one'), ('u2', 'Profile two')",
		"INSERT INTO workspace_members VALUES ('ws', 'u1', 'Team alias'), ('other', 'u1', 'Other alias')",
	} {
		if err := repo.db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, connection := range []model.MCPConnection{
		{ID: "one", WorkspaceID: "ws", UserID: "u1", ClientName: "App"},
		{ID: "two", WorkspaceID: "ws", UserID: "u2", ClientName: "App"},
		{ID: "three", WorkspaceID: "other", UserID: "u1", ClientName: "App"},
	} {
		if err := repo.CreateConnection(ctx, &connection); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		all  bool
		want map[string]string
	}{
		{false, map[string]string{"one": "Team alias"}},
		{true, map[string]string{"one": "Team alias", "two": "Profile two"}},
	} {
		rows, err := repo.ListConnections(ctx, "ws", "u1", tc.all)
		if err != nil || len(rows) != len(tc.want) {
			t.Fatalf("all=%v: connections=%v, error=%v", tc.all, rows, err)
		}
		for _, row := range rows {
			if name, ok := tc.want[row.ID]; !ok || row.ConnectedByName != name {
				t.Errorf("all=%v: unexpected connection %s by %q", tc.all, row.ID, row.ConnectedByName)
			}
		}
	}
}

func TestMCPActivityAttribution(t *testing.T) {
	repo := setupMCPRepositoryTest(t)
	for _, sql := range []string{
		"INSERT INTO users (id, full_name) VALUES ('u', 'Member')",
		"INSERT INTO workspace_members VALUES ('ws','u','Team member'), ('other','u','Other alias')",
		`INSERT INTO mcp_audit_events (id, workspace_id, user_id, event_type, outcome, created_at, client_name, service_principal_id) VALUES
			('b', 'ws', 'u', 'token.refreshed', 'success', CURRENT_TIMESTAMP, 'App', NULL),
			('e', 'ws', 'u', 'service_token.revoked', 'success', CURRENT_TIMESTAMP, 'Automation', 'sp'),
			('c', 'ws', 'u', 'service_principal.created', 'success', CURRENT_TIMESTAMP, 'Automation', 'sp'),
			('d', 'other', 'u', 'tool.call', 'success', CURRENT_TIMESTAMP, 'Other', NULL)`,
	} {
		if err := repo.db.Exec(sql).Error; err != nil {
			t.Fatal(err)
		}
	}
	ctx := context.Background()
	serviceID, userID := "sp", "u"
	if err := repo.CreateAuditEvent(ctx, &model.MCPAuditEvent{
		ID: "a", WorkspaceID: "ws", UserID: &userID, ServicePrincipalID: &serviceID,
		ClientName: "Automation", EventType: "tool.call", Outcome: "success",
		MCPRequestSource: model.MCPRequestSource{AccessRoute: model.MCPRouteREST, RequestClient: "CLI"},
	}); err != nil {
		t.Fatal(err)
	}
	events, err := repo.ListAuditEvents(ctx, "ws", 50)
	if err != nil || len(events) != 4 {
		t.Fatalf("events = %+v, %v", events, err)
	}
	for _, event := range events {
		if event.ID == "a" {
			if event.UsedBy != "Automation" || event.AccessRoute != "rest" || event.RequestClient != "CLI" {
				t.Errorf("service attribution = %+v", event)
			}
		} else if event.UsedBy != "Team member" || event.AccessRoute != "" {
			t.Errorf("member attribution = %+v", event)
		}
	}
}

func setupMCPRepositoryTest(t *testing.T) *MCPRepository {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(fmt.Sprintf("file:mcp_%d?mode=memory&cache=shared", time.Now().UnixNano())), &gorm.Config{})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	statements := []string{
		`CREATE TABLE users (id text primary key, full_name text, email text)`,
		`CREATE TABLE mcp_workspace_policies (workspace_id text primary key, enabled boolean not null default true, enforce_read_only boolean not null default true, service_accounts_enabled boolean not null default false, allowed_toolsets text not null default '[]', allowed_scopes text not null default '[]', updated_by text, created_at datetime not null default current_timestamp, updated_at datetime not null default current_timestamp)`,
		`CREATE TABLE mcp_oauth_authorization_codes (id text primary key, code_hash text unique not null, connection_id text not null, client_id text not null, redirect_uri text not null, code_challenge text not null, code_challenge_method text not null, expires_at datetime not null, consumed_at datetime, created_at datetime)`,
		`CREATE TABLE mcp_refresh_tokens (id text primary key, token_hash text unique not null, family_id text not null, connection_id text not null, expires_at datetime not null, consumed_at datetime, revoked_at datetime, replaced_by_id text, created_at datetime)`,
		`CREATE TABLE workspace_members (workspace_id text, user_id text, display_name text)`,
		`CREATE TABLE mcp_audit_events (id text primary key, workspace_id text not null, user_id text, service_principal_id text, client_name text, access_route text, request_client text, event_type text not null, tool_name text, outcome text not null, connection_id text, reason_code text, request_hash text, result_hash text, duration_ms integer, created_at datetime not null)`,
		`CREATE TABLE mcp_connections (id text primary key, workspace_id text not null default '', user_id text not null, client_id text not null default '', client_name text not null default '', scopes text not null default '[]', toolsets text not null default '[]', read_only boolean not null default true, status text not null default 'active', token_version integer not null default 1, last_used_at datetime, revoked_at datetime, revoked_by text, created_at datetime not null default current_timestamp, updated_at datetime not null default current_timestamp)`,
		`CREATE TABLE mcp_service_principals (id text primary key, workspace_id text not null default '', name text not null default '', description text, actor_user_id text not null, scopes text not null default '[]', toolsets text not null default '[]', read_only boolean not null default true, status text not null default 'active', expires_at datetime, last_used_at datetime, revoked_at datetime, created_by text not null default '', created_at datetime not null default current_timestamp, updated_at datetime not null default current_timestamp)`,
		`CREATE TABLE mcp_service_tokens (id text primary key, service_principal_id text not null, token_prefix text not null, token_hash text not null, created_by text not null, created_at datetime not null, expires_at datetime, revoked_at datetime, last_used_at datetime)`,
		`CREATE TABLE agent_runs (id text primary key, status text not null)`,
		`CREATE TABLE mcp_agent_run_attributions (run_id text primary key, workspace_id text not null, connection_id text, service_principal_id text)`,
	}
	for _, statement := range statements {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatalf("create MCP test table: %v", err)
		}
	}
	return NewMCPRepository(db)
}

func TestMCPTaskCreationClaimFencesReplayAndExpires(t *testing.T) {
	r := setupMCPRepositoryTest(t)
	ctx := t.Context()
	if err := r.db.Exec(`CREATE TABLE mcp_idempotency_records (
		id text PRIMARY KEY, principal_key text, key text, tool_name text, request_hash text,
		result blob, is_error boolean, expires_at datetime, created_at datetime,
		UNIQUE(principal_key, key))`).Error; err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	first := model.MCPIdempotencyRecord{ID: "first", PrincipalKey: "principal", Key: "key", ToolName: "create_task",
		RequestHash: "request", Result: json.RawMessage(`{"Code":"TASK_CREATION_PENDING"}`), IsError: true, ExpiresAt: now.Add(time.Hour)}
	claim := func(rec model.MCPIdempotencyRecord, when time.Time, want bool) {
		t.Helper()
		won, err := r.ClaimTaskCreation(ctx, &rec, when)
		if err != nil || won != want {
			t.Fatalf("ClaimTaskCreation() = %v, %v; want %v", won, err, want)
		}
	}
	claim(first, now, true)
	second := first
	second.ID = "second"
	second.ExpiresAt = now.Add(48 * time.Hour)
	claim(second, now, false)
	partial := json.RawMessage(`{"Code":"TASK_CREATED_LINK_FAILED","Message":"Task ENG-1 was created."}`)
	if err := r.FinishTaskCreationClaim(ctx, first.ID, partial, true); err != nil {
		t.Fatal(err)
	}
	claim(second, now, false)
	saved, err := r.GetIdempotencyRecord(ctx, first.PrincipalKey, first.Key, now)
	if err != nil || saved == nil || !saved.IsError || string(saved.Result) != string(partial) {
		t.Fatalf("missing partial-success receipt: %+v, %v", saved, err)
	}
	claim(second, now.Add(2*time.Hour), true)
	if err := r.FinishTaskCreationClaim(ctx, first.ID, partial, true); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("expired owner updated replacement receipt: %v", err)
	}
	if err := r.ReleaseTaskCreationClaim(ctx, second.ID); err != nil {
		t.Fatal(err)
	}
	claim(first, now, true)
}
