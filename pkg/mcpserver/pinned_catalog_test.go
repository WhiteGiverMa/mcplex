package mcpserver

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ptcruntime "github.com/aliothmoon/mcplex/pkg/runtime"
)

type catalogMockTool struct {
	name        string
	description string
	inputSchema map[string]any
}

func newCatalogMockDownstream(t *testing.T, tools []catalogMockTool) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     any            `json:"id"`
			Method string         `json:"method"`
			Params map[string]any `json:"params"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"protocolVersion": "2025-11-25"},
			})
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			definitions := make([]map[string]any, 0, len(tools))
			for _, tool := range tools {
				definitions = append(definitions, map[string]any{
					"name":        tool.name,
					"description": tool.description,
					"inputSchema": tool.inputSchema,
					"annotations": map[string]any{"readOnlyHint": true},
				})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result":  map[string]any{"tools": definitions},
			})
		case "tools/call":
			name, _ := req.Params["name"].(string)
			arguments, _ := req.Params["arguments"].(map[string]any)
			_ = json.NewEncoder(w).Encode(map[string]any{
				"jsonrpc": "2.0",
				"id":      req.ID,
				"result": map[string]any{
					"content": []map[string]any{
						{"type": "text", "text": "called " + name},
						{"type": "image", "data": "aW1hZ2U=", "mimeType": "image/png"},
					},
					"isError":           name == "fail",
					"structuredContent": map[string]any{"tool": name, "arguments": arguments},
				},
			})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": req.ID, "result": map[string]any{}})
		}
	}))
}

func writeCatalogMCPConfig(t *testing.T, servers map[string]map[string]any) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "downstream-mcp.json")
	raw, err := json.Marshal(map[string]any{"mcpServers": servers})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func newCatalogTestEngine(t *testing.T, configPath string) *ptcruntime.Engine {
	t.Helper()
	eng := ptcruntime.NewEngineWithOptions(ptcruntime.EngineOptions{
		DataDir:        t.TempDir(),
		DefaultCwd:     t.TempDir(),
		MCPConfigPaths: []string{configPath},
	})
	t.Cleanup(eng.Close)
	return eng
}

func catalogRPC(t *testing.T, srv *Server, method string, params any) *jsonRPCResponse {
	t.Helper()
	rawParams, _ := json.Marshal(params)
	return srv.handleSingle(t.Context(), jsonRPCRequest{
		JSONRPC: "2.0",
		ID:      json.RawMessage(`1`),
		Method:  method,
		Params:  rawParams,
	})
}

func catalogInitializeInstructions(t *testing.T, srv *Server) string {
	t.Helper()
	resp := catalogRPC(t, srv, "initialize", map[string]any{"protocolVersion": "2025-11-25"})
	if resp.Error != nil {
		t.Fatalf("initialize failed: %+v", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var parsed struct {
		Instructions string `json:"instructions"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed.Instructions
}

func catalogToolsList(t *testing.T, srv *Server) []map[string]any {
	t.Helper()
	resp := catalogRPC(t, srv, "tools/list", map[string]any{})
	if resp.Error != nil {
		t.Fatalf("tools/list failed: %+v", resp.Error)
	}
	raw, _ := json.Marshal(resp.Result)
	var parsed struct {
		Tools []map[string]any `json:"tools"`
	}
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatal(err)
	}
	return parsed.Tools
}

func catalogToolNames(tools []map[string]any) []string {
	names := make([]string, 0, len(tools))
	for _, tool := range tools {
		name, _ := tool["name"].(string)
		names = append(names, name)
	}
	return names
}

func catalogExecDescription(t *testing.T, tools []map[string]any) string {
	t.Helper()
	for _, tool := range tools {
		if tool["name"] == "exec" {
			description, _ := tool["description"].(string)
			return description
		}
	}
	t.Fatal("exec tool not found")
	return ""
}

func TestDownstreamCatalogInjectedIntoInitializeAndExec(t *testing.T) {
	tools := []catalogMockTool{
		{name: "alpha", description: "Alpha", inputSchema: map[string]any{"type": "object"}},
		{name: "beta", description: "Beta", inputSchema: map[string]any{"type": "object"}},
		{name: "gamma", description: "Gamma", inputSchema: map[string]any{"type": "object"}},
		{name: "delta", description: "Delta", inputSchema: map[string]any{"type": "object"}},
		{name: "epsilon", description: "Epsilon", inputSchema: map[string]any{"type": "object"}},
		{name: "zeta", description: "Zeta", inputSchema: map[string]any{"type": "object"}},
		{name: "eta", description: "Eta", inputSchema: map[string]any{"type": "object"}},
		{name: "theta", description: "Theta", inputSchema: map[string]any{"type": "object"}},
	}
	downstream := newCatalogMockDownstream(t, tools)
	defer downstream.Close()
	configPath := writeCatalogMCPConfig(t, map[string]map[string]any{
		"catalog": {"url": downstream.URL},
	})
	eng := newCatalogTestEngine(t, configPath)
	srv := NewServerWithOptions(eng, ServerOptions{
		Instructions:    "BASE INSTRUCTIONS",
		ExecDescription: "BASE EXEC DESCRIPTION",
		CatalogPreview:  3,
	})

	want := "Downstream MCP servers (via mcp.<server>.<tool>): catalog [alpha, beta, delta, ... +5 more]"
	instructions := catalogInitializeInstructions(t, srv)
	if !strings.Contains(instructions, want) {
		t.Fatalf("initialize instructions missing catalog %q: %s", want, instructions)
	}
	toolsList := catalogToolsList(t, srv)
	if description := catalogExecDescription(t, toolsList); !strings.Contains(description, want) {
		t.Fatalf("exec description missing catalog %q: %s", want, description)
	}

	compact := NewServerWithOptions(eng, ServerOptions{
		Instructions:    "BASE INSTRUCTIONS",
		ExecDescription: "COMPACT EXEC DESCRIPTION",
		CatalogPreview:  3,
		CompactSchema:   true,
	})
	if instructions := catalogInitializeInstructions(t, compact); !strings.Contains(instructions, want) {
		t.Fatalf("compact server initialize instructions missing catalog: %s", instructions)
	}
	if description := catalogExecDescription(t, catalogToolsList(t, compact)); description != "COMPACT EXEC DESCRIPTION" {
		t.Fatalf("compact-schema exec description changed: %q", description)
	}
}

func TestDownstreamCatalogEmptyAndUnreachableAreNoOps(t *testing.T) {
	t.Run("empty", func(t *testing.T) {
		eng := newCatalogTestEngine(t, writeCatalogMCPConfig(t, map[string]map[string]any{}))
		srv := NewServerWithOptions(eng, ServerOptions{
			Instructions:    "BASE INSTRUCTIONS",
			ExecDescription: "BASE EXEC DESCRIPTION",
		})
		if got := catalogInitializeInstructions(t, srv); got != "BASE INSTRUCTIONS" {
			t.Fatalf("empty downstream changed instructions: %q", got)
		}
		tools := catalogToolsList(t, srv)
		if got := catalogExecDescription(t, tools); got != "BASE EXEC DESCRIPTION" {
			t.Fatalf("empty downstream changed exec description: %q", got)
		}
		if got := strings.Join(catalogToolNames(tools), ","); got != "exec" {
			t.Fatalf("empty downstream changed tools/list: %q", got)
		}
	})

	t.Run("unreachable", func(t *testing.T) {
		configPath := writeCatalogMCPConfig(t, map[string]map[string]any{
			"unreachable": {"url": "http://127.0.0.1:1/mcp"},
		})
		eng := newCatalogTestEngine(t, configPath)
		srv := NewServerWithOptions(eng, ServerOptions{
			Instructions:    "BASE INSTRUCTIONS",
			ExecDescription: "BASE EXEC DESCRIPTION",
		})
		if got := catalogInitializeInstructions(t, srv); got != "BASE INSTRUCTIONS" {
			t.Fatalf("unreachable downstream changed instructions: %q", got)
		}
		tools := catalogToolsList(t, srv)
		if got := catalogExecDescription(t, tools); got != "BASE EXEC DESCRIPTION" {
			t.Fatalf("unreachable downstream changed exec description: %q", got)
		}
	})
}

func TestPinnedConfigAndCLIExposeAndPassThrough(t *testing.T) {
	lookupSchema := map[string]any{
		"type": "object",
		"properties": map[string]any{
			"id": map[string]any{"type": "string"},
		},
		"required": []string{"id"},
	}
	tools := []catalogMockTool{
		{name: "fail", description: "Fail downstream", inputSchema: map[string]any{"type": "object"}},
		{name: "lookup", description: "Look up an item", inputSchema: lookupSchema},
		{name: "other", description: "Other downstream tool", inputSchema: map[string]any{"type": "object"}},
	}
	downstream := newCatalogMockDownstream(t, tools)
	defer downstream.Close()

	tests := []struct {
		name       string
		pinned     any
		cli        []string
		wantPinned []string
	}{
		{name: "pinned true", pinned: true, wantPinned: []string{"fail", "lookup", "other"}},
		{name: "pinned array", pinned: []string{"lookup"}, wantPinned: []string{"lookup"}},
		{name: "cli specific", cli: []string{"srv.lookup"}, wantPinned: []string{"lookup"}},
		{name: "cli server", cli: []string{"srv"}, wantPinned: []string{"fail", "lookup", "other"}},
		{name: "cli wildcard", cli: []string{"srv.*"}, wantPinned: []string{"fail", "lookup", "other"}},
		{name: "config and cli union", pinned: []string{"lookup"}, cli: []string{"srv.other"}, wantPinned: []string{"lookup", "other"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			serverConfig := map[string]any{"url": downstream.URL}
			if tt.pinned != nil {
				serverConfig["pinned"] = tt.pinned
			}
			configPath := writeCatalogMCPConfig(t, map[string]map[string]any{"srv": serverConfig})
			eng := newCatalogTestEngine(t, configPath)
			srv := NewServerWithOptions(eng, ServerOptions{
				Tools:          ToolSet{Docs: true},
				Pinned:         tt.cli,
				CatalogPreview: 2,
			})
			listed := catalogToolsList(t, srv)
			wantNames := append([]string{"exec", "docs"}, tt.wantPinned...)
			if got := strings.Join(catalogToolNames(listed), ","); got != strings.Join(wantNames, ",") {
				t.Fatalf("tools/list = %q, want %q", got, strings.Join(wantNames, ","))
			}

			var lookup map[string]any
			for _, tool := range listed {
				if tool["name"] == "lookup" {
					lookup = tool
					break
				}
			}
			if lookup == nil {
				t.Fatal("lookup tool not exposed")
			}
			if lookup["description"] != "Look up an item" {
				t.Fatalf("lookup description changed: %+v", lookup["description"])
			}
			rawSchema, _ := json.Marshal(lookup["inputSchema"])
			if !strings.Contains(string(rawSchema), `"id"`) || !strings.Contains(string(rawSchema), `"required"`) {
				t.Fatalf("lookup inputSchema changed: %s", rawSchema)
			}
			rawAnnotations, _ := json.Marshal(lookup["annotations"])
			if !strings.Contains(string(rawAnnotations), `"readOnlyHint":true`) {
				t.Fatalf("lookup annotations changed: %s", rawAnnotations)
			}

			call := catalogRPC(t, srv, "tools/call", map[string]any{
				"name":      "lookup",
				"arguments": map[string]any{"id": "SKU-42"},
			})
			if call.Error != nil {
				t.Fatalf("pinned tools/call failed: %+v", call.Error)
			}
			rawResult, _ := json.Marshal(call.Result)
			var result struct {
				Content []struct {
					Type     string `json:"type"`
					Text     string `json:"text"`
					Data     string `json:"data"`
					MimeType string `json:"mimeType"`
				} `json:"content"`
				IsError           bool           `json:"isError"`
				StructuredContent map[string]any `json:"structuredContent"`
			}
			if err := json.Unmarshal(rawResult, &result); err != nil {
				t.Fatal(err)
			}
			if result.IsError || len(result.Content) != 2 || result.Content[0].Text != "called lookup" || result.Content[1].MimeType != "image/png" {
				t.Fatalf("CallToolResult was not preserved: %s", rawResult)
			}
			if result.StructuredContent["tool"] != "lookup" {
				t.Fatalf("structuredContent tool missing: %s", rawResult)
			}
			arguments, _ := result.StructuredContent["arguments"].(map[string]any)
			if arguments["id"] != "SKU-42" {
				t.Fatalf("arguments were not forwarded: %s", rawResult)
			}
		})
	}

	t.Run("isError result preserved", func(t *testing.T) {
		configPath := writeCatalogMCPConfig(t, map[string]map[string]any{
			"srv": {"url": downstream.URL, "pinned": true},
		})
		eng := newCatalogTestEngine(t, configPath)
		srv := NewServerWithOptions(eng, ServerOptions{})
		call := catalogRPC(t, srv, "tools/call", map[string]any{"name": "fail", "arguments": map[string]any{}})
		if call.Error != nil {
			t.Fatalf("isError CallToolResult became an RPC error: %+v", call.Error)
		}
		rawResult, _ := json.Marshal(call.Result)
		if !strings.Contains(string(rawResult), `"isError":true`) {
			t.Fatalf("isError was not preserved: %s", rawResult)
		}
	})
}

func TestPinnedNameCollisionsAndPrefixes(t *testing.T) {
	first := newCatalogMockDownstream(t, []catalogMockTool{
		{name: "read", description: "First read", inputSchema: map[string]any{"type": "object"}},
		{name: "shared", description: "First shared", inputSchema: map[string]any{"type": "object"}},
	})
	defer first.Close()
	second := newCatalogMockDownstream(t, []catalogMockTool{
		{name: "shared", description: "Second shared", inputSchema: map[string]any{"type": "object"}},
	})
	defer second.Close()
	prefixed := newCatalogMockDownstream(t, []catalogMockTool{
		{name: "lookup", description: "Prefixed lookup", inputSchema: map[string]any{"type": "object"}},
	})
	defer prefixed.Close()
	configPath := writeCatalogMCPConfig(t, map[string]map[string]any{
		"a": {"url": first.URL, "pinned": true},
		"b": {"url": second.URL, "pinned": true},
		"c": {"url": prefixed.URL, "pinned": true, "pinPrefix": true},
	})
	eng := newCatalogTestEngine(t, configPath)
	srv := NewServerWithOptions(eng, ServerOptions{})
	listed := catalogToolsList(t, srv)
	if got, want := strings.Join(catalogToolNames(listed), ","), "exec,a__read,shared,b__shared,c__lookup"; got != want {
		t.Fatalf("collision names = %q, want %q", got, want)
	}

	call := catalogRPC(t, srv, "tools/call", map[string]any{"name": "a__read", "arguments": map[string]any{}})
	if call.Error != nil {
		t.Fatalf("collision-routed call failed: %+v", call.Error)
	}
	rawResult, _ := json.Marshal(call.Result)
	if !strings.Contains(string(rawResult), `"tool":"read"`) {
		t.Fatalf("collision-routed call used wrong original tool: %s", rawResult)
	}
}

func TestPinnedCatalogSkipsDirectToolsAndUnusedPinningIsNoOp(t *testing.T) {
	downstream := newCatalogMockDownstream(t, []catalogMockTool{
		{name: "alpha", description: "Alpha", inputSchema: map[string]any{"type": "object"}},
		{name: "beta", description: "Beta", inputSchema: map[string]any{"type": "object"}},
		{name: "gamma", description: "Gamma", inputSchema: map[string]any{"type": "object"}},
		{name: "delta", description: "Delta", inputSchema: map[string]any{"type": "object"}},
	})
	defer downstream.Close()
	configPath := writeCatalogMCPConfig(t, map[string]map[string]any{
		"srv": {"url": downstream.URL, "pinned": []string{"alpha"}},
	})
	eng := newCatalogTestEngine(t, configPath)
	srv := NewServerWithOptions(eng, ServerOptions{CatalogPreview: 2})
	instructions := catalogInitializeInstructions(t, srv)
	if !strings.Contains(instructions, "srv [beta, delta, ... +1 more]") {
		t.Fatalf("pinned tool was not skipped from catalog preview: %s", instructions)
	}
	if strings.Contains(instructions, "srv [alpha") {
		t.Fatalf("catalog still leads with pinned tool: %s", instructions)
	}
	if got := strings.Join(catalogToolNames(catalogToolsList(t, srv)), ","); got != "exec,alpha" {
		t.Fatalf("pinned tools/list = %q", got)
	}

	unpinnedConfig := writeCatalogMCPConfig(t, map[string]map[string]any{
		"srv": {"url": downstream.URL},
	})
	unpinnedEngine := newCatalogTestEngine(t, unpinnedConfig)
	unpinned := NewServerWithOptions(unpinnedEngine, ServerOptions{Tools: ToolSet{Docs: true}})
	listed := catalogToolsList(t, unpinned)
	if got := strings.Join(catalogToolNames(listed), ","); got != "exec,docs" {
		t.Fatalf("unused pinning changed tools/list: %q", got)
	}
	if description := catalogExecDescription(t, listed); !strings.Contains(description, "Downstream MCP servers") {
		t.Fatalf("catalog should still be injected when pinning is unused: %q", description)
	}
}

func TestCatalogPreviewZeroDisablesInjectionButKeepsPins(t *testing.T) {
	downstream := newCatalogMockDownstream(t, []catalogMockTool{
		{name: "lookup", description: "Lookup", inputSchema: map[string]any{"type": "object"}},
	})
	defer downstream.Close()
	configPath := writeCatalogMCPConfig(t, map[string]map[string]any{
		"srv": {"url": downstream.URL, "pinned": true},
	})
	eng := newCatalogTestEngine(t, configPath)
	srv := NewServerWithOptions(eng, ServerOptions{
		Instructions:    "BASE INSTRUCTIONS",
		ExecDescription: "BASE EXEC DESCRIPTION",
		CatalogPreview:  0,
		CatalogDisabled: true,
	})
	if got := catalogInitializeInstructions(t, srv); got != "BASE INSTRUCTIONS" {
		t.Fatalf("catalog-preview 0 changed instructions: %q", got)
	}
	listed := catalogToolsList(t, srv)
	if got := catalogExecDescription(t, listed); got != "BASE EXEC DESCRIPTION" {
		t.Fatalf("catalog-preview 0 changed exec description: %q", got)
	}
	if got := strings.Join(catalogToolNames(listed), ","); got != "exec,lookup" {
		t.Fatalf("catalog-preview 0 disabled pinned tools: %q", got)
	}
}
