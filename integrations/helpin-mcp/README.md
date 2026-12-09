# Helpin MCP workflow package

See the [complete Helpin Public MCP capability and operations guide](../../docs/public-mcp-server.md) for the architecture, tool catalog, authorization model, UI, limits, and rollout controls.

This integration is implemented for controlled beta. The endpoint below is the
configured hosted destination, not a guarantee that the service is enabled for
your deployment or workspace. Check the linked guide's enablement requirements
before connecting. Self-hosted clients use their operator's configured MCP URL.

Connect an authorized remote MCP client to:

```text
https://mcp.helpin.ai/mcp
```

Use OAuth for an individual user. Use a restricted service token only for a named, headless workflow. Each credential is bound to one Helpin workspace, and the server reapplies workspace policy, membership, RBAC, module access, scopes, and toolsets on every call.

Client configuration uses the same remote URL:

```json
{
  "mcpServers": {
    "helpin": {
      "url": "https://mcp.helpin.ai/mcp"
    }
  }
}
```

The `skills/` folders are Codex-compatible adapters. The Markdown files in `prompts/` are portable workflow sources for clients that support MCP prompts or their own command format. No package contains a credential.

Safe defaults:

- start with context, PM read, Docs read, and agent read toolsets
- keep the connection read-only unless bounded mutations are needed
- use a stable `idempotency_key` on every mutation
- poll `get_agent_run`; v1 does not send completion webhooks
- when a user says “publish,” pass the current draft’s ID or Helpin link to `publish_document` using a connection with the `helpin.docs.publish` scope
- stop before customer-visible sends, deletion, member/security changes, or integration management

## Workspace onboarding

For the full workspace, use the [workspace setup prompt](prompts/setup_workspace.md)
or select `setup_workspace` in a client that supports MCP prompts. The
`get_workspace_setup` tool returns workspace essentials and selected goals with
current checks and links to Helpin's UI. Start with Context read access; grant
module read access only for areas the user wants inspected. Scripts can read the
same snapshot through `GET /public/v1/setup` with an authorized workspace token.
The signup flow offers UI or assistant setup after workspace creation; existing
workspaces can use **Set up with AI** in the Setup guide.

Teams and invitations use the existing settings UI, preserving its validation,
role choices and defaults. This workflow adds no direct administrative mutation
tools. An invitation check does not imply delivery or acceptance.

For support-only onboarding, use the [support onboarding skill](skills/helpin-support-onboarding/SKILL.md) to
inspect existing support setup and continue through browser handoffs. Connect as
a support administrator with Support read access; add Docs scopes only when
needed. `get_support_setup` returns current checks and instructions. The external
client must supply browser tools, or the user follows the returned links manually.
This workflow does not grant browser permissions or automatically enable live AI.

The manifest's excluded actions describe direct MCP operations. Workspace onboarding
can guide separately authorized browser actions through the existing Helpin UI;
it does not expand a token's scopes or bypass workspace policy.
