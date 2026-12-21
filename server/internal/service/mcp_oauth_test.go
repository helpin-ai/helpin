package service

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestMCPAuthorizationRequestedWritesAndWorkspaceRestrictions(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, slug TEXT, owner_id TEXT, organization_id TEXT, description TEXT, website_url TEXT, logo_url TEXT, timezone TEXT, link_previews_enabled BOOLEAN NOT NULL DEFAULT true, created_at DATETIME, updated_at DATETIME)`,
		`CREATE TABLE workspace_members (workspace_id TEXT, user_id TEXT, role TEXT, status TEXT)`,
		`CREATE TABLE workspace_billing (workspace_id TEXT)`,
		`CREATE TABLE mcp_client_registrations (id TEXT PRIMARY KEY, client_id TEXT, redirect_uris TEXT)`,
		`CREATE TABLE mcp_workspace_policies (workspace_id TEXT PRIMARY KEY, enabled BOOLEAN, enforce_read_only BOOLEAN, allowed_toolsets TEXT, allowed_scopes TEXT)`,
		`INSERT INTO workspaces (id,name,slug) VALUES ('ws-1','Acme','acme')`,
		`INSERT INTO workspace_members VALUES ('ws-1','user-1','owner','active')`,
		`INSERT INTO mcp_client_registrations VALUES ('client-1','client-1',CAST('["https://client.example/callback"]' AS BLOB))`,
		`INSERT INTO mcp_workspace_policies VALUES ('ws-1',true,false,CAST('["context","docs"]' AS BLOB),CAST('["helpin.context.read","helpin.docs.read","helpin.docs.write"]' AS BLOB))`,
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := &MCPService{repo: repository.NewMCPRepository(db), workspaceRepo: repository.NewWorkspaceRepository(db), config: MCPServiceConfig{ServerEnabled: true, OAuthEnabled: true}}
	query := MCPAuthorizationQuery{ClientID: "client-1", RedirectURI: "https://client.example/callback", ResponseType: "code", State: "state", CodeChallenge: "challenge", CodeChallengeMethod: "S256", Scope: "helpin.context.read helpin.docs.read helpin.docs.write"}
	request, err := s.GetAuthorizationRequest(context.Background(), "user-1", query)
	if err != nil {
		t.Fatal(err)
	}
	if request.ReadOnlyRecommended || len(request.Workspaces) != 1 || request.Workspaces[0].ReadOnlyRequired {
		t.Fatalf("requested, permitted writes defaulted to read-only: %#v", request)
	}
	if err := db.Exec(`UPDATE mcp_workspace_policies SET enforce_read_only=true`).Error; err != nil {
		t.Fatal(err)
	}
	request, err = s.GetAuthorizationRequest(context.Background(), "user-1", query)
	if err != nil {
		t.Fatal(err)
	}
	if !request.Workspaces[0].ReadOnlyRequired {
		t.Fatal("workspace read-only restriction was lost")
	}
	query.Scope = "helpin.context.read helpin.docs.read"
	request, err = s.GetAuthorizationRequest(context.Background(), "user-1", query)
	if err != nil {
		t.Fatal(err)
	}
	if !request.ReadOnlyRecommended {
		t.Fatal("read-only client was offered writes")
	}
}

func TestValidateMCPRedirectURI(t *testing.T) {
	tests := []struct {
		name    string
		value   string
		wantErr bool
	}{
		{name: "HTTPS client", value: "https://client.example/oauth/callback"},
		{name: "loopback HTTP", value: "http://127.0.0.1:48765/callback"},
		{name: "reject remote HTTP", value: "http://client.example/callback", wantErr: true},
		{name: "reject fragment", value: "https://client.example/callback#token", wantErr: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			_, err := validateMCPRedirectURI(test.value)
			if (err != nil) != test.wantErr {
				t.Fatalf("validateMCPRedirectURI() error = %v, wantErr %v", err, test.wantErr)
			}
		})
	}
}

func TestValidateMCPToolArgumentsRejectsAdditionalProperties(t *testing.T) {
	resolved, err := resolveMCPToolSchema(map[string]any{
		"type":                 "object",
		"properties":           map[string]any{"query": map[string]any{"type": "string"}},
		"required":             []string{"query"},
		"additionalProperties": false,
	})
	if err != nil {
		t.Fatalf("resolveMCPToolSchema() error = %v", err)
	}
	service := &MCPService{toolSchemas: map[string]*jsonschema.Resolved{"search": resolved}}
	err = service.validateMCPToolArguments("search", json.RawMessage(`{"query":"roadmap","workspace_id":"other"}`))
	if !errors.Is(err, ErrMCPInvalidArguments) {
		t.Fatalf("validateMCPToolArguments() error = %v, want ErrMCPInvalidArguments", err)
	}
}

func TestVerifyMCPCodeChallenge(t *testing.T) {
	verifier := "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~"
	hash := sha256.Sum256([]byte(verifier))
	challenge := base64.RawURLEncoding.EncodeToString(hash[:])
	if !verifyMCPCodeChallenge(verifier, challenge) {
		t.Fatal("verifyMCPCodeChallenge() rejected a valid S256 verifier")
	}
	if verifyMCPCodeChallenge(verifier+"x", challenge) {
		t.Fatal("verifyMCPCodeChallenge() accepted a different verifier")
	}
}

func TestConstrainMCPGrantAppliesPolicyAndReadOnly(t *testing.T) {
	service := &MCPService{}
	policy := &model.MCPWorkspacePolicy{
		AllowedToolsets: mustMCPJSON([]string{MCPToolsetContext, MCPToolsetPM}),
		AllowedScopes:   mustMCPJSON([]string{MCPScopeContextRead, MCPScopePMRead, MCPScopePMWrite}),
		EnforceReadOnly: true,
	}
	toolsets, scopes, readOnly, err := service.constrainGrant(
		policy,
		[]string{MCPToolsetContext, MCPToolsetPM, MCPToolsetDocs},
		[]string{MCPScopeContextRead, MCPScopePMRead, MCPScopePMWrite},
		false,
	)
	if err != nil {
		t.Fatalf("constrainGrant() error = %v", err)
	}
	if !readOnly || containsMCPValue(scopes, MCPScopePMWrite) || containsMCPValue(toolsets, MCPToolsetDocs) {
		t.Fatalf("constrainGrant() = toolsets %v scopes %v readOnly %v", toolsets, scopes, readOnly)
	}
}

func TestConstrainMCPGrantPreservesApprovedWriteScopes(t *testing.T) {
	service := &MCPService{}
	policy := &model.MCPWorkspacePolicy{
		AllowedToolsets: mustMCPJSON([]string{MCPToolsetContext, MCPToolsetDocs, MCPToolsetAgents}),
		AllowedScopes: mustMCPJSON([]string{
			MCPScopeContextRead, MCPScopeDocsRead, MCPScopeDocsWrite,
			MCPScopeAgentsRead, MCPScopeAgentsRun,
		}),
		EnforceReadOnly: false,
	}
	toolsets, scopes, readOnly, err := service.constrainGrant(
		policy,
		[]string{MCPToolsetContext, MCPToolsetDocs, MCPToolsetAgents},
		[]string{
			MCPScopeContextRead, MCPScopeDocsRead, MCPScopeDocsWrite,
			MCPScopeAgentsRead, MCPScopeAgentsRun,
		},
		false,
	)
	if err != nil {
		t.Fatalf("constrainGrant() error = %v", err)
	}
	if readOnly || !containsMCPValue(scopes, MCPScopeDocsWrite) ||
		!containsMCPValue(scopes, MCPScopeAgentsRun) ||
		!containsMCPValue(toolsets, MCPToolsetDocs) {
		t.Fatalf("constrainGrant() = toolsets %v scopes %v readOnly %v", toolsets, scopes, readOnly)
	}
}

func TestConstrainMCPGrantWithoutWriteScopeIsReadOnly(t *testing.T) {
	service := &MCPService{}
	policy := &model.MCPWorkspacePolicy{
		AllowedToolsets: mustMCPJSON([]string{MCPToolsetContext, MCPToolsetDocs}),
		AllowedScopes:   mustMCPJSON([]string{MCPScopeContextRead, MCPScopeDocsRead}),
		EnforceReadOnly: false,
	}
	_, scopes, readOnly, err := service.constrainGrant(
		policy,
		[]string{MCPToolsetContext, MCPToolsetDocs},
		[]string{MCPScopeContextRead, MCPScopeDocsRead},
		false,
	)
	if err != nil {
		t.Fatalf("constrainGrant() error = %v", err)
	}
	if !readOnly || hasMCPWriteScope(scopes) {
		t.Fatalf("constrainGrant() = scopes %v readOnly %v, want effective read-only", scopes, readOnly)
	}
}

func TestMCPAuthorizationWorkspaceAccessReportsPolicyRestrictions(t *testing.T) {
	tests := []struct {
		name         string
		policy       model.MCPWorkspacePolicy
		wantScopes   []string
		wantToolsets []string
		wantReadOnly bool
	}{
		{
			name: "workspace policy forces read-only",
			policy: model.MCPWorkspacePolicy{
				AllowedToolsets: mustMCPJSON([]string{MCPToolsetContext, MCPToolsetDocs}),
				AllowedScopes: mustMCPJSON([]string{
					MCPScopeContextRead, MCPScopeDocsRead, MCPScopeDocsWrite,
				}),
				EnforceReadOnly: true,
			},
			wantScopes:   []string{MCPScopeContextRead, MCPScopeDocsRead, MCPScopeDocsWrite},
			wantToolsets: []string{MCPToolsetContext, MCPToolsetDocs},
			wantReadOnly: true,
		},
		{
			name: "workspace permits requested writes",
			policy: model.MCPWorkspacePolicy{
				AllowedToolsets: mustMCPJSON([]string{MCPToolsetContext, MCPToolsetDocs}),
				AllowedScopes: mustMCPJSON([]string{
					MCPScopeContextRead, MCPScopeDocsRead, MCPScopeDocsWrite,
				}),
				EnforceReadOnly: false,
			},
			wantScopes:   []string{MCPScopeContextRead, MCPScopeDocsRead, MCPScopeDocsWrite},
			wantToolsets: []string{MCPToolsetContext, MCPToolsetDocs},
		},
	}
	requestedScopes := []string{
		MCPScopeContextRead, MCPScopePMRead,
		MCPScopeDocsRead, MCPScopeDocsWrite,
	}
	proposedToolsets := []string{MCPToolsetContext, MCPToolsetPM, MCPToolsetDocs}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			scopes, toolsets, readOnly := mcpAuthorizationWorkspaceAccess(
				&test.policy,
				requestedScopes,
				proposedToolsets,
			)
			if !slices.Equal(scopes, test.wantScopes) {
				t.Errorf("scopes = %v, want %v", scopes, test.wantScopes)
			}
			if !slices.Equal(toolsets, test.wantToolsets) {
				t.Errorf("toolsets = %v, want %v", toolsets, test.wantToolsets)
			}
			if readOnly != test.wantReadOnly {
				t.Errorf("readOnly = %v, want %v", readOnly, test.wantReadOnly)
			}
		})
	}
}

func TestPlatformToolFlagsFilterRiskyCapabilities(t *testing.T) {
	service := &MCPService{config: MCPServiceConfig{
		PMWriteEnabled: false, DocsWriteEnabled: true, AgentRunEnabled: false,
		CRMEnabled: false, SupportEnabled: true,
	}}
	tests := []struct {
		name string
		tool MCPToolDefinition
		want bool
	}{
		{name: "PM reads remain available", tool: MCPToolDefinition{Toolset: MCPToolsetPM}, want: true},
		{name: "PM writes can be disabled", tool: MCPToolDefinition{Toolset: MCPToolsetPM, Mutating: true}},
		{name: "Docs writes can remain enabled", tool: MCPToolDefinition{Toolset: MCPToolsetDocs, Mutating: true}, want: true},
		{name: "Agent starts can be disabled", tool: MCPToolDefinition{Toolset: MCPToolsetAgents, Name: "start_agent_run"}},
		{name: "Agent reads remain available", tool: MCPToolDefinition{Toolset: MCPToolsetAgents, Name: "get_agent_run"}, want: true},
		{name: "CRM can be disabled", tool: MCPToolDefinition{Toolset: MCPToolsetCRM}},
		{name: "Support can remain enabled", tool: MCPToolDefinition{Toolset: MCPToolsetSupport}, want: true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := service.platformToolEnabled(test.tool); got != test.want {
				t.Fatalf("platformToolEnabled() = %v, want %v", got, test.want)
			}
		})
	}
}

func TestPublicMCPToolCatalogIsBoundedAndExcludesDeferredActions(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	service := &MCPService{commands: commands}
	catalog := service.buildToolCatalog()
	if len(catalog) != 148 {
		t.Fatalf("buildToolCatalog() returned %d tools, want 148", len(catalog))
	}
	expectedTools := map[string]struct {
		toolset  string
		mutating bool
	}{
		"update_help_center_redirect":         {MCPToolsetDocs, true},
		"list_help_center_redirect_targets":   {MCPToolsetDocs, false},
		"preview_help_center_redirect_import": {MCPToolsetDocs, false},
		"apply_help_center_redirect_import":   {MCPToolsetDocs, true},
		"list_help_center_redirect_imports":   {MCPToolsetDocs, false},
		"get_help_center_redirect_backup":     {MCPToolsetDocs, false},
		"restore_help_center_redirect_import": {MCPToolsetDocs, true},

		"list_task_attachments":               {MCPToolsetPM, false},
		"read_task_attachment":                {MCPToolsetPM, false},
		"analyze_task_attachment":             {MCPToolsetPM, false},
		"get_workspace_setup":                 {MCPToolsetContext, false},
		"list_support_conversation_tasks":     {MCPToolsetSupport, false},
		"list_spaces":                         {MCPToolsetDocs, false},
		"list_collections":                    {MCPToolsetDocs, false},
		"search_icons":                        {MCPToolsetDocs, false},
		"create_space":                        {MCPToolsetDocs, true},
		"create_collection":                   {MCPToolsetDocs, true},
		"update_space":                        {MCPToolsetDocs, true},
		"update_collection":                   {MCPToolsetDocs, true},
		"move_document":                       {MCPToolsetDocs, true},
		"link_document_to_object":             {MCPToolsetDocs, true},
		"insert_document_block":               {MCPToolsetDocs, true},
		"create_crm_deal":                     {MCPToolsetCRM, true},
		"get_crm_company":                     {MCPToolsetCRM, false},
		"describe_crm_fields":                 {MCPToolsetCRM, false},
		"upsert_crm_records":                  {MCPToolsetCRM, true},
		"update_task":                         {MCPToolsetPM, true},
		"create_epic":                         {MCPToolsetPM, true},
		"create_task_batch":                   {MCPToolsetPM, true},
		"set_task_dependencies":               {MCPToolsetPM, true},
		"list_task_checklist":                 {MCPToolsetPM, false},
		"create_task_checklist_item":          {MCPToolsetPM, true},
		"update_task_checklist_item":          {MCPToolsetPM, true},
		"get_task_context":                    {MCPToolsetPM, false},
		"update_document":                     {MCPToolsetDocs, true},
		"publish_document":                    {MCPToolsetDocs, true},
		"unpublish_document":                  {MCPToolsetDocs, true},
		"archive_document":                    {MCPToolsetDocs, true},
		"restore_document":                    {MCPToolsetDocs, true},
		"edit_document":                       {MCPToolsetDocs, true},
		"prepare_document_image_upload":       {MCPToolsetDocs, true},
		"complete_document_image_upload":      {MCPToolsetDocs, true},
		"upload_document_image_from_url":      {MCPToolsetDocs, true},
		"read_documents":                      {MCPToolsetDocs, false},
		"publish_documents":                   {MCPToolsetDocs, true},
		"update_help_center_collection_slug":  {MCPToolsetDocs, true},
		"propose_document_change":             {MCPToolsetDocs, true},
		"list_document_change_proposals":      {MCPToolsetDocs, false},
		"apply_document_change_proposal":      {MCPToolsetDocs, true},
		"discard_document_change_proposal":    {MCPToolsetDocs, true},
		"save_support_reply_draft":            {MCPToolsetSupport, true},
		"list_support_attachments":            {MCPToolsetSupport, false},
		"read_support_attachment":             {MCPToolsetSupport, false},
		"list_support_conversation_notes":     {MCPToolsetSupport, false},
		"set_support_conversation_ai_paused":  {MCPToolsetSupport, true},
		"batch_update_support_conversations":  {MCPToolsetSupport, true},
		"merge_support_conversations":         {MCPToolsetSupport, true},
		"get_support_report":                  {MCPToolsetSupport, false},
		"list_support_coverage_gaps":          {MCPToolsetSupport, false},
		"unlink_support_conversation_task":    {MCPToolsetSupport, true},
		"unlink_support_conversation_contact": {MCPToolsetSupport, true},
		"ensure_support_tag":                  {MCPToolsetSupport, true},
	}
	for alias, requirement := range parityMCPCommandRequirements() {
		expectedTools[alias] = struct {
			toolset  string
			mutating bool
		}{requirement.Toolset, requirement.Mutating}
	}
	deferred := map[string]bool{
		"write_document_content":     true,
		"draft_support_reply":        true,
		"send_support_reply":         true,
		"publish_prd_draft":          true,
		"delete_task":                true,
		"delete_task_checklist_item": true,
	}
	for _, tool := range catalog {
		if expected, ok := expectedTools[tool.Name]; ok {
			if tool.Toolset != expected.toolset || tool.Mutating != expected.mutating {
				t.Fatalf("tool %q = toolset %q mutating %v", tool.Name, tool.Toolset, tool.Mutating)
			}
			delete(expectedTools, tool.Name)
		}
		if deferred[tool.Name] {
			t.Fatalf("buildToolCatalog() exposed deferred action %q", tool.Name)
		}
	}
	if len(expectedTools) != 0 {
		t.Fatalf("buildToolCatalog() missing selected tools: %v", expectedTools)
	}
}

func TestPublicMCPToolCatalogSerializesValidRequiredArrays(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	service := &MCPService{commands: commands}

	for _, tool := range service.buildToolCatalog() {
		encoded, err := json.Marshal(tool.InputSchema)
		if err != nil {
			t.Fatalf("marshal input schema for %q: %v", tool.Name, err)
		}
		var schema map[string]any
		if err := json.Unmarshal(encoded, &schema); err != nil {
			t.Fatalf("unmarshal input schema for %q: %v", tool.Name, err)
		}
		required, present := schema["required"]
		if !present {
			continue
		}
		if _, ok := required.([]any); !ok {
			t.Fatalf("tool %q serialized required as %T, want array", tool.Name, required)
		}
	}
}

func TestPublicMCPChecklistSchemasExposeBoundedListAndNullableDueDate(t *testing.T) {
	service := &MCPService{commands: NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)}
	tools := make(map[string]MCPToolDefinition)
	for _, tool := range service.buildToolCatalog() {
		tools[tool.Name] = tool
	}
	listProps := tools["list_task_checklist"].InputSchema["properties"].(map[string]any)
	if limit := listProps["limit"].(map[string]any); limit["maximum"] != 100 {
		t.Fatalf("list checklist limit schema = %#v", limit)
	}
	updateProps := tools["update_task_checklist_item"].InputSchema["properties"].(map[string]any)
	dueDate := updateProps["due_date"].(map[string]any)
	types, ok := dueDate["type"].([]any)
	if !ok || len(types) != 2 || types[0] != "string" || types[1] != "null" {
		t.Fatalf("update checklist due_date schema = %#v", dueDate)
	}
}

func TestPublicMCPToolTitlesAreSentenceCase(t *testing.T) {
	commands := NewInternalCommandService(nil, nil, nil, nil, nil, nil, nil, nil)
	service := &MCPService{commands: commands}
	for _, tool := range service.buildToolCatalog() {
		if tool.Title == "" || strings.Contains(tool.Title, "_") || tool.Title == tool.Name {
			t.Errorf("tool %q has display title %q, want a sentence-case title", tool.Name, tool.Title)
		}
		if first := tool.Title[:1]; first != strings.ToUpper(first) {
			t.Errorf("tool %q title %q must start with a capital letter", tool.Name, tool.Title)
		}
	}
	for name, want := range map[string]string{
		"list_crm_companies":              "List CRM companies",
		"list_pm_labels":                  "List PM labels",
		"list_team_workflows_with_stages": "List team workflows with stages",
	} {
		if got := mcpToolTitle(name); got != want {
			t.Errorf("mcpToolTitle(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestMCPDashboardCustomerReplyAccess(t *testing.T) {
	db, err := gorm.Open(sqlite.Open("file:"+t.Name()+"?mode=memory&cache=shared"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Exec(`CREATE TABLE mcp_workspace_policies (workspace_id TEXT PRIMARY KEY, enabled BOOLEAN, allowed_toolsets BLOB, allowed_scopes BLOB);
		INSERT INTO mcp_workspace_policies VALUES ('workspace', true, CAST('["support"]' AS BLOB), CAST('["helpin.support.write","helpin.support.reply"]' AS BLOB))`).Error; err != nil {
		t.Fatal(err)
	}
	s := &MCPService{
		repo:   repository.NewMCPRepository(db),
		authz:  authorization.NewAuthzService(db, connectionMembers{}, nil),
		config: MCPServiceConfig{ServerEnabled: true, SupportEnabled: true},
		tools:  map[string]MCPToolDefinition{},
	}
	for _, tool := range PublicToolCatalog() {
		s.tools[tool.Name] = tool
	}
	for _, tc := range []struct {
		name, scope                               string
		readOnly, active, wantReadOnly, wantReply bool
	}{
		{"internal notes", MCPScopeSupportWrite, false, true, false, false},
		{"customer replies", MCPScopeSupportReply, false, true, false, true},
		{"read-only grant", MCPScopeSupportReply, true, true, true, false},
		{"revoked connection", MCPScopeSupportReply, false, false, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			principal := &model.MCPPrincipal{WorkspaceID: "workspace", UserID: "owner", Toolsets: []string{MCPToolsetSupport}, Scopes: []string{tc.scope}, ReadOnly: tc.readOnly}
			readOnly, reply := s.dashboardWriteAccess(t.Context(), principal, tc.active)
			if readOnly != tc.wantReadOnly || reply != tc.wantReply {
				t.Fatalf("got readOnly=%v, reply=%v; want %v, %v", readOnly, reply, tc.wantReadOnly, tc.wantReply)
			}
		})
	}
}

func TestMCPContextReportsCatalogChanges(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		"CREATE TABLE workspaces (id TEXT PRIMARY KEY, name TEXT, slug TEXT)",
		"INSERT INTO workspaces VALUES ('ws', 'Example', 'example')",
		"CREATE TABLE users (id TEXT PRIMARY KEY, full_name TEXT)",
		"INSERT INTO users VALUES ('u', 'Member')",
	} {
		if err := db.Exec(statement).Error; err != nil {
			t.Fatal(err)
		}
	}
	s := newMCPExtensionTestService()
	s.userRepo = repository.NewUserRepository(db)
	s.workspaceRepo = repository.NewWorkspaceRepository(db)
	s.authz = &authorization.AuthzService{}
	s.updateCatalogRevision()
	before := s.catalogRevision
	if err := s.RegisterToolExtensions(mcpTestExtension("create_thing")); err != nil {
		t.Fatal(err)
	}
	current := s.catalogRevision
	s.updateCatalogRevision()
	if current == before || current != s.catalogRevision {
		t.Fatal("catalog revision must change on registration and remain stable on recomputation")
	}
	principal := &model.MCPPrincipal{UserID: "u", WorkspaceID: "ws", ReadOnly: true}
	for _, known := range []string{"", current, before} {
		args := map[string]string{}
		if known != "" {
			args["known_catalog_revision"] = known
		}
		result, err := s.executeSpecialMCPTool(t.Context(), principal, &authorization.Actor{Role: model.RoleAdmin}, "get_current_context", mustMCPJSON(args))
		if err != nil {
			t.Fatal(err)
		}
		data := result.Data.(map[string]any)
		if data["catalog_revision"] != current || data["server_version"] != MCPServerVersion || data["read_only"] != true || result.Links["release_notes"] == "" {
			t.Fatalf("unexpected context: %+v", result)
		}
		if (data["refresh_tools"] == true) != (known == before) {
			t.Errorf("known revision %q: unexpected refresh hint %v", known, data["refresh_tools"])
		}
	}
}
