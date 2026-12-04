package service

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/iconcatalog"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/websocket"
)

// DocsSpaceService handles business logic for docs spaces.
type DocsSpaceService struct {
	spaceRepo        *repository.DocsSpaceRepository
	collectionRepo   *repository.DocsCollectionRepository
	docRepo          *repository.DocsDocumentRepository
	documentSvc      *DocsDocumentService
	translationRepo  *repository.DocsHelpcenterTranslationRepository
	translationSvc   *DocsHelpcenterTranslationService
	helpcenterRepo   *repository.DocsHelpcenterRepository
	apiReferenceRepo *repository.DocsAPIReferenceRepository
	wsPublisher      *websocket.Publisher
	helpcenterSync   spaceHelpcenterSync
}

// spaceHelpcenterSync keeps a space's live help center articles consistent
// with its type and audience. It is implemented by DocsHelpcenterService.
type spaceHelpcenterSync interface {
	UnpublishSpace(ctx context.Context, spaceID string) error
	MoveSpaceAudience(ctx context.Context, spaceID, audience string) error
}

// SetHelpcenterSync wires the help center publication updates that type and
// audience changes require.
func (s *DocsSpaceService) SetHelpcenterSync(sync spaceHelpcenterSync) {
	s.helpcenterSync = sync
}

// validHelpcenterAudience reports whether audience is a known value.
func validHelpcenterAudience(audience string) bool {
	return audience == model.HelpcenterAudiencePublic || audience == model.HelpcenterAudienceCustomers
}

// NewDocsSpaceService creates a new DocsSpaceService.
func NewDocsSpaceService(spaceRepo *repository.DocsSpaceRepository, wsPublisher *websocket.Publisher) *DocsSpaceService {
	return &DocsSpaceService{spaceRepo: spaceRepo, wsPublisher: wsPublisher}
}

func (s *DocsSpaceService) SetTranslationService(translationSvc *DocsHelpcenterTranslationService) {
	s.translationSvc = translationSvc
}

func (s *DocsSpaceService) SetPermanentDeleteDependencies(collectionRepo *repository.DocsCollectionRepository, docRepo *repository.DocsDocumentRepository, documentSvc *DocsDocumentService, translationRepo *repository.DocsHelpcenterTranslationRepository) {
	s.collectionRepo = collectionRepo
	s.docRepo = docRepo
	s.documentSvc = documentSvc
	s.translationRepo = translationRepo
}

// SetHelpcenterRepository wires the help center repo for computing
// public document counts in GetDeleteImpact. Optional; when unset,
// the public count defaults to zero.
func (s *DocsSpaceService) SetHelpcenterRepository(helpcenterRepo *repository.DocsHelpcenterRepository) {
	s.helpcenterRepo = helpcenterRepo
}

// SetAPIReferenceRepository wires API reference lifecycle and delete-impact support.
func (s *DocsSpaceService) SetAPIReferenceRepository(apiReferenceRepo *repository.DocsAPIReferenceRepository) {
	s.apiReferenceRepo = apiReferenceRepo
}

// GetDeleteImpact summarizes what permanent deletion of a space will
// affect: total collections, documents (by status), and publicly
// published help-center articles. Safe for both internal spaces
// (public count is always 0) and external spaces.
func (s *DocsSpaceService) GetDeleteImpact(ctx context.Context, workspaceID, id string) (*model.DocsSpaceDeleteImpact, error) {
	space, err := s.spaceRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if space == nil {
		return nil, ErrDocsSpaceNotFound
	}
	if workspaceID != "" && space.WorkspaceID != workspaceID {
		return nil, ErrDocsCrossWorkspace
	}

	impact := &model.DocsSpaceDeleteImpact{
		SpaceID:   space.ID,
		SpaceName: space.Name,
	}

	if s.collectionRepo != nil {
		collections, err := s.collectionRepo.ListBySpace(ctx, space.ID)
		if err != nil {
			return nil, err
		}
		impact.CollectionCount = len(collections)
	}

	if s.apiReferenceRepo != nil {
		references, err := s.apiReferenceRepo.ListBySpace(ctx, space.WorkspaceID, space.ID)
		if err != nil {
			return nil, err
		}
		impact.APIReferenceCount = len(references)
	}

	if s.docRepo == nil {
		return impact, nil
	}

	docs, err := s.docRepo.List(ctx, space.WorkspaceID, &space.ID, nil, nil, nil, "", true)
	if err != nil {
		return nil, err
	}
	documentIDs := make([]string, 0, len(docs))
	for _, doc := range docs {
		documentIDs = append(documentIDs, doc.ID)
		impact.DocumentCount++
		switch doc.Status {
		case model.DocStatusArchived:
			impact.ArchivedDocumentCount++
		case model.DocStatusPublished:
			impact.PublishedDocumentCount++
		}
	}

	if s.helpcenterRepo != nil && len(documentIDs) > 0 {
		publicCount, err := s.helpcenterRepo.CountPublicArticlesByDocumentIDs(ctx, documentIDs)
		if err != nil {
			return nil, err
		}
		impact.PublicDocumentCount = publicCount
	}

	return impact, nil
}

// withTeams enriches a space with its team IDs.
func (s *DocsSpaceService) withTeams(ctx context.Context, space *model.DocsSpace) (*model.DocsSpaceWithTeams, error) {
	teamIDs, err := s.spaceRepo.GetTeamIDs(ctx, space.ID)
	if err != nil {
		return nil, err
	}
	if teamIDs == nil {
		teamIDs = []string{}
	}
	return &model.DocsSpaceWithTeams{DocsSpace: *space, TeamIDs: teamIDs}, nil
}

// Create creates a new space.
func (s *DocsSpaceService) Create(ctx context.Context, workspaceID string, req model.CreateDocsSpaceRequest, userID string) (*model.DocsSpaceWithTeams, error) {
	if req.Name == "" {
		return nil, fmt.Errorf("name is required")
	}
	if req.Slug == "" {
		req.Slug = slugify(req.Name)
	}
	if req.Visibility == "" {
		req.Visibility = model.SpaceVisibilityWorkspaceWide
	}
	if req.Type == "" {
		req.Type = model.SpaceTypeInternal
	}
	if req.Type != model.SpaceTypeInternal && req.Type != model.SpaceTypeExternalCapable {
		return nil, fmt.Errorf("invalid space type: %s", req.Type)
	}
	if req.HelpcenterAudience == "" {
		req.HelpcenterAudience = model.HelpcenterAudiencePublic
	}
	if !validHelpcenterAudience(req.HelpcenterAudience) {
		return nil, fmt.Errorf("invalid help center audience: %s", req.HelpcenterAudience)
	}
	normalizedIcon, err := iconcatalog.NormalizeNew(req.Icon)
	if err != nil {
		return nil, fmt.Errorf("icon: %w", err)
	}
	req.Icon = normalizedIcon

	// Append to end of section.
	nextPos, err := s.spaceRepo.NextPosition(ctx, workspaceID, req.Type)
	if err != nil {
		slog.ErrorContext(ctx, "next space position failed", "error", err)
		nextPos = 0
	}

	space := &model.DocsSpace{
		WorkspaceID:        workspaceID,
		TeamID:             req.TeamID,
		Name:               req.Name,
		Slug:               req.Slug,
		Icon:               req.Icon,
		Visibility:         req.Visibility,
		Type:               req.Type,
		HelpcenterAudience: req.HelpcenterAudience,
		Position:           nextPos,
		DefaultReviewDays:  req.DefaultReviewDays,
		CreatedBy:          userID,
	}
	created, err := s.spaceRepo.Create(ctx, space)
	if err != nil {
		return nil, err
	}

	// Set team associations
	if len(req.TeamIDs) > 0 {
		if err := s.spaceRepo.SetTeamIDs(ctx, created.ID, req.TeamIDs); err != nil {
			return nil, err
		}
	}

	if s.translationSvc != nil && created.Type == model.SpaceTypeExternalCapable {
		if err := s.translationSvc.RefreshSpaceSource(ctx, created.ID); err != nil {
			slog.WarnContext(ctx, "failed to refresh helpcenter space translation source after create", "space_id", created.ID, "error", err)
		}
		// Auto-generate translations for all enabled locales
		go func() {
			if err := s.translationSvc.AutoGenerateSpaceTranslations(ctx, created.ID); err != nil {
				slog.WarnContext(ctx, "failed to auto-generate space translations", "space_id", created.ID, "error", err)
			}
		}()
	}

	spaceWithTeams, err := s.withTeams(ctx, created)
	if err == nil {
		publishWorkspaceEvent(s.wsPublisher, "created", "docs_space", created.ID, workspaceID, userID)
	}
	return spaceWithTeams, err
}

// GetBySlug returns a space by workspace ID + slug (no auth check, for public use).
func (s *DocsSpaceService) GetBySlug(ctx context.Context, workspaceID, slug string) (*model.DocsSpace, error) {
	return s.spaceRepo.GetBySlug(ctx, workspaceID, slug)
}

// Get returns a space by ID, checking team access for the actor.
func (s *DocsSpaceService) Get(ctx context.Context, id string, actor *authorization.Actor) (*model.DocsSpaceWithTeams, error) {
	space, err := s.spaceRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if space == nil {
		return nil, nil
	}

	sw, err := s.withTeams(ctx, space)
	if err != nil {
		return nil, err
	}

	if actor != nil && !canSeeSpace(actor, space.Visibility, sw.TeamIDs) {
		return nil, nil // No access — treat as not found
	}

	return sw, nil
}

// canSeeSpace applies the team_only rule: owners and admins see every space;
// others need a team the space is shared with. team_only with no teams is
// open to the workspace.
func canSeeSpace(actor *authorization.Actor, visibility string, teamIDs []string) bool {
	if visibility != model.SpaceVisibilityTeamOnly || len(teamIDs) == 0 {
		return true
	}
	if actor == nil {
		return false
	}
	if actor.Role == "admin" || actor.Role == "owner" {
		return true
	}
	for _, tid := range teamIDs {
		for _, tm := range actor.TeamMemberships {
			if tm.TeamID == tid {
				return true
			}
		}
	}
	return false
}

// CanAccess reports whether spaceID (soft-deleted or not) belongs to
// workspaceID and the actor may see it.
func (s *DocsSpaceService) CanAccess(ctx context.Context, workspaceID, spaceID string, actor *authorization.Actor) (bool, error) {
	space, err := s.spaceRepo.GetByIDIncludeDeleted(ctx, spaceID)
	if err != nil || space == nil || workspaceID == "" || space.WorkspaceID != workspaceID {
		return false, err
	}
	if space.Visibility != model.SpaceVisibilityTeamOnly {
		return true, nil
	}
	teamIDs, err := s.spaceRepo.GetTeamIDs(ctx, spaceID)
	if err != nil {
		return false, err
	}
	return canSeeSpace(actor, space.Visibility, teamIDs), nil
}

// GetUnfiltered returns a space by ID without access checks (for internal use).
func (s *DocsSpaceService) GetUnfiltered(ctx context.Context, id string) (*model.DocsSpaceWithTeams, error) {
	space, err := s.spaceRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if space == nil {
		return nil, nil
	}
	spaceWithTeams, err := s.withTeams(ctx, space)
	if err == nil {
		publishWorkspaceEvent(s.wsPublisher, "updated", "docs_space", space.ID, space.WorkspaceID, "")
	}
	return spaceWithTeams, err
}

// AccessibleSpaceIDs returns the IDs of spaces the actor can access.
func (s *DocsSpaceService) AccessibleSpaceIDs(ctx context.Context, workspaceID string, actor *authorization.Actor) ([]string, error) {
	if actor != nil && (actor.Role == "admin" || actor.Role == "owner") {
		// Admin/owner can access all spaces — return nil to signal no filtering needed
		return nil, nil
	}

	var teamIDs []string
	if actor != nil {
		for _, tm := range actor.TeamMemberships {
			teamIDs = append(teamIDs, tm.TeamID)
		}
	}
	return s.spaceRepo.AccessibleSpaceIDs(ctx, workspaceID, teamIDs)
}

// List returns spaces for a workspace, filtered by the actor's team access.
// Owners and admins see all spaces. Other roles see workspace_wide spaces
// plus team_only spaces where they are a member of an associated team.
func (s *DocsSpaceService) List(ctx context.Context, workspaceID string, actor *authorization.Actor) ([]model.DocsSpaceWithTeams, error) {
	spaces, err := s.spaceRepo.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return nil, err
	}

	// Batch-load team IDs
	spaceIDs := make([]string, len(spaces))
	for i, sp := range spaces {
		spaceIDs[i] = sp.ID
	}
	teamMap, err := s.spaceRepo.GetTeamIDsForSpaces(ctx, spaceIDs)
	if err != nil {
		return nil, err
	}

	var result []model.DocsSpaceWithTeams
	for _, sp := range spaces {
		tids := teamMap[sp.ID]
		if tids == nil {
			tids = []string{}
		}
		if !canSeeSpace(actor, sp.Visibility, tids) {
			continue
		}
		result = append(result, model.DocsSpaceWithTeams{DocsSpace: sp, TeamIDs: tids})
	}
	if result == nil {
		result = []model.DocsSpaceWithTeams{}
	}
	return result, nil
}

// Update updates a space.
func (s *DocsSpaceService) Update(ctx context.Context, id string, req model.UpdateDocsSpaceRequest) (*model.DocsSpaceWithTeams, error) {
	space, err := s.spaceRepo.GetByID(ctx, id)
	if err != nil {
		return nil, err
	}
	if space == nil {
		return nil, fmt.Errorf("space not found")
	}
	if space.IsSystem {
		// System spaces can update name, icon, visibility, type but not slug.
		if req.Slug != nil {
			return nil, fmt.Errorf("cannot change slug of a system space")
		}
	}

	updates := map[string]interface{}{}
	originalType := space.Type
	originalAudience := space.HelpcenterAudience
	shouldRefreshTranslations := originalType == model.SpaceTypeExternalCapable
	if req.Name != nil {
		updates["name"] = *req.Name
		shouldRefreshTranslations = true
	}
	if req.Slug != nil {
		updates["slug"] = *req.Slug
		shouldRefreshTranslations = true
	}
	if normalizedIcon, changed, err := iconcatalog.NormalizeUpdate(req.Icon, space.Icon); err != nil {
		return nil, fmt.Errorf("icon: %w", err)
	} else if changed {
		if normalizedIcon == nil {
			updates["icon"] = nil
		} else {
			updates["icon"] = *normalizedIcon
		}
	}
	if req.Type != nil {
		if *req.Type != model.SpaceTypeInternal && *req.Type != model.SpaceTypeExternalCapable {
			return nil, fmt.Errorf("invalid space type: %s", *req.Type)
		}
		updates["type"] = *req.Type
		if *req.Type != originalType {
			nextPos, err := s.spaceRepo.NextPosition(ctx, space.WorkspaceID, *req.Type)
			if err != nil {
				return nil, err
			}
			updates["position"] = nextPos
			shouldRefreshTranslations = true
		}
	}
	if req.HelpcenterAudience != nil {
		if !validHelpcenterAudience(*req.HelpcenterAudience) {
			return nil, fmt.Errorf("invalid help center audience: %s", *req.HelpcenterAudience)
		}
		updates["helpcenter_audience"] = *req.HelpcenterAudience
		shouldRefreshTranslations = true
	}
	if req.Visibility != nil {
		updates["visibility"] = *req.Visibility
	}
	if req.DefaultReviewDays != nil {
		updates["default_review_days"] = *req.DefaultReviewDays
	}
	if len(updates) > 0 {
		space, err = s.spaceRepo.Update(ctx, id, updates)
		if err != nil {
			return nil, err
		}
		if req.Type != nil && *req.Type != originalType {
			if err := s.spaceRepo.NormalizeSection(ctx, space.WorkspaceID, originalType); err != nil {
				return nil, err
			}
		}
		if err := s.syncHelpcenterPublications(ctx, space, originalType, originalAudience); err != nil {
			return nil, err
		}
	}

	becameExternal := originalType != model.SpaceTypeExternalCapable &&
		space.Type == model.SpaceTypeExternalCapable
	if becameExternal && s.translationSvc != nil {
		// Public reads no longer backfill mirrors, so a space turning external
		// needs its collection and article mirrors written here.
		if err := s.translationSvc.EnsureDefaultLocaleMirrorsForSpace(ctx, space); err != nil {
			slog.WarnContext(ctx, "failed to write helpcenter mirrors after space became external", "space_id", id, "error", err)
		}
	} else if shouldRefreshTranslations && s.translationSvc != nil {
		if err := s.translationSvc.RefreshSpaceSource(ctx, id); err != nil {
			slog.WarnContext(ctx, "failed to refresh helpcenter space translation source after update", "space_id", id, "error", err)
		}
	}

	// Update team associations if explicitly set
	if req.SetTeamIDs {
		if err := s.spaceRepo.SetTeamIDs(ctx, id, req.TeamIDs); err != nil {
			return nil, err
		}
	}

	return s.withTeams(ctx, space)
}

// syncHelpcenterPublications takes a space's articles off the help center
// when it stops being external, and moves them between the public and the
// signed-in customer audience when that changes.
func (s *DocsSpaceService) syncHelpcenterPublications(ctx context.Context, space *model.DocsSpace, originalType, originalAudience string) error {
	if s.helpcenterSync == nil || space == nil {
		return nil
	}
	if originalType == model.SpaceTypeExternalCapable && space.Type != model.SpaceTypeExternalCapable {
		return s.helpcenterSync.UnpublishSpace(ctx, space.ID)
	}
	if space.Type == model.SpaceTypeExternalCapable && space.HelpcenterAudience != originalAudience {
		return s.helpcenterSync.MoveSpaceAudience(ctx, space.ID, space.HelpcenterAudience)
	}
	return nil
}

// Delete permanently deletes a space when permanent-delete dependencies are
// wired. Without those dependencies it preserves the legacy soft-delete path.
func (s *DocsSpaceService) Delete(ctx context.Context, workspaceID, id string) error {
	space, err := s.spaceRepo.GetByID(ctx, id)
	if err != nil {
		return err
	}
	if space == nil {
		return fmt.Errorf("space not found")
	}
	if workspaceID != "" && space.WorkspaceID != workspaceID {
		return ErrDocsCrossWorkspace
	}
	if space.IsSystem {
		return fmt.Errorf("cannot delete a system space")
	}
	if s.documentSvc != nil && s.docRepo != nil && s.collectionRepo != nil {
		docs, err := s.docRepo.List(ctx, space.WorkspaceID, &space.ID, nil, nil, nil, "", true)
		if err != nil {
			return err
		}
		// Batch-delete all docs in the space in one pass. Avoids the per-doc
		// survivor scan that made full-space deletes take minutes.
		documentIDs := make([]string, 0, len(docs))
		for _, doc := range docs {
			documentIDs = append(documentIDs, doc.ID)
		}
		if err := s.documentSvc.DeleteDocumentsPermanently(ctx, space.WorkspaceID, documentIDs); err != nil {
			return err
		}
		collections, err := s.collectionRepo.ListBySpace(ctx, space.ID)
		if err != nil {
			return err
		}
		collectionIDs := make([]string, 0, len(collections))
		for _, collection := range collections {
			collectionIDs = append(collectionIDs, collection.ID)
		}
		if s.translationRepo != nil {
			if err := s.translationRepo.DeleteCollectionTranslationsByCollectionIDs(ctx, collectionIDs); err != nil {
				return err
			}
			if err := s.translationRepo.DeleteSpaceTranslations(ctx, id); err != nil {
				return err
			}
		}
		if err := s.collectionRepo.HardDeleteByIDs(ctx, collectionIDs); err != nil {
			return err
		}
		if s.apiReferenceRepo != nil {
			if err := s.apiReferenceRepo.HardDeleteBySpace(ctx, id); err != nil {
				return err
			}
		}
		if err := s.spaceRepo.HardDelete(ctx, id); err != nil {
			return err
		}
		publishWorkspaceEvent(s.wsPublisher, "deleted", "docs_space", id, space.WorkspaceID, "")
		return nil
	}
	// Mangle the slug before soft-deleting so the unique constraint (workspace_id, slug)
	// is freed up and a new space with the same name can be created.
	deletedSlug := fmt.Sprintf("%s-deleted-%d", space.Slug, time.Now().UnixMilli())
	if err := s.spaceRepo.UpdateSlug(ctx, id, deletedSlug); err != nil {
		slog.WarnContext(ctx, "failed to mangle slug before delete", "space_id", id, "error", err)
	}
	if err := s.spaceRepo.Delete(ctx, id); err != nil {
		return err
	}
	publishWorkspaceEvent(s.wsPublisher, "deleted", "docs_space", id, space.WorkspaceID, "")
	return nil
}

// Restore restores a soft-deleted space.
func (s *DocsSpaceService) Restore(ctx context.Context, id string) (*model.DocsSpaceWithTeams, error) {
	space, err := s.spaceRepo.Restore(ctx, id)
	if err != nil {
		return nil, err
	}
	// Un-mangle the slug if it was mangled during deletion.
	if idx := strings.LastIndex(space.Slug, "-deleted-"); idx > 0 {
		originalSlug := space.Slug[:idx]
		if err := s.spaceRepo.UpdateSlug(ctx, space.ID, originalSlug); err != nil {
			slog.WarnContext(ctx, "failed to restore original slug", "space_id", id, "original_slug", originalSlug, "error", err)
		} else {
			space.Slug = originalSlug
		}
	}
	spaceWithTeams, err := s.withTeams(ctx, space)
	if err == nil {
		publishWorkspaceEvent(s.wsPublisher, "updated", "docs_space", space.ID, space.WorkspaceID, "")
	}
	return spaceWithTeams, err
}

// SeedDefaultSpaces creates the default spaces for a workspace (idempotent).
func (s *DocsSpaceService) SeedDefaultSpaces(ctx context.Context, workspaceID, userID string) error {
	existing, err := s.spaceRepo.ListByWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	if len(existing) > 0 {
		return nil // Already seeded.
	}

	defaults := []struct {
		Name     string
		Slug     string
		Type     string
		Position int
	}{
		{"Company Wiki", "company-wiki", model.SpaceTypeInternal, 0},
		{"Engineering", "engineering", model.SpaceTypeInternal, 1},
		{"Product Specs", "product-specs", model.SpaceTypeInternal, 2},
		{"Support Knowledge", "support-knowledge", model.SpaceTypeInternal, 3},
		{"Marketing", "marketing", model.SpaceTypeInternal, 4},
		{"Sales", "sales", model.SpaceTypeInternal, 5},
		{"HR & People", "hr-people", model.SpaceTypeInternal, 6},
		{"Operations", "operations", model.SpaceTypeInternal, 7},
		{"Help Center", "help-center", model.SpaceTypeExternalCapable, 8},
		{"Developer / API Docs", "developer-api-docs", model.SpaceTypeExternalCapable, 9},
	}

	for _, d := range defaults {
		space := &model.DocsSpace{
			WorkspaceID: workspaceID,
			Name:        d.Name,
			Slug:        d.Slug,
			Visibility:  model.SpaceVisibilityWorkspaceWide,
			Type:        d.Type,
			IsSystem:    true,
			Position:    d.Position,
			CreatedBy:   userID,
		}
		if _, err := s.spaceRepo.Create(ctx, space); err != nil {
			return fmt.Errorf("seed space %s: %w", d.Name, err)
		}
	}
	return nil
}

// EnsureSystemSpace returns a system space by slug, creating it if needed.
func (s *DocsSpaceService) EnsureSystemSpace(ctx context.Context, workspaceID, userID, slug, name, spaceType string, position int) (*model.DocsSpace, error) {
	existing, err := s.spaceRepo.GetBySlug(ctx, workspaceID, slug)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	space := &model.DocsSpace{
		WorkspaceID: workspaceID,
		Name:        name,
		Slug:        slug,
		Visibility:  model.SpaceVisibilityWorkspaceWide,
		Type:        spaceType,
		IsSystem:    true,
		Position:    position,
		CreatedBy:   userID,
	}
	return s.spaceRepo.Create(ctx, space)
}

// slugify creates a URL-safe slug from a name.
func slugify(name string) string {
	s := strings.ToLower(name)
	s = strings.Map(func(r rune) rune {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' || r == ' ' {
			return r
		}
		return -1
	}, s)
	s = strings.Join(strings.Fields(s), "-")
	return s
}

// ReorderSpaces reorders spaces within a section (internal or external_capable).
func (s *DocsSpaceService) ReorderSpaces(ctx context.Context, workspaceID string, req model.ReorderDocsSpacesRequest) error {
	if req.Section != model.SpaceTypeInternal && req.Section != model.SpaceTypeExternalCapable {
		return fmt.Errorf("invalid section: %s", req.Section)
	}
	if len(req.SpaceIDs) == 0 {
		return nil
	}
	if err := s.spaceRepo.Reorder(ctx, workspaceID, req.Section, req.SpaceIDs); err != nil {
		return err
	}
	publishWorkspaceEvent(s.wsPublisher, "reordered", "docs_space", req.SpaceIDs[0], workspaceID, "")
	return nil
}
