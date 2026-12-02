package model

import (
	"context"
	"strings"
)

type mcpClientNameKey struct{}

// WithMCPClientName carries the authenticated calling application's display name.
func WithMCPClientName(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, mcpClientNameKey{}, strings.TrimSpace(name))
}

func MCPClientName(ctx context.Context) string {
	name, _ := ctx.Value(mcpClientNameKey{}).(string)
	return name
}

// ActionSourceMetadata identifies the app that initiated a teammate action.
func ActionSourceMetadata(ctx context.Context) map[string]any {
	if name := MCPClientName(ctx); name != "" {
		return map[string]any{"mcp_client_name": name}
	}
	link, ok := SlackSource(ctx)
	if !ok {
		return nil
	}
	metadata := map[string]any{"via": "slack"}
	if link != "" {
		metadata["slack_permalink"] = link
	}
	return metadata
}
