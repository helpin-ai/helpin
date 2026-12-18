package router

import (
	"github.com/go-chi/chi/v5"
	"net/http"
)

// EditionRoutes registers optional edition endpoints at the host's existing
// authorization boundaries. A community router leaves it nil.
type EditionRoutes interface {
	RegisterPublic(chi.Router)
	RegisterAuthenticated(chi.Router)
	RegisterWorkspace(chi.Router)
	RequireActiveWorkspace(http.Handler) http.Handler
	// RegisterAdmin may take over /api/admin with its own session gate. It
	// receives the shared email-ops routes to mount behind that gate and
	// returns false to leave the legacy platform-admin gate in place.
	RegisterAdmin(r chi.Router, shared AdminSharedRoutes) bool
}

// AdminSharedRoutes are the admin endpoints that live in shared code.
type AdminSharedRoutes struct {
	// EmailOpsRead mounts the read-only email queue, inbound email, webhook
	// and diagnostics routes.
	EmailOpsRead func(chi.Router)
	Playground   func(chi.Router)
	// Email operations with write access require a platform operator.
	RecoverInbound      http.HandlerFunc
	ReactivateBounce    http.HandlerFunc
	RestoreEmailSending http.HandlerFunc
}
