//go:build ee

package bootstrap

import (
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/helpin-ai/helpin/server/ee/demo"
	eehandler "github.com/helpin-ai/helpin/server/ee/handler"
	eerepository "github.com/helpin-ai/helpin/server/ee/repository"
	eeservice "github.com/helpin-ai/helpin/server/ee/service"
	"github.com/helpin-ai/helpin/server/internal/edition"
	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/service"
)

// adminConsole turns on the admin console once the product's auth services
// exist. ADMIN_BASE_URL selects the admin host; without it, or without the
// TOTP key, the console stays off and /api/admin keeps the legacy gate.
type adminConsole struct {
	baseURL     string
	appBaseURL  string
	billing     *eeservice.BillingService
	billingRepo *eerepository.BillingRepository
	demos       *demoProvisioning
	routes      *eehandler.Routes
	identity    *service.CustomerIOIdentityService
}

func (a *adminConsole) extend(ext edition.Extension) error {
	if strings.TrimSpace(a.baseURL) == "" {
		slog.Info("admin console disabled: ADMIN_BASE_URL is not set")
		return nil
	}
	// ADMIN_BASE_URL asks for the console. If it can't start, refuse to boot
	// rather than quietly fall back to the legacy /api/admin gate.
	if a.routes == nil || ext.DB == nil || ext.Users == nil || ext.Auth == nil || ext.JWT == nil {
		return errors.New("admin console: a product service it needs is missing")
	}
	if len(ext.TOTPKey) != 32 {
		return errors.New("admin console: ADMIN_BASE_URL needs TOTP_ENCRYPTION_KEY")
	}
	if err := checkAdminOrigin(a.baseURL, a.appBaseURL); err != nil {
		return err
	}
	repo := eerepository.NewAdminRepository(ext.DB)
	sessions := eeservice.NewAdminSessionService(ext.Users, ext.JWT, ext.TOTPKey, time.Now)
	sessions.SetStore(repo)
	gate, err := eehandler.NewAdminGate(sessions, a.baseURL)
	if err != nil {
		return fmt.Errorf("admin console: %w", err)
	}
	var mailer email.AppSender
	if email.Configured(ext.AppEmail) {
		mailer = ext.AppEmail
	}
	users := eeservice.NewAdminUserService(repo, ext.Auth, a.billing, adminMailerOrNil(mailer), time.Now)
	if a.identity != nil {
		users.SetIdentitySync(a.identity)
	}
	directory := eeservice.NewAdminDirectoryService(repo)
	impersonation := eeservice.NewAdminImpersonationService(repo, ext.Users, ext.JWT, a.appBaseURL, time.Now)
	middleware.SetImpersonationSessionCheck(impersonation.Active)
	var billing *eeservice.AdminBillingService
	if a.billing != nil && a.billingRepo != nil {
		billing = eeservice.NewAdminBillingService(a.billing, a.billingRepo)
	}
	var demos *demo.Service
	if a.demos != nil {
		demos = a.demos.service
	}
	a.routes.SetAdmin(&eehandler.AdminRoutes{
		Gate:             gate,
		Sessions:         eehandler.NewAdminSessionHandler(sessions, gate),
		Console:          eehandler.NewAdminConsoleHandler(users, directory),
		Ops:              eehandler.NewAdminOpsHandler(directory, billing, demos, impersonation),
		ImpersonationApp: eehandler.NewImpersonationAppHandler(impersonation, ext.JWT),
	})
	slog.Info("admin console enabled", "admin_base_url", a.baseURL)
	return nil
}

// adminMailerOrNil keeps a nil sender a true nil interface.
func adminMailerOrNil(sender email.AppSender) interface {
	SendEmail(to, subject, htmlBody, textBody string) error
} {
	if sender == nil {
		return nil
	}
	return sender
}

// checkAdminOrigin keeps the console on its own hostname over HTTPS. Browsers
// send a host's cookies to every port on it, so another port is no isolation.
// Only loopback hosts, for local development, may use HTTP or share a hostname.
func checkAdminOrigin(adminURL, appURL string) error {
	admin, err := url.Parse(strings.TrimSpace(adminURL))
	if err != nil || admin.Hostname() == "" {
		return errors.New("admin console: ADMIN_BASE_URL must be an absolute URL")
	}
	if isLoopbackHost(admin.Hostname()) {
		return nil
	}
	if admin.Scheme != "https" {
		return errors.New("admin console: ADMIN_BASE_URL must use https")
	}
	app, err := url.Parse(strings.TrimSpace(appURL))
	if err == nil && strings.EqualFold(admin.Hostname(), app.Hostname()) {
		return errors.New("admin console: ADMIN_BASE_URL must use a different hostname from APP_BASE_URL")
	}
	return nil
}

func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
