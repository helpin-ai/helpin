import { describe, expect, it } from "vitest";
import {
  coverageNextStep,
  coverageStarterSuggestions,
  coverageFindings,
} from "../coverageFindings";
import type { SupportCoverageGapDetail } from "@/lib/supportCoverageTypes";

const gap = {
  status: "open",
  gap_kind: "content",
  v1_gap_type: "missing_article",
  recommendations: [
    {
      priority: "primary",
      status: "open",
      recommendation_type: "create_article",
      suggested_change: "Prepare guidance.",
    },
  ],
  suggestions: [],
} as unknown as SupportCoverageGapDetail;

describe("coverage next action", () => {
  it("points to review when an active fix is already prepared", () => {
    const prepared = {
      ...gap,
      suggestions: [{ status: "draft", is_active: true }],
    } as SupportCoverageGapDetail;
    expect(coverageNextStep(prepared)).toContain("Review");
    expect(
      coverageStarterSuggestions(prepared).map((item) => item.label),
    ).not.toContain("Prepare a fix");
  });
  it("ignores superseded drafts when choosing the next step", () => {
    const stale = {
      ...gap,
      suggestions: [{ status: "draft", is_active: false }],
    } as SupportCoverageGapDetail;
    expect(coverageNextStep(stale)).toBe("Prepare guidance.");
  });
  it("keeps verification as the next step after saving", () => {
    const saved = {
      ...gap,
      suggestions: [{ status: "applied", result_document_id: "doc-1" }],
    } as SupportCoverageGapDetail;
    expect(coverageNextStep(saved)).toContain("verify");
    expect(
      coverageStarterSuggestions(saved).map((item) => item.label),
    ).not.toContain("Prepare a fix");
  });
  it("uses only the current saved fix for a reopened issue", () => {
    const reopened = {
      ...gap,
      status_changed_at: "2026-10-12T10:00:00Z",
      suggestions: [{
        status: "applied", result_document_id: "doc-1", applied_at: "2026-10-11T12:00:00Z",
      }],
    } as SupportCoverageGapDetail;
    expect(coverageNextStep(reopened)).toBe("Prepare guidance.");
    reopened.suggestions[0].applied_at = "2026-10-12T12:00:00Z";
    expect(coverageNextStep(reopened)).toContain("verify");
  });
});

describe("saved coverage findings", () => {
  it("lists one source per conversation and every related article while limiting the visible citations", () => {
    const detail = {
      ...gap,
      confidence: 0.8,
      first_seen_at: "2026-09-20T10:00:00Z",
      last_seen_at: "2026-09-30T10:00:00Z",
      evidence_count: 50,
      conversations_all: 20,
      evidence: [1, 2, 3].flatMap(index => [
        { id: `ev-${index}-reply`, evidence_type: "human_reply_after_ai", conversation_id: `conv-${index}`, message_id: `reply-${index}`, sender_role: "user", excerpt: "Billing reviews corrections.", created_at: "2026-09-30T10:00:00Z" },
        { id: `ev-${index}-ask`, evidence_type: "human_reply_after_ai", conversation_id: `conv-${index}`, message_id: `ask-${index}`, sender_role: "customer", excerpt: `Question ${index}`, created_at: "2026-09-30T09:00:00Z" },
      ]),
      related_articles: [1, 2, 3].map(index => ({ document_id: `doc-${index}`, article_title: `Guidance ${index}` })),
    } as SupportCoverageGapDetail;
    const findings = coverageFindings(detail);
    expect(findings.references).toHaveLength(4);
    expect(findings.sources).toHaveLength(6);
    expect(findings.sources?.[0]).toMatchObject({ id: "conversation:conv-1", label: "Customer", content: "**Customer asked:** Question 1" });
    expect(JSON.stringify(findings.sources)).not.toContain("Billing reviews corrections.");
    expect(findings.source_summary).toBe("Showing the latest 3 of 20 conversations.");
    expect(findings.content).not.toContain("**What worked:**");
  });
  it("summarizes a conversation with the customer, their need and why the AI could not solve it", () => {
    const detail = {
      ...gap,
      confidence: 0.8,
      first_seen_at: "2026-09-20T10:00:00Z",
      last_seen_at: "2026-09-30T10:00:00Z",
      evidence: [{
        id: "ev-1", evidence_type: "daily_conversation_analysis", conversation_id: "conv-1", message_id: null, sender_role: "",
        excerpt: "Wants a discount", created_at: "2026-09-30T10:00:00Z",
        customer_name: "Tracey Smith", customer_email: "tracey@example.com",
        metadata: { customer_need: "Wants a recurring discount on a monthly plan", ai_failure: "No pricing policy for monthly discounts" },
      }],
      related_articles: [],
    } as unknown as SupportCoverageGapDetail;
    const source = coverageFindings(detail).sources?.[0];
    expect(source?.label).toBe("Tracey Smith · tracey@example.com");
    expect(source?.content).toBe("**Summary:** Wants a recurring discount on a monthly plan\n\n**Why the AI couldn't solve it:** No pricing policy for monthly discounts");
    expect(source?.reference).toMatchObject({ entity_type: "support_conversation", entity_id: "conv-1" });
  });
  it("explains the need, cause, confirmed answer and next step with descriptive sources", () => {
    const detail = {
      ...gap,
      confidence: 0.85,
      first_seen_at: "2026-09-20T10:00:00Z",
      last_seen_at: "2026-09-30T10:00:00Z",
      evidence_count: 9,
      evidence_all: 9,
      impact_explanation: "3 conversations in the last 30 days",
      analysis_explanation: {
        customer_need: "Correct an invoice.",
        ai_failure: "The correction process is missing.",
        human_resolution: "Billing reviews requests.",
        decision_reason: "Several conversations needed a human answer.",
      },
      evidence: [{ id: "ev-1", evidence_type: "daily_conversation_analysis", conversation_id: "conv-1", excerpt: "How can I correct my invoice?", created_at: "2026-09-30T10:00:00Z" }],
      related_articles: [{ document_id: "doc-1", article_title: "Billing overview" }],
    } as SupportCoverageGapDetail;
    const findings = coverageFindings(detail);
    expect(findings.content).toContain("**Customer need:** Correct an invoice.");
    expect(findings.content).toContain("**What's missing:** The correction process is missing.");
    expect(findings.content).toContain("**What worked:** Billing reviews requests.");
    expect(findings.content).toContain("**Next step:** Prepare guidance.");
    expect(findings.references?.[0].display_title).toContain("How can I correct my invoice?");
    const bundle = findings as unknown as Record<string, unknown>;
    expect(bundle.sources).toEqual(expect.arrayContaining([expect.objectContaining({ content: "**Customer asked:** How can I correct my invoice?", reference: expect.objectContaining({ entity_id: "conv-1" }) })]));
    expect(bundle.source_summary).toBeUndefined();
    expect(JSON.stringify(bundle.details)).toContain("Several conversations needed a human answer.");
  });
});
