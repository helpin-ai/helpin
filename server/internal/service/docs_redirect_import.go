package service

import (
	"context"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

const maxRedirectRows = 2000

func reviewRedirectCSV(c *redirectCatalog, ws, input string, rules []model.DocsRedirect) (*model.DocsRedirectPreview, error) {
	if len(input) > 1<<20 || !utf8.ValidString(input) {
		return nil, RedirectValidationError("use a UTF-8 CSV of up to 1 MiB")
	}
	reader := csv.NewReader(strings.NewReader(strings.TrimPrefix(input, "\uFEFF")))
	reader.FieldsPerRecord = 2
	header, err := reader.Read()
	if err != nil || strings.TrimSpace(header[0]) != "source_path" || strings.TrimSpace(header[1]) != "target_path" {
		return nil, RedirectValidationError("expected CSV header source_path,target_path")
	}
	current := map[string]*model.DocsRedirect{}
	for i := range rules {
		current[rules[i].SourcePath] = &rules[i]
	}
	result := &model.DocsRedirectPreview{}
	counts := map[string]int{}
	for {
		fields, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, RedirectValidationError(fmt.Sprintf("read redirect CSV: %v", err))
		}
		if len(result.Rows) >= maxRedirectRows {
			return nil, RedirectValidationError(fmt.Sprintf("import up to %d redirects at once", maxRedirectRows))
		}
		row := c.review(fields[0], fields[1])
		row.Row = len(result.Rows) + 1
		row.Before = current[row.SourcePath]
		counts[row.SourcePath]++
		result.Rows = append(result.Rows, row)
	}
	if len(result.Rows) == 0 {
		return nil, RedirectValidationError("the CSV contains no redirects")
	}
	edges := c.graph(rules, "")
	for i := range result.Rows {
		row := &result.Rows[i]
		if counts[row.SourcePath] > 1 {
			row.Problem = "Duplicate old path in CSV"
		}
		if row.Problem != "" {
			row.Action = "blocked"
			continue
		}
		row.Action = "create"
		if old := row.Before; old != nil {
			row.Action = "update"
			if (old.Type == model.RedirectTypeManual || old.Type == model.RedirectTypeImported) && redirectPath(*old) == row.Destination.Path {
				row.Action = "unchanged"
			}
		}
		edges[row.SourcePath] = row.Destination.Path
	}
	for i := range result.Rows {
		row := &result.Rows[i]
		if row.Problem == "" {
			if problem := redirectProblem(row.SourcePath, edges); problem != "" {
				row.Action = "blocked"
				row.Problem = problem
			} else if next := edges[row.Destination.Path]; next != "" {
				// The selected page has an explicit override of its own.
				// Include the effective destination in the review and token.
				for edges[next] != "" {
					next = edges[next]
				}
				row.RedirectsTo = next
			}
		}
	}
	// Bind the dry run to the workspace, exact CSV, resolved pages and original
	// rows. Unrelated redirects may change without invalidating the review.
	digest := sha256.New()
	if err := json.NewEncoder(digest).Encode([]any{ws, input, result.Rows}); err != nil {
		return nil, err
	}
	result.Token = fmt.Sprintf("%x", digest.Sum(nil))
	return result, nil
}

func (s *DocsHelpcenterService) PreviewRedirects(ctx context.Context, ws string, req model.DocsRedirectImportRequest) (*model.DocsRedirectPreview, error) {
	c, err := loadRedirectCatalog(ctx, s.redirectRepo, ws)
	if err != nil {
		return nil, err
	}
	rules, err := s.redirectRepo.Rules(ctx, ws, model.DocsRedirectFilter{}, false)
	if err != nil {
		return nil, err
	}
	return reviewRedirectCSV(c, ws, req.CSV, rules)
}

func selectedRedirectRows(req model.DocsRedirectImportRequest, preview *model.DocsRedirectPreview, edges map[string]string) ([]model.DocsRedirectReviewRow, error) {
	if req.Token == "" || req.Token != preview.Token {
		return nil, RedirectValidationError("the CSV or a redirect has changed. Preview the import again")
	}
	selected := map[int]bool{}
	for _, n := range req.SelectedRows {
		if n < 1 || n > len(preview.Rows) || selected[n] {
			return nil, RedirectValidationError("invalid or duplicate row number")
		}
		selected[n] = true
	}
	var rows []model.DocsRedirectReviewRow
	for _, row := range preview.Rows {
		if req.SelectedRows != nil && !selected[row.Row] {
			continue
		}
		if row.Problem != "" {
			return nil, RedirectValidationError(fmt.Sprintf("row %d: %s", row.Row, row.Problem))
		}
		if row.Action == "unchanged" {
			continue
		}
		edges[row.SourcePath] = row.Destination.Path
		rows = append(rows, row)
	}
	if len(rows) == 0 {
		return nil, RedirectValidationError("select at least one new or updated redirect")
	}
	// A partial import can form a cycle even if the full CSV breaks it.
	for _, row := range rows {
		if problem := redirectProblem(row.SourcePath, edges); problem != "" {
			return nil, RedirectValidationError(fmt.Sprintf("row %d: %s", row.Row, problem))
		}
	}
	return rows, nil
}

func (s *DocsHelpcenterService) ApplyRedirects(ctx context.Context, ws string, req model.DocsRedirectImportRequest) (*model.DocsRedirectImport, error) {
	filename := strings.TrimSpace(req.Filename)
	if filename == "" {
		filename = "redirects.csv"
	}
	if len(filename) > 255 || strings.ContainsAny(filename, "/\\\r\n\x00") {
		return nil, RedirectValidationError("invalid CSV filename")
	}
	batch := &model.DocsRedirectImport{ID: uuid.NewString(), WorkspaceID: ws, Filename: filename}
	err := s.redirectRepo.Edit(ctx, ws, func(r *repository.DocsRedirectRepository) error {
		rules, err := r.Rules(ctx, ws, model.DocsRedirectFilter{}, true)
		if err != nil {
			return err
		}
		c, err := loadRedirectCatalog(ctx, r, ws)
		if err != nil {
			return err
		}
		preview, err := reviewRedirectCSV(c, ws, req.CSV, rules)
		if err != nil {
			return err
		}
		rows, err := selectedRedirectRows(req, preview, c.graph(rules, ""))
		if err != nil {
			return err
		}
		changes := make([]model.DocsRedirectChange, 0, len(rows))
		source := "csv"
		for _, row := range rows {
			rule := model.DocsRedirect{ID: uuid.NewString(), WorkspaceID: ws, Type: model.RedirectTypeImported, SourceSystem: &source, CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
			if row.Before != nil {
				rule = *row.Before
			}
			applyDestination(&rule, row)
			changes = append(changes, model.DocsRedirectChange{Before: row.Before, After: rule})
			if row.Before == nil {
				batch.Created++
			} else {
				batch.Updated++
			}
		}
		snapshot, err := json.Marshal(changes)
		if err != nil {
			return err
		}
		batch.Snapshot = string(snapshot)
		if err := r.SaveImport(ctx, batch); err != nil {
			return err
		}
		for _, change := range changes {
			rule := change.After
			if change.Before == nil {
				err = r.Create(ctx, &rule)
			} else {
				err = r.Replace(ctx, rule)
			}
			if err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	s.InvalidateHelpcenterCacheForWorkspace(ctx, ws)
	return batch, nil
}

func (s *DocsHelpcenterService) RedirectImports(ctx context.Context, ws string) ([]model.DocsRedirectImport, error) {
	return s.redirectRepo.Imports(ctx, ws)
}

func redirectBackup(ctx context.Context, r *repository.DocsRedirectRepository, ws, id string, lock bool) (*model.DocsRedirectBackup, error) {
	batch, err := r.Import(ctx, ws, id)
	if errors.Is(err, repository.ErrRedirectImportNotFound) {
		return nil, RedirectValidationError("redirect backup not found")
	}
	if err != nil {
		return nil, err
	}
	detail := &model.DocsRedirectBackup{DocsRedirectImport: *batch}
	if err := json.Unmarshal([]byte(batch.Snapshot), &detail.Changes); err != nil {
		return nil, err
	}
	rules, err := r.Rules(ctx, ws, model.DocsRedirectFilter{}, lock)
	if err != nil {
		return nil, err
	}
	byID := map[string]model.DocsRedirect{}
	for _, rule := range rules {
		byID[rule.ID] = rule
	}
	for i, change := range detail.Changes {
		if change.After.WorkspaceID != ws || (change.Before != nil && (change.Before.WorkspaceID != ws || change.Before.ID != change.After.ID || change.Before.SourcePath != change.After.SourcePath)) {
			return nil, errors.New("invalid redirect backup")
		}
		actual, ok := byID[change.After.ID]
		actual.CreatedAt = actual.CreatedAt.UTC()
		change.After.CreatedAt = change.After.CreatedAt.UTC()
		detail.Changes[i].Conflict = batch.RestoredAt == nil && (!ok || !reflect.DeepEqual(actual, change.After))
	}
	return detail, nil
}

func (s *DocsHelpcenterService) RedirectBackup(ctx context.Context, ws, id string) (*model.DocsRedirectBackup, error) {
	return redirectBackup(ctx, s.redirectRepo, ws, id, false)
}

func (s *DocsHelpcenterService) RestoreRedirects(ctx context.Context, ws, id string) error {
	err := s.redirectRepo.Edit(ctx, ws, func(r *repository.DocsRedirectRepository) error {
		detail, err := redirectBackup(ctx, r, ws, id, true)
		if err != nil {
			return err
		}
		if detail.RestoredAt != nil {
			return RedirectValidationError("backup already restored")
		}
		for _, change := range detail.Changes {
			if change.Conflict {
				return RedirectValidationError(fmt.Sprintf("%s changed after import. No redirects were restored", change.After.SourcePath))
			}
		}
		for _, change := range detail.Changes {
			if change.Before == nil {
				err = r.Delete(ctx, change.After.ID)
			} else {
				err = r.Replace(ctx, *change.Before)
			}
			if err != nil {
				return err
			}
		}
		// Check the resulting graph before commit, including unrelated changes
		// made after this import. A restore must not introduce a cycle.
		c, err := loadRedirectCatalog(ctx, r, ws)
		if err != nil {
			return err
		}
		rules, err := r.Rules(ctx, ws, model.DocsRedirectFilter{}, false)
		if err != nil {
			return err
		}
		edges := c.graph(rules, "")
		for _, change := range detail.Changes {
			if problem := redirectProblem(change.After.SourcePath, edges); problem != "" {
				return RedirectValidationError(problem)
			}
		}
		return r.MarkRestored(ctx, ws, id)
	})
	if err == nil {
		s.InvalidateHelpcenterCacheForWorkspace(ctx, ws)
	}
	return err
}
