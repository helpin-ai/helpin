package handler

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
	flowtemplates "github.com/helpin-ai/helpin/server/internal/templates"
)

// AutomationHandler exposes the product-level Automation API facade.
type AutomationHandler struct {
	automationService   *service.AutomationInventoryService
	ruleEngine          *service.AutomationRuleEngine
	agentService        *service.AgentService
	templateRegistry    *flowtemplates.Registry
	templateInstaller   *flowtemplates.Installer
	templateUninstaller *flowtemplates.Uninstaller
}

// NewAutomationHandler creates a new AutomationHandler.
func NewAutomationHandler(
	automationService *service.AutomationInventoryService,
	ruleEngine *service.AutomationRuleEngine,
	agentService *service.AgentService,
	templateRegistry *flowtemplates.Registry,
	templateInstaller *flowtemplates.Installer,
	templateUninstaller *flowtemplates.Uninstaller,
) *AutomationHandler {
	return &AutomationHandler{
		automationService:   automationService,
		ruleEngine:          ruleEngine,
		agentService:        agentService,
		templateRegistry:    templateRegistry,
		templateInstaller:   templateInstaller,
		templateUninstaller: templateUninstaller,
	}
}

// GetOverview handles GET /api/automation/overview.
func (h *AutomationHandler) GetOverview(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.automationService == nil {
		writeError(w, http.StatusServiceUnavailable, "automation inventory is unavailable")
		return
	}

	inventory, err := h.automationService.GetWorkspaceInventory(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if inventory == nil {
		writeJSON(w, http.StatusOK, model.AutomationInventoryResponse{})
		return
	}
	writeJSON(w, http.StatusOK, inventory)
}

// ListFlows handles GET /api/automation/flows.
func (h *AutomationHandler) ListFlows(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	workflowID := r.URL.Query().Get("workflow_id")
	var (
		rules []model.AutomationRule
		err   error
	)
	if workflowID != "" {
		rules, err = h.ruleEngine.ListRulesByWorkflow(r.Context(), workspaceID, workflowID)
	} else {
		rules, err = h.ruleEngine.ListRules(r.Context(), workspaceID)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rules == nil {
		rules = []model.AutomationRule{}
	}
	writeJSON(w, http.StatusOK, rules)
}

// CreateFlow handles POST /api/automation/flows.
func (h *AutomationHandler) CreateFlow(w http.ResponseWriter, r *http.Request) {
	var req model.CreateAutomationRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if req.WorkspaceID == "" {
		req.WorkspaceID = workspaceID
	}

	rule, err := h.ruleEngine.CreateRuleForActor(r.Context(), workspaceID, middleware.GetUserID(r.Context()), req)
	if err != nil {
		writeWorkspaceSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, rule)
}

// GetFlow handles GET /api/automation/flows/{id}.
func (h *AutomationHandler) GetFlow(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	flowID := chi.URLParam(r, "id")
	if workspaceID == "" || flowID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and flow_id are required")
		return
	}

	rule, err := h.ruleEngine.GetRule(r.Context(), workspaceID, flowID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if rule == nil {
		writeError(w, http.StatusNotFound, "flow not found")
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// UpdateFlow handles PUT /api/automation/flows/{id}.
func (h *AutomationHandler) UpdateFlow(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	flowID := chi.URLParam(r, "id")
	if workspaceID == "" || flowID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and flow_id are required")
		return
	}

	var req model.UpdateAutomationRuleRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	rule, err := h.ruleEngine.UpdateRule(r.Context(), workspaceID, flowID, req)
	if err != nil {
		writeWorkspaceSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rule)
}

// DeleteFlow handles DELETE /api/automation/flows/{id}.
func (h *AutomationHandler) DeleteFlow(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	flowID := chi.URLParam(r, "id")
	if workspaceID == "" || flowID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and flow_id are required")
		return
	}

	if err := h.ruleEngine.DeleteRule(r.Context(), workspaceID, flowID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "flow deleted"})
}

// RunFlowNow handles POST /api/automation/flows/{id}/run.
func (h *AutomationHandler) RunFlowNow(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	flowID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())
	if workspaceID == "" || flowID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and flow_id are required")
		return
	}

	run, err := h.ruleEngine.ExecuteManualRule(r.Context(), workspaceID, flowID, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

// ListFlowTemplates handles GET /api/automation/templates.
func (h *AutomationHandler) ListFlowTemplates(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.templateRegistry == nil {
		writeError(w, http.StatusServiceUnavailable, "flow templates are unavailable")
		return
	}
	writeJSON(w, http.StatusOK, h.templateRegistry.List())
}

// GetFlowTemplate handles GET /api/automation/templates/{key}.
func (h *AutomationHandler) GetFlowTemplate(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	templateKey := chi.URLParam(r, "key")
	if workspaceID == "" || templateKey == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and template_key are required")
		return
	}
	if h.templateRegistry == nil {
		writeError(w, http.StatusServiceUnavailable, "flow templates are unavailable")
		return
	}
	tmpl, ok := h.templateRegistry.Get(templateKey)
	if !ok {
		writeError(w, http.StatusNotFound, "flow template not found")
		return
	}
	writeJSON(w, http.StatusOK, tmpl)
}

type installFlowTemplateRequest struct {
	Name           string                                  `json:"name"`
	Description    string                                  `json:"description,omitempty"`
	AgentName      string                                  `json:"agent_name,omitempty"`
	Inputs         map[string]any                          `json:"inputs"`
	AgentOverrides *model.CreateAgentFromTemplateOverrides `json:"agent_overrides,omitempty"`
}

// InstallFlowTemplate handles POST /api/automation/templates/{key}/install.
func (h *AutomationHandler) InstallFlowTemplate(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	templateKey := chi.URLParam(r, "key")
	if workspaceID == "" || templateKey == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and template_key are required")
		return
	}
	if h.templateInstaller == nil {
		writeError(w, http.StatusServiceUnavailable, "flow templates are unavailable")
		return
	}

	var req installFlowTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	result, err := h.templateInstaller.Install(r.Context(), flowtemplates.InstallRequest{
		WorkspaceID:    workspaceID,
		TemplateKey:    templateKey,
		ActorID:        middleware.GetUserID(r.Context()),
		Name:           req.Name,
		Description:    req.Description,
		AgentName:      req.AgentName,
		Inputs:         req.Inputs,
		AgentOverrides: req.AgentOverrides,
	})
	if err != nil {
		writeFlowTemplateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

type uninstallFlowTemplateRequest struct {
	DeleteCreatedAgent bool `json:"delete_created_agent"`
}

// UninstallFlowTemplate handles POST /api/automation/template-instances/{instanceID}/uninstall.
func (h *AutomationHandler) UninstallFlowTemplate(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	instanceID := chi.URLParam(r, "instanceID")
	if workspaceID == "" || instanceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id and template_instance_id are required")
		return
	}
	if h.templateUninstaller == nil {
		writeError(w, http.StatusServiceUnavailable, "flow templates are unavailable")
		return
	}

	var req uninstallFlowTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	result, err := h.templateUninstaller.Uninstall(r.Context(), flowtemplates.UninstallRequest{
		WorkspaceID:        workspaceID,
		TemplateInstanceID: instanceID,
		ActorID:            middleware.GetUserID(r.Context()),
		DeleteCreatedAgent: req.DeleteCreatedAgent,
	})
	if err != nil {
		writeFlowTemplateError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func writeFlowTemplateError(w http.ResponseWriter, r *http.Request, err error) {
	if templateErr, ok := flowtemplates.ClassifyError(err); ok {
		switch templateErr.Kind {
		case flowtemplates.ErrorKindValidation:
			writeError(w, http.StatusBadRequest, templateErr.Error())
		case flowtemplates.ErrorKindNotFound:
			writeError(w, http.StatusNotFound, templateErr.Error())
		case flowtemplates.ErrorKindConflict:
			writeError(w, http.StatusConflict, templateErr.Error())
		default:
			slog.ErrorContext(r.Context(), "flow template operation failed", "error", err)
			writeError(w, http.StatusInternalServerError, "flow template operation failed")
		}
		return
	}
	slog.ErrorContext(r.Context(), "flow template operation failed", "error", err)
	writeError(w, http.StatusInternalServerError, "flow template operation failed")
}

// ListActivity handles GET /api/automation/activity.
func (h *AutomationHandler) ListActivity(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.automationService == nil {
		writeError(w, http.StatusServiceUnavailable, "automation inventory is unavailable")
		return
	}

	firedAfter, err := parseExecutionTimeFilter(r.URL.Query().Get("fired_after"), false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid fired_after")
		return
	}
	firedBefore, err := parseExecutionTimeFilter(r.URL.Query().Get("fired_before"), true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid fired_before")
		return
	}

	filters := model.TriggerExecutionListFilters{
		ActorID:        queryStringPtr(r, "actor_id"),
		NeedsAttention: r.URL.Query().Get("needs_attention") == "true",
		ExecutionID:    queryStringPtr(r, "execution_id"),
		AgentID:        queryStringPtr(r, "agent_id"),
		BindingID:      queryStringPtr(r, "binding_id"),
		TriggerType:    queryStringPtrWithFallback(r, "trigger_type"),
		BindingKind:    queryStringPtrWithFallback(r, "binding_kind", "source"),
		Status:         queryStringPtr(r, "status"),
		ReferenceID:    queryStringPtr(r, "reference_id"),
		RunID:          queryStringPtr(r, "run_id"),
		FiredAfter:     firedAfter,
		FiredBefore:    firedBefore,
	}
	pagination := queryPagination(r)
	if pagination.PerPage <= 0 {
		pagination.PerPage = 25
	}
	if pagination.PerPage > 100 {
		pagination.PerPage = 100
	}

	result, err := h.automationService.ListTriggerExecutions(r.Context(), workspaceID, filters, pagination)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// ListTriggerCatalog handles GET /api/automation/library/triggers.
func (h *AutomationHandler) ListTriggerCatalog(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	if h.automationService == nil {
		writeError(w, http.StatusServiceUnavailable, "automation inventory is unavailable")
		return
	}

	inventory, err := h.automationService.GetWorkspaceInventory(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if inventory == nil || inventory.TriggerCatalog == nil {
		writeJSON(w, http.StatusOK, []model.AutomationTriggerCatalogEntry{})
		return
	}
	writeJSON(w, http.StatusOK, inventory.TriggerCatalog)
}

// ListToolCatalog handles GET /api/automation/library/tools.
func (h *AutomationHandler) ListToolCatalog(w http.ResponseWriter, r *http.Request) {
	catalog, err := h.agentService.ListToolCatalogForWorkspace(r.Context(), getWorkspaceID(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}

// ListAgentTemplates handles GET /api/automation/agent-templates.
func (h *AutomationHandler) ListAgentTemplates(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	templates, err := h.agentService.ListAgentTemplates(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if templates == nil {
		templates = []model.AgentTemplate{}
	}
	writeJSON(w, http.StatusOK, templates)
}

// GetAgentTemplate handles GET /api/automation/agent-templates/{id}.
func (h *AutomationHandler) GetAgentTemplate(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	templateID := chi.URLParam(r, "id")
	template, err := h.agentService.GetAgentTemplate(r.Context(), workspaceID, templateID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, template)
}

// CreateAgentFromTemplate handles POST /api/automation/agent-templates/{id}/create-agent.
func (h *AutomationHandler) CreateAgentFromTemplate(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	templateID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateAgentFromTemplateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result, err := h.agentService.CreateAgentFromTemplate(r.Context(), workspaceID, templateID, req, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, result)
}

// ListSkillCatalog handles GET /api/automation/library/skills.
func (h *AutomationHandler) ListSkillCatalog(w http.ResponseWriter, r *http.Request) {
	catalog, err := h.agentService.ListSkillCatalog(r.Context(), getWorkspaceID(r))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, catalog)
}

func writeWorkspaceSkillError(w http.ResponseWriter, err error) {
	var entitlementErr *service.EntitlementError
	switch {
	case errors.As(err, &entitlementErr):
		writeError(w, http.StatusPaymentRequired, entitlementErr.Error())
	case errors.Is(err, service.ErrWorkspaceSkillNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrWorkspaceSkillStorageUnavailable):
		writeError(w, http.StatusInternalServerError, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// ImportSkill handles POST /api/automation/library/skills/import.
func (h *AutomationHandler) ImportSkill(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())
	r.Body = http.MaxBytesReader(w, r.Body, 10*1024*1024)
	if err := r.ParseMultipartForm(4 * 1024 * 1024); err != nil {
		writeError(w, http.StatusBadRequest, "invalid multipart form")
		return
	}
	file, header, err := r.FormFile("archive")
	if err != nil {
		writeError(w, http.StatusBadRequest, "archive file is required")
		return
	}
	defer file.Close()
	var sourceRuntime *string
	if raw := r.FormValue("source_runtime"); raw != "" {
		sourceRuntime = &raw
	}
	skill, err := h.agentService.ImportWorkspaceSkill(r.Context(), workspaceID, actorID, header.Filename, file, header.Size, sourceRuntime)
	if err != nil {
		writeWorkspaceSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, skill)
}

// CreateSkill handles POST /api/automation/library/skills.
func (h *AutomationHandler) CreateSkill(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())
	var req model.CreateWorkspaceSkillRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	skill, err := h.agentService.CreateWorkspaceSkill(r.Context(), workspaceID, actorID, req)
	if err != nil {
		writeWorkspaceSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, skill)
}

// UpdateSkill handles PUT /api/automation/library/skills/{id}.
func (h *AutomationHandler) UpdateSkill(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")
	var req model.UpdateWorkspaceSkillRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	skill, err := h.agentService.UpdateWorkspaceSkill(r.Context(), workspaceID, id, req)
	if err != nil {
		writeWorkspaceSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, skill)
}

// DeleteSkill handles DELETE /api/automation/library/skills/{id}.
func (h *AutomationHandler) DeleteSkill(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")
	if err := h.agentService.DeleteWorkspaceSkill(r.Context(), workspaceID, id); err != nil {
		writeWorkspaceSkillError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "skill archived"})
}

// ListAgents handles GET /api/automation/agents.
func (h *AutomationHandler) ListAgents(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	agents, err := h.agentService.ListAgentsForActor(r.Context(), workspaceID, authorization.GetActor(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if agents == nil {
		agents = []model.Agent{}
	}
	writeJSON(w, http.StatusOK, agents)
}

// GetAgentFleet handles GET /api/automation/agent-fleet.
func (h *AutomationHandler) GetAgentFleet(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	fleet, err := h.agentService.GetAgentFleet(r.Context(), workspaceID, authorization.GetActor(r.Context()))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, fleet)
}

// DraftCustomAgent handles POST /api/automation/agents/draft.
func (h *AutomationHandler) DraftCustomAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}

	var req model.CustomAgentDraftRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	result, err := h.agentService.DraftCustomAgent(r.Context(), workspaceID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// CreateAgent handles POST /api/automation/agents.
func (h *AutomationHandler) CreateAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.CreateAgentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.WorkspaceID = workspaceID

	agent, err := h.agentService.CreateAgent(r.Context(), req, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, agent)
}

// GetAgent handles GET /api/automation/agents/{id}.
func (h *AutomationHandler) GetAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")

	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, id, authorization.GetActor(r.Context())); err != nil {
		writeBillingAwareError(w, http.StatusForbidden, err)
		return
	}
	agent, err := h.agentService.GetAgent(r.Context(), workspaceID, id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, agent)
}

// UpdateAgent handles PUT /api/automation/agents/{id}.
func (h *AutomationHandler) UpdateAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.UpdateAgentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, id, authorization.GetActor(r.Context())); err != nil {
		writeBillingAwareError(w, http.StatusForbidden, err)
		return
	}

	agent, err := h.agentService.UpdateAgent(r.Context(), workspaceID, id, req, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, agent)
}

func (h *AutomationHandler) ListAgentVersions(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	agentID := chi.URLParam(r, "id")
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, agentID, authorization.GetActor(r.Context())); err != nil {
		writeBillingAwareError(w, http.StatusForbidden, err)
		return
	}
	versions, err := h.agentService.ListAgentVersions(r.Context(), workspaceID, agentID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, versions)
}

func (h *AutomationHandler) CreateAgentVersion(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	agentID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, agentID, authorization.GetActor(r.Context())); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	var req model.CreateAgentVersionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.WorkspaceID = workspaceID
	req.AgentID = agentID
	version, err := h.agentService.CreateAgentVersion(r.Context(), workspaceID, agentID, req, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, version)
}

func (h *AutomationHandler) UpdateAgentVersion(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	agentID := chi.URLParam(r, "id")
	versionID := chi.URLParam(r, "versionID")
	actorID := middleware.GetUserID(r.Context())
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, agentID, authorization.GetActor(r.Context())); err != nil {
		writeBillingAwareError(w, http.StatusForbidden, err)
		return
	}
	var req model.UpdateAgentVersionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	version, err := h.agentService.UpdateAgentVersion(r.Context(), workspaceID, agentID, versionID, req, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (h *AutomationHandler) ActivateAgentVersion(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	agentID := chi.URLParam(r, "id")
	versionID := chi.URLParam(r, "versionID")
	actorID := middleware.GetUserID(r.Context())
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, agentID, authorization.GetActor(r.Context())); err != nil {
		writeBillingAwareError(w, http.StatusForbidden, err)
		return
	}
	agent, err := h.agentService.ActivateAgentVersion(r.Context(), workspaceID, agentID, versionID, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusOK, agent)
}

func (h *AutomationHandler) DeleteAgentVersion(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	agentID := chi.URLParam(r, "id")
	versionID := chi.URLParam(r, "versionID")
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, agentID, authorization.GetActor(r.Context())); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err := h.agentService.DeleteAgentVersion(r.Context(), workspaceID, agentID, versionID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// DeleteAgent handles DELETE /api/automation/agents/{id}.
func (h *AutomationHandler) DeleteAgent(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, id, authorization.GetActor(r.Context())); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	if err := h.agentService.DeleteAgent(r.Context(), workspaceID, id, actorID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

// GetAgentUsage handles GET /api/automation/agents/{id}/usage.
func (h *AutomationHandler) GetAgentUsage(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")

	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, id, authorization.GetActor(r.Context())); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	summary, err := h.agentService.GetAgentUsageSummary(r.Context(), workspaceID, id)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, summary)
}

// GetAgentAnalytics handles GET /api/automation/agents/{id}/analytics.
func (h *AutomationHandler) GetAgentAnalytics(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	id := chi.URLParam(r, "id")

	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, id, authorization.GetActor(r.Context())); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}
	analytics, err := h.agentService.GetAgentAnalytics(r.Context(), workspaceID, id, r.URL.Query().Get("range"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, analytics)
}

// ListRuns handles GET /api/automation/runs.
func (h *AutomationHandler) ListRuns(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	targetType := r.URL.Query().Get("target_type")
	targetID := r.URL.Query().Get("target_id")

	if targetType != "" || targetID != "" {
		runs, err := h.agentService.ListTargetRuns(r.Context(), workspaceID, targetType, targetID)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		if runs == nil {
			runs = []model.AgentRun{}
		}
		writeJSON(w, http.StatusOK, runs)
		return
	}

	pagination := queryAgentRunPagination(r)
	runs, total, err := h.agentService.ListWorkspaceRuns(r.Context(), workspaceID, pagination)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if runs == nil {
		runs = []model.AgentRun{}
	}

	totalPages := 0
	if pagination.PerPage > 0 {
		totalPages = int((total + int64(pagination.PerPage) - 1) / int64(pagination.PerPage))
	}
	writeJSON(w, http.StatusOK, model.PaginatedResponse{
		Data:       runs,
		Total:      int(total),
		Page:       pagination.Page,
		PerPage:    pagination.PerPage,
		TotalPages: totalPages,
	})
}

// GetRunAttentionCount handles GET /api/automation/runs/attention-count.
func (h *AutomationHandler) GetRunAttentionCount(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	count, err := h.agentService.CountWorkspaceRunsRequiringAttention(r.Context(), workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.AgentRunAttentionCountResponse{
		Count: count,
	})
}

// StartRun handles POST /api/automation/runs.
func (h *AutomationHandler) StartRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	actorID := middleware.GetUserID(r.Context())

	var req model.StartTargetAgentRunRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.agentService.RequireActorCanUseAgent(r.Context(), workspaceID, req.AgentID, authorization.GetActor(r.Context())); err != nil {
		writeError(w, http.StatusForbidden, err.Error())
		return
	}

	run, err := h.agentService.StartTargetRun(r.Context(), workspaceID, req.TargetType, req.TargetID, model.StartAgentRunRequest{
		AgentID:           req.AgentID,
		AdditionalContext: req.AdditionalContext,
		BaseBranch:        req.BaseBranch,
		WorkingBranch:     req.WorkingBranch,
	}, actorID)
	if err != nil {
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, http.StatusCreated, run)
}

// GetRun handles GET /api/automation/runs/{id}.
func (h *AutomationHandler) GetRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")

	run, err := h.agentService.GetAgentRun(r.Context(), workspaceID, runID)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// ListRunMessages handles GET /api/automation/runs/{id}/messages.
func (h *AutomationHandler) ListRunMessages(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")

	messages, err := h.agentService.ListRunMessages(r.Context(), workspaceID, runID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if messages == nil {
		messages = []model.AgentRunMessage{}
	}
	writeJSON(w, http.StatusOK, messages)
}

// SendRunMessage handles POST /api/automation/runs/{id}/messages.
func (h *AutomationHandler) SendRunMessage(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.SendAgentRunMessageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	message, err := h.agentService.SendRunMessage(r.Context(), workspaceID, runID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, message)
}

// ListRunArtifacts handles GET /api/automation/runs/{id}/artifacts.
func (h *AutomationHandler) ListRunArtifacts(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")

	artifacts, err := h.agentService.ListRunArtifacts(r.Context(), workspaceID, runID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if artifacts == nil {
		artifacts = []model.AgentRunArtifact{}
	}
	writeJSON(w, http.StatusOK, artifacts)
}

// ResumeRun handles POST /api/automation/runs/{id}/resume.
func (h *AutomationHandler) ResumeRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.ResumeAgentRunRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	run, err := h.agentService.ResumeRun(r.Context(), workspaceID, runID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// ContinueRun handles POST /api/automation/runs/{id}/continue.
func (h *AutomationHandler) ContinueRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.ContinueAgentRunRequest
	if err := decodeJSON(r, &req); err != nil && r.ContentLength > 0 {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	run, err := h.agentService.ContinueTerminalRun(r.Context(), workspaceID, runID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// ApproveRun handles POST /api/automation/runs/{id}/approve.
func (h *AutomationHandler) ApproveRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	req := model.ApproveAgentRunRequest{SendMessage: true}
	if err := decodeJSON(r, &req); err != nil && r.ContentLength > 0 {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	run, err := h.agentService.ApproveRun(r.Context(), workspaceID, runID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// RequestRunChanges handles POST /api/automation/runs/{id}/request-changes.
func (h *AutomationHandler) RequestRunChanges(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.SendAgentRunRequestChangesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	run, err := h.agentService.RequestRunChanges(r.Context(), workspaceID, runID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// CancelRun handles POST /api/automation/runs/{id}/cancel.
func (h *AutomationHandler) CancelRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	run, err := h.agentService.CancelRun(r.Context(), workspaceID, runID, actorID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}

// HandoffRun handles POST /api/automation/runs/{id}/handoff.
func (h *AutomationHandler) HandoffRun(w http.ResponseWriter, r *http.Request) {
	workspaceID := getWorkspaceID(r)
	runID := chi.URLParam(r, "id")
	actorID := middleware.GetUserID(r.Context())

	var req model.HandoffAgentRunRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	run, err := h.agentService.HandoffRun(r.Context(), workspaceID, runID, actorID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, run)
}
