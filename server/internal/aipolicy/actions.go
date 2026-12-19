package aipolicy

import (
	"time"

	"github.com/helpin-ai/helpin/server/internal/aimodel"
)

const (
	ActionVoiceTranscription         = "agents.voice.transcribe.v1"
	ActionSupportCoverageAnalyze     = "support.coverage.analyze.v1"
	ActionSupportCoverageRefine      = "support.coverage.refine.v1"
	ActionSupportCoverageEmbed       = "support.coverage.embed.v1"
	ActionSupportCoverageAssignTopic = "support.coverage.assign_topic.v1"
	ActionDocsEmbed                  = "docs.embedding.index.v1"
	ActionSupportKnowledgeEmbed      = "support.knowledge.embed.v1"
	ActionHelpcenterSearchEmbed      = "support.helpcenter.search_embed.v1"
	ActionCuratedGuidanceEmbed       = "support.curated_guidance.embed.v1"
	ActionPlatformRerank             = "platform.rerank.v1"
	ActionSupportMediaEnrichment     = "support.media_enrichment.v1"
	ActionTaskAttachmentAnalysis     = "pm.task_attachment_analysis.v1"
	ActionAskMediaEnrichment         = "agents.ask.media_enrichment.v1"
	ActionAgentImageGenerate         = "agents.image.generate.v1"
	ActionAgentImageEdit             = "agents.image.edit.v1"
)

type featureSeed struct {
	key        string
	label      string
	category   Category
	origin     string
	chargeable bool
	modality   Modality
}

func defaultActions() []Action {
	actions := []Action{
		{Key: ActionVoiceTranscription, PolicyVersion: "v2", FeatureKey: "voice_transcription", Label: "Voice input", Category: CategoryAgents, Origin: "ask", Modality: ModalityAudio, DefaultProvider: "openrouter", DefaultModel: "openai/gpt-transcribe", AllowedModels: map[string][]string{"openrouter": {"openai/gpt-transcribe"}}, Timeout: 90 * time.Second, RetryClass: RetryNone, Autonomy: AutonomyAssist, DataClass: DataClassCustomerContent, Chargeable: true},
		coverageChatAction(ActionSupportCoverageAnalyze, "Coverage gap analysis"),
		coverageChatAction(ActionSupportCoverageRefine, "Coverage recommendation refinement"),
		coverageEmbeddingAction(),
		coverageChatAction(ActionSupportCoverageAssignTopic, "Coverage topic assignment"),
		embeddingAction(ActionDocsEmbed, "Docs semantic embedding", CategoryDocsAI, "docs"),
		embeddingAction(ActionSupportKnowledgeEmbed, "Support knowledge embedding", CategorySupportAI, "support"),
		embeddingAction(ActionHelpcenterSearchEmbed, "Help-center search embedding", CategorySupportAI, "helpcenter"),
		embeddingAction(ActionCuratedGuidanceEmbed, "Curated guidance embedding", CategorySupportAI, "support"),
		mediaAction(ActionAskMediaEnrichment, "ask_chat", "Ask media enrichment", CategoryAgents, "ask", DataClassWorkspaceData, MediaEnrichmentMaxOutputTokens),
		mediaAction(ActionTaskAttachmentAnalysis, "ask_chat", "Task attachment analysis", CategoryProjectAI, "task", DataClassWorkspaceData, TaskAttachmentMaxOutputTokens),
		mediaAction(ActionSupportMediaEnrichment, "support_ai_reply", "Support media enrichment", CategorySupportAI, "support", DataClassCustomerContent, MediaEnrichmentMaxOutputTokens),
		imageAction(ActionAgentImageGenerate, "Agent image generation"),
		imageAction(ActionAgentImageEdit, "Agent image editing"),
		{
			Key: ActionPlatformRerank, PolicyVersion: "v1", FeatureKey: "ai_rerank",
			Label: "AI search reranking", Category: CategorySupportAI, Origin: "search",
			Modality: ModalityRerank, DefaultProvider: "cohere", DefaultModel: "rerank-v3.5",
			AllowedModels: map[string][]string{"cohere": {"rerank-v3.5"}},
			Timeout:       15 * time.Second, MaxInputTokens: 32000, RetryClass: RetryTransient,
			Autonomy: AutonomyAnalyze, DataClass: DataClassWorkspaceData, Chargeable: false,
		},
	}
	seeds := []featureSeed{
		{"ai_routing", "AI triage and routing", CategorySupportAI, "support", true, ModalityChat},
		{"crm_signal_detection", "CRM signal detection", CategoryCRMAI, "crm", true, ModalityChat},
		{"support_translation", "Support translation", CategorySupportAI, "support", true, ModalityChat},
		{"support_reply_rewrite", "Support reply rewrite", CategorySupportAI, "support", true, ModalityChat},
		{"pm_comment_rewrite", "Project comment rewrite", CategoryProjectAI, "project", true, ModalityChat},
		{"crm_email_rewrite", "CRM email rewrite", CategoryCRMAI, "crm", true, ModalityChat},
		{"deal_automation_inference", "Deal automation inference", CategoryCRMAI, "crm", true, ModalityChat},
		{"meeting_intelligence", "Meeting intelligence", CategoryCRMAI, "crm", true, ModalityChat},
		{"crm_summary", "CRM summary", CategoryCRMAI, "crm", true, ModalityChat},
		{"task_standing_brief", "Task standing brief", CategoryProjectAI, "project", true, ModalityChat},
		{"support_ai_reply", "Support reply draft", CategorySupportAI, "support", true, ModalityChat},
		{"support_task_draft", "Support task draft", CategorySupportAI, "support", true, ModalityChat},
		{"docs_generation", "Document generation", CategoryDocsAI, "docs", true, ModalityChat},
		{"docs_article_translation", "Help article translation", CategoryDocsAI, "docs", true, ModalityChat},
		{"docs_selection_rewrite", "Document selection rewrite", CategoryDocsAI, "docs", true, ModalityChat},
		{"docs_article_generation", "Help article generation", CategoryDocsAI, "docs", true, ModalityChat},
		{"docs_import_conversion", "Help article import formatting", CategoryDocsAI, "docs", true, ModalityChat},
		{"helpcenter_answer_generation", "Help-center answer generation", CategoryDocsAI, "docs", true, ModalityChat},
		{"crm_action", "CRM / deal action", CategoryCRMAI, "crm", true, ModalityChat},
		{"built_in_light_agent_run", "Built-in agent run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"ask_chat", "Ask Chat", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"planning_run", "Planning run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"scribe_run", "Scribe task planning run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"mira_run", "Mira marketing run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"quill_run", "Quill documentation run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"custom_agent_run", "Custom agent run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"atlas_run", "Atlas epic planning run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"coding_run", "Coding / review run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"forge_run", "Forge coding run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"lens_run", "Lens review run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"custom_coding_review_run", "Custom coding/review run", CategoryAgents, "agent", true, ModalityExternalAgent},
		{"custom_agent_draft", "Custom agent draft", CategorySetup, "setup", false, ModalityChat},
		{"automation_setup", "Automation setup", CategorySetup, "setup", false, ModalityChat},
		{"flow_setup", "Flow setup", CategorySetup, "setup", false, ModalityChat},
		{"agent_prompt_improvement", "Agent prompt improvement", CategorySetup, "setup", false, ModalityChat},
		{"data_import_setup", "Data import setup", CategorySetup, "setup", false, ModalityChat},
		{"company_product_context_generation", "Company/product context generation", CategorySetup, "setup", false, ModalityChat},
		{"dock_chat_title_generation", "Dock chat title", CategoryAgents, "agent", false, ModalityChat},
		{"onboarding_preview_answer", "Onboarding preview answer", CategorySetup, "setup", false, ModalityChat},
	}
	for _, seed := range seeds {
		actions = append(actions, seededAction(seed))
	}
	return actions
}

func coverageChatAction(key, label string) Action {
	action := Action{
		Key: key, PolicyVersion: "v1", FeatureKey: "coverage_gap_analysis", Label: label,
		Category: CategorySupportAI, Origin: "coverage", Modality: ModalityChat,
		DefaultProvider: "anthropic", DefaultModel: "claude-sonnet-4-6",
		AllowedModels: defaultChatModels(),
		Fallbacks:     []Route{{Provider: "openrouter", Model: "openai/gpt-6-luna"}},
		Timeout:       45 * time.Second, MaxInputTokens: 32000, MaxOutputTokens: 4000,
		MaxReasoningTokens: 0, RetryClass: RetryTransient, Autonomy: AutonomyAnalyze,
		DataClass: DataClassCustomerContent, Chargeable: true,
	}
	action.AllowedModels["openrouter"] = append(action.AllowedModels["openrouter"], "deepseek/deepseek-v4.1-flash-1214")
	return action
}

func coverageEmbeddingAction() Action {
	action := embeddingAction(ActionSupportCoverageEmbed, "Coverage semantic embedding", CategorySupportAI, "coverage")
	action.FeatureKey = "coverage_gap_analysis"
	action.Chargeable = true
	action.DataClass = DataClassCustomerContent
	return action
}

func embeddingAction(key, label string, category Category, origin string) Action {
	return Action{
		Key: key, PolicyVersion: "v1", FeatureKey: "semantic_embedding", Label: label,
		Category: category, Origin: origin, Modality: ModalityEmbedding,
		DefaultProvider: "openai", DefaultModel: "text-embedding-3-small",
		AllowedModels: map[string][]string{"openai": {"text-embedding-3-small"}},
		Timeout:       30 * time.Second, MaxInputTokens: 8191, RetryClass: RetryTransient,
		Autonomy: AutonomyAnalyze, DataClass: DataClassWorkspaceData, Chargeable: false,
	}
}

func seededAction(seed featureSeed) Action {
	provider, model := "anthropic", "claude-sonnet-4-6"
	allowed := defaultChatModels()
	if seed.key == "docs_article_generation" {
		allowed["openrouter"] = append(allowed["openrouter"], "deepseek/deepseek-v4.1-flash-1214")
	}
	maxOutput := 4096
	if seed.modality == ModalityExternalAgent {
		provider, model = "helpin-runtime", "policy-selected"
		allowed = map[string][]string{"helpin-runtime": {"policy-selected"}}
		maxOutput = 1
	}
	return Action{
		Key: "feature." + seed.key + ".v1", PolicyVersion: "v1", FeatureKey: seed.key,
		Label: seed.label, Category: seed.category, Origin: seed.origin, Modality: seed.modality,
		DefaultProvider: provider, DefaultModel: model, AllowedModels: allowed,
		Timeout: 5 * time.Minute, MaxInputTokens: 200000, MaxOutputTokens: maxOutput,
		MaxReasoningTokens: 100000, RetryClass: RetryTransient, Autonomy: AutonomyAssist,
		DataClass: DataClassWorkspaceData, Chargeable: seed.chargeable,
	}
}

func defaultChatModels() map[string][]string {
	return map[string][]string{
		"anthropic":  {"claude-haiku-5-5", "claude-sonnet-4-6", "claude-sonnet-5-5", "claude-opus-5-5", "claude-fable-5-2"},
		"openai":     {"gpt-6-luna", "gpt-6.1-terra", "gpt-6.2-sol", "gpt-6.2-astra", "gpt-6.3-astra"},
		"openrouter": {"openai/gpt-oss-120b", "deepseek/deepseek-v4.1-flash", "deepseek/deepseek-v4.1-flash-1017", "deepseek/deepseek-v4.1-flash-1017:nitro", aimodel.DeepSeekFlash1214Nitro, "z-ai/glm-5.3-flash:exacto", "deepseek/deepseek-v4-flash-0731", "openai/gpt-6-luna", "openai/gpt-6.1-terra", "openai/gpt-6.2-sol", "openai/gpt-6.2-astra", "openai/gpt-6.3-astra"},
	}
}

// imageAction governs agent image tools. They run on the workspace's own OpenAI
// connection (or, in Community, the operator's server key), so they are not
// charged by Helpin; every attempt is still audited.
func imageAction(key, label string) Action {
	return Action{
		Key: key, PolicyVersion: "v1", FeatureKey: "agent_images",
		Label: label, Category: CategoryAgents, Origin: "agents",
		Modality: ModalityImage, DefaultProvider: "openai", DefaultModel: "gpt-image-2.5-flare",
		AllowedModels: map[string][]string{"openai": {"gpt-image-2.5-flare", "gpt-image-2.5-sunburst"}},
		Timeout:       4 * time.Minute, RetryClass: RetryNone, Autonomy: AutonomyAssist,
		DataClass: DataClassWorkspaceData, Chargeable: false,
	}
}

const (
	MediaEnrichmentMaxOutputTokens = 700
	TaskAttachmentMaxOutputTokens  = 2048
)

func mediaAction(key, feature, label string, category Category, origin string, dataClass DataClass, maxOutput int) Action {
	return Action{
		Key: key, PolicyVersion: "v2", FeatureKey: feature, Label: label, Category: category, Origin: origin,
		Modality: ModalityChat, DefaultProvider: "openrouter", DefaultModel: "google/gemini-3.8-flash",
		AllowedModels: map[string][]string{"openrouter": {"google/gemini-3.8-flash", "qwen/qwen3.8-omni-flash"}}, Timeout: 4 * time.Minute,
		MaxInputTokens: 200000, MaxOutputTokens: maxOutput, MaxReasoningTokens: 32000,
		RetryClass: RetryTransient, Autonomy: AutonomyAnalyze, DataClass: dataClass, Chargeable: true,
	}
}
