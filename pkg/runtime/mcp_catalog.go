package runtime

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/aliothmoon/mcplex/pkg/capabilities"
)

// DiscoverDownstreamMCP returns a bounded, fail-open snapshot of configured downstream MCP servers.
func (e *Engine) DiscoverDownstreamMCP(ctx context.Context, cwd string) []capabilities.DownstreamServer {
	if e == nil {
		return nil
	}
	_, bridge, release := e.mcpCatalogResources(ctx, cwd)
	defer release()
	return bridge.DiscoverDownstream(ctx, cwd)
}

// CallDownstreamMCPToolRaw forwards a direct pinned tool call and preserves the downstream CallToolResult.
func (e *Engine) CallDownstreamMCPToolRaw(ctx context.Context, cwd, serverName, toolName string, arguments map[string]any) (json.RawMessage, error) {
	if e == nil {
		return nil, errors.New("runtime engine is closed")
	}
	_, bridge, release := e.mcpCatalogResources(ctx, cwd)
	defer release()
	return bridge.CallServerToolRaw(ctx, cwd, serverName, toolName, arguments)
}

func (e *Engine) mcpCatalogResources(ctx context.Context, cwd string) (*capabilities.StateStore, *capabilities.MCPBridge, func()) {
	sid := SessionIDFromContext(ctx)
	wsSet := e.EffectiveWorkspaces(sid)
	if cwd == "" && wsSet != nil {
		cwd = wsSet.PrimaryPath()
	}
	if cwd == "" {
		cwd = e.defaultCwd
	}
	pol := e.newPolicyForWorkspaces(cwd, wsSet)
	return e.workspaceResourcesForSet(wsSet, cwd, pol)
}
