package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
)

type improvementAccess struct {
	authz      *authorization.AuthzService
	spaces     *DocsSpaceService
	helpcenter *DocsHelpcenterService
}

func (s *SupportCoverageService) SetImprovementAccess(authz *authorization.AuthzService, spaces *DocsSpaceService, helpcenter *DocsHelpcenterService) {
	s.improvementAccess = improvementAccess{authz, spaces, helpcenter}
}

// GetImprovement runs only for a selected, authorized improvement. Read the
// current destinations of successful actions, never the text of chat turns.
func (s *SupportCoverageService) GetImprovement(ctx context.Context, ws, id string) (*model.SupportImprovementDetail, error) {
	actor := authorization.GetActor(ctx)
	if actor == nil || actor.WorkspaceID != ws || actor.UserID == "" || s.improvementAccess.authz == nil {
		return nil, nil
	}
	gap, err := s.gapDetail(ctx, ws, id)
	if err != nil || gap == nil {
		return nil, err
	}
	detail := &model.SupportImprovementDetail{SupportCoverageGapDetail: gap, RelatedWork: []model.SupportImprovementWork{}}
	access := s.improvementAccess
	modules, err := access.authz.AccessibleModules(ctx, actor)
	if err != nil {
		return nil, err
	}
	canDocs := slices.Contains(modules, model.ModuleDocs) && access.authz.Can(actor, authorization.PermDocsRead)
	canTasks := slices.Contains(modules, model.ModulePM) && access.authz.Can(actor, authorization.PermPMRead)
	thread, runs, err := s.coverageRepo.ImprovementRuns(ctx, ws, id, actor.UserID)
	if err != nil {
		return nil, err
	}
	if access.authz.CanUseAskAgents(actor) {
		detail.AgentChat = thread
	}
	var results []model.AgentRunWorkResult
	if canDocs || canTasks {
		results, err = s.coverageRepo.ImprovementResults(ctx, ws, runs)
		if err != nil {
			return nil, err
		}
	}
	visible := make(map[string]model.DocsDocument)
	if canDocs {
		if err := s.improvementDocuments(ctx, actor, detail, runs, results, visible); err != nil {
			return nil, err
		}
	}
	filterImprovementDocuments(gap, visible, canDocs)
	if canTasks {
		if err := s.improvementTasks(ctx, *actor, detail, results); err != nil {
			return nil, err
		}
	}
	return detail, nil
}

func improvementDocsScope(ctx context.Context, actor *authorization.Actor, service *DocsSpaceService) (*memberDocsScope, error) {
	if isPrivileged(actor) {
		return nil, nil
	}
	if service == nil {
		return nil, fmt.Errorf("document access unavailable")
	}
	spaces, err := service.AccessibleSpaceIDs(ctx, actor.WorkspaceID, actor)
	if err != nil {
		return nil, err
	}
	return &memberDocsScope{workspaceID: actor.WorkspaceID, draftViewer: draftViewerFor(actor.UserID, actor.Role), spaces: spaces}, nil
}

func isImprovementDocTarget(kind string) bool {
	return kind == "docs" || kind == "document" || kind == "article"
}

// References remain separate from work. Merely reading an article is not
// evidence that an agent changed it.
func improvementDocIDs(gap *model.SupportCoverageGapDetail, results []model.AgentRunWorkResult) map[string]bool {
	ids := map[string]bool{}
	for _, a := range gap.RelatedArticles {
		ids[a.DocumentID] = false
	}
	for _, e := range gap.Evidence {
		ids[derefString(e.DocumentID)] = false
	}
	ids[derefString(gap.NearestContentDocumentID)] = false
	for _, rec := range gap.Recommendations {
		if isImprovementDocTarget(rec.TargetType) && uuid.Validate(derefString(rec.TargetID)) == nil {
			ids[derefString(rec.TargetID)] = false
		}
	}
	for _, s := range gap.Suggestions {
		ids[derefString(s.TargetDocumentID)] = false
	}
	ids[derefString(gap.ResultDocumentID)] = true
	for _, s := range gap.Suggestions {
		if s.Status == model.SupportCoverageSuggestionStatusApplied {
			ids[derefString(s.ResultDocumentID)] = true
		}
	}
	for _, result := range results {
		if result.EntityType == "document" {
			ids[result.EntityID] = ids[result.EntityID] || result.DetailType != "proposal"
		}
	}
	delete(ids, "")
	return ids
}

func (s *SupportCoverageService) improvementDocuments(ctx context.Context, actor *authorization.Actor, detail *model.SupportImprovementDetail, runs []string, results []model.AgentRunWorkResult, visible map[string]model.DocsDocument) error {
	ids := improvementDocIDs(detail.SupportCoverageGapDetail, results)
	if len(ids) == 0 {
		return nil
	}
	scope, err := improvementDocsScope(ctx, actor, s.improvementAccess.spaces)
	if err != nil {
		return err
	}
	docs, err := s.coverageRepo.ImprovementDocuments(ctx, actor.WorkspaceID, slices.Collect(maps.Keys(ids)))
	if err != nil {
		return err
	}
	for _, doc := range docs {
		if scope.canRead(&doc) {
			visible[doc.ID] = doc
		}
	}
	proposals, err := s.coverageRepo.ImprovementProposals(ctx, actor.WorkspaceID, runs, slices.Collect(maps.Keys(visible)))
	if err != nil {
		return err
	}
	pending := map[string][]string{}
	for _, p := range proposals {
		switch p.Status {
		case model.DocsChangeProposalStatusPending:
			pending[p.DocumentID] = append(pending[p.DocumentID], p.ID)
		case model.DocsChangeProposalStatusApplied:
			ids[p.DocumentID] = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(visible)) {
		if !ids[id] && len(pending[id]) == 0 {
			continue
		}
		doc := visible[id]
		status := doc.Status
		if hc := s.improvementAccess.helpcenter; hc != nil && doc.Status != model.DocStatusArchived {
			if err := hc.EnrichDocumentPublishState(ctx, &doc); err != nil {
				return err
			}
			if doc.HasUnpublishedChanges {
				status = "unpublished_changes"
			}
		}
		detail.RelatedWork = append(detail.RelatedWork, model.SupportImprovementWork{
			Kind: "document", ID: id, Title: doc.Title, Status: status, ProposalIDs: pending[id],
		})
	}
	return nil
}

func filterImprovementDocuments(gap *model.SupportCoverageGapDetail, visible map[string]model.DocsDocument, canDocs bool) {
	allowed := func(id *string) bool {
		_, ok := visible[derefString(id)]
		return id == nil || ok
	}
	gap.RelatedArticles = slices.DeleteFunc(gap.RelatedArticles, func(a model.SupportCoverageGapArticle) bool {
		_, ok := visible[a.DocumentID]
		return !ok
	})
	for i := range gap.RelatedArticles {
		a := &gap.RelatedArticles[i]
		a.ArticleTitle = visible[a.DocumentID].Title
	}
	gap.Suggestions = slices.DeleteFunc(gap.Suggestions, func(s model.SupportGapSuggestion) bool {
		return !canDocs || !allowed(s.TargetDocumentID) || !allowed(s.ResultDocumentID)
	})
	for i := range gap.Suggestions {
		s := &gap.Suggestions[i]
		s.TargetDocumentTitle = visible[derefString(s.TargetDocumentID)].Title
	}
	if !allowed(gap.ResultDocumentID) {
		gap.ResultDocumentID = nil
	}
	if !canDocs || !allowed(gap.NearestContentDocumentID) {
		gap.NearestContentDocumentID, gap.NearestContentTitle = nil, ""
	}
	for i := range gap.Evidence {
		e := &gap.Evidence[i]
		if !allowed(e.DocumentID) {
			e.DocumentID, e.ArticlePublicID = nil, nil
		}
	}
	for i := range gap.Recommendations {
		rec := &gap.Recommendations[i]
		if isImprovementDocTarget(rec.TargetType) && (!canDocs || rec.TargetID == nil || !allowed(rec.TargetID)) {
			rec.TargetID, rec.TargetTitle, rec.TargetURL = nil, "", ""
		}
	}
}

func (s *SupportCoverageService) improvementTasks(ctx context.Context, actor authorization.Actor, detail *model.SupportImprovementDetail, results []model.AgentRunWorkResult) error {
	links, err := s.coverageRepo.ImprovementTaskLinks(ctx, actor, detail.ID)
	if err != nil {
		return err
	}
	for _, result := range results {
		if result.EntityType == "task" {
			if _, exists := links[result.EntityID]; !exists {
				links[result.EntityID] = nil
			}
		}
	}
	tasks, err := s.coverageRepo.ImprovementTasks(ctx, detail.WorkspaceID, slices.Collect(maps.Keys(links)))
	if err != nil {
		return err
	}
	for _, t := range tasks {
		if !canAccessTeam(ctx, t.TeamID) {
			continue
		}
		if t.Archived {
			t.Status = "Archived"
		}
		title := strings.TrimSpace(t.Title)
		if t.DisplayID > 0 {
			title = model.FormatTaskKey(t.WorkspaceKey, t.DisplayID) + " · " + title
		}
		detail.RelatedWork = append(detail.RelatedWork, model.SupportImprovementWork{
			Kind: "task", ID: t.ID, Title: title, Status: t.Status, ConversationIDs: links[t.ID], Owners: t.Owners, Team: t.Team,
		})
	}
	return nil
}
