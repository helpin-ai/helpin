package service

import (
	"context"
	"errors"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// For commands acting on behalf of a member, carry their visible spaces into
// discovery queries and validate direct IDs against the same set.
type memberDocsScope struct {
	spaces      []string
	draftViewer string
	workspaceID string
}
type memberDocsScopeKey struct{}

func (s *InternalCommandService) withMemberDocsScope(ctx context.Context, actor *authorization.Actor) (context.Context, error) {
	if s.docsSpaceService == nil {
		return nil, errors.New("Docs spaces are unavailable")
	}
	spaces, err := s.docsSpaceService.List(ctx, actor.WorkspaceID, actor)
	if err != nil {
		return nil, err
	}
	scope := &memberDocsScope{workspaceID: actor.WorkspaceID, spaces: make([]string, 0, len(spaces)), draftViewer: draftViewerFor(actor.UserID, actor.Role)}
	for _, space := range spaces {
		scope.spaces = append(scope.spaces, space.ID)
	}
	return context.WithValue(ctx, memberDocsScopeKey{}, scope), nil
}

func memberDocsScopeFrom(ctx context.Context) *memberDocsScope {
	scope, _ := ctx.Value(memberDocsScopeKey{}).(*memberDocsScope)
	return scope
}

func (scope *memberDocsScope) hasSpace(id string) bool {
	return scope == nil || slices.Contains(scope.spaces, id)
}

func (scope *memberDocsScope) canRead(doc *model.DocsDocument) bool {
	return scope == nil || (doc.WorkspaceID == scope.workspaceID && scope.hasSpace(doc.SpaceID) && (scope.draftViewer == "" || doc.Status != model.DocStatusDraft || doc.CreatedBy == scope.draftViewer))
}

func (s *InternalCommandService) checkSlackDocsDestination(ctx context.Context, scope *memberDocsScope, spaceID string, collectionID *string) error {
	if !scope.hasSpace(spaceID) {
		return errCommandNotFound("space")
	}
	if collectionID == nil || *collectionID == "" {
		return nil
	}
	if s.docsCollectionService == nil {
		return errors.New("Docs collections are unavailable")
	}
	collection, err := s.docsCollectionService.Get(ctx, *collectionID)
	if err != nil {
		return err
	}
	if collection == nil || collection.SpaceID != spaceID || collection.WorkspaceID != scope.workspaceID {
		return errCommandNotFound("collection in selected space")
	}
	return nil
}
