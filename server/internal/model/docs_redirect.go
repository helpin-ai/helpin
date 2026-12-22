package model

import "time"

// DocsRedirect type values. Manual, imported, and legacy slug_change types
// are retained for backwards compatibility with existing rows. New
// automatic redirects emitted by the tree-aware collection rollout use
// the auto_* variants so callers can distinguish them in filters and
// admin UIs.
const (
	RedirectTypeImported             = "imported"
	RedirectTypeSlugChange           = "slug_change" // legacy article slug change — kept for historical rows
	RedirectTypeManual               = "manual"
	RedirectTypeAutoArticleMove      = "auto_article_move"
	RedirectTypeAutoCollectionRename = "auto_collection_rename"
)

// Creation channels for explicit redirects. Keep Type manual so these follow
// the same lookup and conflict rules as redirects created in settings.
const (
	RedirectSourceManual = "manual"
	RedirectSourceMCP    = "mcp"
	RedirectSourceCLI    = "cli"
	RedirectSourceAPI    = "api"
)

// DocsRedirect stores URL redirect rules for the public help center.
type DocsRedirect struct {
	Destination          *DocsRedirectTarget `json:"destination,omitempty" gorm:"-"`
	Status               string              `json:"status,omitempty" gorm:"-"`
	ID                   string              `json:"id" gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	WorkspaceID          string              `json:"workspace_id" gorm:"type:uuid;not null;uniqueIndex:idx_docs_redirects_ws_source,priority:1;index:idx_docs_redirects_ws"`
	SourcePath           string              `json:"source_path" gorm:"not null;uniqueIndex:idx_docs_redirects_ws_source,priority:2"`
	TargetCollectionSlug string              `json:"target_collection_slug" gorm:"not null"`
	TargetArticleSlug    *string             `json:"target_article_slug"`
	TargetPath           *string             `json:"target_path,omitempty"`
	Type                 string              `json:"type" gorm:"not null;default:'manual'"`
	SourceSystem         *string             `json:"source_system"`
	SourceObjectType     *string             `json:"source_object_type"`
	SourceObjectID       *string             `json:"source_object_id"`
	CreatedAt            time.Time           `json:"created_at" gorm:"autoCreateTime"`
}

func (DocsRedirect) TableName() string { return "docs_redirects" }

// CreateDocsRedirectRequest is the payload for creating a manual redirect.
type CreateDocsRedirectRequest struct {
	TargetPath               string `json:"target_path"`
	TargetArticlePublicID    string `json:"target_article_public_id"`
	TargetCollectionPublicID string `json:"target_collection_public_id"`
	// Set by the caller inside the server, never by submitted JSON.
	SourceSystem         string  `json:"-"`
	SourcePath           string  `json:"source_path"`
	TargetCollectionSlug string  `json:"target_collection_slug"`
	TargetArticleSlug    *string `json:"target_article_slug"`
}

// UpdateDocsRedirectRequest is the payload for updating a redirect.
type UpdateDocsRedirectRequest struct {
	TargetPath               string  `json:"target_path"`
	TargetArticlePublicID    string  `json:"target_article_public_id"`
	TargetCollectionPublicID string  `json:"target_collection_public_id"`
	SourcePath               *string `json:"source_path"`
	TargetCollectionSlug     *string `json:"target_collection_slug"`
	TargetArticleSlug        *string `json:"target_article_slug"`
}

// DocsRedirectFilter controls list query filtering and pagination.
type DocsRedirectFilter struct {
	Status  string `json:"status"`
	Search  string `json:"search"`
	Type    string `json:"type"`
	Source  string `json:"source"`
	Page    int    `json:"page"`
	PerPage int    `json:"per_page"`
}

// DocsRedirectListResponse is the paginated response for listing redirects.
type DocsRedirectListResponse struct {
	BaseURL   string         `json:"base_url,omitempty"`
	Published int            `json:"published"`
	Missing   int            `json:"missing"`
	Items     []DocsRedirect `json:"items"`
	Total     int64          `json:"total"`
}

type DocsRedirectTarget struct {
	CollectionPublicID string `json:"collection_public_id,omitempty"`
	Kind               string `json:"kind"`
	PublicID           string `json:"public_id"`
	Title              string `json:"title"`
	SpaceID            string `json:"space_id"`
	SpaceName          string `json:"space_name"`
	CollectionSlug     string `json:"collection_slug"`
	ArticleSlug        string `json:"article_slug,omitempty"`
	Locale             string `json:"locale"`
	Path               string `json:"path"`
}

type DocsRedirectImport struct {
	ID          string     `json:"id" gorm:"type:uuid;primaryKey"`
	WorkspaceID string     `json:"workspace_id" gorm:"type:uuid;not null;index:idx_docs_redirect_imports_ws_created,priority:1"`
	Filename    string     `json:"filename" gorm:"not null"`
	Created     int        `json:"created" gorm:"type:integer;not null"`
	Updated     int        `json:"updated" gorm:"type:integer;not null"`
	Snapshot    string     `json:"-" gorm:"type:text;not null"`
	CreatedAt   time.Time  `json:"created_at" gorm:"type:timestamptz;not null;default:now();autoCreateTime;index:idx_docs_redirect_imports_ws_created,priority:2,sort:desc"`
	RestoredAt  *time.Time `json:"restored_at"`
}

type DocsRedirectImportRequest struct {
	CSV          string `json:"csv"`
	Filename     string `json:"filename"`
	Token        string `json:"token"`
	SelectedRows []int  `json:"selected_rows"`
}

type DocsRedirectReviewRow struct {
	RedirectsTo string               `json:"redirects_to,omitempty"`
	Row         int                  `json:"row"`
	SourcePath  string               `json:"source_path"`
	TargetPath  string               `json:"target_path"`
	Action      string               `json:"action"`
	Problem     string               `json:"problem,omitempty"`
	Destination *DocsRedirectTarget  `json:"destination,omitempty"`
	Candidates  []DocsRedirectTarget `json:"candidates,omitempty"`
	CurrentPage *DocsRedirectTarget  `json:"current_page,omitempty"`
	Before      *DocsRedirect        `json:"before,omitempty"`
}

type DocsRedirectPreview struct {
	Token string                  `json:"token"`
	Rows  []DocsRedirectReviewRow `json:"rows"`
}

type DocsRedirectChange struct {
	Before   *DocsRedirect `json:"before"`
	After    DocsRedirect  `json:"after"`
	Conflict bool          `json:"conflict,omitempty"`
}

type DocsRedirectBackup struct {
	DocsRedirectImport
	Changes []DocsRedirectChange `json:"changes"`
}
