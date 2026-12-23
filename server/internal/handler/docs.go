package handler

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// writeDocsError maps service-layer sentinel errors from the docs module
// to precise HTTP status codes and user-safe messages. Unrecognised errors
// fall through to 500 with a generic message so raw internal errors never
// leak to the wire.
func writeDocsError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrDocsContentConflict):
		writeError(w, http.StatusConflict, "document changed; reread and retry")
	case errors.Is(err, service.ErrDocsCollectionNotFound),
		errors.Is(err, service.ErrDocsSpaceNotFound):
		writeError(w, http.StatusNotFound, err.Error())
	case errors.Is(err, service.ErrDocsCollectionNameRequired),
		errors.Is(err, service.ErrDocsCollectionParentNotFound),
		errors.Is(err, service.ErrDocsCollectionParentDifferentSpace),
		errors.Is(err, service.ErrDocsCollectionSelfParent),
		errors.Is(err, service.ErrDocsCollectionCycle),
		errors.Is(err, service.ErrDocsCollectionDepthExceeded):
		writeError(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, service.ErrDocsCrossWorkspace):
		writeError(w, http.StatusForbidden, err.Error())
	case errors.Is(err, service.ErrDocsDocumentLocked):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		slog.Error("unexpected docs error", "error", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
}

func writeDocsBlockMutationError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, service.ErrDocsContentConflict):
		writeError(w, http.StatusConflict, "document changed; reread and retry")
	case errors.Is(err, service.ErrDocsStaleBlockRevision):
		writeError(w, http.StatusConflict, "block revision is stale")
	case errors.Is(err, service.ErrDocsDocumentLocked):
		writeError(w, http.StatusForbidden, err.Error())
	default:
		writeError(w, http.StatusBadRequest, err.Error())
	}
}

// DocsHandler handles HTTP requests for the Docs module.
type DocsHandler struct {
	publicWidgetURL      string
	publicSDKURL         string
	spaceSvc             *service.DocsSpaceService
	collectionSvc        *service.DocsCollectionService
	documentSvc          *service.DocsDocumentService
	contentSvc           *service.DocsContentService
	blockSvc             *service.DocsBlockService
	aiSectionSvc         *service.DocsAISectionService
	changeProposalSvc    *service.DocsChangeProposalService
	referencesSvc        *service.DocsReferencesService
	versionSvc           *service.DocsVersionService
	linkSvc              *service.DocsLinkService
	helpcenterSvc        *service.DocsHelpcenterService
	translationSvc       *service.DocsHelpcenterTranslationService
	searchSvc            *service.DocsSearchService
	importService        *service.DocsImportService
	aiRewriteSvc         *service.DocsAIRewriteService
	imageEditSvc         *service.DocsImageEditService
	embeddingSvc         *service.DocsEmbeddingService
	embedResolverSvc     *service.DocsEmbedResolverService
	entityRefResolverSvc *service.DocsEntityReferenceResolverService
	agentService         *service.AgentService
	commentService       *service.PMCommentService
	jwtManager           *auth.JWTManager
	supportEventRecorder service.SupportEventRecorder
	supportWidgetConfig  supportWidgetConfigProvider
	aiSearchSvc          *service.HelpcenterAISearchService
	helpAssistant        *service.HelpAssistantService
	supportRequestURL    func(ctx context.Context, workspaceID string) string
	apiReferenceSvc      *service.DocsAPIReferenceService
}

// SetHelpcenterAISearchService injects the public semantic-search / AI-answer
// service (nil leaves the endpoints returning 404-equivalent responses).
func (h *DocsHandler) SetHelpcenterAISearchService(svc *service.HelpcenterAISearchService) {
	h.aiSearchSvc = svc
}

// SetAPIReferenceService injects OpenAPI reference management and public rendering support.
func (h *DocsHandler) SetAPIReferenceService(svc *service.DocsAPIReferenceService) {
	h.apiReferenceSvc = svc
}

type supportWidgetConfigProvider interface {
	GetInstallation(ctx context.Context, workspaceID string) (*model.SupportWidgetInstallation, *model.SupportInboxSettings, error)
}

type publicHelpcenterConfigResponse struct {
	PublicWidgetURL string `json:"public_widget_url,omitempty"`
	PublicSDKURL    string `json:"public_sdk_url,omitempty"`
	*model.DocsHelpcenterConfig
	SupportWidgetKey *string `json:"support_widget_key,omitempty"`
	// AIAssistantEnabled reports whether the help center offers the Ask AI
	// help assistant.
	AIAssistantEnabled bool `json:"ai_assistant_enabled"`
	// SupportRequestURL is the customer portal's new-request form, where the
	// help assistant hands visitors off; empty when the portal takes none.
	SupportRequestURL string `json:"support_request_url,omitempty"`
}

type publicHelpcenterBootstrapResponse struct {
	Config     publicHelpcenterConfigResponse `json:"config"`
	Locale     string                         `json:"locale"`
	Spaces     []model.PublicSpaceResponse    `json:"spaces"`
	RedirectTo string                         `json:"redirect_to,omitempty"`
}

// NewDocsHandler creates a new DocsHandler.
func NewDocsHandler(
	spaceSvc *service.DocsSpaceService,
	collectionSvc *service.DocsCollectionService,
	documentSvc *service.DocsDocumentService,
	contentSvc *service.DocsContentService,
	blockSvc *service.DocsBlockService,
	aiSectionSvc *service.DocsAISectionService,
	changeProposalSvc *service.DocsChangeProposalService,
	referencesSvc *service.DocsReferencesService,
	versionSvc *service.DocsVersionService,
	linkSvc *service.DocsLinkService,
	helpcenterSvc *service.DocsHelpcenterService,
	translationSvc *service.DocsHelpcenterTranslationService,
	searchSvc *service.DocsSearchService,
	importService *service.DocsImportService,
	embeddingSvc *service.DocsEmbeddingService,
	embedResolverSvc *service.DocsEmbedResolverService,
	entityRefResolverSvc *service.DocsEntityReferenceResolverService,
	agentService *service.AgentService,
	commentService *service.PMCommentService,
	jwtManager *auth.JWTManager,
) *DocsHandler {
	return &DocsHandler{
		spaceSvc:             spaceSvc,
		collectionSvc:        collectionSvc,
		documentSvc:          documentSvc,
		contentSvc:           contentSvc,
		blockSvc:             blockSvc,
		aiSectionSvc:         aiSectionSvc,
		changeProposalSvc:    changeProposalSvc,
		referencesSvc:        referencesSvc,
		versionSvc:           versionSvc,
		linkSvc:              linkSvc,
		helpcenterSvc:        helpcenterSvc,
		translationSvc:       translationSvc,
		searchSvc:            searchSvc,
		importService:        importService,
		embeddingSvc:         embeddingSvc,
		embedResolverSvc:     embedResolverSvc,
		entityRefResolverSvc: entityRefResolverSvc,
		agentService:         agentService,
		commentService:       commentService,
		jwtManager:           jwtManager,
	}
}

// SetImageEditService injects the reusable document image editing tool.
func (h *DocsHandler) SetImageEditService(svc *service.DocsImageEditService) { h.imageEditSvc = svc }

// EditImage handles POST /docs/documents/{docId}/images/edit.
func (h *DocsHandler) EditImage(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	if _, ok := h.requireDocumentInWorkspace(w, r, docID); !ok {
		return
	}
	var req model.EditDocsImageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if h.imageEditSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "AI image editing is not configured")
		return
	}
	result, err := h.imageEditSvc.Edit(r.Context(), getWorkspaceID(r), middleware.GetUserID(r.Context()), docID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// SetSupportEventRecorder injects the event recorder for coverage telemetry.
func (h *DocsHandler) SetSupportEventRecorder(r service.SupportEventRecorder) {
	if h == nil {
		return
	}
	h.supportEventRecorder = r
}

func (h *DocsHandler) SetSupportWidgetConfigProvider(p supportWidgetConfigProvider) {
	if h == nil {
		return
	}
	h.supportWidgetConfig = p
}

func (h *DocsHandler) recordSupportEvent(input service.SupportEventInput) {
	if h.supportEventRecorder == nil {
		return
	}
	h.supportEventRecorder.RecordEventBestEffort(input)
}

func (h *DocsHandler) requireDocumentInWorkspace(w http.ResponseWriter, r *http.Request, docID string) (*model.DocsDocument, bool) {
	doc, err := h.documentSvc.Get(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	visible := false
	if doc != nil {
		visible, err = h.inVisibleSpace(r, doc.WorkspaceID, doc.SpaceID)
		if err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return nil, false
		}
	}
	if !visible {
		writeError(w, http.StatusNotFound, "document not found")
		return nil, false
	}
	return doc, true
}

// docsObjectParams maps the docs URL params that name an object to the kind
// RequireObjectAccess checks.
var docsObjectParams = []struct{ param, kind string }{
	{"docId", "document"},
	{"collectionId", "collection"},
	{"referenceId", "API reference"},
	{"spaceId", "space"},
	{"linkId", "link"},
}

// RequireObjectAccess answers 404 when a docs URL param names an object
// outside the selected workspace or in a team_only space the actor is not
// on. 404, not 403, so foreign IDs are not confirmed. Mount it on a chi
// Group so URL params are already resolved.
func (h *DocsHandler) RequireObjectAccess(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		for _, p := range docsObjectParams {
			id := chi.URLParam(r, p.param)
			if id == "" {
				continue
			}
			visible, err := h.docsObjectVisible(r, p.kind, id)
			if err != nil {
				writeError(w, http.StatusInternalServerError, err.Error())
				return
			}
			if !visible {
				writeError(w, http.StatusNotFound, p.kind+" not found")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// docsObjectVisible reports whether the object (soft-deleted ones included,
// so restore works) is in the selected workspace and in a space the actor
// can see.
func (h *DocsHandler) docsObjectVisible(r *http.Request, kind, id string) (bool, error) {
	ctx := r.Context()
	switch kind {
	case "document":
		doc, err := h.documentSvc.GetIncludeDeleted(ctx, id)
		if err != nil || doc == nil {
			return false, err
		}
		return h.inVisibleSpace(r, doc.WorkspaceID, doc.SpaceID)
	case "collection":
		coll, err := h.collectionSvc.GetIncludeDeleted(ctx, id)
		if err != nil || coll == nil {
			return false, err
		}
		return h.inVisibleSpace(r, coll.WorkspaceID, coll.SpaceID)
	case "API reference":
		if h.apiReferenceSvc == nil {
			return true, nil // the handler answers 503 itself
		}
		ref, err := h.apiReferenceSvc.Lookup(ctx, id)
		if err != nil || ref == nil {
			return false, err
		}
		return h.inVisibleSpace(r, ref.WorkspaceID, ref.SpaceID)
	case "space":
		return h.inVisibleSpace(r, middleware.GetWorkspaceID(ctx), id)
	case "link":
		link, err := h.linkSvc.Get(ctx, id)
		if err != nil || link == nil || link.WorkspaceID != middleware.GetWorkspaceID(ctx) {
			return false, err
		}
		return h.docsObjectVisible(r, "document", link.DocumentID)
	}
	return false, nil
}

// inVisibleSpace reports whether an object of workspaceID in spaceID is
// visible to the request: same workspace as selected, and the team_only rule.
func (h *DocsHandler) inVisibleSpace(r *http.Request, workspaceID, spaceID string) (bool, error) {
	ctx := r.Context()
	selected := middleware.GetWorkspaceID(ctx)
	if selected == "" || workspaceID != selected {
		return false, nil
	}
	return h.spaceSvc.CanAccess(ctx, selected, spaceID, authorization.GetActor(ctx))
}

// hideShareTokens blanks the reusable public share link on documents sent to
// a view-as-user session, which must not leave with a credential.
func hideShareTokens(r *http.Request, docs ...*model.DocsDocument) {
	if !middleware.IsImpersonating(r.Context()) {
		return
	}
	for _, doc := range docs {
		if doc != nil {
			doc.ShareToken = nil
		}
	}
}

func (h *DocsHandler) requireDocsComment(w http.ResponseWriter, r *http.Request, commentID string) (*model.PMComment, bool) {
	comment, err := h.commentService.Get(r.Context(), commentID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil, false
	}
	if comment == nil || comment.EntityType != "doc" {
		writeError(w, http.StatusNotFound, "comment not found")
		return nil, false
	}
	if _, ok := h.requireDocumentInWorkspace(w, r, comment.EntityID); !ok {
		return nil, false
	}
	return comment, true
}

// ─── Spaces ─────────────────────────────────────────────────────────────────

func (h *DocsHandler) ListSpaces(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	actor := authorization.GetActor(r.Context())
	spaces, err := h.spaceSvc.List(r.Context(), wsID, actor)
	if err != nil {
		writeError(w, http.StatusNotFound, "article not found")
		return
	}
	// Only enrich the HTTP list. Internal visibility checks also use spaceSvc.List.
	if actor != nil {
		userID := middleware.GetUserID(r.Context())
		if err := h.documentSvc.AddSpaceDocumentCounts(r.Context(), wsID, spaces, userID, actor.Role); err != nil {
			// A count failure should not prevent navigation.
			slog.WarnContext(r.Context(), "count documents by space", "workspace_id", wsID, "error", err)
		}
	}
	writeJSON(w, http.StatusOK, spaces)
}

func (h *DocsHandler) CreateSpace(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	userID := middleware.GetUserID(r.Context())
	var req model.CreateDocsSpaceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	space, err := h.spaceSvc.Create(r.Context(), wsID, req, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, space)
}

func (h *DocsHandler) GetSpace(w http.ResponseWriter, r *http.Request) {
	actor := authorization.GetActor(r.Context())
	space, err := h.spaceSvc.Get(r.Context(), chi.URLParam(r, "spaceId"), actor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if space == nil {
		writeError(w, http.StatusNotFound, "space not found")
		return
	}
	writeJSON(w, http.StatusOK, space)
}

func (h *DocsHandler) UpdateSpace(w http.ResponseWriter, r *http.Request) {
	var req model.UpdateDocsSpaceRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	space, err := h.spaceSvc.Update(r.Context(), chi.URLParam(r, "spaceId"), req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, space)
}

func (h *DocsHandler) DeleteSpace(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	if err := h.spaceSvc.Delete(r.Context(), wsID, chi.URLParam(r, "spaceId")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *DocsHandler) GetSpaceDeleteImpact(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	impact, err := h.spaceSvc.GetDeleteImpact(r.Context(), wsID, chi.URLParam(r, "spaceId"))
	if err != nil {
		writeDocsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, impact)
}

func (h *DocsHandler) RestoreSpace(w http.ResponseWriter, r *http.Request) {
	space, err := h.spaceSvc.Restore(r.Context(), chi.URLParam(r, "spaceId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, space)
}

// ─── Collections ────────────────────────────────────────────────────────────

func (h *DocsHandler) ListCollections(w http.ResponseWriter, r *http.Request) {
	colls, err := h.collectionSvc.List(r.Context(), chi.URLParam(r, "spaceId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, colls)
}

// ListAllCollections returns all collections across all spaces in a workspace.
func (h *DocsHandler) ListAllCollections(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	colls, err := h.collectionSvc.ListByWorkspace(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	visible, err := h.visibleSpaceIDs(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	shown := colls[:0]
	for _, c := range colls {
		if visible[c.SpaceID] {
			shown = append(shown, c)
		}
	}
	writeJSON(w, http.StatusOK, shown)
}

func (h *DocsHandler) CreateCollection(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	userID := middleware.GetUserID(r.Context())
	spaceID := chi.URLParam(r, "spaceId")
	var req model.CreateDocsCollectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	coll, err := h.collectionSvc.Create(r.Context(), wsID, spaceID, req, userID)
	if err != nil {
		writeDocsError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, coll)
}

func (h *DocsHandler) UpdateCollection(w http.ResponseWriter, r *http.Request) {
	var req model.UpdateDocsCollectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	coll, err := h.collectionSvc.Update(r.Context(), chi.URLParam(r, "collectionId"), req)
	if err != nil {
		writeDocsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, coll)
}

func (h *DocsHandler) GetCollectionDeleteImpact(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	impact, err := h.collectionSvc.GetDeleteImpact(r.Context(), wsID, chi.URLParam(r, "collectionId"))
	if err != nil {
		writeDocsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, impact)
}

func (h *DocsHandler) DeleteCollection(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	if err := h.collectionSvc.Delete(r.Context(), wsID, chi.URLParam(r, "collectionId")); err != nil {
		writeDocsError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *DocsHandler) RestoreCollection(w http.ResponseWriter, r *http.Request) {
	coll, err := h.collectionSvc.Restore(r.Context(), chi.URLParam(r, "collectionId"))
	if err != nil {
		writeDocsError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, coll)
}

// ─── Documents ──────────────────────────────────────────────────────────────

func (h *DocsHandler) ListDocuments(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	userID := middleware.GetUserID(r.Context())
	actor := authorization.GetActor(r.Context())
	q := r.URL.Query()
	spaceID := ptrIfSet(q.Get("space_id"))
	collectionID := ptrIfSet(q.Get("collection_id"))
	status := ptrIfSet(q.Get("status"))
	teamID := ptrIfSet(q.Get("team_id"))
	ownerID := ptrIfSet(q.Get("owner_id"))
	includeArchived := q.Get("include_archived") == "true"
	// mine=true: documents the caller owns or created (My documents).
	mine := q.Get("mine") == "true"

	role := ""
	if actor != nil {
		role = actor.Role
	}

	statusVal := ""
	if status != nil {
		statusVal = *status
	}
	slog.Info("[DEBUG] ListDocuments called",
		"workspace_id", wsID,
		"status_filter", statusVal,
		"include_archived", includeArchived,
		"space_id", q.Get("space_id"),
		"raw_query", r.URL.RawQuery,
	)

	var (
		docs []model.DocsDocument
		err  error
	)
	if mine {
		memberID := ""
		if actor != nil {
			memberID = actor.WorkspaceMemberID
		}
		docs, err = h.documentSvc.ListMine(r.Context(), wsID, spaceID, collectionID, status, teamID, memberID, userID, role, includeArchived)
	} else {
		docs, err = h.documentSvc.ListWithOwner(r.Context(), wsID, spaceID, collectionID, status, teamID, ownerID, userID, role, includeArchived)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	visible, err := h.visibleSpaceIDs(r)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	shown := docs[:0]
	for i := range docs {
		if visible[docs[i].SpaceID] {
			hideShareTokens(r, &docs[i])
			shown = append(shown, docs[i])
		}
	}
	docs = shown

	slog.Info("[DEBUG] ListDocuments result",
		"status_filter", statusVal,
		"count", len(docs),
	)

	writeJSON(w, http.StatusOK, docs)
}

// visibleSpaceIDs returns the selected workspace's spaces the actor can see.
func (h *DocsHandler) visibleSpaceIDs(r *http.Request) (map[string]bool, error) {
	spaces, err := h.spaceSvc.List(r.Context(), middleware.GetWorkspaceID(r.Context()), authorization.GetActor(r.Context()))
	if err != nil {
		return nil, err
	}
	ids := make(map[string]bool, len(spaces))
	for _, sp := range spaces {
		ids[sp.ID] = true
	}
	return ids, nil
}

func (h *DocsHandler) CreateDocument(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	userID := middleware.GetUserID(r.Context())
	actor := authorization.GetActor(r.Context())
	var req model.CreateDocsDocumentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// Default owner to the creator's membership ID.
	if req.OwnerID == nil && actor != nil && actor.WorkspaceMemberID != "" {
		req.OwnerID = &actor.WorkspaceMemberID
	}
	doc, err := h.documentSvc.Create(r.Context(), wsID, req, userID)
	if err != nil {
		if errors.Is(err, service.ErrDocsSpaceNotFound) || errors.Is(err, service.ErrDocsCollectionNotFound) {
			writeDocsError(w, err)
			return
		}
		writeBillingAwareError(w, http.StatusBadRequest, err)
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusCreated, doc)
}

func (h *DocsHandler) GetDocument(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	doc, err := h.documentSvc.Get(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if doc == nil {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	if err := h.helpcenterSvc.EnrichDocumentPublishState(r.Context(), doc); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) UpdateDocument(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	var req model.UpdateDocsDocumentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	doc, err := h.documentSvc.Update(r.Context(), docID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.queueEmbeddingSync(r.Context(), docID)
	if err := h.helpcenterSvc.EnrichDocumentPublishState(r.Context(), doc); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) DeleteDocument(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	doc, _ := h.documentSvc.Get(r.Context(), docID)
	if err := h.documentSvc.Delete(r.Context(), docID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if doc != nil && h.embeddingSvc != nil {
		_ = h.embeddingSvc.QueueSpaceSync(r.Context(), doc.WorkspaceID, doc.SpaceID)
	}
	if h.agentService != nil {
		_ = h.agentService.ClearEpicSpecForDocument(r.Context(), docID)
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *DocsHandler) RestoreDocument(w http.ResponseWriter, r *http.Request) {
	doc, err := h.documentSvc.Restore(r.Context(), chi.URLParam(r, "docId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) UnpublishDocument(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")

	// If externally published, unpublish first.
	art, _ := h.helpcenterSvc.GetArticle(r.Context(), docID)
	if art.LivePublishedAt() != nil {
		_ = h.helpcenterSvc.UnpublishExternally(r.Context(), docID)
	}

	doc, err := h.documentSvc.Unpublish(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.queueEmbeddingSync(r.Context(), docID)
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) ArchiveDocument(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")

	// If externally published, unpublish first.
	art, _ := h.helpcenterSvc.GetArticle(r.Context(), docID)
	if art.LivePublishedAt() != nil {
		_ = h.helpcenterSvc.UnpublishExternally(r.Context(), docID)
	}

	doc, err := h.documentSvc.Archive(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.queueEmbeddingSync(r.Context(), docID)
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) UnarchiveDocument(w http.ResponseWriter, r *http.Request) {
	doc, err := h.documentSvc.Unarchive(r.Context(), chi.URLParam(r, "docId"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) MoveDocument(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	var req model.MoveDocsDocumentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	doc, err := h.documentSvc.Move(r.Context(), docID, req)
	if err != nil {
		if errors.Is(err, service.ErrDocsSpaceNotFound) || errors.Is(err, service.ErrDocsCollectionNotFound) {
			writeDocsError(w, err)
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// If moved to a non-external space, unpublish externally.
	space, _ := h.spaceSvc.GetUnfiltered(r.Context(), doc.SpaceID)
	if space != nil && space.Type != model.SpaceTypeExternalCapable {
		_ = h.helpcenterSvc.UnpublishExternally(r.Context(), docID)
	}
	h.queueEmbeddingSync(r.Context(), docID)

	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

// ─── Content ────────────────────────────────────────────────────────────────

func (h *DocsHandler) GetContent(w http.ResponseWriter, r *http.Request) {
	content, err := h.contentSvc.Get(r.Context(), chi.URLParam(r, "docId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if content == nil {
		writeJSON(w, http.StatusOK, nil)
		return
	}
	writeJSON(w, http.StatusOK, content)
}

// UpdateArticleSlug changes a help center article's slug and creates a redirect.
func (h *DocsHandler) UpdateArticleSlug(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	docID := chi.URLParam(r, "docId")
	var body struct {
		Slug string `json:"slug"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Slug == "" {
		writeError(w, http.StatusBadRequest, "slug is required")
		return
	}
	if err := h.helpcenterSvc.UpdateArticleSlug(r.Context(), wsID, docID, body.Slug); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "slug updated"})
}

// ReorderSpaces reorders spaces within a section.
func (h *DocsHandler) ReorderSpaces(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	var req model.ReorderDocsSpacesRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.spaceSvc.ReorderSpaces(r.Context(), wsID, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "order updated"})
}

// ReorderCollections reorders collections within a space.
func (h *DocsHandler) ReorderCollections(w http.ResponseWriter, r *http.Request) {
	spaceID := chi.URLParam(r, "spaceId")
	var req model.ReorderDocsCollectionsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.collectionSvc.ReorderCollections(r.Context(), spaceID, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "order updated"})
}

// ReorderDocuments reorders documents within a bucket.
func (h *DocsHandler) ReorderDocuments(w http.ResponseWriter, r *http.Request) {
	spaceID := chi.URLParam(r, "spaceId")
	var req model.ReorderDocsDocumentsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.documentSvc.ReorderDocuments(r.Context(), spaceID, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "order updated"})
}

// ReorderChildren reorders a mixed list of collections and articles
// sharing the same parent (or the space root). Positions are assigned
// sequentially across both types in one transaction.
func (h *DocsHandler) ReorderChildren(w http.ResponseWriter, r *http.Request) {
	spaceID := chi.URLParam(r, "spaceId")
	var req model.ReorderDocsChildrenRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.collectionSvc.ReorderChildren(r.Context(), spaceID, req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "order updated"})
}

// MoveItem moves a single doc or collection to a specific position
// within a bucket using fractional sort keys.
func (h *DocsHandler) MoveItem(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	var req model.MoveDocsItemRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	// The item and its new parent come from the body, not the URL, so
	// RequireObjectAccess cannot see them.
	kind := "collection"
	if req.Item.Type == "doc" {
		kind = "document"
	}
	visible, err := h.docsObjectVisible(r, kind, req.Item.ID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "move failed")
		return
	}
	if !visible {
		writeError(w, http.StatusNotFound, kind+" not found")
		return
	}
	if err := h.documentSvc.MoveItem(r.Context(), wsID, req); err != nil {
		if errors.Is(err, service.ErrDocsSpaceNotFound) || errors.Is(err, service.ErrDocsCollectionNotFound) {
			writeDocsError(w, err)
			return
		}
		if errors.Is(err, service.ErrCrossSpaceMove) {
			writeError(w, http.StatusBadRequest, "cross-space moves not supported")
			return
		}
		if errors.Is(err, service.ErrStaleNeighbors) || errors.Is(err, service.ErrBetweenFailed) {
			writeError(w, http.StatusConflict, "neighbors changed; retry")
			return
		}
		writeError(w, http.StatusInternalServerError, "move failed")
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "item moved"})
}

// GeneratePreviewToken creates a short-lived JWT for previewing a document in the help center app.
func (h *DocsHandler) GeneratePreviewToken(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	docID := chi.URLParam(r, "docId")

	doc, err := h.documentSvc.Get(r.Context(), docID)
	if err != nil || doc == nil || doc.WorkspaceID != wsID {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}

	cfg, err := h.helpcenterSvc.GetConfig(r.Context(), wsID)
	if err != nil || cfg == nil {
		writeError(w, http.StatusNotFound, "help center not configured")
		return
	}

	token, err := h.jwtManager.GeneratePreviewToken(docID, wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "failed to generate preview token")
		return
	}

	writeJSON(w, http.StatusOK, map[string]interface{}{
		"token":         token,
		"subdomain":     cfg.Subdomain,
		"custom_domain": cfg.CustomDomain,
	})
}

// PublicPreviewArticle returns a preview of a document for the help center app.
// Requires a valid preview JWT token as query parameter.
func (h *DocsHandler) PublicPreviewArticle(w http.ResponseWriter, r *http.Request) {
	setHelpcenterCacheHeader(w, helpcenterCacheNoStore)
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}

	docID := chi.URLParam(r, "docId")
	tokenStr := r.URL.Query().Get("token")
	if tokenStr == "" {
		writeError(w, http.StatusUnauthorized, "preview token required")
		return
	}

	claims, err := h.jwtManager.ValidatePreviewToken(tokenStr)
	if err != nil {
		writeError(w, http.StatusUnauthorized, "invalid or expired preview token")
		return
	}

	if claims.DocID != docID || claims.WorkspaceID != cfg.WorkspaceID {
		writeError(w, http.StatusForbidden, "token does not match document")
		return
	}

	resp, err := h.helpcenterSvc.PreviewArticleHTML(r.Context(), cfg.WorkspaceID, docID)
	if err != nil {
		writeError(w, http.StatusNotFound, "document not found")
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *DocsHandler) SaveContent(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	docID := chi.URLParam(r, "docId")

	// Reject content saves on locked documents.
	doc, err := h.documentSvc.Get(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if doc != nil && doc.IsLocked {
		writeError(w, http.StatusForbidden, "document is locked and cannot be modified")
		return
	}

	var req model.SaveDocsContentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	content, err := h.contentSvc.Save(r.Context(), docID, req.Content, userID)
	if err != nil {
		if errors.Is(err, service.ErrDocsInvalidContent) {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Check for periodic auto-snapshot (non-blocking).
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), docID, userID)
	h.queueEmbeddingSync(r.Context(), docID)

	writeJSON(w, http.StatusOK, content)
}

// SaveMarkdownContent accepts raw Markdown from AI agents or external tools and
// stores it as a JSON envelope that the frontend auto-converts on first load.
func (h *DocsHandler) SaveMarkdownContent(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	docID := chi.URLParam(r, "docId")

	// Reject content saves on locked documents.
	doc, err := h.documentSvc.Get(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if doc != nil && doc.IsLocked {
		writeError(w, http.StatusForbidden, "document is locked and cannot be modified")
		return
	}

	var req model.SaveDocsMarkdownRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if req.Markdown == "" {
		writeError(w, http.StatusBadRequest, "markdown field is required")
		return
	}

	// Wrap markdown in a JSON envelope the frontend Tiptap editor will detect and convert.
	envelope := map[string]string{"_markdown_source": req.Markdown}
	raw, _ := json.Marshal(envelope)

	content, err := h.contentSvc.Save(r.Context(), docID, raw, userID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	go h.versionSvc.MaybeAutoSnapshot(r.Context(), docID, userID)
	h.queueEmbeddingSync(r.Context(), docID)

	writeJSON(w, http.StatusOK, content)
}

func (h *DocsHandler) ListBlocks(w http.ResponseWriter, r *http.Request) {
	blocks, err := h.blockSvc.List(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"))
	if err != nil {
		if strings.Contains(err.Error(), "not found") {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, blocks)
}

func (h *DocsHandler) PatchBlock(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req model.DocsBlockPatchRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	content, err := h.blockSvc.Patch(r.Context(), chi.URLParam(r, "docId"), chi.URLParam(r, "blockId"), req.Revision, req.Content, userID)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), chi.URLParam(r, "docId"), userID)
	h.queueEmbeddingSync(r.Context(), chi.URLParam(r, "docId"))
	writeJSON(w, http.StatusOK, content)
}

func (h *DocsHandler) CreateBlock(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req model.CreateDocsBlockRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	content, err := h.blockSvc.Create(r.Context(), chi.URLParam(r, "docId"), req.AfterBlockID, req.Content, userID)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), chi.URLParam(r, "docId"), userID)
	h.queueEmbeddingSync(r.Context(), chi.URLParam(r, "docId"))
	writeJSON(w, http.StatusCreated, content)
}

func (h *DocsHandler) ReorderBlocks(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req model.ReorderDocsBlocksRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	content, err := h.blockSvc.Reorder(r.Context(), chi.URLParam(r, "docId"), req.BlockIDs, userID)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), chi.URLParam(r, "docId"), userID)
	h.queueEmbeddingSync(r.Context(), chi.URLParam(r, "docId"))
	writeJSON(w, http.StatusOK, content)
}

func (h *DocsHandler) DeleteBlock(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	content, err := h.blockSvc.Delete(r.Context(), chi.URLParam(r, "docId"), chi.URLParam(r, "blockId"), userID)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), chi.URLParam(r, "docId"), userID)
	h.queueEmbeddingSync(r.Context(), chi.URLParam(r, "docId"))
	writeJSON(w, http.StatusOK, content)
}

func (h *DocsHandler) RegenerateAISection(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req model.RegenerateAISectionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	resp, err := h.aiSectionSvc.Regenerate(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"), chi.URLParam(r, "blockId"), userID, req)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, resp)
}

func (h *DocsHandler) GetAISectionCandidate(w http.ResponseWriter, r *http.Request) {
	candidate, err := h.aiSectionSvc.LatestCandidate(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"), chi.URLParam(r, "blockId"))
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, model.AISectionCandidateResponse{Candidate: candidate})
}

func (h *DocsHandler) ApproveAISection(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	resp, err := h.aiSectionSvc.Approve(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"), chi.URLParam(r, "blockId"), userID)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), chi.URLParam(r, "docId"), userID)
	h.queueEmbeddingSync(r.Context(), chi.URLParam(r, "docId"))
	writeJSON(w, http.StatusOK, resp)
}

func (h *DocsHandler) RejectAISection(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	resp, err := h.aiSectionSvc.Reject(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"), chi.URLParam(r, "blockId"), userID)
	if err != nil {
		writeDocsBlockMutationError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, resp)
}

func (h *DocsHandler) ListChangeProposals(w http.ResponseWriter, r *http.Request) {
	if h.changeProposalSvc == nil {
		writeError(w, http.StatusInternalServerError, "docs change proposal service not configured")
		return
	}
	proposals, err := h.changeProposalSvc.ListPending(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"))
	if err != nil {
		if strings.Contains(strings.ToLower(err.Error()), "not found") {
			writeError(w, http.StatusNotFound, "document not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, proposals)
}

func (h *DocsHandler) GetChangeProposal(w http.ResponseWriter, r *http.Request) {
	if h.changeProposalSvc == nil {
		writeError(w, http.StatusInternalServerError, "docs change proposal service not configured")
		return
	}
	proposal, err := h.changeProposalSvc.Get(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"), chi.URLParam(r, "proposalId"))
	if err != nil {
		if errors.Is(err, service.ErrDocsChangeProposalNotFound) {
			writeError(w, http.StatusNotFound, "proposal not found")
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, proposal)
}

func (h *DocsHandler) ApplyChangeProposal(w http.ResponseWriter, r *http.Request) {
	if h.changeProposalSvc == nil {
		writeError(w, http.StatusInternalServerError, "docs change proposal service not configured")
		return
	}
	userID := middleware.GetUserID(r.Context())
	docID := chi.URLParam(r, "docId")
	proposal, content, err := h.changeProposalSvc.Apply(r.Context(), getWorkspaceID(r), docID, chi.URLParam(r, "proposalId"), userID)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrDocsContentConflict):
			writeError(w, http.StatusConflict, "document changed; reread and retry")
		case errors.Is(err, service.ErrDocsStaleBlockRevision):
			writeError(w, http.StatusConflict, "block revision is stale")
		case errors.Is(err, service.ErrDocsProposalAnchorRemoved):
			writeError(w, http.StatusConflict, service.ErrDocsProposalAnchorRemoved.Error())
		case errors.Is(err, service.ErrDocsChangeProposalResolved):
			writeError(w, http.StatusConflict, service.ErrDocsChangeProposalResolved.Error())
		case errors.Is(err, service.ErrDocsDocumentLocked):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, service.ErrDocsChangeProposalNotFound):
			writeError(w, http.StatusNotFound, "proposal not found")
		default:
			writeError(w, http.StatusBadRequest, err.Error())
		}
		return
	}
	go h.versionSvc.MaybeAutoSnapshot(r.Context(), docID, userID)
	h.queueEmbeddingSync(r.Context(), docID)
	writeJSON(w, http.StatusOK, map[string]any{
		"proposal": proposal,
		"content":  content,
	})
}

func (h *DocsHandler) DiscardChangeProposal(w http.ResponseWriter, r *http.Request) {
	if h.changeProposalSvc == nil {
		writeError(w, http.StatusInternalServerError, "docs change proposal service not configured")
		return
	}
	userID := middleware.GetUserID(r.Context())
	proposal, err := h.changeProposalSvc.Discard(r.Context(), getWorkspaceID(r), chi.URLParam(r, "docId"), chi.URLParam(r, "proposalId"), userID)
	if err != nil {
		if errors.Is(err, service.ErrDocsChangeProposalResolved) {
			writeError(w, http.StatusConflict, service.ErrDocsChangeProposalResolved.Error())
			return
		}
		if errors.Is(err, service.ErrDocsChangeProposalNotFound) {
			writeError(w, http.StatusNotFound, "proposal not found")
			return
		}
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, proposal)
}

// ListComments handles GET /api/docs/documents/{docId}/comments.
func (h *DocsHandler) ListComments(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	docID := chi.URLParam(r, "docId")
	if _, ok := h.requireDocumentInWorkspace(w, r, docID); !ok {
		return
	}
	comments, err := h.commentService.List(r.Context(), "doc", docID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if comments == nil {
		comments = []model.CommentWithAuthor{}
	}
	writeJSON(w, http.StatusOK, comments)
}

// CreateComment handles POST /api/docs/documents/{docId}/comments.
func (h *DocsHandler) CreateComment(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	var req model.CreateCommentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	req.EntityType = "doc"
	req.EntityID = chi.URLParam(r, "docId")
	if _, ok := h.requireDocumentInWorkspace(w, r, req.EntityID); !ok {
		return
	}
	comment, err := h.commentService.Create(r.Context(), req, userID, workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, comment)
}

// UpdateComment handles PUT /api/docs/comments/{id}.
func (h *DocsHandler) UpdateComment(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	var req model.UpdateCommentRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	commentID := chi.URLParam(r, "id")
	if _, ok := h.requireDocsComment(w, r, commentID); !ok {
		return
	}
	comment, err := h.commentService.Update(r.Context(), commentID, req, userID, false, workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

// DeleteComment handles DELETE /api/docs/comments/{id}.
func (h *DocsHandler) DeleteComment(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	commentID := chi.URLParam(r, "id")
	if _, ok := h.requireDocsComment(w, r, commentID); !ok {
		return
	}
	if err := h.commentService.Delete(r.Context(), commentID, userID, false, workspaceID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "comment deleted"})
}

// ResolveComment handles POST /api/docs/comments/{id}/resolve.
func (h *DocsHandler) ResolveComment(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	commentID := chi.URLParam(r, "id")
	if _, ok := h.requireDocsComment(w, r, commentID); !ok {
		return
	}
	comment, err := h.commentService.SetResolved(r.Context(), commentID, true, userID, workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

// ReopenComment handles POST /api/docs/comments/{id}/reopen.
func (h *DocsHandler) ReopenComment(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	commentID := chi.URLParam(r, "id")
	if _, ok := h.requireDocsComment(w, r, commentID); !ok {
		return
	}
	comment, err := h.commentService.SetResolved(r.Context(), commentID, false, userID, workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, comment)
}

// ToggleCommentReaction handles POST /api/docs/comments/{id}/reactions.
func (h *DocsHandler) ToggleCommentReaction(w http.ResponseWriter, r *http.Request) {
	if h.commentService == nil {
		writeError(w, http.StatusInternalServerError, "comment service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	userID := middleware.GetUserID(r.Context())
	var req model.ToggleReactionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	commentID := chi.URLParam(r, "id")
	if _, ok := h.requireDocsComment(w, r, commentID); !ok {
		return
	}
	reactions, err := h.commentService.ToggleReaction(r.Context(), commentID, userID, req.Emoji, workspaceID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, reactions)
}

// ListReferences handles GET /api/docs/documents/{docId}/references.
func (h *DocsHandler) ListReferences(w http.ResponseWriter, r *http.Request) {
	if h.referencesSvc == nil {
		writeError(w, http.StatusInternalServerError, "references service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	docID := chi.URLParam(r, "docId")
	if _, ok := h.requireDocumentInWorkspace(w, r, docID); !ok {
		return
	}
	refs, err := h.referencesSvc.List(r.Context(), workspaceID, docID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, refs)
}

// ResolveEntityRefs handles POST /api/docs/entity-refs/resolve.
func (h *DocsHandler) ResolveEntityRefs(w http.ResponseWriter, r *http.Request) {
	if h.entityRefResolverSvc == nil {
		writeError(w, http.StatusInternalServerError, "entity reference resolver service not configured")
		return
	}
	workspaceID := getWorkspaceID(r)
	var req model.ResolveDocsEntityRefsRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	resolved, err := h.entityRefResolverSvc.Resolve(r.Context(), workspaceID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, resolved)
}

// ─── Versions ───────────────────────────────────────────────────────────────

func (h *DocsHandler) ListVersions(w http.ResponseWriter, r *http.Request) {
	versions, err := h.versionSvc.List(r.Context(), chi.URLParam(r, "docId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, versions)
}

func (h *DocsHandler) CreateVersion(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	var req model.CreateDocsVersionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	version, err := h.versionSvc.CreateSnapshot(r.Context(), chi.URLParam(r, "docId"), userID, req.SnapshotLabel)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, version)
}

func (h *DocsHandler) GetVersion(w http.ResponseWriter, r *http.Request) {
	versionID := chi.URLParam(r, "versionId")
	version, err := h.versionSvc.Get(r.Context(), versionID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if version == nil || version.DocumentID != chi.URLParam(r, "docId") {
		writeError(w, http.StatusNotFound, "version not found")
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (h *DocsHandler) UpdateVersionLabel(w http.ResponseWriter, r *http.Request) {
	versionID := chi.URLParam(r, "versionId")
	var req model.UpdateDocsVersionRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	version, err := h.versionSvc.UpdateLabel(r.Context(), chi.URLParam(r, "docId"), versionID, req.SnapshotLabel)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, version)
}

func (h *DocsHandler) RevertVersion(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	docID := chi.URLParam(r, "docId")
	versionID := chi.URLParam(r, "versionId")
	content, err := h.versionSvc.Revert(r.Context(), docID, versionID, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, content)
}

// ─── Publish (internal status) ──────────────────────────────────────────────

func (h *DocsHandler) PublishDocument(w http.ResponseWriter, r *http.Request) {
	userID := middleware.GetUserID(r.Context())
	docID := chi.URLParam(r, "docId")

	// Accept optional slug for external publish.
	var body struct {
		Slug             string          `json:"slug"`
		PublishedContent json.RawMessage `json:"published_content"`
	}
	_ = decodeJSON(r, &body)

	// Pre-check: external-capable spaces require a collection before
	// publish. Uncategorized docs must not go public — they have no
	// collection slug for the URL and would appear as a fake "General"
	// bucket in the help center navigation.
	preDoc, err := h.documentSvc.Get(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if preDoc != nil && preDoc.CollectionID == nil {
		space, _ := h.spaceSvc.GetUnfiltered(r.Context(), preDoc.SpaceID)
		if space != nil && space.Type == model.SpaceTypeExternalCapable {
			writeError(w, http.StatusBadRequest, "Assign this document to a collection before publishing to the help center.")
			return
		}
	}

	doc, err := h.documentSvc.Publish(r.Context(), docID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	// Snapshot on publish.
	_, _ = h.versionSvc.SnapshotOnPublish(r.Context(), docID, userID)

	// Auto-publish externally if document is in an external-capable space.
	pubSpace, _ := h.spaceSvc.GetUnfiltered(r.Context(), doc.SpaceID)
	if pubSpace != nil && pubSpace.Type == model.SpaceTypeExternalCapable {
		if err := h.helpcenterSvc.PublishExternally(r.Context(), docID, body.Slug, body.PublishedContent); err != nil {
			slog.ErrorContext(r.Context(), "PublishExternally failed", "doc_id", docID, "error", err)
			writeError(w, http.StatusInternalServerError, "Article published internally but failed to publish to help center: "+err.Error())
			return
		}
	}
	h.queueEmbeddingSync(r.Context(), docID)

	// Re-fetch to include updated helpcenter article data.
	doc, _ = h.documentSvc.Get(r.Context(), docID)
	if doc != nil {
		if err := h.helpcenterSvc.EnrichDocumentPublishState(r.Context(), doc); err != nil {
			writeError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

// ─── External Publish/Unpublish ─────────────────────────────────────────────

func (h *DocsHandler) PublishExternally(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	var body struct {
		Slug             string          `json:"slug"`
		PublishedContent json.RawMessage `json:"published_content"`
	}
	_ = decodeJSON(r, &body)

	if err := h.helpcenterSvc.PublishExternally(r.Context(), docID, body.Slug, body.PublishedContent); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.queueEmbeddingSync(r.Context(), docID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "published"})
}

func (h *DocsHandler) UnpublishExternally(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	if err := h.helpcenterSvc.UnpublishExternally(r.Context(), docID); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	h.queueEmbeddingSync(r.Context(), docID)
	writeJSON(w, http.StatusOK, map[string]string{"status": "unpublished"})
}

func (h *DocsHandler) queueEmbeddingSync(ctx context.Context, docID string) {
	if h == nil || h.embeddingSvc == nil || strings.TrimSpace(docID) == "" {
		return
	}
	if err := h.embeddingSvc.QueueDocumentSync(ctx, docID); err != nil {
		slog.Warn("queue docs embedding sync failed", "doc_id", docID, "error", err)
	}
}

// ─── Links ──────────────────────────────────────────────────────────────────

func (h *DocsHandler) ListLinks(w http.ResponseWriter, r *http.Request) {
	links, err := h.linkSvc.ListByDocument(r.Context(), chi.URLParam(r, "docId"))
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, links)
}

func (h *DocsHandler) CreateLink(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	userID := middleware.GetUserID(r.Context())
	docID := chi.URLParam(r, "docId")
	var req model.CreateDocsLinkRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	link, err := h.linkSvc.Create(r.Context(), wsID, docID, req, userID)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, link)
}

func (h *DocsHandler) DeleteLink(w http.ResponseWriter, r *http.Request) {
	if err := h.linkSvc.Delete(r.Context(), chi.URLParam(r, "linkId")); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (h *DocsHandler) ListLinkedDocs(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	objectType := chi.URLParam(r, "objectType")
	objectID := chi.URLParam(r, "objectId")
	links, err := h.linkSvc.ListByObject(r.Context(), wsID, objectType, objectID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, links)
}

// ─── Search ─────────────────────────────────────────────────────────────────

func (h *DocsHandler) Search(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	actor := authorization.GetActor(r.Context())
	q := r.URL.Query()
	query := q.Get("q")
	status := ptrIfSet(q.Get("status"))
	limit := 50
	if l := q.Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}

	// Get accessible space IDs for the actor (nil = no filtering for admin/owner)
	spaceIDs, err := h.spaceSvc.AccessibleSpaceIDs(r.Context(), wsID, actor)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	results, err := h.searchSvc.Search(r.Context(), wsID, query, spaceIDs, status, limit)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func (h *DocsHandler) ResolveEmbed(w http.ResponseWriter, r *http.Request) {
	if h.embedResolverSvc == nil {
		writeError(w, http.StatusServiceUnavailable, "embed resolver is not configured")
		return
	}
	rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
	if rawURL == "" {
		writeError(w, http.StatusBadRequest, "url is required")
		return
	}
	resolved, err := h.embedResolverSvc.Resolve(r.Context(), rawURL)
	if err != nil {
		if errors.Is(err, service.ErrDocsInvalidEmbedURL) {
			writeError(w, http.StatusBadRequest, "invalid embed url")
			return
		}
		slog.WarnContext(r.Context(), "docs embed resolve failed", "error", err)
		writeError(w, http.StatusBadGateway, "failed to resolve embed")
		return
	}
	writeJSON(w, http.StatusOK, resolved)
}

// ─── Help Center Config ─────────────────────────────────────────────────────

// helpcenterConfigResponse is the admin view of the help center config, with
// the DNS records its custom domain needs.
type helpcenterConfigResponse struct {
	*model.DocsHelpcenterConfig
	// CustomDomainTarget is the CNAME target; empty when domains aren't verified.
	CustomDomainTarget         string `json:"custom_domain_target,omitempty"`
	CustomDomainChallengeName  string `json:"custom_domain_challenge_name,omitempty"`
	CustomDomainChallengeValue string `json:"custom_domain_challenge_value,omitempty"`
}

func (h *DocsHandler) helpcenterConfigResponse(cfg *model.DocsHelpcenterConfig) any {
	if cfg == nil {
		return nil
	}
	resp := helpcenterConfigResponse{DocsHelpcenterConfig: cfg, CustomDomainTarget: h.helpcenterSvc.CustomDomainTarget()}
	if resp.CustomDomainTarget != "" {
		resp.CustomDomainChallengeName, resp.CustomDomainChallengeValue = service.CustomDomainChallenge(cfg)
	}
	return resp
}

func (h *DocsHandler) GetHelpcenterConfig(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	cfg, err := h.helpcenterSvc.GetConfig(r.Context(), wsID)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.helpcenterConfigResponse(cfg))
}

// VerifyHelpcenterCustomDomain checks the custom domain's DNS records now.
func (h *DocsHandler) VerifyHelpcenterCustomDomain(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	cfg, err := h.helpcenterSvc.VerifyCustomDomain(r.Context(), wsID)
	if errors.Is(err, service.ErrHelpcenterDomainNotSet) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "help center domain check failed", "workspace_id", wsID, "error", err)
		writeError(w, http.StatusInternalServerError, "unable to check the custom domain")
		return
	}
	writeJSON(w, http.StatusOK, h.helpcenterConfigResponse(cfg))
}

func (h *DocsHandler) UpdateHelpcenterConfig(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	var req model.UpdateDocsHelpcenterConfigRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	cfg, err := h.helpcenterSvc.UpsertConfig(r.Context(), wsID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, h.helpcenterConfigResponse(cfg))
}

func (h *DocsHandler) UpdateHelpcenterArticleMetadata(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())
	docID := chi.URLParam(r, "docId")
	var req model.UpdateDocsHelpcenterArticleMetadataRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	article, err := h.helpcenterSvc.UpdateArticleMetadata(r.Context(), wsID, docID, req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, article)
}

// UploadHelpcenterAsset handles POST /docs/helpcenter/upload?type={logo|logo_dark|favicon|og_image}.
func (h *DocsHandler) UploadHelpcenterAsset(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())

	assetType := r.URL.Query().Get("type")
	if assetType != "logo" && assetType != "logo_dark" && assetType != "favicon" && assetType != "og_image" {
		writeError(w, http.StatusBadRequest, "type must be 'logo', 'logo_dark', 'favicon', or 'og_image'")
		return
	}

	// A JSON body names an image to copy from a public address instead of
	// carrying the file.
	if strings.HasPrefix(strings.ToLower(r.Header.Get("Content-Type")), "application/json") {
		h.uploadHelpcenterAssetFromURL(w, r, wsID, assetType)
		return
	}

	maxSize := int64(2 << 20) // 2 MB
	if err := r.ParseMultipartForm(maxSize); err != nil {
		writeError(w, http.StatusBadRequest, "file too large (max 2MB)")
		return
	}

	file, header, err := r.FormFile("file")
	if err != nil {
		writeError(w, http.StatusBadRequest, "missing file")
		return
	}
	defer file.Close()

	ct := header.Header.Get("Content-Type")
	allowed := map[string]bool{
		"image/png": true, "image/jpeg": true, "image/webp": true,
		"image/svg+xml": true, "image/x-icon": true, "image/vnd.microsoft.icon": true,
	}
	if !allowed[ct] {
		writeError(w, http.StatusBadRequest, "only PNG, JPEG, WebP, SVG, and ICO images are allowed")
		return
	}

	publicURL, err := h.helpcenterSvc.UploadAsset(r.Context(), wsID, assetType, ct, header.Size, file)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"url": publicURL})
}

func (h *DocsHandler) uploadHelpcenterAssetFromURL(w http.ResponseWriter, r *http.Request, workspaceID, assetType string) {
	var req struct {
		SourceURL string `json:"source_url"`
	}
	if err := decodeJSON(r, &req); err != nil || strings.TrimSpace(req.SourceURL) == "" {
		writeError(w, http.StatusBadRequest, "source_url is required")
		return
	}
	publicURL, err := h.helpcenterSvc.UploadAssetFromURL(r.Context(), workspaceID, assetType, req.SourceURL)
	if err != nil {
		writeHelpcenterBrandError(w, r, err, "The image could not be saved. Try again in a moment.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": publicURL})
}

// writeHelpcenterBrandError shows a problem the caller can fix as written
// and reports anything else without internals.
func writeHelpcenterBrandError(w http.ResponseWriter, r *http.Request, err error, fallback string) {
	if errors.Is(err, service.ErrHelpcenterBrandInvalid) {
		writeError(w, http.StatusBadRequest, strings.TrimPrefix(err.Error(), service.ErrHelpcenterBrandInvalid.Error()+": "))
		return
	}
	slog.ErrorContext(r.Context(), "help center brand import", "error", err, "workspace_id", middleware.GetWorkspaceID(r.Context()))
	writeError(w, http.StatusBadGateway, fallback)
}

// ImportHelpcenterBrand handles POST /docs/helpcenter/brand-import. It reads
// the branding of a public help center or website and returns it as a
// proposal; nothing is saved.
func (h *DocsHandler) ImportHelpcenterBrand(w http.ResponseWriter, r *http.Request) {
	var req model.HelpcenterBrandImportRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	proposal, err := h.helpcenterSvc.ProposeBrand(r.Context(), req.URL)
	if err != nil {
		writeHelpcenterBrandError(w, r, err, "The site could not be read. Try again in a moment.")
		return
	}
	if proposal.HeaderLinks == nil {
		proposal.HeaderLinks = []model.HelpcenterHeaderLink{}
	}
	if proposal.SocialLinks == nil {
		proposal.SocialLinks = []model.HelpcenterSocialLink{}
	}
	if proposal.Notes == nil {
		proposal.Notes = []string{}
	}
	writeJSON(w, http.StatusOK, proposal)
}

// ImportExternalImage handles POST /docs/images/import.
func (h *DocsHandler) ImportExternalImage(w http.ResponseWriter, r *http.Request) {
	wsID := middleware.GetWorkspaceID(r.Context())

	var req model.ImportDocsExternalImageRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}

	publicURL, err := h.importService.ImportExternalImage(r.Context(), wsID, strings.TrimSpace(req.ImageURL))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	writeJSON(w, http.StatusOK, model.ImportDocsExternalImageResponse{URL: publicURL})
}

// ─── Article Feedback ───────────────────────────────────────────────────────

func (h *DocsHandler) SubmitArticleFeedback(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	var req model.DocsArticleFeedbackRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.helpcenterSvc.SubmitFeedback(r.Context(), docID, req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ─── Redirect Management ────────────────────────────────────────────────────

// ListRedirects handles GET /api/docs/redirects.
func (h *DocsHandler) ListRedirects(w http.ResponseWriter, r *http.Request) {
	workspaceID := middleware.GetWorkspaceID(r.Context())
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	filter := model.DocsRedirectFilter{
		Search: r.URL.Query().Get("search"),
		Type:   r.URL.Query().Get("type"),
		Status: r.URL.Query().Get("status"),
		Source: r.URL.Query().Get("source"),
	}
	if p := r.URL.Query().Get("page"); p != "" {
		if v, err := strconv.Atoi(p); err == nil {
			filter.Page = v
		}
	}
	if pp := r.URL.Query().Get("per_page"); pp != "" {
		if v, err := strconv.Atoi(pp); err == nil {
			filter.PerPage = v
		}
	}
	result, err := h.helpcenterSvc.RedirectList(r.Context(), workspaceID, filter)
	if err != nil {
		writeRedirectError(w, err, http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

// CreateRedirect handles POST /api/docs/redirects.
func (h *DocsHandler) CreateRedirect(w http.ResponseWriter, r *http.Request) {
	workspaceID := middleware.GetWorkspaceID(r.Context())
	if workspaceID == "" {
		writeError(w, http.StatusBadRequest, "workspace_id is required")
		return
	}
	var req model.CreateDocsRedirectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if model.IsCLIUserAgent(r.UserAgent()) {
		req.SourceSystem = model.RedirectSourceCLI
	}
	redirect, err := h.helpcenterSvc.CreateRedirect(r.Context(), workspaceID, req)
	if err != nil {
		writeRedirectError(w, err, http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusCreated, redirect)
}

// UpdateRedirect updates a redirect's fields.
func (h *DocsHandler) UpdateRedirect(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	var req model.UpdateDocsRedirectRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	redirect, err := h.helpcenterSvc.UpdateRedirect(r.Context(), middleware.GetWorkspaceID(r.Context()), id, req)
	if err != nil {
		writeRedirectError(w, err, http.StatusBadRequest)
		return
	}
	writeJSON(w, http.StatusOK, redirect)
}

// DeleteRedirect handles DELETE /api/docs/redirects/{id}.
func (h *DocsHandler) DeleteRedirect(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := h.helpcenterSvc.DeleteRedirect(r.Context(), middleware.GetWorkspaceID(r.Context()), id); err != nil {
		if errors.Is(err, service.ErrDocsRedirectNotFound) {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, model.MessageResponse{Message: "redirect deleted"})
}

// ─── Public Help Center routes ──────────────────────────────────────────────

// resolveSubdomain resolves a subdomain to its help center config.
// Returns nil config with a 404 written if not found or not published.
func (h *DocsHandler) resolveSubdomain(w http.ResponseWriter, r *http.Request) *model.DocsHelpcenterConfig {
	subdomain := chi.URLParam(r, "subdomain")
	cfg, err := h.helpcenterSvc.ResolveConfig(r.Context(), subdomain)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return nil
	}
	if cfg == nil {
		writeError(w, http.StatusNotFound, "help center not found")
		return nil
	}
	return cfg
}

func publicDefaultLocale(cfg *model.DocsHelpcenterConfig) string {
	if cfg != nil && cfg.DefaultLocale != "" {
		return cfg.DefaultLocale
	}
	return "en"
}

func publicMultilingualEnabled(cfg *model.DocsHelpcenterConfig) bool {
	if cfg == nil {
		return false
	}

	seen := make(map[string]struct{}, len(cfg.EnabledLocales))
	for _, locale := range cfg.EnabledLocales {
		normalized := strings.TrimSpace(strings.ToLower(locale))
		if normalized == "" {
			continue
		}
		seen[normalized] = struct{}{}
		if len(seen) > 1 {
			return true
		}
	}

	return false
}

func publicLocaleEnabled(cfg *model.DocsHelpcenterConfig, locale string) bool {
	if cfg == nil {
		return false
	}
	for _, enabled := range cfg.EnabledLocales {
		if enabled == locale {
			return true
		}
	}
	return false
}

// Canonical Cache-Control policies for public help-center responses.
//
// helpcenterCachePublicRead is the default policy for idempotent public reads
// (spaces, navigation, collections, articles). Short browser TTL keeps the
// editor experience responsive; longer s-maxage is friendly to shared caches
// and future CDNs; stale-while-revalidate hides revalidation latency for users.
//
// helpcenterCacheNoStore is emitted on endpoints that must not be cached:
// authenticated previews and write responses.
const (
	helpcenterCachePublicRead = "public, max-age=60, s-maxage=300, stale-while-revalidate=86400"
	helpcenterCacheNoStore    = "no-store"
)

func setHelpcenterCacheHeader(w http.ResponseWriter, value string) {
	w.Header().Set("Cache-Control", value)
}

// writeJSONWithETag marshals data to JSON, emits a strong ETag computed from
// the response body, honors If-None-Match by returning 304 Not Modified, and
// otherwise writes the body with the given status. Intended for idempotent
// public help-center GETs so repeat visitors can revalidate cheaply after
// max-age expires without a full response round-trip.
func writeJSONWithETag(w http.ResponseWriter, r *http.Request, status int, data any) {
	body, err := json.Marshal(data)
	if err != nil {
		slog.ErrorContext(r.Context(), "helpcenter response marshal failed", "error", err)
		writeError(w, http.StatusInternalServerError, "response serialization failed")
		return
	}
	sum := sha256.Sum256(body)
	etag := `"` + hex.EncodeToString(sum[:]) + `"`
	w.Header().Set("ETag", etag)

	if match := r.Header.Get("If-None-Match"); match == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body)
}

func (h *DocsHandler) publicLocaleRedirectTarget(r *http.Request, cfg *model.DocsHelpcenterConfig) string {
	subdomain := chi.URLParam(r, "subdomain")
	base := "/api/hc/" + subdomain
	rest := strings.TrimPrefix(r.URL.Path, base)

	currentLocale := chi.URLParam(r, "locale")
	if currentLocale != "" {
		if rest == "/"+currentLocale {
			rest = ""
		} else if strings.HasPrefix(rest, "/"+currentLocale+"/") {
			rest = strings.TrimPrefix(rest, "/"+currentLocale)
		}
	}

	target := base + "/" + publicDefaultLocale(cfg) + rest
	if r.URL.RawQuery != "" {
		target += "?" + r.URL.RawQuery
	}
	return target
}

func (h *DocsHandler) resolveRequestedPublicLocale(w http.ResponseWriter, r *http.Request, cfg *model.DocsHelpcenterConfig) (string, bool) {
	requested := strings.TrimSpace(strings.ToLower(chi.URLParam(r, "locale")))
	if requested == "" {
		return publicDefaultLocale(cfg), true
	}
	if publicLocaleEnabled(cfg, requested) {
		return requested, true
	}
	http.Redirect(w, r, h.publicLocaleRedirectTarget(r, cfg), http.StatusFound)
	return "", false
}

func (h *DocsHandler) PublicGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	resp := h.publicHelpcenterConfigResponse(r, cfg)
	setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
	writeJSONWithETag(w, r, http.StatusOK, resp)
}

func (h *DocsHandler) PublicGetSpaces(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	if chi.URLParam(r, "locale") == "" && publicMultilingualEnabled(cfg) {
		http.Redirect(w, r, h.publicLocaleRedirectTarget(r, cfg), http.StatusFound)
		return
	}
	locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
	if !ok {
		return
	}
	spaces, err := h.helpcenterSvc.ListPublicSpaces(r.Context(), cfg.WorkspaceID, locale)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
	writeJSONWithETag(w, r, http.StatusOK, spaces)
}

func (h *DocsHandler) PublicGetSpaceNavigation(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	if chi.URLParam(r, "locale") == "" && publicMultilingualEnabled(cfg) {
		http.Redirect(w, r, h.publicLocaleRedirectTarget(r, cfg), http.StatusFound)
		return
	}
	locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
	if !ok {
		return
	}
	spaceSlug := chi.URLParam(r, "spaceSlug")
	nav, err := h.helpcenterSvc.GetSpaceNavigation(r.Context(), cfg.WorkspaceID, locale, spaceSlug)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
	writeJSONWithETag(w, r, http.StatusOK, nav)
}

func (h *DocsHandler) PublicGetSpaceArticle(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
	if !ok {
		return
	}
	spaceSlug := chi.URLParam(r, "spaceSlug")
	collectionSlug := chi.URLParam(r, "collectionSlug")
	articleSlug := chi.URLParam(r, "articleSlug")

	var (
		article *model.PublicArticleResponse
		err     error
	)
	if spaceSlug == "" {
		article, err = h.helpcenterSvc.GetPublicArticleByLocalizedCanonicalPath(r.Context(), cfg.WorkspaceID, locale, collectionSlug, articleSlug)
	} else {
		article, err = h.helpcenterSvc.GetPublicArticle(r.Context(), cfg.WorkspaceID, locale, spaceSlug, collectionSlug, articleSlug)
	}
	if err != nil {
		writeError(w, http.StatusNotFound, "article not found")
		return
	}
	setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
	writeJSONWithETag(w, r, http.StatusOK, article)
}

// PublicGetCollectionPage returns a collection and its published articles for the public help center.
func (h *DocsHandler) PublicGetCollectionPage(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	if spaceSlug := chi.URLParam(r, "spaceSlug"); spaceSlug != "" {
		locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
		if !ok {
			return
		}
		collectionSlug := chi.URLParam(r, "collectionSlug")
		coll, articles, err := h.helpcenterSvc.GetPublicLocalizedCollection(r.Context(), cfg.WorkspaceID, locale, spaceSlug, collectionSlug)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if coll == nil {
			writeError(w, http.StatusNotFound, "collection not found")
			return
		}
		alternatePaths, err := h.helpcenterSvc.GetPublicCollectionAlternatePaths(
			r.Context(),
			cfg,
			coll.ID,
			coll.PublicID,
		)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "help center unavailable")
			return
		}
		setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
		writeJSONWithETag(w, r, http.StatusOK, map[string]interface{}{
			"collection":      coll,
			"articles":        articles,
			"space_slug":      coll.SpaceSlug,
			"alternate_paths": alternatePaths,
		})
		return
	}
	if locale, ok := h.resolveRequestedPublicLocale(w, r, cfg); ok {
		collectionSlug := chi.URLParam(r, "collectionSlug")
		coll, articles, err := h.helpcenterSvc.GetPublicLocalizedCollectionByCanonicalPath(r.Context(), cfg.WorkspaceID, locale, collectionSlug)
		if err != nil {
			writeError(w, http.StatusNotFound, err.Error())
			return
		}
		if coll == nil {
			writeError(w, http.StatusNotFound, "collection not found")
			return
		}
		alternatePaths, err := h.helpcenterSvc.GetPublicCollectionAlternatePaths(
			r.Context(),
			cfg,
			coll.ID,
			coll.PublicID,
		)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "help center unavailable")
			return
		}
		setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
		writeJSONWithETag(w, r, http.StatusOK, map[string]interface{}{
			"collection":      coll,
			"articles":        articles,
			"space_slug":      coll.SpaceSlug,
			"alternate_paths": alternatePaths,
		})
		return
	}
	collectionSlug := chi.URLParam(r, "collectionSlug")
	coll, articles, spaceSlug, err := h.helpcenterSvc.GetPublicCollection(r.Context(), cfg.WorkspaceID, collectionSlug)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if coll == nil {
		writeError(w, http.StatusNotFound, "collection not found")
		return
	}
	setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
	writeJSONWithETag(w, r, http.StatusOK, map[string]interface{}{
		"collection": coll,
		"articles":   articles,
		"space_slug": spaceSlug,
	})
}

// PublicGetCanonicalArticle returns a public article by its canonical key ({slug}-{publicID}).
func (h *DocsHandler) PublicGetCanonicalArticle(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	articleKey := chi.URLParam(r, "articleKey")
	var (
		article *model.PublicArticleResponse
		err     error
	)
	if localeParam := chi.URLParam(r, "locale"); localeParam != "" {
		locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
		if !ok {
			return
		}
		article, err = h.helpcenterSvc.GetPublicArticleByLocalizedCanonicalKey(r.Context(), cfg.WorkspaceID, locale, articleKey)
	} else {
		article, err = h.helpcenterSvc.GetPublicArticleByCanonicalKey(r.Context(), cfg.WorkspaceID, articleKey)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if article == nil {
		writeError(w, http.StatusNotFound, "article not found")
		return
	}
	setHelpcenterCacheHeader(w, helpcenterCachePublicRead)
	writeJSONWithETag(w, r, http.StatusOK, article)
}

// PublicRecordArticleView counts one view of a published article. The public
// page calls it after rendering, because rendered pages are served from cache
// and article reads no longer count views.
func (h *DocsHandler) PublicRecordArticleView(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	locale := ""
	if chi.URLParam(r, "locale") != "" {
		resolved, ok := h.resolveRequestedPublicLocale(w, r, cfg)
		if !ok {
			return
		}
		locale = resolved
	}
	err := h.helpcenterSvc.RecordPublicArticleView(r.Context(), cfg.WorkspaceID, locale, chi.URLParam(r, "articleKey"))
	if errors.Is(err, service.ErrPublicArticleNotFound) {
		writeError(w, http.StatusNotFound, "article not found")
		return
	}
	if err != nil {
		slog.WarnContext(r.Context(), "record help center article view failed", "error", err, "workspace_id", cfg.WorkspaceID)
		writeError(w, http.StatusNotFound, "article not found")
		return
	}
	setHelpcenterCacheHeader(w, helpcenterCacheNoStore)
	w.WriteHeader(http.StatusNoContent)
}

// PublicResolvePath resolves a legacy or imported URL path to a redirect target.
func (h *DocsHandler) PublicResolvePath(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	// Extract the catch-all path after /resolve/.
	path := chi.URLParam(r, "*")
	if path == "" {
		writeError(w, http.StatusNotFound, "path required")
		return
	}
	target, err := h.helpcenterSvc.ResolvePublicPath(r.Context(), cfg.WorkspaceID, path)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if target == "" {
		writeError(w, http.StatusNotFound, "no redirect found")
		return
	}
	writeJSON(w, http.StatusOK, map[string]interface{}{
		"redirect": true,
		"target":   target,
		"status":   301,
	})
}

func (h *DocsHandler) PublicSearchArticles(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	if chi.URLParam(r, "locale") == "" && publicMultilingualEnabled(cfg) {
		http.Redirect(w, r, h.publicLocaleRedirectTarget(r, cfg), http.StatusFound)
		return
	}
	locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
	if !ok {
		return
	}
	query := r.URL.Query().Get("q")
	spaceSlug := r.URL.Query().Get("space")
	limit := 0
	if l := r.URL.Query().Get("limit"); l != "" {
		if n, err := strconv.Atoi(l); err == nil {
			limit = n
		}
	}

	mode := strings.TrimSpace(r.URL.Query().Get("mode"))
	var results []model.PublicSearchResultResponse
	var err error
	if mode == "semantic" && h.aiSearchSvc != nil {
		// Semantic retrieval with the shared full-text fallback.
		results, err = h.aiSearchSvc.Search(r.Context(), cfg.WorkspaceID, locale, publicAnswerFallbackLocale(cfg, locale), query, spaceSlug, limit)
	} else {
		results, err = h.searchSvc.PublicSearch(r.Context(), cfg.WorkspaceID, locale, query, spaceSlug, limit)
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	searchSourceSignal := model.SupportCoverageSourceSelfService
	if len(results) == 0 && service.IsMeaningfulCoverageSearchQuery(query) {
		searchSourceSignal = "no_results"
	}
	h.recordSupportEvent(service.SupportEventInput{
		WorkspaceID:  cfg.WorkspaceID,
		EventType:    model.SupportEventWidgetSearchPerformed,
		AnonymousID:  service.NormalizeVisitorAnonymousID(r.URL.Query().Get("anonymous_id")),
		ActorType:    model.SupportEventActorCustomer,
		Channel:      "widget",
		SourceSignal: searchSourceSignal,
		IssueSummary: query,
		Metadata:     map[string]any{"query": query, "result_count": len(results), "mode": mode},
	})

	setHelpcenterCacheHeader(w, "public, max-age=60")
	writeJSON(w, http.StatusOK, results)
}

func (h *DocsHandler) PublicSubmitFeedback(w http.ResponseWriter, r *http.Request) {
	cfg := h.resolveSubdomain(w, r)
	if cfg == nil {
		return
	}
	locale, ok := h.resolveRequestedPublicLocale(w, r, cfg)
	if !ok {
		return
	}
	articleSlug := chi.URLParam(r, "articleSlug")
	articleKey := chi.URLParam(r, "articleKey")
	spaceSlug := chi.URLParam(r, "spaceSlug")
	collectionSlug := chi.URLParam(r, "collectionSlug")

	// Resolve article.
	var (
		article *model.PublicArticleResponse
		err     error
	)
	if articleKey != "" {
		article, err = h.helpcenterSvc.GetPublicArticleByLocalizedCanonicalKey(r.Context(), cfg.WorkspaceID, locale, articleKey)
	} else if spaceSlug == "" {
		article, err = h.helpcenterSvc.GetPublicArticleByLocalizedCanonicalPath(r.Context(), cfg.WorkspaceID, locale, collectionSlug, articleSlug)
	} else {
		article, err = h.helpcenterSvc.GetPublicArticle(r.Context(), cfg.WorkspaceID, locale, spaceSlug, collectionSlug, articleSlug)
	}
	if err != nil || article == nil {
		writeError(w, http.StatusNotFound, "article not found")
		return
	}

	var req model.DocsArticleFeedbackRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	if err := h.helpcenterSvc.SubmitFeedbackForLocale(r.Context(), article.ID, article.Locale, req); err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}

	// Only record a coverage event for negative feedback — helpful feedback
	// does not indicate a gap and would create noise in coverage tracking.
	if !req.IsHelpful {
		h.recordSupportEvent(service.SupportEventInput{
			WorkspaceID:  cfg.WorkspaceID,
			EventType:    model.SupportEventArticleFeedback,
			DocumentID:   &article.ID,
			ActorType:    model.SupportEventActorCustomer,
			Channel:      "widget",
			SourceSignal: model.SupportCoverageSourceArticleFeedback,
			Metadata:     map[string]any{"is_helpful": req.IsHelpful, "locale": article.Locale},
		})
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// ─── Share Toggle ────────────────────────────────────────────────────────────

func (h *DocsHandler) ToggleDocShare(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	var req model.ToggleDocShareRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	doc, err := h.documentSvc.ToggleShare(r.Context(), docID, req.IsPubliclyShared)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

func (h *DocsHandler) ToggleDocLock(w http.ResponseWriter, r *http.Request) {
	docID := chi.URLParam(r, "docId")
	userID := middleware.GetUserID(r.Context())
	actor := authorization.GetActor(r.Context())
	var req model.ToggleDocLockRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid request body")
		return
	}
	role := ""
	if actor != nil {
		role = actor.Role
	}
	doc, err := h.documentSvc.ToggleLock(r.Context(), docID, req.IsLocked, userID, role)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	hideShareTokens(r, doc)
	writeJSON(w, http.StatusOK, doc)
}

// ─── Public Shared Document (no JWT) ────────────────────────────────────────

func (h *DocsHandler) PublicGetSharedDoc(w http.ResponseWriter, r *http.Request) {
	token := chi.URLParam(r, "shareToken")
	doc, err := h.documentSvc.GetByShareToken(r.Context(), token)
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if doc == nil {
		writeError(w, http.StatusNotFound, "document not found or sharing disabled")
		return
	}

	content, _ := h.contentSvc.Get(r.Context(), doc.ID)

	writeJSON(w, http.StatusOK, model.PublicDocResponse{
		Document: doc,
		Content:  service.RedactPublicDocsContent(content),
	})
}

// ─── Helpers ────────────────────────────────────────────────────────────────

func ptrIfSet(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func (h *DocsHandler) SetPublicWidgetURLs(widget, sdk string) {
	h.publicWidgetURL = widget
	h.publicSDKURL = sdk
}

func (h *DocsHandler) DecideChangeProposal(w http.ResponseWriter, r *http.Request) {
	if h.changeProposalSvc == nil {
		writeError(w, http.StatusInternalServerError, "docs change proposal service not configured")
		return
	}
	var input service.ProposalDecision
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "invalid proposal selection")
		return
	}
	doc := chi.URLParam(r, "docId")
	result, err := h.changeProposalSvc.Decide(r.Context(), getWorkspaceID(r), doc, chi.URLParam(r, "proposalId"), middleware.GetUserID(r.Context()), input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrDocsChangeProposalNotFound):
			writeError(w, http.StatusNotFound, "proposal not found")
		case errors.Is(err, service.ErrProposalSelection):
			writeError(w, http.StatusBadRequest, err.Error())
		case errors.Is(err, service.ErrDocsStaleBlockRevision), errors.Is(err, service.ErrDocsChangeProposalResolved), errors.Is(err, service.ErrDocsProposalAnchorRemoved):
			writeError(w, http.StatusConflict, "Proposal changed. Refresh the review.")
		default:
			writeDocsError(w, err)
		}
		return
	}
	if result.Content != nil {
		go h.versionSvc.MaybeAutoSnapshot(r.Context(), doc, middleware.GetUserID(r.Context()))
		h.queueEmbeddingSync(r.Context(), doc)
	}
	writeJSON(w, http.StatusOK, result)
}

func (h *DocsHandler) ResolveChangeProposals(w http.ResponseWriter, r *http.Request) {
	if h.changeProposalSvc == nil {
		writeError(w, http.StatusInternalServerError, "docs change proposal service not configured")
		return
	}
	var input service.ProposalBatch
	if decodeJSON(r, &input) != nil {
		writeError(w, http.StatusBadRequest, "invalid review")
		return
	}
	doc := chi.URLParam(r, "docId")
	result, err := h.changeProposalSvc.ResolveBatch(r.Context(), getWorkspaceID(r), doc, middleware.GetUserID(r.Context()), input)
	if err != nil {
		switch {
		case errors.Is(err, service.ErrProposalSelection):
			writeError(w, http.StatusBadRequest, "These changes cannot be applied together.")
		case errors.Is(err, service.ErrDocsContentConflict), errors.Is(err, service.ErrDocsStaleBlockRevision), errors.Is(err, service.ErrDocsChangeProposalResolved):
			writeError(w, http.StatusConflict, "The article or review changed. No changes were applied. Refresh and review again.")
		default:
			writeDocsError(w, err)
		}
		return
	}
	if result.Content != nil {
		if h.versionSvc != nil {
			go h.versionSvc.MaybeAutoSnapshot(r.Context(), doc, middleware.GetUserID(r.Context()))
		}
		h.queueEmbeddingSync(r.Context(), doc)
	}
	writeJSON(w, http.StatusOK, result)
}
