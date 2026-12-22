package service

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/model"
)

type mcpRedirectAdmin interface {
	UpdateRedirect(context.Context, string, string, model.UpdateDocsRedirectRequest) (*model.DocsRedirect, error)
	RedirectTargets(context.Context, string) ([]model.DocsRedirectTarget, error)
	PreviewRedirects(context.Context, string, model.DocsRedirectImportRequest) (*model.DocsRedirectPreview, error)
	ApplyRedirects(context.Context, string, model.DocsRedirectImportRequest) (*model.DocsRedirectImport, error)
	RedirectImports(context.Context, string) ([]model.DocsRedirectImport, error)
	RedirectBackup(context.Context, string, string) (*model.DocsRedirectBackup, error)
	RestoreRedirects(context.Context, string, string) error
}

func (s *MCPService) executeMCPRedirectAdmin(ctx context.Context, ws, name string, args json.RawMessage) (*MCPToolResult, error) {
	admin, ok := s.helpcenter.(mcpRedirectAdmin)
	if !ok {
		return nil, ErrMCPForbidden
	}
	var input struct {
		model.UpdateDocsRedirectRequest
		model.DocsRedirectImportRequest
		model.DocsRedirectFilter
		RedirectID string `json:"redirect_id"`
		ImportID   string `json:"import_id"`
	}
	if err := decodeMCPArguments(args, &input); err != nil {
		return nil, err
	}
	var err error
	var result MCPToolResult
	page, limit := max(1, input.Page), normalizeMCPLimit(input.PerPage)
	switch name {
	case "update_help_center_redirect":
		result.Data, err = admin.UpdateRedirect(ctx, ws, input.RedirectID, input.UpdateDocsRedirectRequest)
		result.Summary = "Redirect updated."
	case "list_help_center_redirect_targets":
		pages, err := admin.RedirectTargets(ctx, ws)
		if err != nil {
			return nil, err
		}
		search := strings.ToLower(strings.TrimSpace(input.Search))
		items := []model.DocsRedirectTarget{}
		total := 0
		for _, p := range pages {
			if strings.Contains(strings.ToLower(p.Title+" "+p.SpaceName+" "+p.Path), search) {
				if total/limit == page-1 {
					items = append(items, p)
				}
				total++
			}
		}
		result.Data = map[string]any{"items": items, "total": total, "page": page, "per_page": limit}
		result.Summary = "Returned published redirect destinations."
	case "preview_help_center_redirect_import":
		preview, err := admin.PreviewRedirects(ctx, ws, input.DocsRedirectImportRequest)
		if err != nil {
			return nil, err
		}
		data := redirectPage("rows", preview.Rows, page, limit)
		data["token"] = preview.Token
		result.Data = data
		result.Summary = "Redirect CSV reviewed. No redirects changed."
	case "apply_help_center_redirect_import":
		result.Data, err = admin.ApplyRedirects(ctx, ws, input.DocsRedirectImportRequest)
		result.Summary = "Redirects applied and backup saved."
	case "list_help_center_redirect_imports":
		items, err := admin.RedirectImports(ctx, ws)
		if err != nil {
			return nil, err
		}
		result.Data = redirectPage("items", items, page, limit)
		result.Summary = "Returned redirect import history."
	case "get_help_center_redirect_backup":
		backup, err := admin.RedirectBackup(ctx, ws, input.ImportID)
		if err != nil {
			return nil, err
		}
		data := redirectPage("changes", backup.Changes, page, limit)
		data["import"] = backup.DocsRedirectImport
		result.Data = data
		result.Summary = "Returned redirect backup and restore conflicts."
	case "restore_help_center_redirect_import":
		err = admin.RestoreRedirects(ctx, ws, input.ImportID)
		result.Summary = "Redirect backup restored."
		result.Data = map[string]any{"import_id": input.ImportID, "restored": true}
	default:
		return nil, ErrMCPForbidden
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// Large CSV reviews and backups must fit the MCP result limit. Page only
// the response, keeping the token bound to the entire file.
func redirectPage[T any](key string, items []T, page, limit int) map[string]any {
	start := len(items)
	if page-1 <= len(items)/limit {
		start = (page - 1) * limit
	}
	return map[string]any{key: items[start:min(start+limit, len(items))], "total": len(items), "page": page, "per_page": limit}
}
