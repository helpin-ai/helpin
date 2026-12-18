package service

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

type improvementSummaries map[string]*improvementSummary
type improvementSummary struct {
	statuses     []string
	search, chat bool
}

// ListImprovements hydrates one page normally. A work or text filter must
// account for matching links outside this page before counting or sorting.
func (s *SupportCoverageService) ListImprovements(ctx context.Context, f model.ImprovementFilter) (*model.ImprovementPage, error) {
	actor := authorization.GetActor(ctx)
	if actor == nil || actor.WorkspaceID == "" || actor.UserID == "" || s.improvementAccess.authz == nil {
		return nil, fmt.Errorf("improvement access unavailable")
	}
	var summaries improvementSummaries
	var matches repository.ImprovementMatches
	var err error
	if len(f.Work) > 0 || f.Search != "" {
		summaries, err = s.improvementSummaries(ctx, actor, f, nil)
		if err != nil {
			return nil, err
		}
		matches = summaries.matches(f.Work)
	}
	page, err := s.coverageRepo.ImprovementList(ctx, *actor, f, matches)
	if err != nil || len(page.Items) == 0 {
		return page, err
	}
	if summaries == nil || (!slices.Contains(f.Work, "published") && !slices.Contains(f.Work, "unpublished_changes")) {
		ids := make([]string, 0, len(page.Items))
		for _, row := range page.Items {
			ids = append(ids, row.ID)
		}
		summaries, err = s.improvementSummaries(ctx, actor, f, ids)
		if err != nil {
			return nil, err
		}
	}
	for i := range page.Items {
		row := &page.Items[i]
		if summary := summaries[row.ID]; summary != nil {
			row.WorkStatuses = summary.statuses
			row.HasAgentChat = summary.chat
		}
	}
	return page, nil
}

func (summaries improvementSummaries) matches(work []string) repository.ImprovementMatches {
	result := repository.ImprovementMatches{Exclude: slices.Contains(work, "none")}
	for id, s := range summaries {
		if s.search {
			result.Search = append(result.Search, id)
		}
		if len(work) == 0 || len(s.statuses) == 0 {
			continue
		}
		found := slices.ContainsFunc(s.statuses, func(status string) bool {
			return slices.Contains(work, status) || (slices.Contains([]string{"task_archived", "started", "backlog", "done"}, status) && slices.Contains(work, "task"))
		})
		if found != result.Exclude {
			result.Work = append(result.Work, id)
		}
	}
	return result
}

func (s *SupportCoverageService) improvementSummaries(ctx context.Context, actor *authorization.Actor, f model.ImprovementFilter, ids []string) (improvementSummaries, error) {
	links, err := s.coverageRepo.ImprovementLinks(ctx, *actor, f, ids)
	if err != nil {
		return nil, err
	}
	out := improvementSummaries{}
	if len(links) == 0 {
		return out, nil
	}
	modules, err := s.improvementAccess.authz.AccessibleModules(ctx, actor)
	if err != nil {
		return nil, err
	}
	canDocs := slices.Contains(modules, model.ModuleDocs) && s.improvementAccess.authz.Can(actor, authorization.PermDocsRead)
	canTasks := slices.Contains(modules, model.ModulePM) && s.improvementAccess.authz.Can(actor, authorization.PermPMRead)
	docIDs, taskIDs := map[string]bool{}, map[string]bool{}
	for _, l := range links {
		if l.ID == "" {
			continue
		}
		if canDocs && (l.Kind == "document" || l.Kind == "review") {
			docIDs[l.ID] = true
		}
		if canTasks && l.Kind == "task" {
			taskIDs[l.ID] = true
		}
	}
	docs, err := s.improvementListDocuments(ctx, actor, slices.Collect(maps.Keys(docIDs)), ids != nil || slices.Contains(f.Work, "unpublished_changes") || slices.Contains(f.Work, "published"))
	if err != nil {
		return nil, err
	}
	tasks, err := s.coverageRepo.ImprovementTaskStates(ctx, actor.WorkspaceID, slices.Collect(maps.Keys(taskIDs)))
	if err != nil {
		return nil, err
	}
	visible := map[string]repository.ImprovementTask{}
	for _, t := range tasks {
		if canAccessTeam(ctx, t.TeamID) {
			visible[t.ID] = t
		}
	}
	term := strings.ToLower(f.Search)
	for _, link := range links {
		summary := out[link.GapID]
		if summary == nil {
			summary = &improvementSummary{}
			out[link.GapID] = summary
		}
		if link.Kind == "chat" {
			summary.chat = s.improvementAccess.authz.CanUseAskAgents(actor)
			continue
		}
		status, title := improvementLinkState(link, docs, visible, canDocs)
		if status == "" {
			continue
		}
		if !slices.Contains(summary.statuses, status) {
			summary.statuses = append(summary.statuses, status)
		}
		if term != "" && strings.Contains(strings.ToLower(title), term) {
			summary.search = true
		}
	}
	return out, nil
}

func improvementLinkState(l repository.ImprovementLink, docs map[string]model.DocsDocument, tasks map[string]repository.ImprovementTask, canDocs bool) (string, string) {
	if l.Kind == "task" {
		t, ok := tasks[l.ID]
		if !ok {
			return "", ""
		}
		status := "task"
		if t.Archived {
			status = "task_archived"
		} else {
			switch t.Status {
			case model.PMStateTypeBacklog, model.PMStateTypeUnstarted:
				status = "backlog"
			case model.PMStateTypeStarted:
				status = "started"
			case model.PMStateTypeDone:
				status = "done"
			}
		}
		return status, model.FormatTaskKey(t.WorkspaceKey, t.DisplayID) + " " + t.Title
	}
	d, ok := docs[l.ID]
	if l.Kind == "review" && canDocs && (ok || l.ID == "") {
		return "review", d.Title
	}
	if !ok {
		return "", ""
	}
	if d.HasUnpublishedChanges {
		return "unpublished_changes", d.Title
	}
	return d.Status, d.Title
}

// Load docs, articles, and live snapshots in bounded batches. Reuse the
// exact comparison used by Docs, including its normalized rich text.
func (s *SupportCoverageService) improvementListDocuments(ctx context.Context, actor *authorization.Actor, ids []string, publication bool) (map[string]model.DocsDocument, error) {
	visible := map[string]model.DocsDocument{}
	if len(ids) == 0 {
		return visible, nil
	}
	scope, err := improvementDocsScope(ctx, actor, s.improvementAccess.spaces)
	if err != nil {
		return nil, err
	}
	for batch := range slices.Chunk(ids, 100) {
		docs, err := s.coverageRepo.ImprovementDocuments(ctx, actor.WorkspaceID, batch)
		if err != nil {
			return nil, err
		}
		var live []string
		for _, doc := range docs {
			if !scope.canRead(&doc) {
				continue
			}
			visible[doc.ID] = doc
			if publication && doc.Status != model.DocStatusArchived {
				live = append(live, doc.ID)
			}
		}
		if len(live) > 0 && s.improvementAccess.helpcenter != nil {
			if err := s.improvementPublicationStates(ctx, actor.WorkspaceID, live, visible); err != nil {
				return nil, err
			}
		}
	}
	return visible, nil
}

func (s *SupportCoverageService) improvementPublicationStates(ctx context.Context, ws string, ids []string, docs map[string]model.DocsDocument) error {
	articles, err := s.coverageRepo.ImprovementLiveArticles(ctx, ids)
	if err != nil || len(articles) == 0 {
		return err
	}
	hc := s.improvementAccess.helpcenter
	cfg, err := hc.hcRepo.GetConfig(ctx, ws)
	if err != nil {
		return err
	}
	live := map[string]model.DocsHelpcenterArticle{}
	for _, a := range articles {
		live[a.DocumentID] = a
	}
	pub, err := hc.publicationRepo.ListArticlePublicationsByDocumentIDs(ctx, slices.Collect(maps.Keys(live)))
	if err != nil {
		return err
	}
	contents, err := hc.contentRepo.ListByDocumentIDs(ctx, slices.Collect(maps.Keys(live)))
	if err != nil {
		return err
	}
	byID := map[string]*model.DocsContent{}
	for i := range contents {
		byID[contents[i].DocumentID] = &contents[i]
	}
	for _, p := range pub {
		if p.WorkspaceID != ws || p.Locale != defaultHelpcenterLocale(cfg) {
			continue
		}
		d, a := docs[p.DocumentID], live[p.DocumentID]
		d.HasUnpublishedChanges = articleSourceChanged(&d, &a, &p, byID[p.DocumentID])
		docs[d.ID] = d
	}
	return nil
}
