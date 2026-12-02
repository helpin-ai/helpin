package service

import (
	"context"
	"errors"
	"slices"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

// Slack commands run as the linked member. Carry the visible spaces into
// discovery queries and validate direct IDs against the same set.
type slackDocsScope struct {
	spaces      []string
	draftViewer string
	workspaceID string
}
type slackDocsScopeKey struct{}

func (s *InternalCommandService) withSlackDocsScope(ctx context.Context, actor *authorization.Actor) (context.Context, error) {
	if s.docsSpaceService == nil {
		return nil, errors.New("Docs spaces are unavailable")
	}
	spaces, err := s.docsSpaceService.List(ctx, actor.WorkspaceID, actor)
	if err != nil {
		return nil, err
	}
	scope := &slackDocsScope{workspaceID: actor.WorkspaceID, spaces: make([]string, 0, len(spaces)), draftViewer: draftViewerFor(actor.UserID, actor.Role)}
	for _, space := range spaces {
		scope.spaces = append(scope.spaces, space.ID)
	}
	return context.WithValue(ctx, slackDocsScopeKey{}, scope), nil
}

func slackDocsScopeFrom(ctx context.Context) *slackDocsScope {
	scope, _ := ctx.Value(slackDocsScopeKey{}).(*slackDocsScope)
	return scope
}

func (scope *slackDocsScope) hasSpace(id string) bool {
	return scope == nil || slices.Contains(scope.spaces, id)
}

func (scope *slackDocsScope) canRead(doc *model.DocsDocument) bool {
	return scope == nil || (doc.WorkspaceID == scope.workspaceID && scope.hasSpace(doc.SpaceID) && (scope.draftViewer == "" || doc.Status != model.DocStatusDraft || doc.CreatedBy == scope.draftViewer))
}

func (s *InternalCommandService) checkSlackDocsDestination(ctx context.Context, scope *slackDocsScope, spaceID string, collectionID *string) error {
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
