package service

import (
	"bytes"
	"context"
	"crypto/sha256"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/helpin-ai/helpin/server/internal/cache"
)

// Keep in sync with the public routes in help-center/serverRedirects.mjs.
// Slugs are display text, but a manual override is for one exact URL, not
// every spelling or locale that happens to refer to the same public ID.
var publicIDPagePath = regexp.MustCompile(`^/(?:[A-Za-z]{2}(?:-[A-Za-z0-9]+)?/)?(?:articles|c)/(?:[^/?#\\\x00]+-)?[a-fA-F0-9]{8}$`)

// PublicIDRedirect checks explicit rules during the existing page bootstrap.
// Do not run dynamic slug resolution for ordinary public-ID pages: that would
// load the very article or collection the page is about to request.
func (s *DocsHelpcenterService) PublicIDRedirect(ctx context.Context, workspaceID, path string) (string, error) {
	path = strings.TrimRight(path, "/")
	if s.redirectRepo == nil || !publicIDPagePath.MatchString(path) {
		return "", nil
	}
	sources, err := s.publicIDRedirectSources(ctx, workspaceID)
	if err != nil {
		return "", err
	}

	// Follow overrides that point to another live page with its own rule.
	// A cycle or excessive chain must never turn into a browser redirect loop.
	seen := make(map[string]bool)
	target := path
	for sources.contains(target) {
		if seen[target] || len(seen) >= 8 {
			return "", nil
		}
		seen[target] = true
		target, err = s.ResolvePublicPath(ctx, workspaceID, target)
		if err != nil || target == "" {
			return "", err
		}
	}
	if target == path || !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "//") ||
		strings.ContainsAny(target, "\\\r\n\x00") {
		return "", nil
	}
	return target, nil
}

// Fixed-width, sorted path digests let the tiered byte cache answer membership
// checks in O(log n) without decoding the workspace's rules on every page.
// Only the existing exact-path resolver can supply a redirect destination.
type publicIDRedirectIndex []byte

func buildPublicIDRedirectIndex(paths []string) publicIDRedirectIndex {
	entries := make([][]byte, 0, len(paths))
	for _, path := range paths {
		if publicIDPagePath.MatchString(path) {
			sum := sha256.Sum256([]byte(path))
			entries = append(entries, sum[:])
		}
	}
	slices.SortFunc(entries, bytes.Compare)
	return bytes.Join(entries, nil)
}

func (index publicIDRedirectIndex) contains(path string) bool {
	if len(index) == 0 {
		return false
	}
	sum := sha256.Sum256([]byte(path))
	_, found := sort.Find(len(index)/sha256.Size, func(i int) int {
		return bytes.Compare(sum[:], index[i*sha256.Size:(i+1)*sha256.Size])
	})
	return found
}

// One workspace-tagged entry also caches an empty set. Do not accumulate
// negative cache entries for arbitrary visitor-supplied paths.
func (s *DocsHelpcenterService) publicIDRedirectSources(ctx context.Context, workspaceID string) (publicIDRedirectIndex, error) {
	key := hcCacheKey("hc", "public-id-redirect-sources", workspaceID)
	if s.hcCache != nil {
		if data, hit, err := cache.GetWithTags(ctx, s.hcCache, key, HelpcenterCacheTagWorkspace(workspaceID)); err != nil {
			slog.WarnContext(ctx, "hc cache: get redirect sources failed", "error", err)
		} else if hit {
			return data, nil
		}
	}
	paths, err := s.redirectRepo.PublicIDRedirectSources(ctx, workspaceID)
	if err != nil {
		return nil, err
	}
	data := buildPublicIDRedirectIndex(paths)
	if s.hcCache != nil {
		if err := s.hcCache.Set(ctx, key, []byte(data), hcCacheTTL, HelpcenterCacheTagWorkspace(workspaceID)); err != nil {
			slog.WarnContext(ctx, "hc cache: set redirect sources failed", "error", err)
		}
	}
	return data, nil
}
