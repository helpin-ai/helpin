package main

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	firebase "firebase.google.com/go/v4"
	clickhouse "github.com/ClickHouse/clickhouse-go/v2"
	"github.com/joho/godotenv"
	"github.com/redis/go-redis/v9"
	"go.temporal.io/api/serviceerror"
	workflowservice "go.temporal.io/api/workflowservice/v1"
	tclient "go.temporal.io/sdk/client"
	"golang.org/x/sync/errgroup"
	"google.golang.org/api/option"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"

	"github.com/helpin-ai/helpin/server/internal/aimodel"
	"github.com/helpin-ai/helpin/server/internal/aipolicy"
	"github.com/helpin-ai/helpin/server/internal/auth"
	"github.com/helpin-ai/helpin/server/internal/authorization"
	"github.com/helpin-ai/helpin/server/internal/cache"
	"github.com/helpin-ai/helpin/server/internal/channels"
	"github.com/helpin-ai/helpin/server/internal/channels/telegram"
	"github.com/helpin-ai/helpin/server/internal/config"
	"github.com/helpin-ai/helpin/server/internal/coordination"
	"github.com/helpin-ai/helpin/server/internal/crawler"
	"github.com/helpin-ai/helpin/server/internal/crmemail"
	"github.com/helpin-ai/helpin/server/internal/crmsignal"
	"github.com/helpin-ai/helpin/server/internal/dbschema"
	"github.com/helpin-ai/helpin/server/internal/decision"
	"github.com/helpin-ai/helpin/server/internal/deployment"
	"github.com/helpin-ai/helpin/server/internal/edition"
	"github.com/helpin-ai/helpin/server/internal/email"
	"github.com/helpin-ai/helpin/server/internal/geoip"
	"github.com/helpin-ai/helpin/server/internal/githubapp"
	"github.com/helpin-ai/helpin/server/internal/handler"
	"github.com/helpin-ai/helpin/server/internal/linkpreview"
	"github.com/helpin-ai/helpin/server/internal/llm"
	"github.com/helpin-ai/helpin/server/internal/meetingcapture"
	"github.com/helpin-ai/helpin/server/internal/middleware"
	"github.com/helpin-ai/helpin/server/internal/model"
	"github.com/helpin-ai/helpin/server/internal/oauth"
	"github.com/helpin-ai/helpin/server/internal/observability"
	"github.com/helpin-ai/helpin/server/internal/publicapi"
	"github.com/helpin-ai/helpin/server/internal/ratelimit"
	"github.com/helpin-ai/helpin/server/internal/repository"
	"github.com/helpin-ai/helpin/server/internal/router"
	"github.com/helpin-ai/helpin/server/internal/service"
	"github.com/helpin-ai/helpin/server/internal/storage"
	syncpkg "github.com/helpin-ai/helpin/server/internal/sync"
	flowtemplates "github.com/helpin-ai/helpin/server/internal/templates"
	"github.com/helpin-ai/helpin/server/internal/temporalapp"
	appwebauthn "github.com/helpin-ai/helpin/server/internal/webauthn"
	ws "github.com/helpin-ai/helpin/server/internal/websocket"
)

func main() {
	// Load .env file if present (ignored in production).
	_ = godotenv.Load()

	if err := observability.InitSentry("api"); err != nil {
		log.Fatalf("sentry.Init: %v", err)
	}
	defer observability.Flush(2 * time.Second)
	defer func() {
		if recovered := recover(); recovered != nil {
			observability.CaptureRecovered(recovered)
			observability.Flush(2 * time.Second)
			panic(recovered)
		}
	}()

	// Load configuration.
	cfg, err := config.Load()
	if err != nil {
		fatalWithSentry("failed to load config", err)
	}

	if err := config.ValidateAPIKeys(); err != nil {
		fatalWithSentry("invalid API key configuration", err)
	}

	// Initialize structured logger.
	metrics := observability.NewMetrics()
	logger := slog.New(metrics.BackgroundHandler(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: parseLogLevel(cfg.LogLevel)})))
	slog.SetDefault(logger)

	// Connect to PostgreSQL via GORM.
	// PreferSimpleProtocol avoids pgx prepared-statement cache errors when
	// AutoMigrate changes table schemas between restarts.
	db, err := gorm.Open(postgres.New(postgres.Config{
		DSN:                  cfg.DatabaseURL,
		PreferSimpleProtocol: true,
	}), &gorm.Config{
		Logger: gormlogger.New(
			slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
			gormlogger.Config{
				SlowThreshold:             200 * time.Millisecond,
				IgnoreRecordNotFoundError: true,
				ParameterizedQueries:      true,
				LogLevel:                  gormlogger.Warn,
			},
		),
	})
	if err != nil {
		fatalWithSentry("failed to connect to database", err)
	}

	sqlDB, err := db.DB()
	if err != nil {
		fatalWithSentry("failed to get underlying sql.DB", err)
	}
	defer sqlDB.Close()
	// Keep warm connections between requests and cap open connections per API pod
	// so query bursts cannot flood PostgreSQL with hundreds of concurrent backends
	// and trigger OOMKills. Override via DB_MAX_OPEN_CONNS if needed.
	maxOpenConns := 35
	if raw := strings.TrimSpace(os.Getenv("DB_MAX_OPEN_CONNS")); raw != "" {
		if parsed, parseErr := strconv.Atoi(raw); parseErr == nil && parsed > 0 {
			maxOpenConns = parsed
		}
	}
	sqlDB.SetMaxOpenConns(maxOpenConns)
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetConnMaxIdleTime(5 * time.Minute)

	if err := sqlDB.Ping(); err != nil {
		fatalWithSentry("failed to ping database", err)
	}
	slog.Info("connected to database")

	// Offline only. Exit before starting a listener, worker or external client.
	if len(os.Args) > 1 && os.Args[1] == "rewrap-credentials" {
		if len(os.Args) != 2 {
			log.Fatal("rewrap-credentials takes no arguments")
		}
		var previous [][]byte
		for _, name := range []string{"PREVIOUS_WIDGET_SECRET_ENCRYPTION_KEY", "PREVIOUS_TOTP_ENCRYPTION_KEY", "PREVIOUS_WEBHOOK_ENCRYPTION_KEY"} {
			key, err := decodeOptionalAES256HexKey(os.Getenv(name))
			if err != nil || len(key) != 32 {
				log.Fatalf("missing or invalid %s", name)
			}
			previous = append(previous, key)
		}
		store := repository.NewSupportInboxInstallationRepository(db)
		if err := store.RewrapCredentials(context.Background(), resolveTOTPEncryptionKey(cfg), resolveWebhookEncryptionKey(cfg), previous[0], previous[1], previous[2]); err != nil {
			log.Fatalf("credential re-encryption failed: %v", err)
		}
		slog.Info("credential re-encryption completed")
		return
	}

	var clickHouseDB *sql.DB
	if cfg.ClickHouseDSN != "" {
		clickHouseOptions, parseErr := eventClickHouseOptions(cfg.ClickHouseDSN)
		if parseErr != nil {
			fatalWithSentry("failed to parse ClickHouse DSN", parseErr)
		}
		clickHouseCtx, cancelClickHouse := context.WithTimeout(context.Background(), 5*time.Second)
		clickHouseDB = clickhouse.OpenDB(clickHouseOptions)
		if err := clickHouseDB.PingContext(clickHouseCtx); err != nil {
			slog.Warn("ClickHouse unavailable; CRM behavioral signals disabled", "error", err)
			closeClickHouse(clickHouseDB)
			clickHouseDB = nil
		}
		if clickHouseDB != nil {
			retention, err := repository.InspectEventRetentionPolicy(clickHouseCtx, clickHouseDB)
			if err != nil {
				slog.Warn("ClickHouse event schema unavailable; CRM behavioral signals disabled", "error", err)
				closeClickHouse(clickHouseDB)
				clickHouseDB = nil
			} else {
				defer closeClickHouse(clickHouseDB)
				slog.Info("connected to ClickHouse for CRM behavioral signals",
					"ttl_configured", retention.TTLConfigured, "ttl_clause", retention.TTLClause)
			}
		}
		cancelClickHouse()
	}

	// Ensure pgcrypto extension is available for gen_random_uuid().
	slog.Info("startup: enabling pgcrypto extension")
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS "pgcrypto"`).Error; err != nil {
		fatalWithSentry("failed to enable pgcrypto extension", err)
	}
	slog.Info("startup: enabling vector extension")
	if err := db.Exec(`CREATE EXTENSION IF NOT EXISTS vector`).Error; err != nil {
		fatalWithSentry("failed to enable vector extension", err)
	}

	slog.Info("startup: running MigrateAgentRunTargets")
	if err := repository.MigrateAgentRunTargets(db); err != nil {
		fatalWithSentry("failed to migrate agent run targets", err)
	}

	slog.Info("startup: running MigratePMImportSchema")
	if err := repository.MigratePMImportSchema(db); err != nil {
		fatalWithSentry("failed to migrate pm import schema", err)
	}

	slog.Info("startup: running MigrateDropDocType")
	if err := repository.MigrateDropDocType(db); err != nil {
		fatalWithSentry("failed to migrate drop doc_type", err)
	}

	slog.Info("startup: running MigrateDropRestrictToOwners")
	if err := repository.MigrateDropRestrictToOwners(db); err != nil {
		fatalWithSentry("failed to migrate drop restrict_to_owners", err)
	}

	if err := repository.MigrateSupportTranslationConversationDefaults(db); err != nil {
		fatalWithSentry("failed to repair support translation conversation defaults", err)
	}
	if err := repository.MigrateSupportTranslationPolicyRevision(db); err != nil {
		fatalWithSentry("failed to repair support translation policy revision", err)
	}

	if cfg.RunAutoMigrate {
		// Fix: idx_ws_member_ws_user was incorrectly created as a single-column unique
		// index on user_id only. Drop it so AutoMigrate recreates it as composite (workspace_id, user_id).
		if err := db.Exec("DROP INDEX IF EXISTS idx_ws_member_ws_user").Error; err != nil {
			fatalWithSentry("failed to drop incorrect ws member index", err)
		}

		// Auto-migrate all models.
		slog.Info("startup: running AutoMigrate")
		if err := db.AutoMigrate(dbschema.AutoMigrationModels()...); err != nil {
			fatalWithSentry("failed to auto-migrate", err)
		}
		if err := autoMigrateEdition(db); err != nil {
			fatalWithSentry("failed to auto-migrate edition", err)
		}
		slog.Info("startup: AutoMigrate complete")
	} else {
		slog.Info("startup: AutoMigrate disabled by RUN_AUTO_MIGRATE")
	}

	slog.Info("startup: running MigrateAgentKnowledgeSourceSchema")
	if err := repository.MigrateAgentKnowledgeSourceSchema(db); err != nil {
		fatalWithSentry("failed to migrate agent knowledge source schema", err)
	}

	slog.Info("startup: running MigrateAgentSchema")
	if err := repository.MigrateAgentSchema(db); err != nil {
		fatalWithSentry("failed to migrate agent schema", err)
	}

	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS idx_docs_chunks_embedding_ivfflat ON docs_chunks USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100)`,
		`CREATE INDEX IF NOT EXISTS idx_docs_chunks_fts ON docs_chunks USING GIN ((setweight(to_tsvector('english', COALESCE(title, '')), 'A') || setweight(to_tsvector('english', COALESCE(content, '')), 'B')))`,
		`CREATE INDEX IF NOT EXISTS idx_support_content_chunks_embedding_ivfflat ON support_content_chunks USING ivfflat (embedding vector_cosine_ops) WITH (lists = 100)`,
		`CREATE INDEX IF NOT EXISTS idx_support_content_chunks_fts ON support_content_chunks USING GIN ((setweight(to_tsvector('english', COALESCE(title, '')), 'A') || setweight(to_tsvector('english', COALESCE(content, '')), 'B')))`,
		`CREATE INDEX IF NOT EXISTS idx_docs_chunks_fts_v2 ON docs_chunks USING GIN ((setweight(to_tsvector('english', COALESCE(title, '')), 'A') || setweight(to_tsvector('english', COALESCE(NULLIF(search_content, ''), content, '')), 'B')))`,
		`CREATE INDEX IF NOT EXISTS idx_support_content_chunks_fts_v2 ON support_content_chunks USING GIN ((setweight(to_tsvector('english', COALESCE(title, '')), 'A') || setweight(to_tsvector('english', COALESCE(NULLIF(search_content, ''), content, '')), 'B')))`,
		`CREATE INDEX IF NOT EXISTS idx_curated_guidance_embedding_ivfflat ON curated_guidance USING ivfflat (embedding vector_cosine_ops) WITH (lists = 20) WHERE embedding IS NOT NULL`,
		`CREATE INDEX IF NOT EXISTS idx_curated_guidance_fts ON curated_guidance USING GIN ((setweight(to_tsvector('english', COALESCE(title, '')), 'A') || setweight(to_tsvector('english', COALESCE(array_to_string(question_patterns, ' '), '')), 'A') || setweight(to_tsvector('english', COALESCE(answer, '')), 'B')))`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			slog.Warn("failed to create docs chunk index", "error", err, "stmt", stmt)
		}
	}

	slog.Info("startup: running MigrateEmailFallbackSchema")
	if err := repository.MigrateEmailFallbackSchema(db); err != nil {
		fatalWithSentry("failed to migrate email fallback schema", err)
	}
	slog.Info("startup: running MigrateSupportEmailRouteSchema")
	if err := repository.MigrateSupportEmailRouteSchema(db); err != nil {
		fatalWithSentry("failed to migrate support email route schema", err)
	}

	// Drop legacy ticket_id columns (renamed to conversation_id in migration 039).
	for _, stmt := range []string{
		"ALTER TABLE support_messages DROP COLUMN IF EXISTS ticket_id",
		"ALTER TABLE support_widget_sessions DROP COLUMN IF EXISTS ticket_id",
	} {
		if err := db.Exec(stmt).Error; err != nil {
			slog.Error("failed to drop legacy ticket_id column", "error", err, "stmt", stmt)
		}
	}

	// Post-AutoMigrate schema migrations that reference tables created above.
	slog.Info("startup: running MigrateWorkspaceMemberSchema")
	if err := repository.MigrateWorkspaceMemberSchema(db); err != nil {
		fatalWithSentry("failed to migrate workspace member schema", err)
	}
	slog.Info("startup: running DropLegacyWorkspaceIdentitySchema")
	if err := repository.DropLegacyWorkspaceIdentitySchema(db); err != nil {
		fatalWithSentry("failed to drop legacy workspace identity schema", err)
	}
	slog.Info("startup: running MigrateCRMEmailAssociations")
	if err := repository.MigrateCRMEmailAssociations(db); err != nil {
		fatalWithSentry("failed to migrate crm email associations", err)
	}
	slog.Info("startup: running MigrateCRMSummarySchema")
	if err := repository.MigrateCRMSummarySchema(db); err != nil {
		fatalWithSentry("failed to migrate crm summary schema", err)
	}
	slog.Info("startup: running MigrateAutomationHealthSchema")
	if err := repository.MigrateAutomationHealthSchema(db); err != nil {
		fatalWithSentry("failed to migrate automation health schema", err)
	}
	slog.Info("startup: running MigrateDocsRedirectPaths")
	if err := repository.MigrateDocsRedirectPaths(db); err != nil {
		slog.Error("failed to migrate docs redirect paths", "error", err)
		os.Exit(1)
	}

	// Migrate existing workspaces to organizations (one-time, idempotent).
	slog.Info("startup: running MigrateWorkspacesToOrganizations")
	if err := repository.MigrateWorkspacesToOrganizations(db); err != nil {
		fatalWithSentry("failed to migrate workspaces to organizations", err)
	}
	slog.Info("startup: all migrations complete")

	// Initialize email clients (nil if not configured).
	appEmailClient, err := email.NewAppSender(email.SMTPConfig{Host: cfg.SMTPHost, Port: cfg.SMTPPort, Username: cfg.SMTPUsername, Password: cfg.SMTPPassword, From: cfg.SMTPFrom, TLSMode: cfg.SMTPTLSMode}, cfg.PostmarkAppServerToken, cfg.PostmarkAppFromEmail)
	if err != nil {
		fatalWithSentry("configure application email", err)
	}
	if cfg.EmailVerificationRequired && appEmailClient == nil {
		fatalWithSentry("configure application email", fmt.Errorf("AUTH_EMAIL_VERIFICATION_REQUIRED requires an SMTP or Postmark application email sender"))
	}
	// Community: server admins may also save SMTP settings in the app; the
	// environment sender above still takes precedence.
	appEmailConfig := newAppEmailConfig(db, cfg, appEmailClient)
	if appEmailConfig != nil {
		appEmailClient = appEmailConfig.Sender()
	}
	replyEmailClient := email.NewClient(cfg.PostmarkReplyServerToken, cfg.PostmarkReplyFromEmail)
	postmarkDomainClient := email.NewDomainClient(cfg.PostmarkAccountToken)
	if email.Configured(appEmailClient) {
		slog.Info("Application email configured")
	} else {
		slog.Info("Application email is not configured; invitations are shared as links and password reset is unavailable")
	}
	if replyEmailClient != nil {
		slog.Info("Postmark support reply email configured")
	} else {
		slog.Info("Postmark support reply email not configured — support reply emails will be logged only")
	}
	if postmarkDomainClient != nil {
		slog.Info("Postmark account domain API configured")
	} else {
		slog.Info("Postmark account domain API not configured — custom sender domain onboarding disabled")
	}

	// Initialize S3 storage client (nil if not configured).
	s3Client := storage.NewS3Client(
		cfg.AWSAccessKeyID,
		cfg.AWSSecretAccessKey,
		cfg.AWSBucket,
		cfg.AWSRegion,
		cfg.AWSEndpointURL,
		cfg.AWSPublicBaseURL,
		cfg.AWSPresignEndpointURL,
	)
	s3Client.ConfigureAssetAccess(cfg.AppBaseURL, cfg.AWSPrivateBucket)
	if s3Client != nil {
		if cfg.AWSPrivateBucket {
			if err := s3Client.EnsureCORS(context.Background()); err != nil {
				fatalWithSentry("configure private bucket browser uploads", err)
			}
		}
		slog.Info("S3 storage configured")
	} else {
		slog.Info("S3 storage not configured — attachments disabled")
	}

	geoIPResolver := geoip.Open(geoip.Options{
		Path:        cfg.MaxMindDBPath,
		DownloadURL: cfg.MaxMindDownloadURL,
		AccountID:   cfg.MaxMindAccountID,
		LicenseKey:  cfg.MaxMindLicenseKey,
	})
	if geoIPResolver != nil {
		defer func() {
			if closeErr := geoIPResolver.Close(); closeErr != nil {
				slog.Warn("maxmind db close failed", "error", closeErr)
			}
		}()
	}

	// Initialize JWT manager.
	jwtManager := auth.NewJWTManager(cfg.JWTSecret)

	// Initialize WebSocket hub and publisher.
	wsHub := ws.NewHub()
	podID := os.Getenv("HOSTNAME") // K8s sets this to pod name
	if podID == "" {
		podID = fmt.Sprintf("pod-%d", time.Now().UnixNano()%10000)
	}

	// Initialize Redis relay for cross-pod event broadcasting (optional).
	var redisRelay *ws.RedisRelay
	var redisClient *redis.Client
	if cfg.RedisURL != "" {
		redisOpts, err := redis.ParseURL(cfg.RedisURL)
		if err != nil {
			fatalWithSentry("invalid REDIS_URL", err)
		}
		redisClient = redis.NewClient(redisOpts)
		if err := redisClient.Ping(context.Background()).Err(); err != nil {
			fatalWithSentry("Redis unreachable at startup — cannot run multi-pod", err)
		}
		redisRelay = ws.NewRedisRelay(redisClient, wsHub, podID)
		redisRelayCtx, redisRelayCancel := context.WithCancel(context.Background())
		go redisRelay.Start(redisRelayCtx)
		_ = redisRelayCancel // stored for shutdown
		slog.Info("Redis connected for WebSocket scaling", "addr", redisOpts.Addr, "db", redisOpts.DB, "pod", podID)
	} else {
		slog.Info("REDIS_URL not set — running in local-only mode (single pod)")
	}

	wsHub.SetRelay(redisRelay) // nil in local-only mode

	// When Redis is available, use RedisPresence for shared state across pods.
	// Otherwise, the default in-memory PresenceState set in NewHub() is used.
	if redisClient != nil {
		wsHub.SetPresenceProvider(ws.NewRedisPresence(redisClient, podID))
		slog.Info("Redis presence provider enabled")
	}

	wsPublisher := ws.NewPublisher(wsHub, redisRelay)
	wsHandler := ws.NewHandler(wsHub, jwtManager)

	// Start JetStream -> WS bridge for cross-process events (e.g. Temporal worker).
	realtimeCtx, realtimeCancel := context.WithCancel(context.Background())
	realtimeInstanceID := ws.ResolveRealtimeInstanceID()
	natsConn, jetstream, err := ws.ConnectJetStream(cfg.NatsURL, "helpin-api-"+realtimeInstanceID)
	if err != nil {
		fatalWithSentry("failed to connect to NATS", err, "url", cfg.NatsURL)
	}
	defer natsConn.Close()
	if err := ws.EnsureJetStreamInfrastructure(jetstream); err != nil {
		fatalWithSentry("failed to ensure JetStream infrastructure", err)
	}
	jetstreamBridge := ws.NewJetStreamBridge(jetstream, wsHub, realtimeInstanceID)
	go func() {
		if err := jetstreamBridge.Start(realtimeCtx); err != nil {
			slog.Error("jetstream bridge stopped (non-fatal in dev)", "error", err)
		}
	}()
	// Agent-runtime transcript projections are published through the durable
	// workspace-event bridge. Every API pod consumes that bridge independently,
	// so all WebSocket owners observe one sequenced publication path.
	agentRuntimeProjectionPublisher := ws.NewOrderedJetStreamPublisher(jetstream)

	// Initialize repositories.
	userRepo := repository.NewUserRepository(db)
	consoleConfigured := deployment.EditionName == "enterprise" && cfg.AdminBaseURL != ""
	if consoleConfigured || len(cfg.PlatformAdminEmails) > 0 || len(cfg.PlatformSupportEmails) > 0 {
		changed, revoked, err := userRepo.SyncPlatformAdmins(context.Background(), cfg.PlatformAdminEmails, cfg.PlatformSupportEmails)
		if err != nil {
			fatalWithSentry("failed to sync platform admins", err)
		}
		slog.Info("startup: platform admin sync complete", "operators", len(cfg.PlatformAdminEmails), "support", len(cfg.PlatformSupportEmails), "changed", changed, "revoked", revoked)
	}
	// Community server administration: first-account admin, signup policy.
	instanceService := newInstanceService(db, cfg, func() bool { return email.Configured(appEmailClient) })
	if instanceService != nil {
		if err := instanceService.Bootstrap(context.Background()); err != nil {
			slog.Error("startup: server admin bootstrap failed", "error", err)
		}
	}
	passkeyRepo := repository.NewPasskeyRepository(db)
	orgRepo := repository.NewOrganizationRepository(db)
	workspaceRepo := repository.NewWorkspaceRepository(db)
	mcpRepo := repository.NewMCPRepository(db)
	externalMCPRepo := repository.NewExternalMCPRepository(db)
	if err := mcpRepo.CleanupExpired(context.Background(), time.Now()); err != nil {
		slog.Warn("MCP retention cleanup skipped", "error", err)
	}
	setupRepo := repository.NewSetupRepository(db)
	settingsRepo := repository.NewSettingsRepository(db)
	moduleGrantRepo := repository.NewWorkspaceModuleGrantRepository(db)
	crmAutonomyRepo := repository.NewCRMAutonomyRepository(db)
	pmWorkflowRepo := repository.NewPMWorkflowRepository(db)
	pmLabelRepo := repository.NewPMLabelRepository(db)
	pmEpicRepo := repository.NewPMEpicRepository(db)
	pmSprintRepo := repository.NewPMSprintRepository(db)
	pmAISuggestionRepo := repository.NewPMAISuggestionRepository(db)
	pmTaskRepo := repository.NewPMTaskRepository(db)
	pmCommentRepo := repository.NewPMCommentRepository(db)
	pmActivityRepo := repository.NewPMActivityRepository(db)
	pmAttachmentRepo := repository.NewPMAttachmentRepository(db)
	pmObjectiveRepo := repository.NewPMObjectiveRepository(db)
	pmKeyResultRepo := repository.NewPMKeyResultRepository(db)
	pmChecklistItemRepo := repository.NewPMChecklistItemRepository(db)
	pmExternalLinkRepo := repository.NewPMExternalLinkRepository(db)
	pmViewRepo := repository.NewPMViewRepository(db)
	pmAutomationRepo := repository.NewPMAutomationRepository(db)
	pmSprintCloseoutRepo := repository.NewPMSprintCloseoutRepository(db)
	automationRuleRepo := repository.NewAutomationRuleRepository(db)
	pmTaskTemplateRepo := repository.NewPMTaskTemplateRepository(db)
	pmRecurringTemplateRepo := repository.NewPMRecurringTemplateRepository(db)
	searchRepo := repository.NewSearchRepository(db)
	invitationRepo := repository.NewInvitationRepository(db)
	agentRepo := repository.NewAgentRepository(db)
	workspacePresetVersionRepo := repository.NewWorkspaceAgentPresetVersionRepository(db)
	agentTemplateRepo := repository.NewAgentTemplateRepository(db)
	workspaceSkillRepo := repository.NewWorkspaceSkillRepository(db)
	agentRunRepo := repository.NewAgentRunRepository(db)
	agentTriggerExecutionRepo := repository.NewAgentTriggerExecutionRepository(db)
	agentRunMessageRepo := repository.NewAgentRunMessageRepository(db)
	agentRunRepo.SetNotifier(ws.NewRunNotifier(wsPublisher)) // publishes run events via Redis/local Hub
	agentRunRepo.SetTriggerExecutionRepository(agentTriggerExecutionRepo)
	agentRunArtifactRepo := repository.NewAgentRunArtifactRepository(db)
	agentRunInteractionRepo := repository.NewAgentRunInteractionRepository(db)
	dockActionProposalRepo := repository.NewDockActionProposalRepository(db)
	commandBarPlanRepo := repository.NewCommandBarPlanRepository(db)
	commandBarPlanDismissalRepo := repository.NewCommandBarPlanDismissalRepository(db)
	codingSessionStateSnapshotRepo := repository.NewCodingSessionStateSnapshotRepository(db)
	pmTaskLinkRepo := repository.NewPMTaskLinkRepository(db)
	supportConversationRepo := repository.NewSupportConversationRepository(db)
	supportInboxViewRepo := repository.NewSupportInboxViewRepository(db)
	supportConversationTriageRepo := repository.NewSupportConversationTriageRepository(db)
	supportConversationTriageEventRepo := repository.NewSupportConversationTriageEventRepository(db)
	supportMailboxRepo := repository.NewSupportMailboxRepository(db)
	supportTriageRuleRepo := repository.NewSupportTriageRuleRepository(db)
	supportEmailRouteRepo := repository.NewSupportEmailRouteRepository(db)
	supportEmailSenderRepo := repository.NewSupportEmailSenderRepository(db)
	supportEmailSenderDomainRepo := repository.NewSupportEmailSenderDomainRepository(db)
	supportMessageRepo := repository.NewSupportMessageRepository(db)
	supportEmailLogRepo := repository.NewSupportEmailLogRepository(db)
	supportEmailWebhookEventRepo := repository.NewSupportEmailWebhookEventRepository(db)
	customerIOOutboxRepo := repository.NewCustomerIOLifecycleOutboxRepository(db)
	productAnalyticsOutboxRepo := repository.NewProductAnalyticsOutboxRepository(db)
	supportTagRepo := repository.NewSupportTagRepository(db)
	productAnalytics := service.NewProductAnalyticsService(productAnalyticsOutboxRepo)
	supportInstallRepo := repository.NewSupportInboxInstallationRepository(db)
	legacyKey, err := decodeOptionalAES256HexKey(strings.TrimSpace(cfg.CRMEncryptionKey))
	if err != nil {
		fatalWithSentry("invalid key for credential migration", err)
	}
	if err := supportInstallRepo.ProtectCredentials(context.Background(), resolveTOTPEncryptionKey(cfg), resolveWebhookEncryptionKey(cfg), legacyKey); err != nil {
		fatalWithSentry("failed to protect stored credentials", err)
	}
	supportSessionRepo := repository.NewSupportInboxSessionRepository(db)
	supportSessionRepo.SetRedisClient(redisClient)
	supportAttachmentRepo := repository.NewSupportAttachmentRepository(db)
	orgService := service.NewOrganizationService(orgRepo)
	authzMemberRepo := authorization.NewGORMMemberRepository(db)
	authzService := authorization.NewAuthzService(db, authzMemberRepo, moduleGrantRepo)
	authzService.SetDeploymentModules(cfg.EnabledModules)
	authzService.SetWorkspaceMFARepository(workspaceRepo)
	editionServices, err := newEditionServices(db, cfg, workspaceRepo, orgService, authzService, productAnalytics, customerIOOutboxRepo)
	if err != nil {
		fatalWithSentry("configure edition", err)
	}
	if editionServices.InitializeAIProfiles != nil {
		if err := editionServices.InitializeAIProfiles(context.Background()); err != nil {
			fatalWithSentry("failed to initialize standard AI profiles", err)
		}
	}
	aiUsageService := editionServices.Usage
	customerIOIdentityService := service.NewCustomerIOIdentityService(
		service.NewCustomerIOTrackClient(service.CustomerIOTrackConfig{
			SiteID:                   cfg.CustomerIOSiteID,
			APIKey:                   cfg.CustomerIOTrackAPIKey,
			Region:                   cfg.CustomerIORegion,
			WorkspaceObjectTypeID:    cfg.CustomerIOWorkspaceObjectTypeID,
			OrganizationObjectTypeID: cfg.CustomerIOOrganizationObjectTypeID,
		}),
		userRepo,
		workspaceRepo,
		orgRepo,
		editionServices.BillingInsights,
	)
	if editionServices.AttachIdentity != nil {
		editionServices.AttachIdentity(customerIOIdentityService)
	}
	modelCatalog, modelCatalogErr := aimodel.LoadCatalog()
	if modelCatalogErr != nil {
		log.Fatalf("load model catalog: %v", modelCatalogErr)
	}
	customerIOOutboxWorker := service.NewCustomerIOLifecycleOutboxWorker(customerIOOutboxRepo, workspaceRepo, customerIOIdentityService)
	customerIOOutboxCtx, customerIOOutboxCancel := context.WithCancel(context.Background())
	customerIOOutboxDone := make(chan struct{})
	go func() {
		defer close(customerIOOutboxDone)
		customerIOOutboxWorker.Run(customerIOOutboxCtx, 15*time.Second)
	}()
	productAnalyticsWorker := service.NewProductAnalyticsOutboxWorker(
		productAnalyticsOutboxRepo,
		userRepo,
		workspaceRepo,
		orgRepo,
		editionServices.BillingMetadata,
		service.NewUsermavenClient(service.UsermavenConfig{
			APIKey:      cfg.UsermavenAPIKey,
			ServerToken: cfg.UsermavenServerToken,
			Endpoint:    cfg.UsermavenEndpoint,
		}),
	)
	productAnalyticsCtx, productAnalyticsCancel := context.WithCancel(context.Background())
	productAnalyticsDone := make(chan struct{})
	go func() {
		defer close(productAnalyticsDone)
		productAnalyticsWorker.Run(productAnalyticsCtx, 15*time.Second)
	}()
	aiUsageMeter := service.NewTokenPricedAIUsageMeter(aiUsageService)
	aiActionExecutionRepo := repository.NewAIActionExecutionRepository(db)
	aiActionRegistry := aipolicy.DefaultRegistry()
	if err := aiActionRegistry.Validate(); err != nil {
		fatalWithSentry("validate AI action registry", err)
	}
	gitIntegrationRepo := repository.NewGitIntegrationRepository(db)
	gitCredentialRepo := repository.NewGitCredentialRepository(db)
	gitRepositoryRepo := repository.NewGitRepositoryRepository(db)
	taskDeliveryTargetRepo := repository.NewTaskDeliveryTargetRepository(db)
	epicDeliveryTargetRepo := repository.NewEpicDeliveryTargetRepository(db)
	taskGitLinkRepo := repository.NewTaskGitLinkRepository(db)
	gitWebhookEventRepo := repository.NewGitWebhookEventRepository(db)
	agentHandoffRepo := repository.NewAgentHandoffRepository(db)
	docsSpaceRepo := repository.NewDocsSpaceRepository(db)
	docsCollectionRepo := repository.NewDocsCollectionRepository(db, cfg.DocsOrderingUseSortKey)
	docsDocumentRepo := repository.NewDocsDocumentRepository(db, cfg.DocsOrderingUseSortKey)
	docsContentRepo := repository.NewDocsContentRepository(db)
	docsBlockRepo := repository.NewDocsBlockRepository(db)
	docsAISectionCandidateRepo := repository.NewDocsAISectionCandidateRepository(db)
	docsChangeProposalRepo := repository.NewDocsChangeProposalRepository(db)
	docsContentRepo.SetBlockRepository(docsBlockRepo)
	docsVersionRepo := repository.NewDocsVersionRepository(db)
	docsLinkRepo := repository.NewDocsLinkRepository(db)
	docsHelpcenterRepo := repository.NewDocsHelpcenterRepository(db, cfg.DocsOrderingUseSortKey)
	docsHelpcenterTranslationRepo := repository.NewDocsHelpcenterTranslationRepository(db)
	docsHelpcenterPublicationRepo := repository.NewDocsHelpcenterPublicationRepository(db)
	docsHelpcenterSearchRepo := repository.NewDocsHelpcenterSearchRepository(db)
	docsSearchRepo := repository.NewDocsSearchRepository(db)
	docsImportRepo := repository.NewDocsImportRepository(db)
	docsAPIReferenceRepo := repository.NewDocsAPIReferenceRepository(db)
	docsRedirectRepo := repository.NewDocsRedirectRepository(db)
	docsChunkRepo := repository.NewDocsChunkRepository(db)
	supportContentSourceRepo := repository.NewSupportContentSourceRepository(db)
	agentContentSourceRepo := repository.NewAgentContentSourceRepository(db)
	supportContentPageRepo := repository.NewSupportContentPageRepository(db)
	supportContentChunkRepo := repository.NewSupportContentChunkRepository(db)
	curatedGuidanceRepo := repository.NewCuratedGuidanceRepository(db)
	notificationRepo := repository.NewNotificationRepository(db)
	notificationPrefRepo := repository.NewNotificationPreferenceRepository(db)
	followerRepo := repository.NewFollowerRepository(db)
	userNotifSettingsRepo := repository.NewUserNotificationSettingsRepository(db)
	pushDeviceRepo := repository.NewPushDeviceRepository(db)
	crmContactRepo := repository.NewCRMContactRepository(db)
	crmCompanyRepo := repository.NewCRMCompanyRepository(db)
	crmCompanyTimelineRepo := repository.NewCRMCompanyTimelineRepository(db)
	crmDealRepo := repository.NewCRMDealRepository(db)
	crmAssociationRepo := repository.NewCRMAssociationRepository(db)
	crmActivityRepo := repository.NewCRMActivityRepository(db)
	crmImportRepo := repository.NewCRMImportRepository(db)
	crmEmailRepo := repository.NewCRMEmailRepository(db)
	crmEmailAttachmentRepo := repository.NewCRMEmailAttachmentRepository(db)
	crmCalendarRepo := repository.NewCRMCalendarRepository(db)
	crmEnrichmentRepo := repository.NewCRMEnrichmentRepository(db)
	crmSignalRepo := repository.NewCRMSignalRepository(db)
	crmBehaviorProfileRepo := repository.NewCRMBehaviorProfileRepository(db)
	eventProjectRepo := repository.NewEventProjectRepository(db)
	crmSummaryRepo := repository.NewCRMSummaryRepository(db)
	crmMeetingRepo := repository.NewCRMMeetingRepository(db)
	pmTaskInsightsRepo := repository.NewPMTaskInsightsRepository(db)
	crmSuggestionRepo := repository.NewCRMSuggestionRepository(db)
	crmSituationRepo := repository.NewCRMSituationRepository(db)
	crmSituationRepo.SetInboxSignalComposer(service.ComposeCRMInboxSignalGroups)
	crmWritingProfileRepo := repository.NewCRMWritingProfileRepository(db)
	crmEmailSyncSettingsRepo := repository.NewCRMEmailSyncSettingsRepository(db)
	automationHealthRepo := repository.NewAutomationHealthRepository(db)

	crmEmailResolver := crmemail.NewResolver(crmContactRepo)
	crmEmailBackfillRunner := crmemail.NewBackfillRunner(crmEmailRepo, crmEmailSyncSettingsRepo, crmEmailResolver)
	go func() {
		slog.Info("startup: running CRM email association backfill")
		if err := crmEmailBackfillRunner.Run(context.Background()); err != nil {
			slog.Error("crm email association backfill failed", "error", err)
			return
		}
		slog.Info("startup: CRM email association backfill complete")
	}()

	// Initialize services.
	passwordResetRepo := repository.NewPasswordResetTokenRepository(db)
	emailVerificationRepo := repository.NewEmailVerificationTokenRepository(db)
	oauthMobileHandoffRepo := repository.NewOAuthMobileHandoffRepository(db)
	passkeySessionCache := newPasskeySessionCache(redisClient, podID)
	passkeyWebAuthnClient, err := appwebauthn.NewClient(cfg.WebAuthnRPID, cfg.WebAuthnRPOrigins, passkeySessionCache)
	if err != nil {
		fatalWithSentry("failed to initialize webauthn", err)
	}
	authService := service.NewAuthService(userRepo, passwordResetRepo, orgRepo, workspaceRepo, emailVerificationRepo, jwtManager, s3Client, appEmailClient, cfg.AppBaseURL, resolveTOTPEncryptionKey(cfg))
	authService.SetEmailVerificationRequired(cfg.EmailVerificationRequired)
	authService.SetSignupGate(instanceService)
	authService.ConfigureDemo(service.DemoConfig{
		ViewerEmail:    cfg.DemoViewerEmail,
		RequireEmail:   cfg.DemoRequireEmail,
		LeadWebhookURL: cfg.DemoLeadWebhookURL,
	})
	authService.SetOAuthMobileHandoffRepository(oauthMobileHandoffRepo)
	authService.SetCustomerIOIdentityService(customerIOIdentityService)
	authService.SetProductAnalyticsService(productAnalytics)
	passkeyService := service.NewPasskeyService(userRepo, passkeyRepo, jwtManager, passkeyWebAuthnClient, resolveTOTPEncryptionKey(cfg))
	pmActivityService := service.NewPMActivityService(pmActivityRepo)
	pmLabelService := service.NewPMLabelService(pmLabelRepo, wsPublisher)
	pmTaskTemplateService := service.NewPMTaskTemplateService(pmTaskTemplateRepo, wsPublisher)
	pmTaskTemplateService.SetAttachmentRepository(pmAttachmentRepo)
	pmRecurringTemplateService := service.NewPMRecurringTemplateService(pmRecurringTemplateRepo, pmTaskRepo, pmWorkflowRepo, pmSprintRepo, workspaceRepo, pmChecklistItemRepo, pmExternalLinkRepo, pmActivityService, wsPublisher)
	pmWorkflowService := service.NewPMWorkflowService(pmWorkflowRepo, pmTaskRepo, pmLabelRepo, wsPublisher)
	pmAutomationService := service.NewPMAutomationService(pmAutomationRepo, pmEpicRepo, pmTaskRepo, pmSprintRepo, pmWorkflowRepo, pmActivityService, wsPublisher, pmSprintCloseoutRepo)
	automationHealthService := service.NewAutomationHealthService(automationHealthRepo)
	pmAutomationService.SetHealthObserver(automationHealthService)
	notificationService := service.NewNotificationService(notificationRepo, notificationPrefRepo, userNotifSettingsRepo, followerRepo, userRepo, workspaceRepo, wsPublisher, appEmailClient, cfg.AppBaseURL)
	slackRepo := repository.NewSlackRepository(db)
	channelJobs := repository.NewSupportInboundJobRepository(db)
	notificationService.SetSlackNotifications(slackRepo, channelJobs)
	notificationService.SetAccessChecker(service.NewNotificationAccessPolicy(authzService, notificationRepo))
	userNotifSettingsService := service.NewUserNotificationSettingsService(userNotifSettingsRepo)
	pushDeviceService := service.NewPushDeviceService(pushDeviceRepo)
	var fcmClient service.FCMClient
	if cfg.FCMServiceAccountJSON != "" {
		fbApp, err := firebase.NewApp(context.Background(), nil, option.WithCredentialsJSON([]byte(cfg.FCMServiceAccountJSON)))
		if err != nil {
			slog.Error("failed to initialize firebase app, mobile push disabled", "error", err)
		} else if msgClient, err := fbApp.Messaging(context.Background()); err != nil {
			slog.Error("failed to initialize firebase messaging client, mobile push disabled", "error", err)
		} else {
			fcmClient = service.NewFirebaseFCMClient(msgClient)
			slog.Info("firebase cloud messaging initialized")
		}
	}
	pushSenderService := service.NewPushSenderService(pushDeviceRepo, fcmClient)
	followerService := service.NewFollowerService(followerRepo)
	pmAISuggestionService := service.NewPMAISuggestionService(pmAISuggestionRepo)
	pmTaskService := service.NewPMTaskService(pmTaskRepo, workspaceRepo, pmWorkflowRepo, pmEpicRepo, pmSprintRepo, pmLabelRepo, pmChecklistItemRepo, pmExternalLinkRepo, pmAttachmentRepo, pmActivityService, wsPublisher, pmAutomationService, notificationService, followerService)
	pmTaskService.SetProductAnalyticsService(productAnalytics)
	pmTaskService.SetTaskTemplateRepository(pmTaskTemplateRepo)
	pmRoadmapRepo := repository.NewPMRoadmapRepository(db)
	pmEpicService := service.NewPMEpicService(pmEpicRepo, pmTaskRepo, pmLabelRepo, gitRepositoryRepo, pmAttachmentRepo, workspaceRepo, pmActivityService, wsPublisher, notificationService)
	pmEpicService.SetProductAnalyticsService(productAnalytics)
	pmRoadmapService := service.NewPMRoadmapService(pmEpicService, pmRoadmapRepo)
	pmSprintService := service.NewPMSprintService(pmSprintRepo, pmTaskRepo, pmLabelRepo, pmAttachmentRepo, workspaceRepo, settingsRepo, pmActivityService, wsPublisher, notificationService, pmSprintCloseoutRepo)
	pmCommentService := service.NewPMCommentService(pmCommentRepo, pmTaskRepo, pmAttachmentRepo, pmActivityService, wsPublisher, notificationService, workspaceRepo, s3Client)
	pmCommentService.SetProductAnalyticsService(productAnalytics)
	pmAttachmentService := service.NewPMAttachmentService(pmAttachmentRepo, s3Client, wsPublisher)
	docsImageEditService := service.NewDocsImageEditService(cfg.FalAPIKey, pmAttachmentService)
	pmObjectiveService := service.NewPMObjectiveService(pmObjectiveRepo, pmKeyResultRepo, pmLabelRepo, pmAttachmentRepo, workspaceRepo, pmActivityService, wsPublisher, notificationService)
	pmChecklistItemService := service.NewPMChecklistItemService(pmChecklistItemRepo, pmTaskRepo, wsPublisher, notificationService, workspaceRepo)
	docsEmbedResolverService := service.NewDocsEmbedResolverService(cfg.CrawlerProxyURLs)
	pmExternalLinkService := service.NewPMExternalLinkService(pmExternalLinkRepo, wsPublisher)
	pmExternalLinkService.SetMetadataResolver(docsEmbedResolverService)
	pmViewService := service.NewPMViewService(pmViewRepo, wsPublisher)
	pmImportService := service.NewPMImportService(db, workspaceRepo, pmWorkflowRepo, pmAttachmentService, resolvePMImportEncryptionKey(cfg))
	pmImportService.SetPublisher(wsPublisher)
	searchService := service.NewSearchService(searchRepo, workspaceRepo)
	cannedResponseRepo := repository.NewSupportCannedResponseRepository(db)
	supportTeammateStatusOverrideRepo := repository.NewSupportTeammateStatusOverrideRepository(db)
	supportInboxViewService := service.NewSupportInboxViewService(supportInboxViewRepo, supportConversationRepo, wsPublisher)
	supportTagService := service.NewSupportTagService(supportTagRepo, supportConversationRepo, wsPublisher).
		SetMessageRepo(supportMessageRepo).
		SetUserRepo(userRepo)
	supportInboxService := service.NewSupportInboxService(supportConversationRepo, supportMailboxRepo, supportMessageRepo, agentRepo, crmAssociationRepo, supportInstallRepo, supportSessionRepo, cannedResponseRepo, pmActivityService, wsPublisher, crmContactRepo, userRepo, docsSpaceRepo, docsCollectionRepo, docsHelpcenterRepo)
	customerPortalService := service.NewCustomerPortalService(repository.NewCustomerPortalRepository(db), supportInboxService, appEmailClient, cfg.AppBaseURL)
	customerPortalService.SetHelpcenterHostedDomain(cfg.HelpcenterHostedDomain)
	supportInboxService.SetProductAnalyticsService(productAnalytics)
	supportInboxService.SetDocsSearchRepository(docsSearchRepo)
	supportInboxService.SetCRMCompanyRepository(crmCompanyRepo)
	supportInboxService.SetSupportTagRepo(supportTagRepo)
	supportLinkPreviewService := service.NewSupportLinkPreviewService(cfg.CrawlerProxyURLs)
	supportLinkPreviewService.SetLinkScanner(service.NewGoogleWebRiskClient(cfg.GoogleWebRiskAPIKey))
	emailFallbackService := service.NewEmailFallbackService(
		redisClient,
		wsHub,
		wsPublisher,
		replyEmailClient,
		supportMessageRepo,
		supportConversationRepo,
		supportEmailLogRepo,
		supportEmailWebhookEventRepo,
		supportInstallRepo,
		supportSessionRepo,
		workspaceRepo,
		cfg.SupportEmailReplyDomain,
		cfg.AppBaseURL,
		podID,
	)
	emailFallbackService.SetCRMContactRepository(crmContactRepo)
	emailFallbackService.SetPortalLinks(customerPortalService)
	emailFallbackService.SetEmailLinkScanner(supportLinkPreviewService)
	supportMessageActionsService := service.NewSupportMessageActionsService(supportMessageRepo, emailFallbackService, supportEmailLogRepo, wsPublisher)
	supportAttachmentService := service.NewSupportAttachmentService(supportAttachmentRepo, s3Client)
	supportAttachmentService.ConfigureEmailLinks(cfg.JWTSecret, publicAPIBaseURL(cfg))
	emailFallbackService.SetAttachmentService(supportAttachmentService)
	supportInboxService.SetAttachmentService(supportAttachmentService)
	supportInboxService.SetLinkPreviewService(supportLinkPreviewService)
	supportInboxService.SetEmailFallbackService(emailFallbackService)
	supportInboxService.SetRouteDomain(cfg.SupportEmailRouteDomain)
	supportInboxService.SetHelpcenterHostedDomain(cfg.HelpcenterHostedDomain)
	supportInboxService.SetEmailRouteRepository(supportEmailRouteRepo)
	supportInboxService.SetEmailSenderRepository(supportEmailSenderRepo)
	supportInboxService.SetEmailSenderDomainRepository(supportEmailSenderDomainRepo)
	supportInboxService.SetPostmarkDomainClient(postmarkDomainClient)
	supportInboxService.SetEmailLogRepo(supportEmailLogRepo)
	supportInboxService.SetTriageEventRepo(supportConversationTriageEventRepo)
	supportInboxService.SetWorkspaceRepo(workspaceRepo)
	supportInboxService.SetTaskService(pmTaskService)
	supportInboxService.SetPresenceProvider(wsHub.Presence)
	supportInboxService.SetStatusOverrideRepo(supportTeammateStatusOverrideRepo)
	supportResponderDirectory := service.NewSupportResponderDirectory(supportMessageRepo)
	supportInboxService.SetResponderDirectory(supportResponderDirectory)
	supportInboxService.SetGeoIPResolver(geoIPResolver)
	if geoIPResolver != nil {
		if updated, err := supportInboxService.BackfillWidgetSessionGeo(context.Background(), 5000); err != nil {
			slog.Warn("support widget geoip backfill failed", "error", err)
		} else if updated > 0 {
			slog.Info("support widget geoip backfill completed", "updated_sessions", updated)
		}
	}
	emailFallbackService.SetSupportInboxService(supportInboxService)
	notificationService.SetSupportRoutingDependencies(supportInstallRepo, supportMailboxRepo, wsHub.Presence, supportTeammateStatusOverrideRepo)
	notificationService.SetSupportEmailHistoryRepositories(supportMessageRepo, supportEmailLogRepo)
	notificationService.SetSupportResponderDirectory(supportResponderDirectory)

	// AI Support Agent — new repositories and service
	agentKnowledgeSourceRepo := repository.NewAgentKnowledgeSourceRepository(db)
	aiMessageProcessingRepo := repository.NewAIMessageProcessingRepository(db)
	supportLLMRouter, supportEmbeddingProvider := llm.NewSupportRouter(
		cfg.AnthropicAPIKey,
		cfg.OpenAIAPIKey,
		cfg.OpenAIBaseURL,
		cfg.OpenRouterAPIKey,
		cfg.OpenRouterBaseURL,
	)
	supportEmbeddingProvider = service.NewGovernedEmbeddingProvider(
		supportEmbeddingProvider, aiUsageMeter, aiActionRegistry, aiActionExecutionRepo,
	)
	coverageEmbeddingProvider := supportEmbeddingProvider
	completionRoutes := service.NewAICompletionRouteRegistry(service.CRMCompletionRouteConfig{
		Primary: service.AICompletionRoute{
			Provider: cfg.CRMLLMProvider, Model: cfg.CRMLLMModel,
			OpenRouterProvider: cfg.CRMLLMOpenRouterProvider,
		},
		Fallback: service.AICompletionRoute{
			Provider: cfg.CRMLLMFallbackProvider, Model: cfg.CRMLLMFallbackModel,
			OpenRouterProvider: cfg.CRMLLMFallbackOpenRouterProvider,
		},
		MeetingFallback: service.AICompletionRoute{
			Provider: cfg.CRMMeetingFallbackProvider, Model: cfg.CRMMeetingFallbackModel,
			OpenRouterProvider: cfg.CRMMeetingFallbackOpenRouterProvider,
		},
	})
	if issues := completionRoutes.Validate(modelCatalog); len(issues) != 0 {
		fatalWithSentry("validate AI completion model routes", errors.Join(issues...))
	}
	if issues := completionRoutes.ValidateAvailability(editionServices.ValidateCompletionRoute); len(issues) != 0 {
		fatalWithSentry("validate edition completion routes", errors.Join(issues...))
	}
	if issues := completionRoutes.ValidateProviders(supportLLMRouter.HasChatProvider); editionServices.RequireConfiguredProviders && len(issues) != 0 {
		fatalWithSentry("validate AI completion providers", errors.Join(issues...))
	}
	agentTierResolver := service.NewAgentModelTierResolver(modelCatalog, supportLLMRouter.HasChatProvider)
	if issues := agentTierResolver.ValidateSelectable(); editionServices.RequireConfiguredProviders && len(issues) != 0 {
		fatalWithSentry("validate agent model sizes", errors.Join(issues...))
	}
	supportLLMProvider := service.NewAICompletionService(supportLLMRouter, aiUsageService, completionRoutes).
		SetGovernance(aiActionRegistry, aiActionExecutionRepo).SetMetrics(metrics)
	supportInboxTriageService := service.NewSupportInboxTriageService(
		supportInboxService,
		supportConversationTriageRepo,
		supportConversationTriageEventRepo,
		supportTriageRuleRepo,
		supportInstallRepo,
		supportMailboxRepo,
		supportConversationRepo,
		supportMessageRepo,
		supportLLMProvider,
	)
	var decisionPolicies []service.SupportDecisionPolicy
	if cfg.SupportDecisionMode != "" && cfg.SupportDecisionMode != "off" && cfg.SupportDecisionPolicies != "" {
		if err := json.Unmarshal([]byte(cfg.SupportDecisionPolicies), &decisionPolicies); err != nil {
			fatalWithSentry("invalid support decision policies", err)
		}
	}
	decisionClient, err := service.NewSupportDecisionClient(service.SupportDecisionConfig{
		Mode: cfg.SupportDecisionMode, URL: cfg.SupportDecisionURL, Token: cfg.SupportDecisionToken,
		Timeout:      time.Duration(cfg.SupportDecisionTimeoutMS) * time.Millisecond,
		WorkspaceIDs: strings.Split(cfg.SupportDecisionWorkspaceIDs, ","), Policies: decisionPolicies,
	})
	if err != nil {
		fatalWithSentry("configure support decision client", err)
	}
	supportInboxTriageService.SetLocalDecisionClient(decisionClient)
	var supportJevService *service.SupportJevService
	var pmJevProvider decision.Provider
	if strings.TrimSpace(cfg.JevAPIKey) != "" {
		jevClient, jevErr := decision.NewJev(cfg.JevAPIKey, time.Duration(cfg.JevTimeoutMS)*time.Millisecond)
		if jevErr != nil {
			fatalWithSentry("configure Jev client", jevErr)
		}
		pmJevProvider = jevClient
		jevService, jevErr := service.NewSupportJevService(service.SupportJevConfig{
			ContextBudgets: cfg.JevContextBudgets,
			HandoffMode:    cfg.JevHandoffMode, FollowUpMode: cfg.JevFollowUpMode,
			HandoffThreshold: cfg.JevHandoffThreshold, FollowUpThreshold: cfg.JevFollowUpThreshold,
			RoutingMode: cfg.JevRoutingMode, TagsMode: cfg.JevTagsMode, WorkspaceIDs: strings.Split(cfg.JevWorkspaceIDs, ","),
			RoutingThreshold: cfg.JevRoutingThreshold, TagThreshold: cfg.JevTagThreshold, DailyLimit: cfg.JevDailyLimit,
			PriorityMode: cfg.JevPriorityMode, PriorityThreshold: cfg.JevPriorityThreshold,
		}, jevClient, repository.NewSupportJevRepository(db), repository.NewAIExecutionUsageRepository(db), supportTagService)
		if jevErr != nil {
			fatalWithSentry("configure support Jev", jevErr)
		}
		jevService.SetMetrics(metrics)
		supportInboxTriageService.SetJevService(jevService)
		supportJevService = jevService
	}
	supportTagJobs := service.NewSupportTagJobService(repository.NewSupportTagJobRepository(db), supportMessageRepo, supportConversationRepo, supportInstallRepo, supportJevService, editionServices.Entitlements)

	jevProductDecisions, jevProductErr := service.NewJevDecisionService(pmJevProvider, repository.NewJevDecisionRepository(db), repository.NewAIExecutionUsageRepository(db), cfg.JevProductPolicies, cfg.JevContextBudgets, strings.Split(cfg.JevWorkspaceIDs, ","))
	if jevProductErr != nil {
		fatalWithSentry("configure product decisions", jevProductErr)
	}
	jevProductDecisions.SetMetrics(metrics)
	supportInboxService.SetScreeningDecisions(jevProductDecisions)
	translationRoute := service.AICompletionRoute{Provider: "openrouter", Model: "openai/gpt-oss-120b", OpenRouterProvider: "cerebras/fp16"}
	supportInboxService.SetTranslations(repository.NewSupportTranslationRepository(db), supportLLMProvider, translationRoute, supportLLMRouter.HasChatProvider("openrouter")).
		SetTranslationProviderConfigured(supportLLMRouter.HasChatProvider("openrouter"))
	supportInboxService.SetTranslationMetrics(metrics)
	pmTriageService, pmTriageErr := service.NewPMTriageService(service.PMTriageConfig{
		ContextBudgets: cfg.JevContextBudgets,
		Mode:           cfg.JevPMMode, Threshold: cfg.JevPMThreshold, DailyLimit: cfg.JevPMDailyLimit,
		WorkspaceIDs: strings.Split(cfg.JevWorkspaceIDs, ","),
	}, pmJevProvider, repository.NewPMTriageRepository(db), repository.NewAIExecutionUsageRepository(db), pmTaskRepo, workspaceRepo, pmLabelRepo, supportInboxService)
	if pmTriageErr != nil {
		fatalWithSentry("configure PM Jev", pmTriageErr)
	}
	pmTriageService.SetMetrics(metrics)

	pmTaskService.SetTriageService(pmTriageService)
	supportInboxService.SetTriageService(supportInboxTriageService)

	slog.Info("startup: initializing GitHub App client")
	githubAppConfig, err := newGitHubAppConfigService(db, cfg)
	if err != nil {
		fatalWithSentry("failed to initialize github app client", err)
	}
	githubAppClient := githubapp.NewClientWithSource(githubAppConfig)
	var temporalClient tclient.Client
	temporalClient, err = tclient.Dial(temporalapp.BuildClientOptions(cfg))
	if err != nil {
		slog.Warn("Temporal unavailable", "address", cfg.TemporalAddress, "namespace", cfg.TemporalNamespace, "error", err)
	} else {
		defer temporalClient.Close()
		slog.Info("Temporal configured", "address", cfg.TemporalAddress, "namespace", cfg.TemporalNamespace)
	}
	runEngine := temporalapp.NewRunEngine(temporalClient, cfg.TemporalNamespace)

	gitService := service.NewGitService(
		gitIntegrationRepo,
		gitRepositoryRepo,
		taskGitLinkRepo,
		taskDeliveryTargetRepo,
		settingsRepo,
		workspaceRepo,
		orgRepo,
		pmTaskRepo,
		pmActivityService,
		wsPublisher,
		githubAppClient,
		cfg.AppBaseURL,
		cfg.GitHubAppSlug,
		cfg.JWTSecret,
	).
		SetEpicDeliveryDependencies(epicDeliveryTargetRepo, pmEpicRepo).
		SetGitLabDependencies(gitCredentialRepo, resolveGitOAuthEncryptionKey(cfg)).
		SetGitHubAppSource(githubAppConfig).
		SetGitHubInstallClaimEnabled(gitHubAppManifestEnabled)
	githubAppConfig.SetInstallRedirector(gitService).SetAppLookup(githubAppClient)
	pmTaskService.SetGitService(gitService)
	pmEpicService.SetGitService(gitService)
	var agentRuntimeClient *service.AgentRuntimeClient
	if strings.TrimSpace(cfg.AgentRuntimeBaseURL) != "" {
		agentRuntimeClient, err = service.NewAgentRuntimeClient(cfg.AgentRuntimeBaseURL, cfg.AgentRuntimeAppID, cfg.AgentRuntimeServiceToken, nil, cfg.AgentRuntimeEventProtocol)
		if err != nil {
			fatalWithSentry("failed to initialize agent runtime client", err)
		}
	}
	aiConnectionService, err := service.NewAIConnectionService(repository.NewAIConnectionRepository(db), modelCatalog, agentRuntimeClient, service.AIConnectionConfig{
		EncryptionKey: cfg.AIConnectionEncryptionKey, ChatGPTEnabled: cfg.ChatGPTConnectionsEnabled, ChatGPTClientID: cfg.ChatGPTClientID, AppID: cfg.AgentRuntimeAppID,
	})
	if err != nil {
		fatalWithSentry("failed to initialize AI connections", err)
	}
	// Re-map untouched standard profiles when shared connections change. The
	// customer-mode instance never seals keys; managed defaults are never bypassed.
	standardProfileRemapper, err := service.NewAIStandardProfiles(repository.NewAIStandardProfileRepository(db), "", "customer", nil)
	if err != nil {
		fatalWithSentry("failed to initialize standard AI profile re-mapping", err)
	}
	aiConnectionService.SetChangeObserver(standardProfileRemapper)
	aiProfileService := service.NewAIProfileService(repository.NewAIProfileRepository(db), aiConnectionService).SetAdmissionPolicy(editionServices.ConnectionPolicy).CheckRuntimeReadiness()
	// Knowledge embeddings: a server key serves every workspace; otherwise each
	// workspace's own OpenAI or OpenRouter connection does.
	embeddingResolver := service.NewWorkspaceEmbeddingResolver(service.WorkspaceEmbeddingResolverConfig{
		Server: supportEmbeddingProvider, ServerProvider: llm.SupportEmbeddingProviderName(cfg.OpenAIAPIKey, cfg.OpenRouterAPIKey),
		Model: cfg.OpenAIEmbeddingModel, Connections: aiConnectionService,
		Meter: aiUsageMeter, Registry: aiActionRegistry, Audit: aiActionExecutionRepo,
	})
	aiConnectionService.AddChangeObserver(embeddingResolver)
	supportEmbeddingProvider = embeddingResolver
	externalMCPService, err := service.NewExternalMCPService(
		externalMCPRepo,
		notificationService,
		service.ExternalMCPServiceConfig{
			Enabled:                cfg.ExternalMCPEnabled,
			EncryptionKey:          cfg.ExternalMCPEncryptionKey,
			AllowedHosts:           cfg.ExternalMCPAllowedHosts,
			OAuthRedirectURL:       cfg.ExternalMCPOAuthRedirectURL,
			AppBaseURL:             cfg.AppBaseURL,
			OAuthClientID:          cfg.ExternalMCPOAuthClientID,
			OAuthClientSecret:      cfg.ExternalMCPOAuthClientSecret,
			OAuthClientAuthMethod:  cfg.ExternalMCPOAuthClientAuthMethod,
			AllowInsecureLocalhost: cfg.ExternalMCPAllowInsecureLocalhost,
		},
	)
	if err != nil {
		fatalWithSentry("failed to initialize external MCP service", err)
	}
	agentService := service.NewAgentService(
		agentRepo,
		workspacePresetVersionRepo,
		agentRunRepo,
		agentRunMessageRepo,
		agentRunArtifactRepo,
		agentRunInteractionRepo,
		codingSessionStateSnapshotRepo,
		pmTaskRepo,
		pmTaskLinkRepo,
		pmEpicRepo,
		supportConversationRepo,
		supportMessageRepo,
		agentHandoffRepo,
		automationRuleRepo,
		supportInstallRepo,
		settingsRepo,
		docsSpaceRepo,
		docsDocumentRepo,
		docsContentRepo,
		docsVersionRepo,
		docsLinkRepo,
		gitService,
		pmTaskService,
		pmActivityService,
		wsPublisher,
	).SetModelProviderConfig(
		cfg.AnthropicAPIKey,
		cfg.OpenAIAPIKey,
		cfg.OpenRouterAPIKey).SetTriggerExecutionRepository(agentTriggerExecutionRepo).SetCommandBarPlanRepository(commandBarPlanRepo).SetWorkspaceRepository(workspaceRepo).SetUserRepository(userRepo).SetWorkspaceSkillStore(workspaceSkillRepo, s3Client).SetNotificationService(notificationService).SetAgentTemplateRepository(agentTemplateRepo).SetCRMRepositories(crmContactRepo, crmCompanyRepo, crmDealRepo).SetAgentDraftLLM(supportLLMProvider).SetModelTierResolver(agentTierResolver).SetAIUsageMeter(aiUsageMeter).SetAgentRuntimeLaunchEnabled(cfg.AgentRuntimeLaunchEnabled).
		SetCommandBarRunGroups(cfg.CommandBarRunGroupsEnabled, repository.NewCommandBarPlanRunGroupRepository(db))
	agentService.SetProductAnalyticsService(productAnalytics)
	if agentRuntimeClient != nil {
		agentService.SetAgentRuntimeClient(agentRuntimeClient)
	}
	agentService.SetExternalMCPService(externalMCPService)
	agentService.SetAIConnectionService(aiConnectionService).SetAIProfileService(aiProfileService)
	commandBarService := service.NewCommandBarService(agentService, commandBarPlanRepo, commandBarPlanDismissalRepo).
		SetWebsocketPublisher(wsPublisher)
	supportInboxService.SetConversationAgentRunner(agentService.RunConversationAgentAuto)
	supportInboxService.SetNotificationService(notificationService, workspaceRepo)
	supportInboxService.SetPushSenderService(pushSenderService)
	emailFallbackService.SetNotificationService(notificationService)
	emailFallbackService.SetPushSenderService(pushSenderService)

	// Automation Rule Engine — wired after agent + story services to break circular deps.
	ruleEngine := service.NewAutomationRuleEngine(
		automationRuleRepo,
		pmTaskRepo,
		pmWorkflowRepo,
		taskDeliveryTargetRepo,
		gitService,
		notificationService,
		pmActivityService,
		wsPublisher,
	)
	ruleEngine.SetJevDecisions(jevProductDecisions)
	ruleEngine.SetAgentService(agentService)
	ruleEngine.SetTaskService(pmTaskService)
	ruleEngine.SetHealthObserver(automationHealthService)
	ruleEngine.SetTriggerExecutionRepository(agentTriggerExecutionRepo)
	ruleEngine.SetRunEngine(runEngine)
	gitService.SetRuleEngine(ruleEngine)
	pmTaskService.SetRuleEngine(ruleEngine)
	pmTaskService.SetAgentService(agentService)
	pmEpicService.SetAgentService(agentService)
	pmTaskService.SetRecurringService(pmRecurringTemplateService)
	pmRecurringTemplateService.SetTaskService(pmTaskService)
	agentService.SetRuleEngine(ruleEngine)
	agentService.SetWorkflowService(pmWorkflowService)
	agentService.SetPMSprintService(pmSprintService)
	agentService.SetPMObjectiveService(pmObjectiveService)
	pmRecurringTemplateService.SetTemporalClient(temporalClient)
	pmImportService.SetTemporalClient(temporalClient)

	slog.Info("startup: backfilling built-in agents for existing workspaces")
	if err := agentService.EnsureSystemTemplates(context.Background()); err != nil {
		fatalWithSentry("failed to seed system agent templates", err)
	}
	workspaceIDs, err := workspaceRepo.ListIDs(context.Background())
	if err != nil {
		fatalWithSentry("failed to list workspaces for built-in agent backfill", err)
	}
	seeded := 0
	for _, workspaceID := range workspaceIDs {
		if err := agentService.SeedWorkspaceDefaults(context.Background(), workspaceID, ""); err != nil {
			fatalWithSentry("failed to backfill built-in agents", fmt.Errorf("workspace %s: %w", workspaceID, err))
		}
		seeded++
	}
	slog.Info("startup: built-in agent backfill complete", "workspaces_processed", seeded)

	// Log orchestration availability.
	if cfg.AnthropicAPIKey != "" {
		slog.Info("Anthropic API configured — orchestration enabled")
	} else {
		slog.Info("Anthropic API not configured — orchestration disabled")
	}

	// Every product-owned direct completion shares the validated route registry.
	var llmProvider llm.Provider = supportLLMProvider

	docsSpaceService := service.NewDocsSpaceService(docsSpaceRepo, wsPublisher)
	docsAPIReferenceService := service.NewDocsAPIReferenceService(docsAPIReferenceRepo, docsSpaceRepo)
	docsCollectionService := service.NewDocsCollectionService(docsCollectionRepo, docsSpaceRepo, wsPublisher, cfg.DocsOrderingUseSortKey)
	docsDocumentService := service.NewDocsDocumentService(docsDocumentRepo, docsSpaceRepo, wsPublisher, cfg.DocsOrderingUseSortKey)
	docsDocumentService.SetProductAnalyticsService(productAnalytics)
	docsDocumentService.SetRuleEngine(ruleEngine)
	docsContentService := service.NewDocsContentService(docsContentRepo, docsDocumentRepo, wsPublisher)
	docsContentService.SetMentionNotificationDependencies(notificationService, workspaceRepo)
	docsContentService.SetAgentMentionDependencies(agentService)
	docsBlockService := service.NewDocsBlockService(docsBlockRepo, docsContentService, docsDocumentRepo)
	docsBlockService.SetActivityService(pmActivityService)
	docsSearchService := service.NewDocsSearchService(docsSearchRepo)
	docsAISectionService := service.NewDocsAISectionService(
		docsAISectionCandidateRepo,
		docsBlockRepo,
		docsBlockService,
		docsDocumentRepo,
		agentService,
	)
	docsAISectionService.SetRuleEngine(ruleEngine)
	docsAISectionService.SetActivityService(pmActivityService)
	docsVersionService := service.NewDocsVersionService(docsVersionRepo, docsContentRepo, docsDocumentRepo, wsPublisher)
	docsChangeProposalService := service.NewDocsChangeProposalService(docsChangeProposalRepo, docsDocumentRepo, docsContentService, docsBlockService, docsVersionService, wsPublisher)
	docsChangeProposalService.SetFlowAccess(authzService)
	docsReferencesService := service.NewDocsReferencesService(docsLinkRepo, docsBlockRepo, docsDocumentRepo, pmCommentService, agentService)
	var docsEntityReferenceResolverService *service.DocsEntityReferenceResolverService
	pmImportService.SetDocsImportDependencies(docsDocumentService, docsContentService)
	docsLinkService := service.NewDocsLinkService(docsLinkRepo, pmTaskRepo, docsDocumentRepo, wsPublisher)
	docsHelpcenterService := service.NewDocsHelpcenterService(docsHelpcenterRepo, docsHelpcenterPublicationRepo, docsDocumentRepo, docsContentRepo, docsSpaceRepo, docsCollectionRepo, docsRedirectRepo, s3Client, wsPublisher)
	docsHelpcenterService.SetSearchRepository(docsHelpcenterSearchRepo)
	docsHelpcenterService.SetPublicationArtifactDependencies(agentRunArtifactRepo, s3Client)
	// Custom domains serve only after ownership (TXT) and DNS (CNAME) checks.
	if cfg.HelpcenterCustomDomainTarget != "" {
		docsHelpcenterService.SetCustomDomainVerification(cfg.HelpcenterCustomDomainTarget, nil, notificationService, settingsRepo)
	}
	docsHelpcenterService.SetPublicationAttachmentRepository(pmAttachmentRepo)
	tlsAskService := service.NewTLSAskService(docsHelpcenterRepo, cfg.TLSAskExtraAllowedDomains)

	// Tiered cache for hot public help-center reads. L1 is an in-process LRU;
	// L2 is Redis when available so cache entries survive pod restarts and
	// invalidations fan out across pods via pub/sub.
	hcL1 := cache.NewLRU(2048)
	var hcCache cache.Cache = hcL1
	if redisClient != nil {
		// Public help-center reads must fail open when the shared remote cache is
		// degraded. Use a dedicated client with bounded retries/timeouts so an
		// L2 miss or write can never hold a page response for many seconds.
		hcRedisOpts := *redisClient.Options()
		hcRedisOpts.DialTimeout = 500 * time.Millisecond
		hcRedisOpts.ReadTimeout = 250 * time.Millisecond
		hcRedisOpts.WriteTimeout = 250 * time.Millisecond
		hcRedisOpts.PoolTimeout = 500 * time.Millisecond
		hcRedisOpts.MaxRetries = -1
		hcRedisClient := redis.NewClient(&hcRedisOpts)
		hcL2 := cache.NewRedis(hcRedisClient, "hc")
		tiered := cache.NewTiered(cache.TieredConfig{
			L1:      hcL1,
			L2:      hcL2,
			Redis:   hcRedisClient,
			Channel: "cache:hc:invalidate",
			PodID:   podID,
			L1TTL:   60 * time.Second,
		})
		tiered.StartInvalidationSubscriber(context.Background())
		hcCache = tiered
		slog.Info("help-center cache: tiered L1+L2 (Redis) enabled")
	} else {
		slog.Info("help-center cache: L1-only (no Redis) — single-pod consistency only")
	}
	docsHelpcenterService.SetHelpcenterCache(hcCache)
	docsHelpcenterTranslationService := service.NewDocsHelpcenterTranslationService(docsHelpcenterTranslationRepo, docsHelpcenterRepo, docsHelpcenterPublicationRepo, docsRedirectRepo, docsDocumentRepo, docsContentRepo, docsSpaceRepo, docsCollectionRepo, llmProvider)
	docsHelpcenterTranslationService.SetSearchRepository(docsHelpcenterSearchRepo)
	docsHelpcenterTranslationService.SetPublicationArtifactDependencies(agentRunArtifactRepo, s3Client)
	docsHelpcenterTranslationService.SetPublicationAttachmentRepository(pmAttachmentRepo)
	docsImportService := service.NewDocsImportService(
		docsImportRepo,
		docsSpaceService,
		docsCollectionService,
		docsDocumentService,
		docsContentService,
		docsHelpcenterService,
		docsRedirectRepo,
		s3Client,
		supportLLMProvider,
		service.DocsImportAIConversionConfig{
			Enabled:      cfg.DocsImportAIConversionEnabled,
			Provider:     cfg.DocsImportAIConversionProvider,
			Model:        cfg.DocsImportAIConversionModel,
			ArticleLimit: cfg.DocsImportAIConversionArticleLimit,
		},
	).SetTemporalClient(temporalClient, resolvePMImportEncryptionKey(cfg)).SetIntercomBaseURL(cfg.IntercomAPIBaseURL)
	docsSpaceService.SetTranslationService(docsHelpcenterTranslationService)
	docsSpaceService.SetHelpcenterSync(docsHelpcenterService)
	docsCollectionService.SetTranslationService(docsHelpcenterTranslationService)
	docsDocumentService.SetTranslationService(docsHelpcenterTranslationService)
	docsContentService.SetTranslationService(docsHelpcenterTranslationService)
	docsHelpcenterService.SetTranslationService(docsHelpcenterTranslationService)
	docsHelpcenterTranslationService.SetHelpcenterCacheInvalidator(docsHelpcenterService.InvalidateHelpcenterCacheForWorkspace)
	go runStartupHelpcenterMirrorBackfill(docsHelpcenterTranslationService, docsHelpcenterService, redisClient, podID)
	docsDocumentService.SetHelpcenterService(docsHelpcenterService)
	docsDeletionDeps := service.DocsDocumentDeletionDependencies{
		ContentRepo:     docsContentRepo,
		BlockRepo:       docsBlockRepo,
		VersionRepo:     docsVersionRepo,
		LinkRepo:        docsLinkRepo,
		ChunkRepo:       docsChunkRepo,
		HelpcenterRepo:  docsHelpcenterRepo,
		PublicationRepo: docsHelpcenterPublicationRepo,
		SearchRepo:      docsHelpcenterSearchRepo,
		TranslationRepo: docsHelpcenterTranslationRepo,
	}
	if s3Client != nil {
		docsDeletionDeps.AssetStore = s3Client
	}
	if cleanupEnqueuer := service.NewTemporalDocsAssetCleanupEnqueuer(temporalClient); cleanupEnqueuer != nil {
		docsDeletionDeps.CleanupEnqueuer = cleanupEnqueuer
	}
	docsDocumentService.SetDeletionDependencies(docsDeletionDeps)
	docsCollectionService.SetPermanentDeleteDependencies(docsDocumentRepo, docsDocumentService, docsHelpcenterTranslationRepo)
	docsCollectionService.SetHelpcenterRepository(docsHelpcenterRepo)
	docsSpaceService.SetPermanentDeleteDependencies(docsCollectionRepo, docsDocumentRepo, docsDocumentService, docsHelpcenterTranslationRepo)
	docsSpaceService.SetHelpcenterRepository(docsHelpcenterRepo)
	docsSpaceService.SetAPIReferenceRepository(docsAPIReferenceRepo)
	contentCrawler := crawler.NewSmartCrawler(
		cfg.CrawlerMode,
		cfg.CloudflareAccountID,
		cfg.CloudflareAPIToken,
		cfg.CloudflareAPIBaseURL,
		cfg.CrawlerProxyURLs,
		slog.Default(),
	)
	docsEmbeddingService := service.NewDocsEmbeddingServiceWithCollections(
		docsChunkRepo,
		docsBlockRepo,
		agentKnowledgeSourceRepo,
		docsContentRepo,
		docsSpaceRepo,
		docsCollectionRepo,
		docsHelpcenterRepo,
		docsDocumentRepo,
		supportEmbeddingProvider,
		cfg.OpenAIEmbeddingModel,
		runEngine,
	)
	docsImportService.SetSpaceIndexer(docsEmbeddingService)
	agentKnowledgeSourceService := service.NewAgentKnowledgeSourceServiceWithScopes(agentKnowledgeSourceRepo, docsSpaceRepo, docsCollectionRepo, docsDocumentRepo, docsEmbeddingService)
	supportContentSyncService := service.NewSupportContentSyncService(
		supportContentSourceRepo,
		supportContentPageRepo,
		supportContentChunkRepo,
		supportEmbeddingProvider,
		cfg.OpenAIEmbeddingModel,
		contentCrawler,
		s3Client,
		runEngine,
	)
	embeddingResolver.SetBackfiller(service.NewKnowledgeEmbeddingBackfill(docsEmbeddingService, supportContentSyncService))
	supportContentSourceService := service.NewSupportContentSourceService(
		supportContentSourceRepo,
		agentRepo,
		agentContentSourceRepo,
		supportContentPageRepo,
		supportContentChunkRepo,
		supportContentSyncService,
		s3Client,
	)
	agentContentSourceService := service.NewAgentContentSourceService(
		agentContentSourceRepo,
		agentRepo,
		supportContentSourceRepo,
		supportContentSyncService,
	)
	curatedGuidanceService := service.NewCuratedGuidanceService(
		curatedGuidanceRepo,
		agentRepo,
		supportEmbeddingProvider,
		cfg.OpenAIEmbeddingModel,
	)

	crmContactService := service.NewCRMContactService(crmContactRepo).SetNotificationService(notificationService).
		SetIdentitySync(crmActivityRepo, wsPublisher).
		SetTimelineRepository(crmCompanyTimelineRepo)
	crmCompanyService := service.NewCRMCompanyService(crmCompanyRepo).SetNotificationService(notificationService).
		SetTimelineRepository(crmCompanyTimelineRepo)
	crmContactService.SetProductAnalyticsService(productAnalytics)
	crmCompanyService.SetProductAnalyticsService(productAnalytics)
	crmContactService.SetBehaviorProfiles(crmBehaviorProfileRepo)
	crmCompanyService.SetBehaviorProfiles(crmBehaviorProfileRepo)
	customFieldService := service.NewCustomFieldService(repository.NewCustomFieldRepository(db))
	supportRequestTypeService := service.NewSupportRequestTypeService(repository.NewSupportRequestTypeRepository(db), customFieldService, supportMailboxRepo)
	supportInboxService.SetRequestTypes(supportRequestTypeService, customFieldService)
	crmContactService.SetCustomFieldService(customFieldService)
	crmCompanyService.SetCustomFieldService(customFieldService)
	crmFieldCatalogService := service.NewCRMFieldCatalogService(crmCompanyRepo, crmContactService, crmBehaviorProfileRepo)
	crmFieldCatalogService.SetCustomFieldService(customFieldService)
	crmDealService := service.NewCRMDealService(crmDealRepo, crmAssociationRepo).SetNotificationService(notificationService).
		SetActivityService(pmActivityService).
		SetTimelineRepository(crmCompanyTimelineRepo)
	crmDealService.SetProductAnalyticsService(productAnalytics)
	crmAssociationService := service.NewCRMAssociationService(crmAssociationRepo)
	associationsService := service.NewAssociationsService(crmAssociationRepo, crmContactRepo, workspaceRepo, pmTaskLinkRepo, pmTaskRepo, supportConversationRepo, docsLinkRepo, docsDocumentRepo)
	pmTriageHandler := handler.NewPMTriageHandler(pmTriageService)
	pmTriageHandler.SetReviewer(service.NewPMTriageReviewService(pmTriageService, pmTaskService, associationsService))
	crmActivityService := service.NewCRMActivityService(crmActivityRepo).SetNotificationService(notificationService)
	crmImportService := service.NewCRMImportService(crmImportRepo, crmContactRepo, crmCompanyRepo, crmDealRepo).SetDealService(crmDealService)

	// Gmail OAuth + encryption setup.
	gmailOAuth := oauth.NewGmailOAuthClient(cfg.GmailClientID, cfg.GmailClientSecret, cfg.GmailOAuthRedirectURL)
	var encryptionKey []byte
	if cfg.CRMEncryptionKey != "" {
		var err error
		encryptionKey, err = hex.DecodeString(cfg.CRMEncryptionKey)
		if err != nil {
			slog.Warn("invalid CRM_ENCRYPTION_KEY (must be hex-encoded)", "error", err)
		}
	}
	gmailSyncClient := syncpkg.NewGmailSyncClient(gmailOAuth, crmEmailRepo, encryptionKey)
	if gmailOAuth != nil {
		slog.Info("Gmail OAuth configured")
	} else {
		slog.Info("Gmail OAuth not configured — email sync disabled")
	}

	crmSummaryService := service.NewCRMSummaryService(crmSummaryRepo, crmContactRepo, crmCompanyRepo, crmDealRepo, crmAssociationRepo, crmSignalRepo, crmEmailRepo, llmProvider, temporalClient).
		SetCompanyEvidenceRepositories(crmCompanyTimelineRepo, pmTaskRepo, supportConversationRepo)
	crmContactService.SetCompanySummaryRefresh(crmSummaryService)
	crmCompanyService.SetCompanySummaryRefresh(crmSummaryService)
	crmDealService.SetCompanySummaryRefresh(crmSummaryService)
	crmAssociationService.SetCompanySummaryRefresh(crmSummaryService)
	crmAssociationService.SetConversationTaskLinkRecorder(supportInboxService)
	crmActivityService.SetCompanySummaryRefresh(crmSummaryService)
	pmActivityService.SetCompanySummaryRefresh(crmSummaryService)
	pmTaskInsightsService := service.NewPMTaskInsightsService(pmTaskInsightsRepo, pmTaskRepo, pmCommentRepo, pmActivityRepo, agentRunRepo, agentRepo, taskGitLinkRepo, pmChecklistItemRepo, llmProvider)
	crmEmailService := service.NewCRMEmailService(crmEmailRepo, crmContactRepo, workspaceRepo, crmEmailSyncSettingsRepo, gmailOAuth, encryptionKey, gmailSyncClient, temporalClient, crmSummaryService)
	crmEmailService.SetSupportInbox(supportInboxService)
	crmEmailService.SetAttachmentStorage(crmEmailAttachmentRepo, s3Client)
	go func() {
		cleanup := func() {
			if err := crmEmailService.CleanupStaleAttachments(context.Background()); err != nil {
				slog.Error("failed to clean stale CRM email attachments", "error", err)
			}
		}
		cleanup()
		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for range ticker.C {
			cleanup()
		}
	}()
	crmCalendarService := service.NewCRMCalendarService(crmCalendarRepo).
		SetCompanySummaryRefresh(crmSummaryService).
		SetSignalDetection(crmsignal.NewTemporalStarter(temporalClient, temporalapp.QueueAutomation), crmSignalRepo)
	crmEnrichmentService := service.NewCRMEnrichmentService(crmEnrichmentRepo, crmContactRepo, crmCompanyRepo, crmAssociationRepo).
		SetActivityRepository(crmActivityRepo).
		SetWebsocketPublisher(wsPublisher).
		SetCompanySummaryRefresh(crmSummaryService)
	crmSignalService := service.NewCRMSignalService(crmSignalRepo, crmSummaryService).
		SetHealthScoreDependencies(crmDealRepo).
		SetActivationDependencies(notificationService)
	crmContactService.SetMotionSignalRefresher(crmSignalService)
	crmCompanyService.SetMotionSignalRefresher(crmSignalService)
	crmDealService.SetMotionSignalReconciler(crmSignalService)
	crmSuggestionService := service.NewCRMSuggestionService(crmSuggestionRepo, crmDealRepo, crmAssociationRepo).SetDealService(crmDealService)
	crmWritingProfileService := service.NewCRMWritingProfileService(crmWritingProfileRepo)
	meetingProviderHTTPClient := &http.Client{Timeout: 45 * time.Second}
	recallMeetingProvider := meetingcapture.NewRecallProvider(meetingcapture.RecallConfig{
		BaseURL:       cfg.RecallBaseURL,
		APIKey:        cfg.RecallAPIKey,
		WebhookSecret: cfg.RecallWebhookSecret,
		HTTPClient:    meetingProviderHTTPClient,
	})
	vexaMeetingProvider := meetingcapture.NewVexaProvider(meetingcapture.VexaConfig{
		BaseURL:       cfg.VexaBaseURL,
		APIKey:        cfg.VexaAPIKey,
		WebhookSecret: cfg.VexaWebhookSecret,
		HTTPClient:    meetingProviderHTTPClient,
	})
	crmMeetingService := service.NewCRMMeetingService(
		crmMeetingRepo,
		crmAssociationRepo,
		pmTaskService,
		recallMeetingProvider,
		vexaMeetingProvider,
	).SetCaptureProvider(cfg.CRMMeetingCaptureProvider).
		SetProcessingRunner(service.NewTemporalMeetingProcessingRunner(temporalClient)).
		SetAIUsageMeter(aiUsageMeter).
		SetCaptureScheduler(service.NewTemporalMeetingCaptureScheduler(temporalClient)).
		SetCalendarIntegration(crmCalendarRepo, crmEmailRepo)
	if s3Client != nil {
		crmMeetingService.SetRecordingStore(s3Client)
	}
	crmSearchService := service.NewCRMSearchService(crmContactRepo, crmCompanyRepo, crmDealRepo)
	commandService := service.NewInternalCommandService(
		agentService,
		pmTaskService,
		crmDealService,
		crmActivityService,
		docsContentService,
		docsLinkService,
		pmTaskRepo,
		pmTaskLinkRepo,
	)
	commandService.SetPMAutomationService(pmAutomationService)
	commandService.SetPMLabelService(pmLabelService)
	commandService.SetTaskFileStore(s3Client)
	commandService.SetPMCommentService(pmCommentService)
	commandService.SetPMOperationalServices(workspaceRepo, pmEpicService, pmSprintService, pmObjectiveService, pmWorkflowService, pmChecklistItemService)
	commandService.SetGitService(gitService)
	commandService.SetSettingsRepository(settingsRepo)
	commandService.SetCRMEnrichmentService(crmEnrichmentService)
	commandService.SetDocsCreateDependencies(docsDocumentService, docsContentRepo)
	commandService.SetDocsOrganizationServices(docsSpaceService, docsCollectionService)
	commandService.SetDocsBlockService(docsBlockService)
	commandService.SetSupportDependencies(supportMessageRepo, supportConversationRepo, wsPublisher)
	commandService.SetSupportAttachmentService(supportAttachmentService)
	commandService.SetAttachmentMediaAnalyzer(supportLLMProvider)
	commandService.SetSupportOperationalServices(supportInboxService, supportTagService)
	commandService.SetCRMReadServices(crmContactService, crmSignalService)
	commandService.SetCRMOperationalServices(crmCompanyService, crmAssociationService)
	commandService.SetCRMFieldCatalog(crmFieldCatalogService)
	commandService.SetWorkspaceSearchServices(searchService, crmSearchService, supportInboxService)
	commandService.SetDocsSearchRepository(docsSearchRepo)
	commandService.SetDocsChangeProposalService(docsChangeProposalService)
	commandService.SetAgentRunDependencies(agentRunRepo, agentRunArtifactRepo)
	commandService.SetImageTools(service.NewAgentImageService(service.AgentImageConfig{
		ServerOpenAIKey: cfg.OpenAIAPIKey, ServerOpenAIBaseURL: cfg.OpenAIBaseURL,
		// Only Community (no edition connection policy) may fund images from the server key.
		AllowServerKey: editionServices.ConnectionPolicy == nil,
	}, aiConnectionService, agentRunArtifactRepo, s3Client, pmAttachmentService, aiActionRegistry, aiActionExecutionRepo))
	commandService.SetDockActionProposalRepository(dockActionProposalRepo)
	commandService.SetReleaseFactsProvider(service.NewReleaseFactsService(
		gitIntegrationRepo,
		gitRepositoryRepo,
		pmTaskRepo,
		taskGitLinkRepo,
		pmCommentRepo,
		docsLinkRepo,
		docsDocumentRepo,
		docsContentRepo,
		workspaceRepo,
		githubAppClient,
	))
	commandBarService.SetInternalCommandService(commandService).
		SetReadOnlyDataServices(docsDocumentService, crmDealService, crmContactService, crmCompanyService)
	ruleEngine.SetCommandService(commandService)
	agentRuntimeHostService := service.NewAgentRuntimeHostService(
		cfg.AgentRuntimeAppID,
		agentRunRepo,
		workspaceRepo,
		pmTaskRepo,
		pmEpicRepo,
		supportConversationRepo,
		docsDocumentRepo,
		crmContactRepo,
		crmCompanyRepo,
		crmDealRepo,
		commandService,
		gitService,
	).SetPMSprintService(pmSprintService).
		SetPMObjectiveService(pmObjectiveService).
		SetAgentRepository(agentRepo).
		SetBrowserAssetStore(agentRunArtifactRepo, s3Client).
		SetWorkspaceSkillStore(workspaceSkillRepo, s3Client)
	// External A2A agents stay unavailable (HTTP 503) without an encryption key.
	externalA2APublicAPI := cfg.PublicAPIBaseURL
	for _, candidate := range []string{cfg.CLIPublicBaseURL, cfg.AppBaseURL} {
		if strings.TrimSpace(externalA2APublicAPI) == "" {
			externalA2APublicAPI = candidate
		}
	}
	externalA2AService, err := service.NewExternalA2AService(
		repository.NewExternalA2ARepository(db),
		agentService,
		service.ExternalA2AServiceConfig{
			EncryptionKey:       cfg.ExternalA2AEncryptionKey,
			AllowedPrivateHosts: cfg.ExternalA2AAllowedPrivateHosts,
			PublicAPIBaseURL:    externalA2APublicAPI,
		},
	)
	if err != nil {
		fatalWithSentry("failed to initialize external A2A agent service", err)
	}
	externalA2AService.SetTaskCollaborators(pmCommentService, pmAttachmentService)
	if externalA2AService.Enabled() {
		pmCommentService.SetTaskCommentRouter(externalA2AService)
		agentRuntimeHostService.SetExternalA2AService(externalA2AService)
	}
	var agentRuntimeProjectionService *service.AgentRuntimeProjectionService
	var runFinalizers *service.AgentRunFinalizerService
	if strings.TrimSpace(cfg.AgentRuntimeBaseURL) != "" {
		runFinalizers = service.NewAgentRunFinalizerService(
			agentRunRepo,
			agentRepo,
			pmTaskRepo,
			pmEpicRepo,
			supportConversationRepo,
			supportMessageRepo,
			ruleEngine,
			wsPublisher,
		).SetRepositoryDeliveryService(gitService).SetCommandBarPlanAdvancer(agentService)
		runFinalizers.SetProductAnalyticsService(productAnalytics)
		agentRuntimeProjectionService = service.NewAgentRuntimeProjectionService(agentRunRepo, cfg.AgentRuntimeAppID).
			SetEventProtocol(cfg.AgentRuntimeEventProtocol).
			SetOverageDependencies(agentRepo, aiUsageMeter, agentRuntimeClient).
			SetTranscriptRepositories(agentRunMessageRepo, agentRunArtifactRepo, agentRunInteractionRepo).
			SetAttentionNotifier(notificationService).
			SetNotificationRules(automationRuleRepo).
			SetCodingSessionSnapshotRepository(codingSessionStateSnapshotRepo).
			SetWebSocketPublisher(agentRuntimeProjectionPublisher).
			SetRunFinalizers(runFinalizers)
		if externalA2AService.Enabled() {
			agentRuntimeProjectionService.SetExternalA2AProjector(externalA2AService)
		}
		agentService.SetAgentRuntimeProjectionService(agentRuntimeProjectionService)
	}
	agentRuntimeProjectionCancel := context.CancelFunc(func() {})
	var projectionCtx context.Context
	if agentRuntimeProjectionService != nil {
		projectionCtx, agentRuntimeProjectionCancel = context.WithCancel(context.Background())
		projectionLeader := coordination.NewPostgresLeader(sqlDB, coordination.PostgresLeaderOptions{
			Name: fmt.Sprintf(
				"agent-runtime-projection:%s:%s",
				cfg.AgentRuntimeAppID,
				cfg.AgentRuntimeEventProtocol,
			),
			InstanceID: realtimeInstanceID,
		})
		go func() {
			err := projectionLeader.Run(projectionCtx, func(leaderCtx context.Context) error {
				group, groupCtx := errgroup.WithContext(leaderCtx)
				group.Go(func() error {
					err := agentRuntimeProjectionService.StartNATSConsumer(groupCtx, jetstream)
					if err == nil && groupCtx.Err() == nil {
						return errors.New("agent runtime projection consumer exited unexpectedly")
					}
					return err
				})
				if cfg.CommandBarRunGroupsEnabled {
					group.Go(func() error {
						return agentService.StartCommandBarRunGroupConsumer(groupCtx, 2*time.Second)
					})
				}
				group.Go(func() error {
					return agentRuntimeProjectionService.StartReconciliationSweep(
						groupCtx,
						time.Minute,
						2*time.Minute,
						50,
					)
				})
				return group.Wait()
			})
			if err != nil && !errors.Is(err, context.Canceled) {
				slog.Error("agent runtime projection leadership stopped", "error", err)
			}
		}()
		// Self-healing backstop for command-bar plan advancement: the
		// projection finalizer advances plans on terminal run events; this
		// sweep re-kicks plans that stall between events (replaces the
		// retired CommandBarPlanWorkflow watchdog timer).
		go func() {
			if err := agentService.StartCommandBarPlanSweep(projectionCtx, time.Minute, 3*time.Minute, 50); err != nil {
				slog.Error("command bar plan sweep stopped", "error", err)
			}
		}()
	}

	signalDetectionService := service.NewSignalDetectionService(llmProvider, crmSignalRepo, crmSummaryService).
		SetHealthScoreRefresh(crmSignalService)
	crmSummaryService.SetIntelligenceDependencies(signalDetectionService, crmActivityRepo, supportMessageRepo)
	crmActivityService.SetSignalDetection(crmsignal.NewTemporalStarter(temporalClient, temporalapp.QueueAutomation), crmSignalRepo)
	dealAutomationService := service.NewDealAutomationService(llmProvider, crmDealRepo, crmSignalRepo, crmSuggestionRepo, crmContactRepo, crmAssociationRepo, crmAutonomyRepo).SetDealService(crmDealService)
	_ = signalDetectionService // Used by Temporal workers

	// AI Support Agent — wire SupportAIService with LLM provider and JetStream.
	supportAIService := service.NewSupportAIService(
		supportLLMProvider, supportEmbeddingProvider, cfg.OpenAIEmbeddingModel, docsChunkRepo,
		agentKnowledgeSourceRepo, supportContentChunkRepo, agentContentSourceRepo, aiMessageProcessingRepo,
		supportConversationRepo, supportMessageRepo, supportAttachmentRepo,
		agentRepo, agentHandoffRepo, supportInstallRepo,
		wsPublisher, jetstream, redisClient, db,
		cfg.QueryExpansionModel, cfg.QueryExpansionProvider,
	)
	supportAIService.SetQueryExpansionTimeout(time.Duration(cfg.QueryExpansionTimeoutMS) * time.Millisecond)
	supportAIService.SetSupportRoutingDependencies(workspaceRepo, wsHub.Presence, supportTeammateStatusOverrideRepo)
	supportAIService.SetSupportAvailabilitySources(supportResponderDirectory, supportSessionRepo)
	supportAIService.SetCustomerNoticeTranslator(supportInboxService)
	supportAIService.SetMailboxRepository(supportMailboxRepo)
	supportAIService.SetTriageService(supportInboxTriageService)
	supportAIService.SetLinkPreviewService(supportLinkPreviewService)
	supportAIService.SetPortalReplyNotifier(emailFallbackService)
	supportTeamReplyService := service.NewSupportTeamReplyService(cfg.JWTSecret, cfg.AppBaseURL, supportConversationRepo, workspaceRepo, supportInboxService, supportAIService)
	emailFallbackService.SetTeamReplyLinks(supportTeamReplyService)
	supportAIService.SetCuratedGuidanceRepository(curatedGuidanceRepo)
	if reranker := service.NewHTTPSupportKnowledgeReranker(cfg.SupportRerankerURL, cfg.SupportRerankerModel, cfg.SupportRerankerAPIKey); reranker != nil {
		supportAIService.SetKnowledgeReranker(service.NewGovernedSupportKnowledgeReranker(reranker, aiActionRegistry, aiActionExecutionRepo))
	}
	supportInboxService.SetSupportAIService(supportAIService)

	// Coverage telemetry: repos → services → async recorder → inject into hot-path services.
	supportEventRepo := repository.NewSupportEventRepository(db)
	supportCoverageRepo := repository.NewSupportCoverageRepository(db)
	supportCoverageAnalysisRepo := repository.NewSupportCoverageAnalysisRepository(db)
	supportCoverageV2Repo := repository.NewCoverageV2Repository(db)
	coverageV2Mode := strings.TrimSpace(os.Getenv("SUPPORT_COVERAGE_V2_MODE"))
	if coverageV2Mode == "" {
		coverageV2Mode = string(service.CoverageRolloutDisabled)
	}
	supportCoverageRolloutPolicy, err := service.NewCoverageRolloutPolicy(coverageV2Mode, os.Getenv("SUPPORT_COVERAGE_V2_WORKSPACE_MODES"))
	if err != nil {
		fatalWithSentry("invalid coverage v2 rollout policy", err)
	}
	supportCoverageService := service.NewSupportCoverageService(supportCoverageRepo)
	supportCoverageService.SetImprovementAccess(authzService, docsSpaceService, docsHelpcenterService)
	commandService.SetSupportCoverageService(supportCoverageService)
	agentRuntimeHostService.SetSupportCoverageService(supportCoverageService)
	agentRuntimeHostService.SetSupportTeamAvailability(supportAIService)
	if runFinalizers != nil {
		runFinalizers.SetSupportCoverageService(supportCoverageService)
	}
	agentService.SetSupportCoverageService(supportCoverageService)
	supportCoverageService.SetDocsBlockService(docsBlockService)
	supportCoverageService.SetTemporalClient(temporalClient)
	supportCoverageKnowledgeMatcher := service.NewCoverageKnowledgeMatcher(docsChunkRepo, supportContentChunkRepo, coverageEmbeddingProvider, cfg.OpenAIEmbeddingModel)
	supportCoverageClusterRebuildService := service.NewSupportCoverageClusterRebuildService(supportCoverageRepo, coverageEmbeddingProvider, cfg.OpenAIEmbeddingModel)
	supportCoverageDailyAnalyzer := service.NewSupportCoverageDailyAnalyzer(llmProvider, cfg.CRMLLMProvider, cfg.CRMLLMModel).
		SetCoverageRepositories(supportCoverageRepo, supportCoverageAnalysisRepo).
		SetCoverageV2Repository(supportCoverageV2Repo).
		SetCoverageRolloutPolicy(supportCoverageRolloutPolicy).
		SetEmbeddingProvider(coverageEmbeddingProvider, cfg.OpenAIEmbeddingModel).
		SetConversationRepositories(supportConversationRepo, supportMessageRepo).
		SetKnowledgeMatcher(supportCoverageKnowledgeMatcher, docsSpaceRepo, supportContentSourceRepo).
		SetTemporalClient(temporalClient)
	supportCoverageDailyAnalyzer.SetJevDecisions(jevProductDecisions)
	supportCoverageClusterRebuildService.SetNeedJudge(llmProvider)
	commandService.SetJevDecisions(jevProductDecisions)
	supportCoverageTraceService := service.NewSupportCoverageRetrievalTraceService(supportCoverageAnalysisRepo)
	supportEventService := service.NewSupportEventService(supportEventRepo, supportCoverageService).
		SetCoverageV2Repository(supportCoverageV2Repo).
		SetCoverageRolloutPolicy(supportCoverageRolloutPolicy).
		SetCompanySummaryRefresh(crmSummaryService).
		SetSignalDetection(supportMessageRepo, supportConversationRepo, crmsignal.NewTemporalStarter(temporalClient, temporalapp.QueueAutomation))
	supportEventRecorder := service.NewSupportEventAsyncRecorder(supportEventService, 250)
	supportAIService.SetSupportEventRecorder(supportEventRecorder)
	supportAIService.SetSupportAIRetrievalTraceRecorder(supportCoverageTraceService)
	supportInboxService.SetSupportEventRecorder(supportEventRecorder)
	// search_knowledge runtime tool: agent-scoped knowledge search for
	// support chat runs, executed in this process (full retrieval wiring
	// including curated guidance and the reranker).
	supportRunEvidenceRepo := repository.NewSupportRunEvidenceRepository(db)
	commandService.SetSupportKnowledgeDependencies(supportAIService, supportRunEvidenceRepo)
	commandService.SetSupportReplyDependencies(supportAIService, aiMessageProcessingRepo, aiUsageMeter)
	// Support chat lifecycle: conversation = agent-runtime chat-mode run.
	// Dark until the consumer cutover — only the pause hook and sweep are
	// live (both no-op without support_chat-trigger runs).
	supportChatService := service.NewSupportChatService(
		supportConversationRepo,
		supportMessageRepo,
		aiMessageProcessingRepo,
		agentRunRepo,
		commandBarPlanRepo,
		agentService,
		supportAIService,
	)
	supportChatService.SetJevService(supportJevService)
	supportChatService.SetResearchEvidenceDependencies(supportRunEvidenceRepo)
	supportFollowUpRepo := repository.NewSupportFollowUpRepository(db)
	supportFollowUpService := service.NewSupportFollowUpService(supportFollowUpRepo, supportChatService)
	commandService.SetSupportFollowUpService(supportFollowUpService)
	supportInboxService.SetFollowUpRepository(supportFollowUpRepo)
	if agentRuntimeProjectionService != nil {
		agentRuntimeProjectionService.SetSupportChatRunHook(supportChatService.OnSupportChatRunStateChanged)
	}
	if projectionCtx != nil {
		portalAIDispatchService := service.NewPortalAIDispatchService(repository.NewPortalAIDispatchRepository(db), supportAIService)
		go portalAIDispatchService.Start(projectionCtx)
		go func() {
			if err := supportChatService.StartSupportChatSweep(projectionCtx, 30*time.Second, 30*time.Second, 50); err != nil {
				slog.Error("support chat sweep stopped", "error", err)
			}
		}()
		// Visitor-message consumer: NATS stays the serializer/retry layer;
		// each message now drives the conversation's chat-mode run.
		go func() {
			if err := supportAIService.StartNATSConsumer(projectionCtx, supportChatService.HandleVisitorMessage); err != nil {
				slog.Error("support AI consumer stopped", "error", err)
			}
		}()
	}

	orgService.SetCustomerIOIdentityService(customerIOIdentityService)
	compositeDefaults := service.NewCompositeDefaultsInitializer(pmWorkflowService, pmAutomationService, crmDealService, supportInboxService, agentService, service.NewSupportAgentDefaults(supportInboxService))
	workspaceService := service.NewWorkspaceService(workspaceRepo, pmAttachmentRepo, s3Client, compositeDefaults)
	workspaceService.SetEmailVerificationRequired(cfg.EmailVerificationRequired)
	workspaceService.SetSubscriptionGrantRevoker(aiConnectionService)
	workspaceService.SetTaskService(pmTaskService)
	workspaceService.SetProductAnalyticsService(productAnalytics)
	workspaceService.SetWebsiteDefaultsApplier(supportInboxService)
	workspaceService.SetOrganizationRoles(orgRepo)
	setupService := service.NewSetupService(setupRepo)
	setupSuccessEnabled := cfg.SetupGuideEnabled
	if setupSuccessEnabled {
		workspaceService.SetSetupInitializer(setupService)
	}
	workspaceService.SetContextGeneratorDependencies(supportLLMProvider, nil).SetContextAIProfiles(aiProfileService)
	entitlementService := editionServices.Entitlements
	setupService.SetEntitlementService(entitlementService)
	pmImportService.SetEntitlementService(entitlementService)
	supportInboxService.SetEntitlementService(entitlementService)
	supportSLAService := service.NewSupportSLAService(repository.NewSupportSLARepository(db), supportInboxService).
		SetNotificationService(notificationService).SetEntitlementService(entitlementService)
	supportInboxService.SetSLAService(supportSLAService)
	webhookService := service.NewWebhookService(repository.NewWebhookRepository(db), supportInboxService, service.WebhookConfig{
		EncryptionKey: resolveWebhookEncryptionKey(cfg), AllowPrivateNetworks: cfg.WebhooksAllowPrivateNetworks, AppBaseURL: cfg.AppBaseURL,
	}).SetSLAService(supportSLAService)
	supportInboxService.SetWebhookService(webhookService)
	supportSLAService.SetWebhookService(webhookService)
	channelAdapters := channels.NewRegistry(telegram.NewAdapter(cfg.TelegramAPIBaseURL))
	supportChannelService := service.NewSupportChannelService(
		repository.NewSupportChannelAccountRepository(db), channelJobs, channelAdapters,
		service.SupportChannelConfig{
			EncryptionKey:    resolveChannelEncryptionKey(cfg),
			PublicAPIBaseURL: publicAPIBaseURL(cfg),
			// Telegram requires HTTPS webhooks; only a local Bot API fake runs without.
			RequireHTTPS: cfg.TelegramAPIBaseURL == "",
		}).SetInboxService(supportInboxService)
	slackService := service.NewSlackService(supportChannelService, slackRepo, service.SlackConfig{ClientID: cfg.SlackClientID, ClientSecret: cfg.SlackClientSecret, SigningSecret: cfg.SlackSigningSecret, RedirectURL: strings.TrimRight(cfg.AppBaseURL, "/") + "/oauth/slack/callback"})
	slackService.SetNotificationService(notificationService)
	slackService.SetPM(pmTaskService, pmCommentService, authzService, pmTriageService, pmTaskInsightsService, cfg.AppBaseURL)
	channelOutbox := repository.NewSupportChannelOutboxRepository(db)
	supportChannelService.SetOutboxRepository(channelOutbox)
	supportInboxService.SetChannelOutbox(channelOutbox)
	commandService.SetSupportSLAService(supportSLAService)
	supportImportService := service.NewSupportImportService(repository.NewSupportImportRepository(db), supportInboxService, resolvePMImportEncryptionKey(cfg)).
		SetIntercomBaseURL(cfg.IntercomAPIBaseURL)
	supportInboxTriageService.SetEntitlementService(entitlementService)
	agentService.SetEntitlementService(entitlementService)
	ruleEngine.SetEntitlementService(entitlementService)
	docsDocumentService.SetEntitlementService(entitlementService)
	docsHelpcenterTranslationService.SetEntitlementService(entitlementService)
	crmMeetingService.SetEntitlementService(entitlementService)
	crmContactService.SetEntitlementService(entitlementService)
	crmImportService.SetEntitlementService(entitlementService)
	dealAutomationService.SetEntitlementService(entitlementService)
	workspaceService.SetBillingService(editionServices.WorkspaceLifecycle)
	workspaceService.SetCustomerIOIdentityService(customerIOIdentityService)
	workspaceService.SetPresenceProvider(wsHub.Presence)
	workspaceService.SetStatusOverrideRepo(supportTeammateStatusOverrideRepo)
	settingsService := service.NewSettingsService(settingsRepo, moduleGrantRepo, pmWorkflowService, wsPublisher).
		SetGitRepositoryRepository(gitRepositoryRepo).
		SetEntitlementService(entitlementService)
	automationInventoryService := service.NewAutomationInventoryService(settingsRepo, pmAutomationRepo, crmEmailRepo, automationHealthRepo, automationRuleRepo, agentTriggerExecutionRepo, agentRunRepo, agentRepo, workspaceRepo, pmTaskRepo, supportInstallRepo).
		SetTargetResolvers(pmEpicRepo, docsDocumentRepo, supportConversationRepo, crmContactRepo, crmCompanyRepo, crmDealRepo, gitRepositoryRepo, supportCoverageRepo).
		SetJevDecisions(jevProductDecisions)
	flowTemplateRegistry, err := flowtemplates.LoadSystemRegistry()
	if err != nil {
		fatalWithSentry("failed to load flow templates", err)
	}
	flowTemplateInstaller := flowtemplates.NewInstaller(db, flowTemplateRegistry)
	flowTemplateInstaller.SetScheduleManager(ruleEngine).SetAgentValidator(agentService)
	flowTemplateUninstaller := flowtemplates.NewUninstaller(db)
	flowTemplateUninstaller.SetScheduleManager(ruleEngine)
	if err := pmRecurringTemplateService.EnsureScheduler(context.Background()); err != nil {
		slog.Error("failed to ensure PM recurring scheduler", "error", err)
	}
	inviteService := service.NewInviteService(invitationRepo, workspaceRepo, orgRepo, userRepo, settingsRepo, appEmailClient, cfg.AppBaseURL, jwtManager)
	inviteService.SetEmailVerificationRequired(cfg.EmailVerificationRequired)
	inviteService.SetBillingService(editionServices.Seats)
	inviteService.SetCustomerIOIdentityService(customerIOIdentityService)
	inviteService.SetProductAnalyticsService(productAnalytics)
	aiConnectionService.SetAuthorizationService(authzService)
	crmOutreachService := service.NewCRMOutreachService(repository.NewCRMOutreachRepository(db), crmEmailService, crmEmailRepo, authzService, pmTaskService, cfg.AppBaseURL)
	crmSituationService := service.NewCRMSituationService(crmSituationRepo, authzService)
	crmPlaybookService := service.NewCRMPlaybookService(repository.NewCRMPlaybookRepository(db), authzService, crmSituationService).SetAIProfileService(aiProfileService)
	crmPlaybookExecutionRepo := repository.NewCRMPlaybookExecutionRepository(db)
	crmPlaybookLauncher := service.NewCRMPlaybookAgentLauncher(agentService, crmPlaybookExecutionRepo, aiUsageMeter)
	crmPlaybookExecution := service.NewCRMPlaybookExecutionService(crmPlaybookExecutionRepo, crmPlaybookService, crmPlaybookLauncher, authzService, workspaceRepo).SetEntitlements(entitlementService)
	crmPlaybookLauncher.SetExecutionService(crmPlaybookExecution)
	crmPlaybookExecutor := service.NewCRMPlaybookModuleExecutor(crmPlaybookExecution, crmPlaybookExecutionRepo, crmEmailService, pmTaskService, crmDealService, workspaceRepo, agentRepo, crmDealRepo)
	crmPlaybookActions := service.NewCRMPlaybookActionService(crmPlaybookExecutionRepo, crmSuggestionRepo, crmPlaybookExecution, crmPlaybookExecutor)
	crmPlaybookSetup := service.NewCRMPlaybookSetupService(crmPlaybookExecution, crmPlaybookExecutionRepo, agentService)
	crmSuggestionService.SetPlaybookActions(crmPlaybookActions)
	crmSituationService.SetAutomationLifecycle(crmPlaybookExecution)
	commandService.SetCRMPlaybookActions(crmPlaybookActions)
	agentRuntimeHostService.SetCRMPlaybookExecution(crmPlaybookExecution)
	if agentRuntimeProjectionService != nil {
		agentRuntimeProjectionService.SetCRMPlaybookExecution(crmPlaybookExecution)
	}
	crmSituationSources := service.NewCRMSituationSourceService(crmSituationRepo, crmSignalService)
	crmSuggestionService.SetSituationSources(crmSituationSources)
	crmSuggestionService.SetSituationGuard(crmSituationRepo)
	crmSituationService.SetActions(crmSuggestionService)
	commandService.SetAuthorizationService(authzService)
	commandService.SetAgentOrchestrationDependencies(commandBarService, agentRunInteractionRepo)
	agentRuntimeHostService.SetAuthorizationService(authzService)
	dockChatRepo := repository.NewDockChatRepository(db)
	commandService.SetDockChatRepository(dockChatRepo)
	dockChatService := service.NewDockChatService(dockChatRepo, agentRunRepo, agentRunMessageRepo, commandBarPlanRepo, agentService, commandService, authzService).
		SetTitleLLM(supportLLMProvider).
		SetPMAttachmentRepository(pmAttachmentRepo).
		SetArtifactRepository(agentRunArtifactRepo).
		SetMediaSourceService(supportInboxService).
		SetMediaAnalyzer(pmAttachmentService, supportLLMProvider)
	publicShareRepo := repository.NewPublicShareRepository(db)
	slackService.SetAskAgent(dockChatService)
	slackService.SetFiles(pmAttachmentService, supportLLMProvider)
	if agentRuntimeProjectionService != nil {
		agentRuntimeProjectionService.SetSlackAnswerHook(slackService.WakeAgentReply)
	}
	automationInventoryService.SetActivitySources(agentRunMessageRepo, dockChatService, docsSpaceService, authzService)
	dockChatService.SetFlowBuilder(ruleEngine, flowTemplateRegistry, flowTemplateInstaller)
	commandService.SetFlowBuilderChat(dockChatService)
	publicShareSource := service.NewPublicShareSource(dockChatService, agentService, dockChatRepo, agentRunMessageRepo, workspaceRepo)
	publicShareService := service.NewPublicShareService(publicShareRepo, publicShareSource, cfg.AppBaseURL)
	previewRenderer, err := linkpreview.NewRenderer()
	if err != nil {
		fatalWithSentry("initialize link preview renderer", err)
	}
	linkPreviewService := service.NewLinkPreviewService(repository.NewLinkPreviewRepository(db), cfg.EnabledModules)
	linkPreviewHandler := handler.NewLinkPreviewHandler(linkPreviewService, previewRenderer, cfg.AppBaseURL, cfg.PublicAPIBaseURL, cfg.AppIndexURL)
	if runFinalizers != nil {
		// Immediate delivery of settled child-plan results into dock chats;
		// the sweep below retries chats that were mid-turn at that moment.
		runFinalizers.SetDockChatResultNotifier(dockChatService)
		runFinalizers.SetSupportChatResultNotifier(supportChatService)
	}
	if projectionCtx != nil {
		go func() {
			if err := dockChatService.StartDockChatResultSweep(projectionCtx, 30*time.Second, 50); err != nil {
				slog.Error("dock chat result sweep stopped", "error", err)
			}
		}()
	}
	docsEntityReferenceResolverService = service.NewDocsEntityReferenceResolverService(pmTaskService, pmEpicService, supportInboxService, crmDealService, crmContactService, crmCompanyService, docsDocumentService, authzService)
	docsReferencesService.SetEntityReferenceResolver(docsEntityReferenceResolverService)
	agentService.SetMCPRepository(mcpRepo)
	cliService, err := service.NewCLIService(repository.NewCLIRepository(db), workspaceRepo, authzService, agentService, service.CLIConfig{Enabled: cfg.CLIEnabled, GatewayEnabled: cfg.CLIModelGatewayEnabled, PublicBaseURL: cfg.CLIPublicBaseURL, AppBaseURL: cfg.AppBaseURL})
	if err != nil {
		slog.Error("invalid CLI configuration", "error", err)
		os.Exit(1)
	}
	cliService.SetUserReader(userRepo)
	mcpService := service.NewMCPService(
		mcpRepo,
		workspaceRepo,
		userRepo,
		authzService,
		jwtManager,
		commandService,
		agentService,
		searchService,
		pmTaskService,
		docsDocumentService,
		docsSpaceService,
		docsCollectionService,
		docsLinkService,
		docsEntityReferenceResolverService,
		pmChecklistItemService,
		crmContactService,
		crmDealService,
		supportInboxService,
		service.MCPServiceConfig{
			AppBaseURL:           cfg.AppBaseURL,
			IssuerURL:            cfg.MCPPublicBaseURL,
			ResourceURL:          cfg.MCPPublicBaseURL + "/mcp",
			ServerEnabled:        cfg.MCPServerEnabled,
			OAuthEnabled:         cfg.MCPOAuthEnabled,
			ServiceTokensEnabled: cfg.MCPServiceTokensEnabled,
			PMWriteEnabled:       cfg.MCPPMWriteEnabled,
			DocsWriteEnabled:     cfg.MCPDocsWriteEnabled,
			AgentRunEnabled:      cfg.MCPAgentRunEnabled,
			CRMEnabled:           cfg.MCPCRMEnabled,
			SupportEnabled:       cfg.MCPSupportEnabled,
		},
	)
	mcpService.SetSupportSetup(setupService)
	mcpService.SetWorkspaceSetup(setupService)
	mcpService.SetDocsLifecycle(docsDocumentService, docsHelpcenterService, docsEmbeddingService)
	mcpService.SetDocsChangeProposals(docsChangeProposalService)
	mcpService.SetAttachments(pmAttachmentService)
	mcpService.SetDocsContentReader(docsContentRepo)
	mcpService.SetPMComments(pmCommentService)
	supportReportService := service.NewSupportReportService(supportConversationRepo)
	mcpService.SetCRMRecords(crmCompanyService, crmActivityService, service.NewCRMRecordUpsertService(
		crmCompanyRepo, crmContactRepo, crmCompanyService, crmContactService, crmActivityService,
	))
	mcpService.SetSupportExtras(supportTagService, supportReportService, supportCoverageService)
	supportInboxService.SetAuthzService(authzService)

	// The edition may add features on top of the product services, such as
	// extra MCP tools. It must do so before the MCP and REST handlers are built.
	supportPreviewService := service.NewSupportPreviewService(agentService, supportAIService, supportRunEvidenceRepo)
	if err := editionServices.ExtendWith(edition.Extension{
		DB:                     db,
		HelpcenterHostedDomain: cfg.HelpcenterHostedDomain,
		MCP:                    mcpService,
		Users:                  userRepo,
		Organizations:          orgService,
		Workspaces:             workspaceService,
		Helpcenter:             docsHelpcenterService,
		DocsImport:             docsImportService,
		DocsSpaces:             docsSpaceService,
		DocsCollections:        docsCollectionService,
		SupportInbox:           supportInboxService,
		CRMCompanies:           crmCompanyRepo,
		CRMActivities:          crmActivityService,
		DocsDocuments:          docsDocumentService,
		AgentKnowledgeSources:  agentKnowledgeSourceService,
		ContentSources:         supportContentSourceService,
		AgentContentSources:    agentContentSourceService,
		SupportPreview:         supportPreviewService,
		Auth:                   authService,
		JWT:                    jwtManager,
		TOTPKey:                resolveTOTPEncryptionKey(cfg),
		AppEmail:               appEmailClient,
	}); err != nil {
		slog.Error("startup: edition extension failed", "error", err)
		os.Exit(1)
	}

	// Inject authorization into WebSocket handler for workspace access checks.
	wsHandler.SetAuthzService(authzService)
	// Close sockets of suspended accounts and of sessions revoked after the
	// socket's token was issued.
	wsHandler.SetSessionCheck(func(ctx context.Context, claims *auth.Claims) (bool, error) {
		user, err := userRepo.GetByID(ctx, claims.UserID)
		if err != nil {
			return false, err
		}
		return user != nil && user.SuspendedAt == nil && !claims.RevokedBy(user.SessionsRevokedAt), nil
	})

	// Inject user lookup for agent identity in typing events.
	wsHandler.SetUserLookup(func(ctx context.Context, userID string) (string, *string) {
		user, err := userRepo.GetByID(ctx, userID)
		if err != nil || user == nil {
			return "", nil
		}
		return user.FullName, user.AvatarURL
	})

	// Inject mark-read for support:conversation:read WS messages.
	wsHandler.SetMarkRead(func(ctx context.Context, workspaceID, conversationID, userID string) error {
		return supportInboxService.MarkConversationRead(ctx, workspaceID, conversationID, userID)
	})

	// Widget WebSocket handler — authenticates via session_token, not JWT.
	widgetWsHandler := ws.NewWidgetHandler(wsHub, supportInboxService)
	portalWsHandler := ws.NewPortalHandler(wsHub, customerPortalService, cfg.AppBaseURL)

	// Initialize handlers.
	emailDiagnosticsConfig := model.EmailDiagnosticsConfig{
		AppEmailConfigured:        email.Configured(appEmailClient),
		ReplyEmailConfigured:      replyEmailClient != nil,
		RouteEmailConfigured:      strings.TrimSpace(cfg.PostmarkRouteServerToken) != "",
		RedisConfigured:           redisClient != nil,
		FallbackPollerEnabled:     redisClient != nil && replyEmailClient != nil,
		AppFromEmail:              cfg.PostmarkAppFromEmail,
		ReplyFromEmail:            cfg.PostmarkReplyFromEmail,
		VerifiedFallbackFromEmail: cfg.PostmarkReplyFromEmail,
		SupportEmailReplyDomain:   cfg.SupportEmailReplyDomain,
		SupportEmailRouteDomain:   cfg.SupportEmailRouteDomain,
		ReplyInboundSecretSet:     strings.TrimSpace(cfg.PostmarkReplyInboundWebhookSecret) != "",
		RouteInboundSecretSet:     strings.TrimSpace(cfg.PostmarkRouteInboundWebhookSecret) != "",
	}

	if appEmailClient != nil {
		emailDiagnosticsConfig.AppFromEmail = appEmailClient.FromEmail()
	}
	var setupHandler *handler.SetupHandler
	if setupSuccessEnabled {
		setupHandler = handler.NewSetupHandler(setupService, authzService)
	}
	// Public help center AI search: semantic retrieval over published chunks
	// plus cached, validated one-shot answers (free tier — cost is bounded by
	// per-IP rate limits and the per-workspace daily generation budget).
	helpcenterAnswerRepo := repository.NewHelpcenterAnswerRepository(db)
	helpcenterAnswerProvider, helpcenterAnswerModel := service.ResolveHelpcenterAnswerRouting(
		cfg.HelpcenterAnswerProvider, cfg.HelpcenterAnswerModel,
		cfg.OpenRouterAPIKey != "", cfg.OpenAIAPIKey != "", cfg.AnthropicAPIKey != "",
	)
	helpcenterAISearchService := service.NewHelpcenterAISearchService(
		docsChunkRepo,
		docsSearchRepo,
		helpcenterAnswerRepo,
		supportEmbeddingProvider,
		cfg.OpenAIEmbeddingModel,
		supportLLMProvider,
		helpcenterAnswerProvider,
		helpcenterAnswerModel,
		redisClient,
	)
	// Lazy chunk backfill for workspaces whose help center predates
	// agent-independent auto-indexing.
	helpcenterAISearchService.SetAutoIndexer(docsEmbeddingService)
	// An explicitly configured answer model replaces the shared route default.
	if strings.TrimSpace(cfg.HelpcenterAnswerModel) != "" {
		helpcenterAISearchService.SetAnswerModelOverride(helpcenterAnswerProvider, helpcenterAnswerModel)
	}
	customerPortalService.SetKnowledgeSearch(helpcenterAISearchService)
	supportInboxService.SetKnowledgeSearch(helpcenterAISearchService)
	// Help assistant: answers help center and portal visitors in lightweight
	// agent runs, from published articles in the visitor's audience.
	helpAssistantService := service.NewHelpAssistantService(
		repository.NewHelpAssistantRepository(db), agentService, supportInboxService,
		docsHelpcenterRepo, docsHelpcenterPublicationRepo, docsChunkRepo,
		helpcenterAISearchService, supportRunEvidenceRepo,
	)
	commandService.SetHelpAssistant(helpAssistantService)
	customerPortalService.SetHelpAssistant(helpAssistantService)
	if runFinalizers != nil {
		runFinalizers.SetHelpAssistant(helpAssistantService)
	}

	requestLimiter := ratelimit.New(redisClient, ratelimit.Config{RequestsPerMinute: cfg.AuthenticatedRateLimit, ExpensivePerMinute: cfg.ExpensiveRateLimit})

	// Public REST API: a documented adapter over the MCP tool layer, so it shares
	// service-account tokens, scopes, read-only enforcement, audit, and rate limits.
	var publicAPIHandler http.Handler
	if cfg.PublicAPIEnabled {
		publicAPIServerURL := ""
		if cfg.PublicAPIBaseURL != "" {
			publicAPIServerURL = cfg.PublicAPIBaseURL + publicapi.BasePath
		}
		restAPI, err := publicapi.NewHandler(mcpService, requestLimiter, publicAPIServerURL)
		if err != nil {
			fatalWithSentry("failed to initialize public API", err)
		}
		publicAPIHandler = restAPI
	}
	var demoReadOnly func(http.Handler) http.Handler
	if authService.DemoEnabled() {
		demoReadOnly = middleware.DemoReadOnly(authService.IsDemoUser)
	}
	var voiceProvider service.VoiceTranscriber
	if strings.TrimSpace(cfg.OpenRouterAPIKey) != "" {
		voiceProvider = llm.NewOpenRouterTranscriptionClient(cfg.OpenRouterAPIKey, cfg.OpenRouterBaseURL, nil)
	}
	voiceInputService := service.NewVoiceInputService(voiceProvider, aiUsageService, aiActionRegistry, aiActionExecutionRepo)
	handlers := router.Handlers{
		Metrics:                      metrics,
		AuthenticatedRateLimit:       middleware.AuthenticatedRateLimit(requestLimiter),
		WidgetRateLimit:              middleware.WidgetRateLimit(redisClient),
		VerificationRequestRateLimit: middleware.VerificationRequestRateLimit(redisClient),
		HelpcenterAnswerRateLimit:    middleware.HelpcenterAnswerRateLimit(redisClient),
		HelpAssistantRateLimit:       middleware.HelpAssistantRateLimit(redisClient),
		OnboardingReadRateLimit:      middleware.OnboardingReadRateLimit(redisClient),
		OnboardingAnswerRateLimit:    middleware.OnboardingAnswerRateLimit(redisClient),
		DemoReadOnly:                 demoReadOnly,
		Assets:                       handler.NewAssetHandler(s3Client),
		Health:                       handler.NewHealthHandler(s3Client, geoIPResolver),
		Auth: handler.NewAuthHandler(authService, handler.GoogleOAuthConfig{
			ClientID:         cfg.GoogleAuthClientID,
			ClientSecret:     cfg.GoogleAuthClientSecret,
			RedirectURL:      cfg.GoogleAuthRedirectURL,
			AppBaseURL:       cfg.AppBaseURL,
			MobileAppBaseURL: cfg.MobileAppBaseURL,
		}),
		Passkey:      handler.NewPasskeyHandler(passkeyService),
		Organization: handler.NewOrganizationHandler(orgService),
		Workspace:    handler.NewWorkspaceHandler(workspaceService, authzService),
		LinkPreview:  linkPreviewHandler,
		Setup:        setupHandler,
		SupportQuickstart: handler.NewSupportQuickstartHandler(service.NewSupportQuickstartService(service.SupportQuickstartDeps{
			Brand: docsHelpcenterService, Imports: docsImportService, Workspaces: workspaceService, Support: supportInboxService,
			ContentSources: supportContentSourceService, AgentContentSources: agentContentSourceService, Chunks: docsChunkRepo, Documents: docsDocumentRepo,
			AI: supportLLMProvider, Redis: redisClient,
		})),
		SampleData: handler.NewSampleDataHandler(service.NewSampleDataService(db, cfg.DocsOrderingUseSortKey), authzService),
		Edition:    editionServices.Routes,
		ActiveAccount: middleware.RequireActiveAccount(func(ctx context.Context, userID string) (middleware.AccountStatus, error) {
			user, err := userRepo.GetByID(ctx, userID)
			if err != nil || user == nil {
				return middleware.AccountStatus{}, err
			}
			return middleware.AccountStatus{Exists: true, TOTPVerified: user.TOTPVerified, SuspendedAt: user.SuspendedAt, SessionsRevokedAt: user.SessionsRevokedAt, PlatformOperator: user.IsPlatformOperator()}, nil
		}, 15*time.Second),
		Settings:            handler.NewSettingsHandler(settingsService, automationInventoryService),
		Automation:          handler.NewAutomationHandler(automationInventoryService, ruleEngine, agentService, flowTemplateRegistry, flowTemplateInstaller, flowTemplateUninstaller),
		Invite:              handler.NewInviteHandler(inviteService),
		PMWorkflow:          handler.NewPMWorkflowHandler(pmWorkflowService),
		PMImport:            handler.NewPMImportHandler(pmImportService),
		PMLabel:             handler.NewPMLabelHandler(pmLabelService),
		PMEpic:              handler.NewPMEpicHandler(pmEpicService),
		PMRoadmap:           handler.NewPMRoadmapHandler(pmRoadmapService),
		PMSprint:            handler.NewPMSprintHandler(pmSprintService),
		PMAISuggestion:      handler.NewPMAISuggestionHandler(pmAISuggestionService),
		PMTask:              handler.NewPMTaskHandler(pmTaskService),
		PMTaskInsights:      handler.NewPMTaskInsightsHandler(pmTaskInsightsService),
		PMTriage:            pmTriageHandler,
		PMComment:           handler.NewPMCommentHandler(pmCommentService),
		PMAttachment:        handler.NewPMAttachmentHandler(pmAttachmentService, docsSpaceService, authzService),
		PMObjective:         handler.NewPMObjectiveHandler(pmObjectiveService),
		PMChecklistItem:     handler.NewPMChecklistItemHandler(pmChecklistItemService),
		PMExternalLink:      handler.NewPMExternalLinkHandler(pmExternalLinkService),
		PMView:              handler.NewPMViewHandler(pmViewService),
		Search:              handler.NewSearchHandler(searchService, commandService),
		CommandBar:          handler.NewCommandBarHandler(commandBarService, authzService),
		DockChat:            handler.NewDockChatHandler(dockChatService, agentService),
		VoiceInput:          handler.NewVoiceInputHandler(voiceInputService),
		PublicShare:         handler.NewPublicShareHandler(publicShareService),
		PMAutomation:        handler.NewPMAutomationHandler(pmAutomationService),
		AutomationRule:      handler.NewAutomationRuleHandler(ruleEngine),
		PMTaskTemplate:      handler.NewPMTaskTemplateHandler(pmTaskTemplateService),
		PMRecurringTemplate: handler.NewPMRecurringTemplateHandler(pmRecurringTemplateService),
		Agent:               handler.NewAgentHandler(agentService),
		AIConnection:        handler.NewAIConnectionHandler(aiConnectionService),
		AIProfile:           handler.NewAIProfileHandler(aiProfileService),
		AgentRuntimeHost:    handler.NewAgentRuntimeHostHandler(agentRuntimeHostService).SetProjectionService(agentRuntimeProjectionService),
		CLI:                 handler.NewCLIHandler(cliService),
		MCP:                 handler.NewMCPHandler(mcpService, requestLimiter),
		PublicAPI:           publicAPIHandler,
		ExternalMCP:         handler.NewExternalMCPHandler(externalMCPService, agentService, authzService, cfg.AppBaseURL),
		ExternalA2A:         handler.NewExternalA2AHandler(externalA2AService),
		IconSuggestion:      handler.NewIconSuggestionHandler(service.NewIconSuggestionService(jevProductDecisions)),
		SupportInbox:        handler.NewSupportInboxHandler(supportInboxService, agentService, supportMessageActionsService),
		CustomerPortal:      handler.NewCustomerPortalHandler(customerPortalService),
		CustomerPortalAdmin: handler.NewCustomerPortalAdminHandler(customerPortalService),
		SupportInboxView:    handler.NewSupportInboxViewHandler(supportInboxViewService),
		SupportTag:          handler.NewSupportTagHandler(supportTagService),
		SupportInboxWidget:  handler.NewSupportInboxWidgetHandler(supportInboxService),
		SupportAI:           handler.NewSupportAIHandler(supportAIService, supportInboxService, agentKnowledgeSourceService, supportContentSourceService, agentContentSourceService, curatedGuidanceService).SetPreviewService(supportPreviewService),
		SupportAttachment:   handler.NewSupportAttachmentHandler(supportAttachmentService, supportInboxService),
		PostmarkInbound:     handler.NewPostmarkInboundHandler(emailFallbackService, cfg.PostmarkReplyInboundWebhookSecret, cfg.PostmarkRouteInboundWebhookSecret),
		EmailImageProxy:     handler.NewEmailImageProxyHandler(),
		AdminWebhookEvent:   handler.NewAdminWebhookEventHandler(supportEmailWebhookEventRepo, emailFallbackService),
		AdminEmailQueue:     handler.NewAdminEmailQueueHandler(emailFallbackService, supportEmailLogRepo, supportEmailWebhookEventRepo, emailDiagnosticsConfig),
		Git:                 handler.NewGitHandler(gitService, gitWebhookEventRepo),
		GitHubApp:           handler.NewGitHubAppHandler(githubAppConfig),
		Notification:        handler.NewNotificationHandler(notificationService, followerService),
		UserNotifSettings:   handler.NewUserNotificationSettingsHandler(userNotifSettingsService),
		PushDevice:          handler.NewPushDeviceHandler(pushDeviceService),
		CRMContact:          handler.NewCRMContactHandler(crmContactService).SetAuthorization(authzService),
		CRMCompany:          handler.NewCRMCompanyHandler(crmCompanyService),
		CRMDeal:             handler.NewCRMDealHandler(crmDealService),
		CRMAssociation:      handler.NewCRMAssociationHandler(crmAssociationService),
		Associations:        handler.NewAssociationsHandler(associationsService, authzService),
		CRMActivity:         handler.NewCRMActivityHandler(crmActivityService),
		CRMMeeting:          handler.NewCRMMeetingHandler(crmMeetingService),
		CRMImport:           handler.NewCRMImportHandler(crmImportService),
		CRMEmail:            handler.NewCRMEmailHandler(crmEmailService, cfg.AppBaseURL),
		CRMOutreach:         handler.NewCRMOutreachHandler(crmOutreachService),
		SupportTeamReply:    handler.NewSupportTeamReplyHandler(supportTeamReplyService),
		CRMCalendar:         handler.NewCRMCalendarHandler(crmCalendarService),
		CRMEnrichment:       handler.NewCRMEnrichmentHandler(crmEnrichmentService),
		CRMSignal:           handler.NewCRMSignalHandler(crmSignalService),
		CRMSummary:          handler.NewCRMSummaryHandler(crmSummaryService),
		CRMSuggestion:       handler.NewCRMSuggestionHandler(crmSuggestionService),
		CRMSituation:        handler.NewCRMSituationHandler(crmSituationService),
		CRMPlaybook:         handler.NewCRMPlaybookHandler(crmPlaybookService).SetExecution(crmPlaybookExecution, crmPlaybookSetup, crmPlaybookActions),
		CRMWritingProfile:   handler.NewCRMWritingProfileHandler(crmWritingProfileService),
		CRMSearch:           handler.NewCRMSearchHandler(crmSearchService),
		CRMDealAutomation:   handler.NewCRMDealAutomationHandler(dealAutomationService),
		SDKAssets: func() *handler.SDKAssetsHandler {
			sdkDist := os.Getenv("SDK_DIST_DIR")
			if sdkDist == "" {
				sdkDist = "../packages/sdk-js/dist"
			}
			return handler.NewSDKAssetsHandler(sdkDist)
		}(),
		Docs: handler.NewDocsHandler(
			docsSpaceService,
			docsCollectionService,
			docsDocumentService,
			docsContentService,
			docsBlockService,
			docsAISectionService,
			docsChangeProposalService,
			docsReferencesService,
			docsVersionService,
			docsLinkService,
			docsHelpcenterService,
			docsHelpcenterTranslationService,
			docsSearchService,
			docsImportService,
			docsEmbeddingService,
			docsEmbedResolverService,
			docsEntityReferenceResolverService,
			agentService,
			pmCommentService,
			jwtManager,
		),
		SupportReports:      handler.NewSupportReportsHandler(supportReportService),
		SupportSLA:          handler.NewSupportSLAHandler(supportSLAService),
		ConversationFields:  handler.NewConversationFieldHandler(customFieldService),
		RequestTypes:        handler.NewSupportRequestTypeHandler(supportRequestTypeService),
		CRMFieldDefinitions: handler.NewCRMFieldDefinitionHandler(customFieldService),
		SupportWebhooks:     handler.NewSupportWebhookHandler(webhookService),
		Slack:               handler.NewSlackHandler(slackService),
		SupportChannels:     handler.NewSupportChannelHandler(supportChannelService),
		SupportImports:      handler.NewSupportImportHandler(supportImportService),
		SupportActions:      handler.NewSupportConversationActionsHandler(service.NewSupportConversationActionService(supportInboxService, supportTagService)),
		SupportCoverage: handler.NewSupportCoverageHandler(
			supportCoverageService,
			supportEventService,
			service.NewSupportCoverageDraftService(supportCoverageRepo, docsDocumentService, docsContentService, docsVersionService, llmProvider),
			supportCoverageClusterRebuildService,
		).SetCoverageV2Service(service.NewSupportCoverageV2Service(supportCoverageV2Repo).SetRolloutPolicy(supportCoverageRolloutPolicy).SetTemporalClient(temporalClient)),
		SupportInboxClear: handler.NewSupportInboxClearHandler(
			service.NewSupportInboxClearService(repository.NewSupportInboxClearRepository(db)),
		),
		TLSAsk: handler.NewTLSAskHandler(tlsAskService),
	}

	improvementsPreview := handler.NewSupportImprovementsAccess(userRepo.GetByID)
	handlers.Workspace.ImprovementsPreview = improvementsPreview
	handlers.SupportCoverage.ImprovementsPreview = improvementsPreview
	handlers.SupportCoverage.ImprovementReplay = service.NewImprovementReplay(supportCoverageRepo, llmProvider)

	// Set support event recorder on DocsHandler after handler creation.
	handlers.Docs.SetSupportEventRecorder(supportEventRecorder)
	handlers.Docs.SetAIRewriteService(service.NewDocsAIRewriteService(supportLLMProvider))
	handlers.Docs.SetImageEditService(docsImageEditService)
	handlers.Docs.SetSupportWidgetConfigProvider(supportInboxService)
	handlers.SupportInboxWidget.SetPublicOrigin(cfg.PublicWidgetURL)
	supportEmbeddingModel := llm.SupportEmbeddingModel(cfg.OpenAIAPIKey, cfg.OpenRouterAPIKey, cfg.OpenAIEmbeddingModel)
	handlers.AIConnection.SetKnowledgeConfiguration(supportEmbeddingModel != "", supportEmbeddingModel, supportLLMRouter.ConfiguredChatProviders())
	handlers.AIConnection.SetKnowledgeEmbeddingSource(embeddingResolver.EmbeddingSource)
	handlers.Capability = newCapabilityHandler(db, cfg, capabilityWiring{
		appEmail: appEmailClient, emailDiagnostics: emailDiagnosticsConfig,
		aiConnectionsEnabled: aiConnectionService.Enabled(), chatProviders: supportLLMRouter.ConfiguredChatProviders(),
		embeddingModel: supportEmbeddingModel, embeddingSource: embeddingResolver.EmbeddingSource,
		storage: s3Client, temporal: temporalClient,
		gitHubAppConfigured:   githubAppClient.Configured,
		meetingCapture:        crmMeetingService.CaptureAvailability,
		googleOAuthConfigured: gmailOAuth != nil,
	})
	handlers.Docs.SetPublicWidgetURLs(cfg.PublicWidgetURL, cfg.PublicSDKURL)
	handlers.Auth.SetPublicWidgetURLs(cfg.PublicWidgetURL, cfg.PublicSDKURL)
	handlers.Auth.SetSetupGuideEnabled(setupSuccessEnabled)
	if instanceService != nil && appEmailConfig != nil {
		handlers.Capability.SetAppEmailState(appEmailConfig.AppEmailState)
		handlers.Instance = handler.NewInstanceHandler(instanceService, appEmailConfig)
		handlers.Auth.SetSignupPolicy(instanceService)
	}
	handlers.Docs.SetHelpcenterAISearchService(helpcenterAISearchService)
	handlers.Docs.SetHelpAssistant(helpAssistantService)
	handlers.Docs.SetSupportRequestURL(customerPortalService.NewRequestURL)
	if handlers.CustomerPortal != nil {
		handlers.CustomerPortal.SetHelpAssistant(helpAssistantService)
	}
	handlers.Docs.SetAPIReferenceService(docsAPIReferenceService)

	// Slug resolver adapts workspace repo for RBAC middleware.
	slugResolver := authorization.SlugResolver(func(ctx context.Context, slug string) (string, error) {
		ws, err := workspaceRepo.GetBySlug(ctx, slug)
		if err != nil {
			return "", err
		}
		if ws == nil {
			return "", errors.New("workspace not found")
		}
		return ws.ID, nil
	})

	// Set up router.
	r := router.New(handlers, jwtManager, authzService, slugResolver, cfg.CORSOrigins)

	if err := crmSummaryService.EnsureDailyReconciliation(context.Background()); err != nil {
		slog.Error("failed to ensure crm summary daily reconciliation workflow", "error", err)
	}
	if err := ruleEngine.EnsureScheduledRules(context.Background()); err != nil {
		slog.Error("failed to ensure automation rule schedules", "error", err)
	}
	if runEngine != nil {
		scheduleCtx, scheduleCancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := runEngine.EnsureScheduledEvents(scheduleCtx); err != nil {
			slog.Error("failed to ensure shared scheduled event delivery", "error", err)
		}
		scheduleCancel()
	}
	if terminated, err := removeLegacyAgentScheduleWorkflows(context.Background(), temporalClient); err != nil {
		slog.Error("failed to remove legacy agent schedule workflows", "error", err)
	} else if terminated > 0 {
		slog.Info("removed legacy agent schedule workflows", "count", terminated)
	}
	if err := supportCoverageService.EnsureDailyEnrichment(context.Background()); err != nil {
		slog.Error("failed to ensure coverage gap daily enrichment workflow", "error", err)
	}
	if err := supportCoverageDailyAnalyzer.EnsureDailyAnalysis(context.Background()); err != nil {
		slog.Error("failed to ensure coverage daily analysis workflow", "error", err)
	}

	// Start sprint automation cron workflow via Temporal (replaces local ticker).
	if temporalClient != nil {
		if err := ensureSprintCronWorkflow(temporalClient); err != nil {
			slog.Error("failed to ensure sprint cron workflow", "error", err)
		}
	}

	// Evaluate cross-module rules daily and behavioral rules every ten minutes.
	signalRuleCtx, signalRuleCancel := context.WithCancel(context.Background())
	signalRuleDone := make(chan struct{})
	signalRuleEvaluator := service.NewCRMSignalRuleEvaluator(crmSignalRepo, eventProjectRepo, clickHouseDB, podID)
	go func() {
		defer close(signalRuleDone)
		signalRuleEvaluator.Run(signalRuleCtx)
	}()

	// Materialize server-authenticated company state only after a workspace has
	// passed the Phase 1 shadow gate and explicitly cut over.
	commercialStateCtx, commercialStateCancel := context.WithCancel(context.Background())
	commercialStateDone := make(chan struct{})
	commercialStateSync := service.NewCRMCommercialStateSynchronizer(crmSignalService, crmSignalRepo, eventProjectRepo, clickHouseDB)
	go func() {
		defer close(commercialStateDone)
		commercialStateSync.Run(commercialStateCtx)
	}()

	// Rebuild workspace-local weekday baselines daily under a replica lease.
	usageBaselineCtx, usageBaselineCancel := context.WithCancel(context.Background())
	usageBaselineDone := make(chan struct{})
	usageBaselineSync := service.NewCRMUsageBaselineSynchronizer(crmSignalRepo, eventProjectRepo, clickHouseDB)
	go func() {
		defer close(usageBaselineDone)
		usageBaselineSync.Run(usageBaselineCtx)
	}()

	// Rebuild CRM behavior profiles from product events hourly under a replica lease.
	behaviorProfileCtx, behaviorProfileCancel := context.WithCancel(context.Background())
	behaviorProfileDone := make(chan struct{})
	behaviorProfileSync := service.NewCRMBehaviorProfileSynchronizer(crmBehaviorProfileRepo, crmSignalRepo, eventProjectRepo, clickHouseDB)
	go func() {
		defer close(behaviorProfileDone)
		defer func() {
			if recovered := recover(); recovered != nil {
				observability.CaptureRecovered(recovered)
				slog.Error("CRM behavior-profile synchronizer stopped unexpectedly")
			}
		}()
		behaviorProfileSync.Run(behaviorProfileCtx)
	}()

	// Wake snoozed conversations and keep SLA targets current. Both jobs are
	// safe on several replicas: wake-ups are conditional updates and SLA work
	// is claimed with SKIP LOCKED under a per-conversation lock.
	supportOpsCtx, supportOpsCancel := context.WithCancel(context.Background())
	supportOpsDone := make(chan struct{})
	go func() {
		defer close(supportOpsDone)
		var jobs sync.WaitGroup
		for name, run := range map[string]func(context.Context){
			"support snooze waker": func(ctx context.Context) { supportInboxService.RunSnoozeWaker(ctx, 30*time.Second) },
			"support SLA worker":   func(ctx context.Context) { supportSLAService.Run(ctx, 5*time.Second) },
			"support webhooks":     func(ctx context.Context) { webhookService.Run(ctx, 5*time.Second) },
			"support imports":      func(ctx context.Context) { supportImportService.Run(ctx, 5*time.Second) },
		} {
			jobs.Add(1)
			go func(name string, run func(context.Context)) {
				defer jobs.Done()
				defer func() {
					if recovered := recover(); recovered != nil {
						observability.CaptureRecovered(recovered)
						slog.Error("support background job stopped unexpectedly", "job", name)
					}
				}()
				run(supportOpsCtx)
			}(name, run)
		}
		jobs.Wait()
	}()

	// Re-check help center custom domains: pending ones hourly, live ones daily.
	domainCheckCtx, domainCheckCancel := context.WithCancel(context.Background())
	domainCheckDone := make(chan struct{})
	go func() {
		defer close(domainCheckDone)
		docsHelpcenterService.RunCustomDomainChecks(domainCheckCtx)
	}()

	// Route only policy-eligible, versioned signals. Delivery rows make every
	// channel idempotent across replicas and restarts.
	signalRouteDone := make(chan struct{})
	go func() {
		runSignalRouteSweep := func() {
			workspaceIDs, err := workspaceRepo.ListIDs(context.Background())
			if err != nil {
				slog.Error("list workspaces for signal routing", "error", err)
				return
			}
			for _, workspaceID := range workspaceIDs {
				sweepCtx, sweepCancel := context.WithTimeout(context.Background(), 2*time.Minute)
				if err := crmSituationSources.ReconcileWorkspace(sweepCtx, workspaceID); err != nil {
					slog.WarnContext(sweepCtx, "CRM customer work reconciliation failed", "error", err, "workspace_id", workspaceID)
				}
				sweepCancel()
				if _, err := crmSignalService.RouteWorkspaceSignals(context.Background(), workspaceID); err != nil {
					slog.Warn("CRM signal routing failed", "error", err, "workspace_id", workspaceID)
				}
			}
		}
		runSignalRouteSweep()
		ticker := time.NewTicker(10 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				runSignalRouteSweep()
			case <-signalRouteDone:
				return
			}
		}
	}()

	// Produce explainable deal-health snapshots on startup and every six hours.
	healthScoreDone := make(chan struct{})
	go func() {
		runHealthScoreSweep := func() {
			workspaceIDs, err := workspaceRepo.ListIDs(context.Background())
			if err != nil {
				slog.Error("list workspaces for deal health sweep", "error", err)
				return
			}
			for _, workspaceID := range workspaceIDs {
				if err := crmSignalService.RefreshWorkspaceHealthScores(context.Background(), workspaceID); err != nil {
					slog.Warn("deal health sweep failed", "error", err, "workspace_id", workspaceID)
				}
			}
		}

		runHealthScoreSweep()
		ticker := time.NewTicker(6 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				runHealthScoreSweep()
			case <-healthScoreDone:
				return
			}
		}
	}()

	// Start background ticker for digest email delivery.
	digestDone := make(chan struct{})
	go func() {
		runDigestSweep := func() {
			if err := notificationService.ProcessPendingDigests(context.Background(), time.Now()); err != nil {
				slog.Error("notification digest sweep failed", "error", err)
			}
		}

		runDigestSweep()

		ticker := time.NewTicker(15 * time.Minute)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				runDigestSweep()
			case <-digestDone:
				return
			}
		}
	}()

	// Start background ticker for delayed support reply fallback emails.
	delayedTeamReplyCtx, cancelDelayedTeamReply := context.WithCancel(context.Background())
	defer cancelDelayedTeamReply()
	go supportInboxService.StartDelayedTeamReplyWorker(delayedTeamReplyCtx)

	supportReplyEmailDone := make(chan struct{})
	go func() {
		runSupportReplySweep := func() {
			if err := notificationService.ProcessPendingSupportReplyEmails(context.Background(), time.Now()); err != nil {
				slog.Error("support reply email sweep failed", "error", err)
			}
		}

		runSupportReplySweep()

		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				runSupportReplySweep()
			case <-supportReplyEmailDone:
				return
			}
		}
	}()

	editionCtx, editionCancel := context.WithCancel(context.Background())
	editionDone := editionServices.StartWorkers(editionCtx)

	// Durable inbound processing does not depend on outbound Postmark/Redis configuration.
	inboundCtx, inboundCancel := context.WithCancel(context.Background())
	go aiConnectionService.RunModelGrantRevocations(inboundCtx)
	defer inboundCancel()
	supportTagJobsDone := make(chan struct{})
	go func() {
		defer close(supportTagJobsDone)
		defer func() {
			if recovered := recover(); recovered != nil {
				observability.CaptureRecovered(recovered)
				slog.Error("support tagging worker stopped unexpectedly")
			}
		}()
		supportTagJobs.Run(inboundCtx)
	}()
	go supportInboxService.RunLiveTranslate(inboundCtx)
	go supportInboxService.RunLiveTranslate(inboundCtx)
	go supportInboxService.RunTranslationReview(inboundCtx)
	go supportInboxService.RunMergeReconciliation(inboundCtx)
	go supportInboxService.RunPendingSupportSends(inboundCtx)
	go supportInboxService.RunPendingSupportSends(inboundCtx)
	go emailFallbackService.StartInboundWorker(inboundCtx, "email")
	go emailFallbackService.StartInboundWorker(inboundCtx, "attachment")
	go emailFallbackService.StartInboundWorker(inboundCtx, "attachment")
	go supportChannelService.StartWorker(inboundCtx, service.SupportInboundKindChannelEvent)
	go supportChannelService.StartWorker(inboundCtx, service.SupportInboundKindChannelAttachment)
	go supportChannelService.StartWorker(inboundCtx, "slack_shortcut")
	go supportChannelService.StartWorker(inboundCtx, service.SlackNotificationJob)
	go supportChannelService.StartWorker(inboundCtx, service.SlackPMDeliveryJob)
	go supportChannelService.StartWorker(inboundCtx, service.SlackInboxFeedJob)
	go supportChannelService.StartWorker(inboundCtx, service.SlackFeedActionJob)
	go supportChannelService.StartWorker(inboundCtx, service.SlackAgentReplyJob)
	go supportChannelService.StartWorker(inboundCtx, service.SlackEventJob)
	go supportChannelService.RunOutbox(inboundCtx, 2*time.Second)
	go emailFallbackService.StartEmailHealthMonitor(inboundCtx, appEmailClient, cfg.OpsAlertEmails)
	go emailFallbackService.StartInboundBacklogMonitor(inboundCtx, metrics, appEmailClient, cfg.OpsAlertEmails)
	// Start email fallback workers only when both Redis and Postmark are available.
	var emailFallbackCancel context.CancelFunc
	if redisClient != nil && replyEmailClient != nil {
		var emailFallbackCtx context.Context
		emailFallbackCtx, emailFallbackCancel = context.WithCancel(context.Background())
		slog.Info("email fallback workers starting",
			"redis_configured", redisClient != nil,
			"postmark_reply_configured", replyEmailClient != nil,
		)
		go emailFallbackService.StartPoller(emailFallbackCtx)
		go emailFallbackService.StartReconciler(emailFallbackCtx)
	} else {
		slog.Warn("email fallback workers not started",
			"redis_configured", redisClient != nil,
			"postmark_reply_configured", replyEmailClient != nil,
		)
	}

	// Start background ticker for archived notification cleanup (daily).
	cleanupDone := make(chan struct{})
	go func() {
		// Run once on startup, then every 24 hours.
		if count, err := notificationService.CleanupArchivedNotifications(context.Background(), 90); err != nil {
			slog.Error("notification cleanup failed", "error", err)
		} else if count > 0 {
			slog.Info("notification cleanup complete", "deleted_count", count)
		}

		ticker := time.NewTicker(24 * time.Hour)
		defer ticker.Stop()
		for {
			select {
			case <-ticker.C:
				if count, err := notificationService.CleanupArchivedNotifications(context.Background(), 90); err != nil {
					slog.Error("notification cleanup failed", "error", err)
				} else if count > 0 {
					slog.Info("notification cleanup complete", "deleted_count", count)
				}
			case <-cleanupDone:
				return
			}
		}
	}()

	// Wrap router so /api/ws bypasses Chi middleware (Recoverer strips
	// http.Hijacker which WebSocket upgrade requires).
	var topHandler http.Handler = r
	if wsHandler != nil || widgetWsHandler != nil {
		var sentryWSHandler http.Handler
		if wsHandler != nil {
			sentryWSHandler = middleware.SentryHTTP(middleware.SentryRequestContext(wsHandler))
		}
		var sentryWidgetWSHandler http.Handler
		if widgetWsHandler != nil {
			sentryWidgetWSHandler = middleware.SentryHTTP(middleware.SentryRequestContext(widgetWsHandler))
		}
		sentryPortalWSHandler := middleware.SentryHTTP(middleware.SentryRequestContext(portalWsHandler))
		topHandler = http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			if req.URL.Path == "/api/ws" && sentryWSHandler != nil {
				sentryWSHandler.ServeHTTP(w, req)
				return
			}
			if req.URL.Path == "/widget/ws" && sentryWidgetWSHandler != nil {
				sentryWidgetWSHandler.ServeHTTP(w, req)
				return
			}
			// Customer portal live updates also bypass Chi for the upgrade.
			if _, ok := ws.PortalSocketSlug(req.URL.Path); ok {
				sentryPortalWSHandler.ServeHTTP(w, req)
				return
			}
			r.ServeHTTP(w, req)
		})
	}

	// Start HTTP server with graceful shutdown.
	// WriteTimeout must be 0 for long-lived WebSocket connections.
	// ReadTimeout is safe to keep because the topHandler wrapper
	// routes /api/ws before Chi middleware processes the request.
	srv := &http.Server{
		Addr:         fmt.Sprintf(":%s", cfg.Port),
		Handler:      topHandler,
		ReadTimeout:  5 * time.Minute,
		WriteTimeout: 0,
		IdleTimeout:  60 * time.Second,
	}

	// Metrics uses a dedicated cluster-only port, never the public API ingress.
	var metricsServer *http.Server
	if addr := os.Getenv("METRICS_ADDR"); addr != "" {
		mux := http.NewServeMux()
		mux.Handle("/metrics", metrics.Handler())
		metricsServer = &http.Server{Addr: addr, Handler: mux, ReadHeaderTimeout: 5 * time.Second, WriteTimeout: 10 * time.Second}
		go func() {
			if err := metricsServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
				fatalWithSentry("metrics server failed", err)
			}
		}()
	}
	// Listen for shutdown signals.
	done := make(chan os.Signal, 1)
	signal.Notify(done, os.Interrupt, syscall.SIGINT, syscall.SIGTERM)

	go func() {
		slog.Info("server starting", "port", cfg.Port)
		if err := srv.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			fatalWithSentry("server error", err)
		}
	}()

	<-done
	slog.Info("server shutting down")
	realtimeCancel()
	agentRuntimeProjectionCancel()
	customerIOOutboxCancel()
	productAnalyticsCancel()
	signalRuleCancel()
	commercialStateCancel()
	usageBaselineCancel()
	behaviorProfileCancel()
	supportOpsCancel()
	domainCheckCancel()
	editionCancel()
	select {
	case <-customerIOOutboxDone:
	case <-time.After(6 * time.Second):
		slog.Warn("customer.io outbox worker did not stop before shutdown timeout")
	}
	select {
	case <-productAnalyticsDone:
	case <-time.After(6 * time.Second):
		slog.Warn("product analytics outbox worker did not stop before shutdown timeout")
	}
	select {
	case <-editionDone:
	case <-time.After(6 * time.Second):
		slog.Warn("edition workers did not stop before shutdown timeout")
	}
	select {
	case <-signalRuleDone:
	case <-time.After(6 * time.Second):
		slog.Warn("CRM signal rule evaluator did not stop before shutdown timeout")
	}
	select {
	case <-commercialStateDone:
	case <-time.After(6 * time.Second):
		slog.Warn("CRM commercial-state synchronizer did not stop before shutdown timeout")
	}
	select {
	case <-usageBaselineDone:
	case <-time.After(6 * time.Second):
		slog.Warn("CRM usage-baseline synchronizer did not stop before shutdown timeout")
	}
	select {
	case <-behaviorProfileDone:
	case <-time.After(6 * time.Second):
		slog.Warn("CRM behavior-profile synchronizer did not stop before shutdown timeout")
	}
	select {
	case <-supportOpsDone:
	case <-time.After(6 * time.Second):
		slog.Warn("support snooze and SLA workers did not stop before shutdown timeout")
	}
	select {
	case <-domainCheckDone:
	case <-time.After(6 * time.Second):
		slog.Warn("help center domain checks did not stop before shutdown timeout")
	}
	inboundCancel()
	select {
	case <-supportTagJobsDone:
	case <-time.After(6 * time.Second):
		slog.Warn("support tagging worker did not stop before shutdown timeout")
	}
	if emailFallbackCancel != nil {
		emailFallbackCancel()
	}
	close(digestDone)
	close(healthScoreDone)
	close(signalRouteDone)
	close(supportReplyEmailDone)
	close(cleanupDone)

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if metricsServer != nil {
		if err := metricsServer.Shutdown(shutdownCtx); err != nil {
			slog.Error("metrics shutdown failed", "error", err)
		}
	}
	if err := srv.Shutdown(shutdownCtx); err != nil {
		fatalWithSentry("server forced to shutdown", err)
	}
	// Drain comment-driven external agent work and file imports after requests
	// stop; anything still running after the bound is cancelled.
	backgroundCtx, backgroundCancel := context.WithTimeout(context.Background(), 20*time.Second)
	if err := externalA2AService.Shutdown(backgroundCtx); err != nil {
		slog.Warn("external agent background work did not finish before shutdown timeout", "error", err)
	}
	assignmentRunsDone := make(chan struct{})
	go func() {
		pmTaskService.WaitForAssignmentRuns()
		close(assignmentRunsDone)
	}()
	select {
	case <-assignmentRunsDone:
	case <-backgroundCtx.Done():
		slog.Warn("assignment run starts did not finish before shutdown timeout")
	}
	backgroundCancel()

	slog.Info("server stopped")
}

func eventClickHouseOptions(dsn string) (*clickhouse.Options, error) {
	options, err := clickhouse.ParseDSN(dsn)
	if err != nil {
		return nil, err
	}
	options.Settings["do_not_merge_across_partitions_select_final"] = 1
	options.Settings["use_skip_indexes_if_final_exact_mode"] = 1
	return options, nil
}

func closeClickHouse(db *sql.DB) {
	if db == nil {
		return
	}
	if err := db.Close(); err != nil {
		slog.Warn("failed to close ClickHouse connection", "error", err)
	}
}

func parseLogLevel(value string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}

// ensureSprintCronWorkflow starts the sprint automation cron workflow if not already running.
func ensureSprintCronWorkflow(client tclient.Client) error {
	if client == nil {
		return nil
	}
	_, err := client.ExecuteWorkflow(context.Background(), tclient.StartWorkflowOptions{
		ID:           "sprint-automation-cron",
		TaskQueue:    temporalapp.QueueAutomation,
		CronSchedule: "0 * * * *",
	}, temporalapp.SprintAutomationCronWorkflow, temporalapp.SprintAutomationInput{})
	if err != nil {
		// Already running is not an error.
		var alreadyStarted *serviceerror.WorkflowExecutionAlreadyStarted
		if errors.As(err, &alreadyStarted) {
			return nil
		}
		return fmt.Errorf("start sprint cron workflow: %w", err)
	}
	slog.Info("sprint automation cron workflow started")
	return nil
}

func removeLegacyAgentScheduleWorkflows(ctx context.Context, client tclient.Client) (int, error) {
	if client == nil {
		return 0, nil
	}

	query := `WorkflowId STARTS_WITH "agent-schedule-" AND CloseTime IS NULL`
	var (
		terminated    int
		nextPageToken []byte
	)

	for {
		resp, err := client.ListWorkflow(ctx, &workflowservice.ListWorkflowExecutionsRequest{
			Query:         query,
			PageSize:      200,
			NextPageToken: nextPageToken,
		})
		if err != nil {
			return terminated, err
		}
		for _, execution := range resp.GetExecutions() {
			workflowExec := execution.GetExecution()
			if workflowExec == nil || strings.TrimSpace(workflowExec.GetWorkflowId()) == "" {
				continue
			}
			if err := client.TerminateWorkflow(ctx, workflowExec.GetWorkflowId(), workflowExec.GetRunId(), "legacy agent schedule workflow removed"); err != nil {
				var notFound *serviceerror.NotFound
				if errors.As(err, &notFound) {
					continue
				}
				return terminated, err
			}
			terminated++
		}
		nextPageToken = resp.GetNextPageToken()
		if len(nextPageToken) == 0 {
			break
		}
	}
	return terminated, nil
}

func fatalWithSentry(message string, err error, attrs ...any) {
	if err != nil {
		observability.CaptureException(err)
	}
	logAttrs := make([]any, 0, len(attrs)+2)
	if err != nil {
		logAttrs = append(logAttrs, "error", err)
	}
	logAttrs = append(logAttrs, attrs...)
	slog.Error(message, logAttrs...)
	observability.Flush(2 * time.Second)
	os.Exit(1)
}

func resolveTOTPEncryptionKey(cfg *config.Config) []byte {
	if cfg == nil {
		return nil
	}
	key, err := decodeOptionalAES256HexKey(cfg.TOTPEncryptionKey)
	if err != nil {
		return nil
	}
	return key
}

func resolvePMImportEncryptionKey(cfg *config.Config) []byte {
	if cfg == nil {
		return nil
	}
	if key, err := decodeOptionalAES256HexKey(strings.TrimSpace(cfg.PMImportEncryptionKey)); err != nil {
		slog.Warn("invalid PM_IMPORT_ENCRYPTION_KEY (must be a 32-byte hex-encoded AES key)", "error", err)
	} else if len(key) == 32 {
		return key
	}
	if key, err := decodeOptionalAES256HexKey(strings.TrimSpace(cfg.CRMEncryptionKey)); err != nil {
		slog.Warn("invalid CRM_ENCRYPTION_KEY for PM import fallback (must be a 32-byte hex-encoded AES key)", "error", err)
	} else if len(key) == 32 {
		return key
	}
	return nil
}

// publicAPIBaseURL follows external agents' upload links:
// PUBLIC_API_BASE_URL, then CLI_PUBLIC_BASE_URL, then APP_BASE_URL.
func publicAPIBaseURL(cfg *config.Config) string {
	for _, value := range []string{cfg.PublicAPIBaseURL, cfg.CLIPublicBaseURL, cfg.AppBaseURL} {
		if value = strings.TrimSpace(value); value != "" {
			return value
		}
	}
	return ""
}

// resolveChannelEncryptionKey returns CHANNEL_ENCRYPTION_KEY, or
// CRM_ENCRYPTION_KEY when it is unset.
func resolveChannelEncryptionKey(cfg *config.Config) []byte {
	if key, err := decodeOptionalAES256HexKey(cfg.ChannelEncryptionKey); err != nil {
		slog.Warn("invalid CHANNEL_ENCRYPTION_KEY (must be a 32-byte hex-encoded AES key)", "error", err)
	} else if len(key) == 32 {
		return key
	}
	if key, err := decodeOptionalAES256HexKey(strings.TrimSpace(cfg.CRMEncryptionKey)); err == nil && len(key) == 32 {
		return key
	}
	return nil
}

// resolveWebhookEncryptionKey returns only the dedicated webhook key.
func resolveWebhookEncryptionKey(cfg *config.Config) []byte {
	if cfg == nil {
		return nil
	}
	key, err := decodeOptionalAES256HexKey(cfg.WebhookEncryptionKey)
	if err != nil {
		return nil
	}
	return key
}

func resolveGitOAuthEncryptionKey(cfg *config.Config) []byte {
	if cfg == nil {
		return nil
	}
	if key, err := decodeOptionalAES256HexKey(strings.TrimSpace(cfg.GitOAuthEncryptionKey)); err != nil {
		slog.Warn("invalid GIT_OAUTH_ENCRYPTION_KEY (must be a 32-byte hex-encoded AES key)", "error", err)
	} else if len(key) == 32 {
		return key
	}
	if key, err := decodeOptionalAES256HexKey(strings.TrimSpace(cfg.CRMEncryptionKey)); err != nil {
		slog.Warn("invalid CRM_ENCRYPTION_KEY for git oauth fallback (must be a 32-byte hex-encoded AES key)", "error", err)
	} else if len(key) == 32 {
		return key
	}
	return nil
}

func newPasskeySessionCache(redisClient *redis.Client, podID string) cache.Cache {
	l1 := cache.NewLRU(2048)
	if redisClient == nil {
		slog.Info("passkey cache: L1-only (no Redis) — single-pod consistency only")
		return l1
	}

	l2 := cache.NewRedis(redisClient, "passkey")
	tiered := cache.NewTiered(cache.TieredConfig{
		L1:      l1,
		L2:      l2,
		Redis:   redisClient,
		Channel: "cache:passkey:invalidate",
		PodID:   podID,
		L1TTL:   5 * time.Minute,
	})
	tiered.StartInvalidationSubscriber(context.Background())
	slog.Info("passkey cache: tiered L1+L2 (Redis) enabled")
	return tiered
}

func decodeOptionalAES256HexKey(value string) ([]byte, error) {
	trimmed := strings.TrimSpace(value)
	if trimmed == "" {
		return nil, nil
	}
	key, err := hex.DecodeString(trimmed)
	if err != nil {
		return nil, err
	}
	if len(key) != 32 {
		return nil, fmt.Errorf("expected 32 bytes after hex decode, got %d", len(key))
	}
	return key, nil
}
