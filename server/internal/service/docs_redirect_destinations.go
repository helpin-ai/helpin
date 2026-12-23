package service

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/repository"
)

// RedirectValidationError is safe to show to the person editing the rules.
type RedirectValidationError string

func (e RedirectValidationError) Error() string { return string(e) }

// Only index published destinations. Public IDs are authoritative, including
// when a page moves and another space takes over its old slug.
type redirectCatalog struct {
	cfg     *model.DocsHelpcenterConfig
	base    string
	pages   []model.DocsRedirectTarget
	aliases map[string][]model.DocsRedirectTarget
}

func loadRedirectCatalog(ctx context.Context, r *repository.DocsRedirectRepository, ws string) (*redirectCatalog, error) {
	if ws == "" {
		return nil, RedirectValidationError("workspace_id is required")
	}
	cfg, err := r.Config(ctx, ws)
	if err != nil {
		return nil, err
	}
	if cfg == nil {
		cfg = &model.DocsHelpcenterConfig{DefaultLocale: "en"}
	}
	multi := docsHelpcenterMultilingualEnabled(cfg)
	locales := []string{defaultHelpcenterLocale(cfg)}
	if multi {
		locales = cfg.EnabledLocales
	}
	pages, err := r.Targets(ctx, ws, locales, multi)
	if err != nil {
		return nil, err
	}
	c := &redirectCatalog{
		cfg:     cfg,
		base:    strings.TrimRight(supportHelpcenterPublicBaseURL(cfg), "/"),
		pages:   make([]model.DocsRedirectTarget, 0, len(pages)),
		aliases: make(map[string][]model.DocsRedirectTarget),
	}
	for _, p := range pages {
		p.PublicID = normalizeDocsHelpcenterPublicID(p.PublicID)
		if len(p.PublicID) != docsHelpcenterPublicIDLength {
			continue
		}
		// ID keys have a separate namespace so an eight-hex slug can
		// never mask another page's public ID.
		keys := []string{"#c/" + p.PublicID, "/c/" + p.CollectionSlug, "/" + p.CollectionSlug}
		p.Path = buildDocsHelpcenterCollectionCanonicalPath(cfg, p.Locale, p.CollectionSlug, p.PublicID)
		if p.Kind == "article" {
			p.Path = buildDocsHelpcenterArticleCanonicalPath(cfg, p.Locale, p.ArticleSlug, p.PublicID)
			keys = []string{"#articles/" + p.PublicID, "/articles/" + p.ArticleSlug}
			if p.CollectionSlug != "" {
				keys = append(keys, "/"+p.CollectionSlug+"/"+p.ArticleSlug)
			}
		}
		if _, err := c.path(p.Path); err != nil {
			continue
		}
		c.pages = append(c.pages, p)
		seen := map[string]bool{}
		for _, k := range keys {
			if seen[k] || k == "/" {
				continue
			}
			seen[k] = true
			index := strings.ToLower(p.Locale) + k
			c.aliases[index] = append(c.aliases[index], p)
		}
	}
	return c, nil
}

func (c *redirectCatalog) path(value string) (string, error) {
	path := strings.TrimSpace(value)
	if c.base != "" && strings.HasPrefix(path, c.base+"/") {
		path = strings.TrimPrefix(path, c.base)
	}
	decoded, err := url.PathUnescape(path)
	if err != nil || len(path) > 500 || !strings.HasPrefix(path, "/") || strings.ContainsAny(decoded, "\\?#") || strings.Contains(decoded, "//") ||
		strings.Contains(strings.ToLower(path), "%2f") || strings.IndexFunc(decoded, unicode.IsControl) >= 0 || strings.IndexFunc(path, unicode.IsSpace) >= 0 {
		return "", RedirectValidationError("use a local path beginning with / or a URL on this help center, without a query or fragment")
	}
	for _, part := range strings.Split(decoded, "/") {
		if part == "." || part == ".." {
			return "", RedirectValidationError("path cannot contain dot segments")
		}
	}
	path = strings.TrimSuffix(path, "/")
	if path == "" {
		return "", RedirectValidationError("choose a page other than the help center home page")
	}
	return path, nil
}

func (c *redirectCatalog) matches(path string) []model.DocsRedirectTarget {
	locale, _, parts := parseDocsHelpcenterPublicPath(c.cfg, path)
	if len(parts) == 2 && (parts[0] == "articles" || parts[0] == "c") {
		if _, id, ok := parseDocsHelpcenterArticleKey(parts[1]); ok {
			return c.aliases[strings.ToLower(locale)+"#"+parts[0]+"/"+id]
		}
	}
	return c.aliases[strings.ToLower(locale)+"/"+strings.Join(parts, "/")]
}

func (s *DocsHelpcenterService) RedirectTargets(ctx context.Context, ws string) ([]model.DocsRedirectTarget, error) {
	c, err := loadRedirectCatalog(ctx, s.redirectRepo, ws)
	if err != nil {
		return nil, err
	}
	return c.pages, nil
}

func redirectPath(r model.DocsRedirect) string {
	if r.TargetPath != nil && *r.TargetPath != "" {
		return *r.TargetPath
	}
	return buildDocsRedirectPath(r.TargetCollectionSlug, r.TargetArticleSlug)
}

func (s *DocsHelpcenterService) ListRedirects(ctx context.Context, ws string, f model.DocsRedirectFilter) ([]model.DocsRedirect, int64, error) {
	result, err := s.RedirectList(ctx, ws, f)
	if err != nil {
		return nil, 0, err
	}
	return result.Items, result.Total, nil
}

func (s *DocsHelpcenterService) RedirectList(ctx context.Context, ws string, f model.DocsRedirectFilter) (*model.DocsRedirectListResponse, error) {
	if f.Status != "" && f.Status != "published" && f.Status != "missing" {
		return nil, RedirectValidationError("invalid redirect status")
	}
	catalog, err := loadRedirectCatalog(ctx, s.redirectRepo, ws)
	if err != nil {
		return nil, err
	}
	rules, err := s.redirectRepo.Rules(ctx, ws, f, false)
	if err != nil {
		return nil, err
	}
	if f.Page < 1 {
		f.Page = 1
	}
	if f.PerPage < 1 {
		f.PerPage = 50
	}
	if f.PerPage > 100 {
		f.PerPage = 100
	}
	result := &model.DocsRedirectListResponse{BaseURL: catalog.base, Items: []model.DocsRedirect{}}
	for _, r := range rules {
		path := redirectPath(r)
		matches := catalog.matches(path)
		if len(matches) == 1 {
			r.Destination = &matches[0]
			path = matches[0].Path
			r.Status = "published"
			result.Published++
		} else {
			r.Status = "missing"
			result.Missing++
		}
		if f.Status != "" && f.Status != r.Status {
			continue
		}
		r.TargetPath = &path
		if int(result.Total)/f.PerPage == f.Page-1 {
			result.Items = append(result.Items, r)
		}
		result.Total++
	}
	return result, nil
}

func requestedRedirectPath(req model.CreateDocsRedirectRequest) (string, error) {
	options := 0
	path := req.TargetPath
	if path != "" {
		options++
	}
	for prefix, id := range map[string]string{"/articles/": req.TargetArticlePublicID, "/c/": req.TargetCollectionPublicID} {
		if id == "" {
			continue
		}
		if len(normalizeDocsHelpcenterPublicID(id)) != docsHelpcenterPublicIDLength {
			return "", RedirectValidationError("expected an eight-character hexadecimal public ID")
		}
		options++
		path = prefix + id
	}
	if req.TargetCollectionSlug != "" || req.TargetArticleSlug != nil {
		if req.TargetCollectionSlug == "" || strings.ContainsAny(req.TargetCollectionSlug+stringValue(req.TargetArticleSlug), "/\\?#") {
			return "", RedirectValidationError("invalid target slugs")
		}
		options++
		path = buildDocsRedirectPath(req.TargetCollectionSlug, req.TargetArticleSlug)
	}
	if options != 1 {
		return "", RedirectValidationError("provide exactly one destination using target_path, target_article_public_id, target_collection_public_id or legacy slugs")
	}
	return path, nil
}

func (c *redirectCatalog) review(source, target string) model.DocsRedirectReviewRow {
	row := model.DocsRedirectReviewRow{SourcePath: source, TargetPath: target}
	normalized, err := c.path(source)
	if err != nil {
		row.Problem = "Old path: " + err.Error()
		return row
	}
	row.SourcePath = normalized
	if matches := c.matches(normalized); len(matches) == 1 && matches[0].Path == normalized {
		row.CurrentPage = &matches[0]
	}
	path, err := c.path(target)
	if err != nil {
		row.Problem = "Destination: " + err.Error()
		return row
	}
	matches := c.matches(path)
	switch len(matches) {
	case 0:
		row.Problem = "No published destination found"
	case 1:
		row.Destination = &matches[0]
		if matches[0].Path == normalized {
			row.Problem = "A redirect cannot point to itself"
		}
	default:
		row.Problem = "Multiple pages match. Choose a destination by public ID"
		row.Candidates = matches
	}
	return row
}

func applyDestination(rule *model.DocsRedirect, row model.DocsRedirectReviewRow) {
	dest := row.Destination
	rule.SourcePath = row.SourcePath
	rule.TargetPath = &dest.Path
	rule.TargetCollectionSlug = dest.CollectionSlug
	rule.TargetArticleSlug = nil
	if dest.Kind == "article" {
		rule.TargetArticleSlug = &dest.ArticleSlug
	}
	// Editing an automatic alias makes it explicit. Provider imports retain
	// their creation metadata and cannot be overwritten by automatic moves.
	if rule.Type != model.RedirectTypeImported && rule.Type != model.RedirectTypeManual {
		source := rule.Type
		rule.Type = model.RedirectTypeManual
		rule.SourceSystem = &source
	}
}

func (c *redirectCatalog) graph(rules []model.DocsRedirect, exceptID string) map[string]string {
	edges := map[string]string{}
	for _, r := range rules {
		if r.ID == exceptID || (publicIDPagePath.MatchString(r.SourcePath) && r.Type != model.RedirectTypeManual && r.Type != model.RedirectTypeImported) {
			continue
		}
		path := redirectPath(r)
		if pages := c.matches(path); len(pages) == 1 {
			path = pages[0].Path
		}
		edges[r.SourcePath] = path
	}
	return edges
}

func redirectProblem(source string, edges map[string]string) string {
	seen := map[string]bool{}
	for path := source; path != ""; path = edges[path] {
		if seen[path] {
			return "This redirect would create a loop"
		}
		if len(seen) > 8 {
			return "This redirect chain is too long"
		}
		seen[path] = true
	}
	return ""
}

func (s *DocsHelpcenterService) CreateRedirect(ctx context.Context, ws string, req model.CreateDocsRedirectRequest) (*model.DocsRedirect, error) {
	if req.SourceSystem == "" {
		req.SourceSystem = model.RedirectSourceManual
	}
	return s.editRedirect(ctx, ws, "", req, nil)
}

func (s *DocsHelpcenterService) UpdateRedirect(ctx context.Context, ws, id string, req model.UpdateDocsRedirectRequest) (*model.DocsRedirect, error) {
	if id == "" {
		return nil, ErrDocsRedirectNotFound
	}
	return s.editRedirect(ctx, ws, id, model.CreateDocsRedirectRequest{TargetPath: req.TargetPath, TargetArticlePublicID: req.TargetArticlePublicID, TargetCollectionPublicID: req.TargetCollectionPublicID}, &req)
}

func (s *DocsHelpcenterService) editRedirect(ctx context.Context, ws, id string, req model.CreateDocsRedirectRequest, patch *model.UpdateDocsRedirectRequest) (*model.DocsRedirect, error) {
	var rule model.DocsRedirect
	err := s.redirectRepo.Edit(ctx, ws, func(r *repository.DocsRedirectRepository) error {
		rules, err := r.Rules(ctx, ws, model.DocsRedirectFilter{}, true)
		if err != nil {
			return err
		}
		if patch == nil {
			rule = model.DocsRedirect{WorkspaceID: ws, SourceSystem: &req.SourceSystem, Type: model.RedirectTypeManual}
		} else {
			for _, old := range rules {
				if old.ID == id {
					rule = old
					break
				}
			}
			if rule.ID == "" {
				return ErrDocsRedirectNotFound
			}
			req.SourcePath = rule.SourcePath
			if patch.SourcePath != nil {
				req.SourcePath = *patch.SourcePath
			}
			if patch.TargetCollectionSlug != nil || patch.TargetArticleSlug != nil {
				req.TargetCollectionSlug, req.TargetArticleSlug = rule.TargetCollectionSlug, rule.TargetArticleSlug
				if patch.TargetCollectionSlug != nil {
					req.TargetCollectionSlug = *patch.TargetCollectionSlug
				}
				if patch.TargetArticleSlug != nil {
					req.TargetArticleSlug = patch.TargetArticleSlug
				}
			} else if req.TargetPath == "" && req.TargetArticlePublicID == "" && req.TargetCollectionPublicID == "" {
				if patch.SourcePath == nil {
					return RedirectValidationError("no fields to update")
				}
				req.TargetPath = redirectPath(rule)
			}
		}
		path, err := requestedRedirectPath(req)
		if err != nil {
			return err
		}
		c, err := loadRedirectCatalog(ctx, r, ws)
		if err != nil {
			return err
		}
		row := c.review(req.SourcePath, path)
		if row.Problem != "" {
			return RedirectValidationError(row.Problem)
		}
		for _, old := range rules {
			if old.SourcePath == row.SourcePath && old.ID != id {
				return RedirectValidationError(fmt.Sprintf("a redirect already exists for %s", row.SourcePath))
			}
		}
		applyDestination(&rule, row)
		edges := c.graph(rules, id)
		edges[rule.SourcePath] = *rule.TargetPath
		if problem := redirectProblem(rule.SourcePath, edges); problem != "" {
			return RedirectValidationError(problem)
		}
		rule.Destination = row.Destination
		rule.Status = "published"
		if id == "" {
			return r.Create(ctx, &rule)
		}
		return r.Replace(ctx, rule)
	})
	if err != nil {
		return nil, err
	}
	s.InvalidateHelpcenterCacheForWorkspace(ctx, ws)
	return &rule, nil
}
