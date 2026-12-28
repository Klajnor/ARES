package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"ares/internal/config"
	"ares/internal/tools"
)

const scSecret = "sk-test-secret"

func scIsolateEnv(t *testing.T) {
	t.Helper()
	isolateProcessEnv(t,
		"AI_API_KEY", "ARES_API_KEY", "ARES_PROVIDER", "ARES_MODEL",
		"ARES_BASE_URL", "ARES_REASONING_EFFORT", "ARES_LANG", "ARES_DATA_DIR",
		"ARES_AGENTS_FILE", "ARES_ROLES_FILE", "ARES_LLM_TIMEOUT",
		"ARES_CONTEXT_WINDOW", "ARES_COMPACT_RESERVE", "ARES_COMPACT_KEEP_TOKENS",
		"ARES_QUEUE_MODE", "ARES_STEERING_MODE", "ARES_FOLLOWUP_MODE",
		"ARES_TOOL_EXECUTION", "OPENCODE_API_KEY",
	)
}

type scProbeRequest struct {
	Path    string
	Auth    string
	XAPIKey string
	Model   string
}

type scProbeServer struct {
	srv  *httptest.Server
	mu   sync.Mutex
	reqs []scProbeRequest
}

func newSCProbeServer(t *testing.T, statusFor func(model string) (int, string)) *scProbeServer {
	t.Helper()
	ps := &scProbeServer{}
	ps.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		ps.mu.Lock()
		ps.reqs = append(ps.reqs, scProbeRequest{Path: r.URL.Path, Auth: r.Header.Get("Authorization"), XAPIKey: r.Header.Get("x-api-key"), Model: body.Model})
		ps.mu.Unlock()
		status, text := 200, ""
		if statusFor != nil {
			status, text = statusFor(body.Model)
		}
		if status == 0 {
			status = 200
		}
		if text == "" && status == 200 {
			if r.URL.Path == "/v1/messages" {
				text = `{"content":[{"type":"text","text":"ok"}],"stop_reason":"end_turn"}`
			} else {
				text = `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = io.WriteString(w, text)
	}))
	t.Cleanup(ps.srv.Close)
	return ps
}

func (p *scProbeServer) requests() []scProbeRequest {
	p.mu.Lock()
	defer p.mu.Unlock()
	return append([]scProbeRequest(nil), p.reqs...)
}

func (p *scProbeServer) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return len(p.reqs)
}

func newSCRuntime(t *testing.T, settingsDir, baseURL string) *Runtime {
	t.Helper()
	root := t.TempDir()
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rt, err := New(Options{
		RootDir:     root,
		Workspace:   ws,
		SettingsDir: settingsDir,
		Env: map[string]string{
			"ARES_LANG":     "en",
			"ARES_DATA_DIR": filepath.Join(t.TempDir(), "data"),
			"ARES_PROVIDER": "openai",
			"ARES_BASE_URL": baseURL,
			"ARES_MODEL":    "m-default",
			"AI_API_KEY":    scSecret,
		},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	t.Cleanup(rt.Close)
	return rt
}

func scTool(t *testing.T, rt *Runtime) tools.Tool {
	t.Helper()
	for _, tl := range rt.Tools {
		if tl.Name == "self_config" {
			return tl
		}
	}
	t.Fatal("self_config tool not found in Runtime.Tools")
	return tools.Tool{}
}

func scCall(t *testing.T, tool tools.Tool, role string, args map[string]any) (string, error) {
	t.Helper()
	return tool.Execute(context.Background(), args, tools.ToolContext{Role: role})
}

func scValidConfig(baseURL string) map[string]any {
	return map[string]any{
		"default_agent": "coder",
		"agents": map[string]any{
			"coder": map[string]any{
				"description": "Coder agent",
				"system":      "You are <coder>.",
				"tools":       []string{"self_read", "self_config"},
				"model":       "m-coder",
				"thinking":    "low",
				"provider":    "openai",
				"base_url":    baseURL,
			},
		},
	}
}

func scDecodeValidation(t *testing.T, out string) selfConfigValidation {
	t.Helper()
	var res selfConfigValidation
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("validation JSON: %v\n%s", err, out)
	}
	return res
}

func scDecodeMap(t *testing.T, out string) map[string]any {
	t.Helper()
	var res map[string]any
	if err := json.Unmarshal([]byte(out), &res); err != nil {
		t.Fatalf("JSON: %v\n%s", err, out)
	}
	return res
}

func TestSelfConfigToolRegistrationAndRoleMatrix(t *testing.T) {
	scIsolateEnv(t)
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), server.srv.URL)

	tool := scTool(t, rt)
	if tool.ExecutionMode != "sequential" {
		t.Errorf("ExecutionMode = %q, want sequential", tool.ExecutionMode)
	}
	if strings.TrimSpace(tool.Description) == "" {
		t.Error("empty description")
	}
	var schema struct {
		Properties struct {
			Action struct {
				Enum []string `json:"enum"`
			} `json:"action"`
		} `json:"properties"`
		Required []string `json:"required"`
	}
	if err := json.Unmarshal(tool.Parameters, &schema); err != nil {
		t.Fatalf("tool schema JSON: %v", err)
	}
	for _, want := range []string{"get", "validate", "apply"} {
		found := false
		for _, v := range schema.Properties.Action.Enum {
			if v == want {
				found = true
			}
		}
		if !found {
			t.Errorf("action enum missing %q", want)
		}
	}
	if len(schema.Required) != 1 || schema.Required[0] != "action" {
		t.Errorf("required = %v, want [action]", schema.Required)
	}

	for _, role := range []string{"orchestrator_smart", "orchestrator", "build", "plan", "worker", "reviewer", "worker-very-smart"} {
		rc := rt.Roles.Role(role)
		if rc == nil {
			t.Fatalf("role %s missing", role)
		}
		listed := false
		for _, name := range rc.Tools {
			if name == "self_config" {
				listed = true
			}
		}
		if !listed {
			t.Errorf("role %s tools missing self_config: %v", role, rc.Tools)
		}
		found := false
		for _, tl := range rt.Roles.ToolsForRole(role, rt.Tools) {
			if tl.Name == "self_config" {
				found = true
			}
		}
		if !found {
			t.Errorf("role %s ToolsForRole missing self_config", role)
		}
	}
}

func TestSelfConfigGetNoSecrets(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)

	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "get"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(out, scSecret) || strings.Contains(out, "AI_API_KEY") {
		t.Errorf("get output leaks secrets: %s", out)
	}
	res := scDecodeMap(t, out)
	fileInfo, ok := res["agents_file"].(map[string]any)
	if !ok {
		t.Fatalf("agents_file = %#v", res["agents_file"])
	}
	if fileInfo["path"] != filepath.Join(settingsDir, "agents.json") || fileInfo["exists"] != false || fileInfo["content"] != nil {
		t.Errorf("agents_file = %#v", fileInfo)
	}
	if res["default_agent"] != "orchestrator_smart" {
		t.Errorf("default_agent = %v", res["default_agent"])
	}
	agents, ok := res["agents"].([]any)
	if !ok || len(agents) != 8 {
		t.Fatalf("agents = %#v", res["agents"])
	}
	first := agents[0].(map[string]any)
	for _, field := range []string{"name", "mode", "hidden", "description", "provider", "model", "base_url", "reasoning_effort", "can_delegate", "delegate_to", "max_steps"} {
		if _, ok := first[field]; !ok {
			t.Errorf("agent missing field %q: %#v", field, first)
		}
	}
	settingsInfo := res["settings"].(map[string]any)
	if settingsInfo["ARES_MODEL"] != "m-default" || settingsInfo["ARES_PROVIDER"] != "openai" || settingsInfo["ARES_BASE_URL"] != server.srv.URL {
		t.Errorf("settings = %#v", settingsInfo)
	}
	if _, ok := settingsInfo["AI_API_KEY"]; ok {
		t.Error("settings must not contain AI_API_KEY")
	}
}

func TestSelfConfigValidateSchemaErrorsNoNetwork(t *testing.T) {
	scIsolateEnv(t)
	cases := map[string]map[string]any{
		"unknown agent field": {"agents": map[string]any{"worker": map[string]any{"bogus": true}}},
		"unknown root field":  {"bogus": 1},
		"bad mode":            {"agents": map[string]any{"worker": map[string]any{"mode": "boss"}}},
		"unknown preset":      {"agents": map[string]any{"worker": map[string]any{"model": "nosuch/model"}}},
		"unknown default":     {"default_agent": "ghost"},
		"unknown tool":        {"agents": map[string]any{"worker": map[string]any{"tools": []string{"no_such_tool"}}}},
	}
	for name, cfg := range cases {
		t.Run(name, func(t *testing.T) {
			scIsolateEnv(t)
			server := newSCProbeServer(t, nil)
			rt := newSCRuntime(t, t.TempDir(), server.srv.URL)
			tool := scTool(t, rt)
			for _, action := range []string{"validate", "apply"} {
				out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": action, "config": cfg})
				if err != nil {
					t.Fatalf("%s: unexpected tool error: %v", action, err)
				}
				res := scDecodeValidation(t, out)
				if res.OK || len(res.Errors) == 0 {
					t.Errorf("%s: expected ok=false with errors, got %+v", action, res)
				}
			}
			if server.count() != 0 {
				t.Errorf("network probe must not run on schema error, got %d requests", server.count())
			}
		})
	}
}

func TestSelfConfigValidateProbeSuccess(t *testing.T) {
	scIsolateEnv(t)
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), server.srv.URL)
	tool := scTool(t, rt)

	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "validate", "config": scValidConfig(server.srv.URL)})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	if strings.Contains(out, scSecret) {
		t.Errorf("validate output leaks secret: %s", out)
	}
	res := scDecodeValidation(t, out)
	if !res.OK || len(res.Errors) != 0 {
		t.Fatalf("validate res = %+v", res)
	}
	if res.DefaultAgent != "coder" || res.AgentsCount != 9 {
		t.Errorf("default_agent=%q agents_count=%d", res.DefaultAgent, res.AgentsCount)
	}
	if len(res.Probed) != 2 {
		t.Fatalf("probed = %+v, want 2 distinct models", res.Probed)
	}
	models := map[string]bool{}
	for _, p := range res.Probed {
		if !p.OK || p.Error != "" {
			t.Errorf("probe failed: %+v", p)
		}
		models[p.Model] = true
	}
	if !models["m-default"] || !models["m-coder"] {
		t.Errorf("probed models = %v", models)
	}
	reqs := server.requests()
	if len(reqs) != 2 {
		t.Fatalf("requests = %+v", reqs)
	}
	for _, req := range reqs {
		if req.Path != "/chat/completions" || req.Auth != "Bearer "+scSecret {
			t.Errorf("request = %+v", req)
		}
	}
}

func TestSelfConfigProbeFailureBlocksApply(t *testing.T) {
	for _, status := range []int{401, 404, 500} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			scIsolateEnv(t)
			server := newSCProbeServer(t, func(model string) (int, string) {
				if model == "bad-model" {
					return status, `{"error":{"message":"model bad-model rejected for ` + scSecret + `"}}`
				}
				return 200, ""
			})
			settingsDir := t.TempDir()
			rt := newSCRuntime(t, settingsDir, server.srv.URL)
			tool := scTool(t, rt)
			cfg := map[string]any{
				"agents": map[string]any{
					"worker": map[string]any{"model": "bad-model", "provider": "openai", "base_url": server.srv.URL},
				},
			}
			out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "apply", "config": cfg})
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			if strings.Contains(out, scSecret) {
				t.Errorf("apply output leaks secret: %s", out)
			}
			res := scDecodeValidation(t, out)
			if res.OK || len(res.Errors) == 0 {
				t.Fatalf("expected ok=false, got %+v", res)
			}
			if len(res.Probed) == 0 {
				t.Error("expected probed entries")
			}
			if _, err := os.Stat(filepath.Join(settingsDir, "agents.json")); !os.IsNotExist(err) {
				t.Errorf("agents.json must not be written on probe failure (err=%v)", err)
			}
			if rt.Roles.Role("worker").Model == "bad-model" {
				t.Error("runtime roles must not change on probe failure")
			}
		})
	}
}

func TestSelfConfigApplyConfigWritesCanonicalAndReloads(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)

	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "apply", "config": scValidConfig(server.srv.URL)})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	res := scDecodeMap(t, out)
	if res["ok"] != true {
		t.Fatalf("apply result = %s", out)
	}
	if res["default_agent"] != "coder" {
		t.Errorf("default_agent = %v", res["default_agent"])
	}
	if res["note"] != "changes take effect from the next turn" {
		t.Errorf("note = %v", res["note"])
	}
	applied := res["applied"].(map[string]any)
	path := filepath.Join(settingsDir, "agents.json")
	if applied["agents_file"] != path {
		t.Errorf("agents_file = %v, want %s", applied["agents_file"], path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read agents.json: %v", err)
	}
	text := string(data)
	if !strings.Contains(text, "\n  \"agents\"") || !strings.HasSuffix(text, "}\n") {
		t.Errorf("agents.json not canonical:\n%s", text)
	}
	if !strings.Contains(text, "<coder>") || strings.Contains(text, `\u003c`) {
		t.Errorf("agents.json must not HTML-escape:\n%s", text)
	}
	var parsed any
	if err := json.Unmarshal(data, &parsed); err != nil {
		t.Errorf("agents.json invalid JSON: %v", err)
	}
	if rt.Primary != "coder" || rt.Roles.Primary != "coder" {
		t.Errorf("primary = %q / %q, want coder", rt.Primary, rt.Roles.Primary)
	}
	coder := rt.Roles.Role("coder")
	if coder == nil || coder.Model != "m-coder" || coder.ReasoningEffort != "low" || coder.BaseURL != server.srv.URL || coder.SystemPrompt != "You are <coder>." {
		t.Errorf("coder = %+v", coder)
	}
	// get reflects the new file
	getOut, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "get"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	getRes := scDecodeMap(t, getOut)
	fileInfo := getRes["agents_file"].(map[string]any)
	if fileInfo["exists"] != true || fileInfo["content"] == nil {
		t.Errorf("agents_file after apply = %#v", fileInfo)
	}
	if getRes["default_agent"] != "coder" {
		t.Errorf("get default_agent = %v", getRes["default_agent"])
	}
}

func TestSelfConfigApplySettingsOnly(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)

	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{
		"action":   "apply",
		"settings": map[string]any{"ARES_MODEL": "m-new", "ARES_REASONING_EFFORT": "high", "ARES_CONTEXT_WINDOW": "64000"},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	res := scDecodeMap(t, out)
	if res["ok"] != true {
		t.Fatalf("apply result = %s", out)
	}
	reqs := server.requests()
	if len(reqs) != 1 || reqs[0].Model != "m-new" {
		t.Errorf("expected single probe for m-new, got %+v", reqs)
	}
	if rt.Config.Model != "m-new" || rt.Config.ReasoningEffort != "high" || rt.Config.ContextWindow != 64000 || !rt.Config.ContextWindowExplicit {
		t.Errorf("rt.Config after settings = %+v", rt.Config)
	}
	primary := rt.Roles.PrimaryRole()
	if primary.Model != "m-new" || primary.ReasoningEffort != "high" {
		t.Errorf("primary after settings = %+v", primary)
	}
	for k, want := range map[string]string{"ARES_MODEL": "m-new", "ARES_REASONING_EFFORT": "high", "ARES_CONTEXT_WINDOW": "64000"} {
		if v, ok := dbSettingsValue(t, settingsDir, k); !ok || v != want {
			t.Errorf("DB[%s] = %q, %v; want %q", k, v, ok, want)
		}
	}
	if _, err := os.Stat(filepath.Join(settingsDir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("settings-only apply must not create agents.json")
	}
	applied := res["applied"].(map[string]any)
	if _, ok := applied["agents_file"]; ok {
		t.Errorf("settings-only applied must not include agents_file: %s", out)
	}
	settingsChanged := applied["settings"].(map[string]any)
	if settingsChanged["ARES_MODEL"] != "m-new" || settingsChanged["ARES_REASONING_EFFORT"] != "high" || settingsChanged["ARES_CONTEXT_WINDOW"] != "64000" {
		t.Errorf("applied.settings = %#v", settingsChanged)
	}
}

func TestSelfConfigApplyBothConfigAndSettings(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)

	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{
		"action":   "apply",
		"config":   scValidConfig(server.srv.URL),
		"settings": map[string]any{"ARES_MODEL": "m-global", "ARES_REASONING_EFFORT": "medium"},
	})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	res := scDecodeMap(t, out)
	if res["ok"] != true {
		t.Fatalf("apply result = %s", out)
	}
	if server.count() != 2 {
		t.Errorf("expected 2 probes (m-global + m-coder), got %+v", server.requests())
	}
	if rt.Primary != "coder" {
		t.Errorf("primary = %q, want coder", rt.Primary)
	}
	if got := rt.Roles.Role("coder").Model; got != "m-coder" {
		t.Errorf("coder model = %q", got)
	}
	if got := rt.Roles.Role("worker").Model; got != "m-global" {
		t.Errorf("worker model = %q", got)
	}
	if rt.Config.Model != "m-global" || rt.Config.ReasoningEffort != "medium" {
		t.Errorf("rt.Config = %+v", rt.Config)
	}
	if _, err := os.Stat(filepath.Join(settingsDir, "agents.json")); err != nil {
		t.Errorf("agents.json should exist: %v", err)
	}
}

func TestSelfConfigSettingsValidationErrorsNoWrite(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)

	// invalid value -> ok=false, no probe, no files/DB
	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "apply", "settings": map[string]any{"ARES_LLM_TIMEOUT": "bad"}})
	if err != nil {
		t.Fatalf("apply invalid value: unexpected error: %v", err)
	}
	res := scDecodeValidation(t, out)
	if res.OK || len(res.Errors) == 0 || !strings.Contains(strings.Join(res.Errors, ";"), "ARES_LLM_TIMEOUT") {
		t.Errorf("invalid value result = %+v", res)
	}
	if server.count() != 0 {
		t.Errorf("no network expected for invalid setting, got %d", server.count())
	}
	if _, err := os.Stat(config.SettingsDBPath(settingsDir)); !os.IsNotExist(err) {
		t.Errorf("settings DB must not be created on validation error")
	}

	// unsupported key -> clear error
	_, err = scCall(t, tool, "orchestrator_smart", map[string]any{"action": "apply", "settings": map[string]any{"AI_API_KEY": "sk-hack"}})
	if err == nil || !strings.Contains(err.Error(), "unsupported setting") || !strings.Contains(err.Error(), "AI_API_KEY") {
		t.Errorf("unsupported key error = %v", err)
	}
	if server.count() != 0 {
		t.Errorf("no network expected for unsupported key, got %d", server.count())
	}
	if _, err := os.Stat(filepath.Join(settingsDir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("agents.json must not exist")
	}
}

func TestSelfConfigRequiresConfigOrSettings(t *testing.T) {
	scIsolateEnv(t)
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), server.srv.URL)
	tool := scTool(t, rt)
	for _, action := range []string{"validate", "apply"} {
		if _, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": action}); err == nil {
			t.Errorf("%s without config/settings must error", action)
		}
	}
	if _, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "nope"}); err == nil {
		t.Error("unknown action must error")
	}
}

func TestSelfConfigApplyRollbackRemovesCreatedFile(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)
	rt.selfConfigHook = func(stage string) error {
		if stage == "reload" {
			return errors.New("boom reload")
		}
		return nil
	}

	_, err := scCall(t, tool, "orchestrator_smart", map[string]any{
		"action":   "apply",
		"config":   scValidConfig(server.srv.URL),
		"settings": map[string]any{"ARES_MODEL": "m-new", "ARES_REASONING_EFFORT": "high"},
	})
	if err == nil || !strings.Contains(err.Error(), "boom reload") {
		t.Fatalf("expected injected error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(settingsDir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("created agents.json must be removed on rollback (err=%v)", err)
	}
	if rt.Primary != "orchestrator_smart" || rt.Roles.Role("coder") != nil {
		t.Errorf("roles not restored: primary=%q coder=%v", rt.Primary, rt.Roles.Role("coder"))
	}
	if rt.Config.Model != "m-default" || rt.Config.ReasoningEffort != "" {
		t.Errorf("settings not restored: model=%q effort=%q", rt.Config.Model, rt.Config.ReasoningEffort)
	}
	if _, ok := dbSettingsValue(t, settingsDir, "ARES_MODEL"); ok {
		t.Error("DB ARES_MODEL must be deleted on rollback")
	}
	if _, ok := dbSettingsValue(t, settingsDir, "ARES_REASONING_EFFORT"); ok {
		t.Error("DB ARES_REASONING_EFFORT must be deleted on rollback")
	}
}

func TestSelfConfigApplyRollbackRestoresExistingFileAndSettings(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	oldContent := "{\"agents\":{\"worker\":{\"model\":\"m-old\"}}}\n"
	agentsPath := filepath.Join(settingsDir, "agents.json")
	if err := os.WriteFile(agentsPath, []byte(oldContent), 0o644); err != nil {
		t.Fatal(err)
	}
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	if rt.Roles.Role("worker").Model != "m-old" {
		t.Fatalf("initial worker model = %q", rt.Roles.Role("worker").Model)
	}
	if err := rt.PersistSettings(map[string]string{"ARES_REASONING_EFFORT": "low"}, nil); err != nil {
		t.Fatalf("seed settings: %v", err)
	}
	tool := scTool(t, rt)
	rt.selfConfigHook = func(stage string) error {
		if stage == "reload" {
			return errors.New("boom reload")
		}
		return nil
	}
	_, err := scCall(t, tool, "orchestrator_smart", map[string]any{
		"action":   "apply",
		"config":   scValidConfig(server.srv.URL),
		"settings": map[string]any{"ARES_REASONING_EFFORT": "high", "ARES_MODEL": "m-new"},
	})
	if err == nil {
		t.Fatal("expected injected error")
	}
	data, err := os.ReadFile(agentsPath)
	if err != nil {
		t.Fatalf("read restored agents.json: %v", err)
	}
	if string(data) != oldContent {
		t.Errorf("agents.json not restored: %q, want %q", string(data), oldContent)
	}
	if rt.Primary != "orchestrator_smart" || rt.Roles.Role("worker").Model != "m-old" {
		t.Errorf("roles not restored: primary=%q worker=%q", rt.Primary, rt.Roles.Role("worker").Model)
	}
	if v, ok := dbSettingsValue(t, settingsDir, "ARES_REASONING_EFFORT"); !ok || v != "low" {
		t.Errorf("DB ARES_REASONING_EFFORT = %q, %v; want low", v, ok)
	}
	if _, ok := dbSettingsValue(t, settingsDir, "ARES_MODEL"); ok {
		t.Error("DB ARES_MODEL must be deleted on rollback")
	}
	if rt.Config.ReasoningEffort != "low" || rt.Config.Model != "m-default" {
		t.Errorf("config after rollback: effort=%q model=%q", rt.Config.ReasoningEffort, rt.Config.Model)
	}
}

func TestSelfConfigInvalidBaseURLMasksUserinfo(t *testing.T) {
	scIsolateEnv(t)
	cases := []string{
		"ftp://user:secretpw@host/v1",
		"https://u:secretpw@bad host/v1",
	}
	for _, rawURL := range cases {
		t.Run(rawURL, func(t *testing.T) {
			scIsolateEnv(t)
			server := newSCProbeServer(t, nil)
			rt := newSCRuntime(t, t.TempDir(), server.srv.URL)
			tool := scTool(t, rt)
			for _, action := range []string{"validate", "apply"} {
				out, err := scCall(t, tool, "orchestrator_smart", map[string]any{
					"action":   action,
					"settings": map[string]any{"ARES_BASE_URL": rawURL},
				})
				if err != nil {
					if strings.Contains(err.Error(), "secretpw") {
						t.Errorf("%s error leaks password: %v", action, err)
					}
					continue
				}
				if strings.Contains(out, "secretpw") {
					t.Errorf("%s output leaks password: %s", action, out)
				}
				res := scDecodeValidation(t, out)
				if res.OK || len(res.Errors) == 0 {
					t.Errorf("%s expected ok=false, got %+v", action, res)
				}
			}
			if server.count() != 0 {
				t.Errorf("no probe expected, got %d requests", server.count())
			}
		})
	}
}

func TestSelfConfigValidateMissingAgentsFileNoProbe(t *testing.T) {
	scIsolateEnv(t)
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), server.srv.URL)
	tool := scTool(t, rt)
	t.Setenv("ARES_AGENTS_FILE", filepath.Join(t.TempDir(), "missing.json"))
	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "validate", "config": scValidConfig(server.srv.URL)})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	res := scDecodeValidation(t, out)
	if res.OK || len(res.Errors) == 0 {
		t.Fatalf("expected ok=false, got %+v", res)
	}
	joined := strings.Join(res.Errors, "; ")
	if !strings.Contains(joined, "ARES_AGENTS_FILE") || !strings.Contains(joined, "missing.json") {
		t.Errorf("error does not mention missing ARES_AGENTS_FILE: %s", joined)
	}
	if server.count() != 0 {
		t.Errorf("no probe expected when agents file is missing, got %d requests", server.count())
	}
}

func TestSelfConfigFailedApplyBeforePersistCreatesNoDB(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)
	rt.selfConfigHook = func(stage string) error {
		if stage == "write" {
			return errors.New("boom write")
		}
		return nil
	}
	_, err := scCall(t, tool, "orchestrator_smart", map[string]any{
		"action":   "apply",
		"config":   scValidConfig(server.srv.URL),
		"settings": map[string]any{"ARES_MODEL": "m-new"},
	})
	if err == nil || !strings.Contains(err.Error(), "boom write") {
		t.Fatalf("expected injected error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(settingsDir, "agents.json")); !os.IsNotExist(err) {
		t.Errorf("agents.json must be removed on rollback (err=%v)", err)
	}
	if _, err := os.Stat(config.SettingsDBPath(settingsDir)); !os.IsNotExist(err) {
		t.Errorf("ares.db must not be created on failed apply before PersistSettings (err=%v)", err)
	}
}

func TestSelfConfigProbeDedupeIncludesAPIKey(t *testing.T) {
	scIsolateEnv(t)
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		auth := r.Header.Get("Authorization")
		mu.Lock()
		seen = append(seen, body.Model+"|"+auth)
		mu.Unlock()
		if auth == "Bearer bad-key" {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"message":"bad key"}}`)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"OK"},"finish_reason":"stop"}]}`)
	}))
	defer srv.Close()

	rt := newSCRuntime(t, t.TempDir(), srv.URL)
	rt.Env["SC_KEY_A"] = "good-key"
	rt.Env["SC_KEY_B"] = "bad-key"
	tool := scTool(t, rt)
	cfg := map[string]any{
		"agents": map[string]any{
			"worker":   map[string]any{"model": "m-shared", "api_key_env": "SC_KEY_A", "provider": "openai", "base_url": srv.URL},
			"reviewer": map[string]any{"model": "m-shared", "api_key_env": "SC_KEY_B", "provider": "openai", "base_url": srv.URL},
		},
	}
	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "validate", "config": cfg})
	if err != nil {
		t.Fatalf("validate: %v", err)
	}
	res := scDecodeValidation(t, out)
	if res.OK {
		t.Fatalf("expected ok=false because one role key is rejected: %+v", res)
	}
	sharedProbes := 0
	sawFail, sawOK := false, false
	for _, p := range res.Probed {
		if p.Model == "m-shared" {
			sharedProbes++
			if p.OK {
				sawOK = true
			} else {
				sawFail = true
			}
		}
	}
	if sharedProbes != 2 || !sawOK || !sawFail {
		t.Errorf("expected 2 m-shared probes (one ok, one failed), got shared=%d ok=%v fail=%v probed=%+v", sharedProbes, sawOK, sawFail, res.Probed)
	}
	joined := strings.Join(seen, ";")
	if !strings.Contains(joined, "Bearer good-key") || !strings.Contains(joined, "Bearer bad-key") {
		t.Errorf("both keys must be probed separately, seen = %s", joined)
	}
}

func TestSelfConfigGetMasksUserinfoInFileContent(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	agentsJSON := `{"agents":{"worker":{"model":"m-old","base_url":"https://user:secretpw@example.invalid/v1"}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)
	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "get"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if strings.Contains(out, "secretpw") {
		t.Errorf("get output leaks password: %s", out)
	}
	res := scDecodeMap(t, out)
	fileInfo := res["agents_file"].(map[string]any)
	if fileInfo["content_masked"] != true {
		t.Errorf("content_masked = %v, want true", fileInfo["content_masked"])
	}
	content, ok := fileInfo["content"].(map[string]any)
	if !ok {
		t.Fatalf("content = %#v", fileInfo["content"])
	}
	agentsMap := content["agents"].(map[string]any)
	worker := agentsMap["worker"].(map[string]any)
	if worker["base_url"] != "https://***@example.invalid/v1" {
		t.Errorf("masked base_url = %v", worker["base_url"])
	}
	warnings, ok := res["warnings"].([]any)
	if !ok || len(warnings) == 0 || !strings.Contains(warnings[0].(string), "masked") {
		t.Errorf("warnings = %#v", res["warnings"])
	}
}

func TestSelfConfigGetDoesNotMaskNonURLStrings(t *testing.T) {
	scIsolateEnv(t)
	settingsDir := t.TempDir()
	prompt := "Contact ops:bot@corp or see https://example.com/docs"
	agentsJSON := `{"agents":{"worker":{"model":"m-old","system":"` + prompt + `","base_url":"https://example.com/v1"}}}`
	if err := os.WriteFile(filepath.Join(settingsDir, "agents.json"), []byte(agentsJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, settingsDir, server.srv.URL)
	tool := scTool(t, rt)
	out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": "get"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	res := scDecodeMap(t, out)
	fileInfo := res["agents_file"].(map[string]any)
	if fileInfo["content_masked"] != false {
		t.Errorf("content_masked = %v, want false", fileInfo["content_masked"])
	}
	content := fileInfo["content"].(map[string]any)
	worker := content["agents"].(map[string]any)["worker"].(map[string]any)
	if worker["system"] != prompt {
		t.Errorf("system prompt changed: %q", worker["system"])
	}
	if worker["base_url"] != "https://example.com/v1" {
		t.Errorf("normal base_url changed: %q", worker["base_url"])
	}
	if warnings, ok := res["warnings"].([]any); !ok || len(warnings) != 0 {
		t.Errorf("warnings = %#v, want empty", res["warnings"])
	}
}

func TestSelfConfigAnthropicProbe(t *testing.T) {
	scIsolateEnv(t)
	server := newSCProbeServer(t, nil)
	rt := newSCRuntime(t, t.TempDir(), server.srv.URL)
	tool := scTool(t, rt)
	cfg := map[string]any{
		"agents": map[string]any{
			"anthropic_agent": map[string]any{
				"system":   "Anthropic agent.",
				"tools":    []string{"self_read"},
				"model":    "m-anth",
				"provider": "anthropic",
				"base_url": server.srv.URL,
			},
		},
	}
	for _, action := range []string{"validate", "apply"} {
		out, err := scCall(t, tool, "orchestrator_smart", map[string]any{"action": action, "config": cfg})
		if err != nil {
			t.Fatalf("%s: %v", action, err)
		}
		res := scDecodeValidation(t, out)
		if !res.OK {
			t.Fatalf("%s result = %+v", action, res)
		}
	}
	anthReqs := 0
	for _, req := range server.requests() {
		if req.Model != "m-anth" {
			continue
		}
		anthReqs++
		if req.Path != "/v1/messages" || req.XAPIKey != scSecret || req.Auth != "" {
			t.Errorf("anthropic request = %+v", req)
		}
	}
	if anthReqs != 2 {
		t.Errorf("expected 2 anthropic probes (validate + apply), got %d (all=%+v)", anthReqs, server.requests())
	}
}

func TestSelfConfigReadOnlyRoleDeniesApply(t *testing.T) {
	scIsolateEnv(t)
	for _, role := range []string{"reviewer", "plan", "explore"} {
		t.Run(role, func(t *testing.T) {
			settingsDir := t.TempDir()
			server := newSCProbeServer(t, nil)
			rt := newSCRuntime(t, settingsDir, server.srv.URL)
			tool := scTool(t, rt)

			if _, err := scCall(t, tool, role, map[string]any{"action": "get"}); err != nil {
				t.Errorf("get must be allowed: %v", err)
			}
			out, err := scCall(t, tool, role, map[string]any{"action": "validate", "config": scValidConfig(server.srv.URL)})
			if err != nil {
				t.Errorf("validate must be allowed: %v", err)
			} else if res := scDecodeValidation(t, out); !res.OK {
				t.Errorf("validate result = %+v", res)
			}
			_, err = scCall(t, tool, role, map[string]any{"action": "apply", "config": scValidConfig(server.srv.URL)})
			if err == nil || !strings.Contains(err.Error(), "read-only") {
				t.Errorf("apply must be denied: %v", err)
			}
			if _, statErr := os.Stat(filepath.Join(settingsDir, "agents.json")); !os.IsNotExist(statErr) {
				t.Errorf("agents.json must not be written by read-only role")
			}
		})
	}
}
