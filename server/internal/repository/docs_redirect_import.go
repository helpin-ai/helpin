package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/helpin-ai/helpin/server/internal/model"
)

var ErrRedirectImportNotFound = errors.New("redirect backup not found")

// Read publication metadata in batches. Never expose drafts or private spaces
// in the chooser, even if a different space uses the same slug.
func (r *DocsRedirectRepository) Targets(ctx context.Context, ws string, locales []string, multilingual bool) ([]model.DocsRedirectTarget, error) {
	base := func() *gorm.DB {
		return r.db.WithContext(ctx).Table("docs_spaces s").
			Where("s.workspace_id = ? AND s.deleted_at IS NULL AND s.type = ? AND s.helpcenter_audience = ?",
				ws, model.SpaceTypeExternalCapable, model.HelpcenterAudiencePublic)
	}
	var articles, collections []model.DocsRedirectTarget
	articlesQuery := base().
		Joins("JOIN docs_documents d ON d.space_id = s.id AND d.workspace_id = s.workspace_id").
		Joins("JOIN docs_helpcenter_articles a ON a.document_id = d.id").
		Joins("JOIN docs_helpcenter_article_publications p ON p.document_id = d.id AND p.workspace_id = d.workspace_id AND p.space_id = s.id").
		Joins("LEFT JOIN docs_collections c ON c.id = d.collection_id AND c.space_id = s.id AND c.deleted_at IS NULL").
		Where("d.deleted_at IS NULL AND d.status = ? AND a.public_published_at IS NOT NULL AND p.locale IN ? AND p.slug <> ''", model.DocStatusPublished, locales).
		Select("'article' AS kind, s.id AS space_id, s.name AS space_name, a.public_id, p.title, p.slug AS article_slug, COALESCE(c.slug, '') AS collection_slug, c.public_id AS collection_public_id, p.locale").
		Order("s.name, p.title, a.public_id, p.locale")
	if multilingual {
		// Localized public routes require a live translation outside the default locale.
		articlesQuery = articlesQuery.Joins("JOIN docs_helpcenter_configs cfg ON cfg.workspace_id = s.workspace_id").
			Joins("JOIN docs_helpcenter_article_translations t ON t.document_id = p.document_id AND t.locale = p.locale AND t.workspace_id = s.workspace_id").
			Where("(p.locale = cfg.default_locale OR (t.status = 'published' AND t.published_at IS NOT NULL))")
	}
	if err := articlesQuery.Scan(&articles).Error; err != nil {
		return nil, err
	}
	q := base().Joins("JOIN docs_collections c ON c.space_id = s.id AND c.workspace_id = s.workspace_id AND c.deleted_at IS NULL")
	if multilingual {
		q = q.Joins("JOIN docs_helpcenter_collection_translations t ON t.collection_id = c.id AND t.space_id = s.id AND t.workspace_id = s.workspace_id").
			Where("t.status = 'published' AND t.published_at IS NOT NULL AND t.locale IN ? AND t.slug <> ''", locales).
			Select("'collection' AS kind, s.id AS space_id, s.name AS space_name, c.public_id, t.name AS title, t.slug AS collection_slug, t.locale")
	} else {
		q = q.Select("'collection' AS kind, s.id AS space_id, s.name AS space_name, c.public_id, c.name AS title, c.slug AS collection_slug, ? AS locale", locales[0])
	}
	if err := q.Order("s.name, c.name, c.public_id, locale").Scan(&collections).Error; err != nil {
		return nil, err
	}
	return append(collections, articles...), nil
}

// Unlike the legacy list, a preview must never repair rows while reading.
func (r *DocsRedirectRepository) Rules(ctx context.Context, ws string, f model.DocsRedirectFilter, lock bool) ([]model.DocsRedirect, error) {
	q := r.filtered(ctx, ws, f).Order("created_at DESC, id DESC")
	if lock {
		q = q.Clauses(clause.Locking{Strength: "UPDATE"})
	}
	var rules []model.DocsRedirect
	err := q.Find(&rules).Error
	return rules, err
}

func (r *DocsRedirectRepository) Config(ctx context.Context, ws string) (*model.DocsHelpcenterConfig, error) {
	return NewDocsHelpcenterRepository(r.db).GetConfig(ctx, ws)
}

// Serialize redirect editors even when the workspace has no redirects yet.
// The unique index also protects against concurrent provider imports.
func (r *DocsRedirectRepository) Edit(ctx context.Context, ws string, fn func(*DocsRedirectRepository) error) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", "docs-redirects:"+ws).Error; err != nil {
				return err
			}
		}
		return fn(NewDocsRedirectRepository(tx))
	})
}

func (r *DocsRedirectRepository) Replace(ctx context.Context, rule model.DocsRedirect) error {
	result := r.db.WithContext(ctx).Model(&model.DocsRedirect{}).
		Where("workspace_id = ? AND id = ?", rule.WorkspaceID, rule.ID).
		Select("source_path", "target_path", "target_article_slug", "target_collection_slug", "type", "source_system", "source_object_type", "source_object_id").Updates(&rule)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *DocsRedirectRepository) SaveImport(ctx context.Context, batch *model.DocsRedirectImport) error {
	return r.db.WithContext(ctx).Create(batch).Error
}

func (r *DocsRedirectRepository) Imports(ctx context.Context, ws string) ([]model.DocsRedirectImport, error) {
	var items []model.DocsRedirectImport
	err := r.db.WithContext(ctx).Omit("snapshot").Where("workspace_id = ?", ws).Order("created_at DESC, id DESC").Find(&items).Error
	return items, err
}

func (r *DocsRedirectRepository) Import(ctx context.Context, ws, id string) (*model.DocsRedirectImport, error) {
	if _, err := uuid.Parse(id); err != nil {
		return nil, ErrRedirectImportNotFound
	}
	var item model.DocsRedirectImport
	err := r.db.WithContext(ctx).Where("workspace_id = ? AND id = ?", ws, id).First(&item).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrRedirectImportNotFound
	}
	return &item, err
}

func (r *DocsRedirectRepository) MarkRestored(ctx context.Context, ws, id string) error {
	result := r.db.WithContext(ctx).Model(&model.DocsRedirectImport{}).
		Where("workspace_id = ? AND id = ? AND restored_at IS NULL", ws, id).Update("restored_at", time.Now().UTC())
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected != 1 {
		return errors.New("backup already restored")
	}
	return nil
}
