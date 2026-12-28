package app

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"ares/internal/config"
	"ares/internal/fsutil"
	"ares/internal/i18n"
	"ares/internal/llm"
	"ares/internal/providers"
	"ares/internal/roles"
	"ares/internal/security"
	"ares/internal/settings"
	"ares/internal/tools"
)

const selfConfigDescription = `Self-configuration of ARES (agents/orchestration config and global model/settings).
action=get: return current agents.json path/content (raw JSON object or null) as agents_file{path, exists, content, content_masked}, effective default_agent, effective agents (name, mode, hidden, description, provider, model, base_url, reasoning_effort, can_delegate, delegate_to, max_steps; disabled agents omitted), effective global settings, and warnings; never includes API keys or secrets. URL userinfo inside agents_file.content is masked recursively (content remains valid JSON; content_masked: true plus a warning when masking occurred; credentials in base_url must be re-entered when editing).
action=validate: validate candidate config (full agents.json document: default_agent, agents map) and/or settings (allowed global keys only) without writing anything. Validation includes schema checks (same merge/validation path as agents.json loading) AND a live model health probe: minimal real chat request to every distinct effective (provider, base_url, model, resolved API key) — different keys are probed separately — supporting OpenAI-compatible and Anthropic endpoints (validate performs real network calls). Error text and URLs are sanitized (Redact + MaskURLs). Missing/invalid ARES_AGENTS_FILE or schema errors return ok:false before any probe (no network). Returns JSON {ok, errors, warnings, probed, default_agent, agents_count}.
action=apply: run the same validation + health probe; if any error or probe failure nothing is written. Only when everything passes: write canonical agents.json (if config given) and/or update global settings, reload runtime; changes take effect from the next turn. Any failure after the first mutation rolls back best-effort; a failed apply before the first mutation creates neither agents.json nor ares.db. Returns JSON {ok, applied, default_agent, note}.
Read-only roles (plan, reviewer, explore) may only use get and validate; apply is denied.`

const selfConfigParameters = `{"type":"object","properties":{"action":{"type":"string","enum":["get","validate","apply"],"description":"Action: get current config, validate candidate with live model probe (no writes), apply validated changes with rollback on failure"},"config":{"type":"object","description":"Full agents.json document (default_agent, agents map) with the same schema as agents.json"},"settings":{"type":"object","additionalProperties":{"type":"string"},"description":"Global settings overrides. Allowed keys: ARES_PROVIDER, ARES_MODEL, ARES_BASE_URL, ARES_REASONING_EFFORT, ARES_LANG, ARES_LLM_TIMEOUT, ARES_CONTEXT_WINDOW, ARES_COMPACT_RESERVE, ARES_COMPACT_KEEP_TOKENS, ARES_QUEUE_MODE, ARES_STEERING_MODE, ARES_FOLLOWUP_MODE, ARES_TOOL_EXECUTION"}},"required":["action"]}`

var selfConfigAllowedSettingNames = []string{
	"ARES_PROVIDER",
	"ARES_MODEL",
	"ARES_BASE_URL",
	"ARES_REASONING_EFFORT",
	"ARES_LANG",
	"ARES_LLM_TIMEOUT",
	"ARES_CONTEXT_WINDOW",
	"ARES_COMPACT_RESERVE",
	"ARES_COMPACT_KEEP_TOKENS",
	"ARES_QUEUE_MODE",
	"ARES_STEERING_MODE",
	"ARES_FOLLOWUP_MODE",
	"ARES_TOOL_EXECUTION",
}

var selfConfigAllowedSettings = func() map[string]bool {
	m := make(map[string]bool, len(selfConfigAllowedSettingNames))
	for _, k := range selfConfigAllowedSettingNames {
		m[k] = true
	}
	return m
}()

func isReadOnlyRole(role string) bool {
	return role == "reviewer" || role == "plan" || role == "explore"
}

// sanitizeSelfConfigText маскирует userinfo в URL и зарегистрированные секреты.
func sanitizeSelfConfigText(s string) string {
	return security.Redact(security.MaskURLs(s))
}

func selfConfigTool(runtime func() *Runtime) tools.Tool {
	return tools.Tool{
		Name:          "self_config",
		Description:   selfConfigDescription,
		Parameters:    []byte(selfConfigParameters),
		ExecutionMode: "sequential",
		Execute: func(ctx context.Context, args map[string]any, tctx tools.ToolContext) (string, error) {
			out, err := func() (string, error) {
				r := runtime()
				if r == nil {
					return "", errors.New("self_config: runtime is not ready")
				}
				action, _ := tools.StringArg(args, "action")
				action = strings.ToLower(strings.TrimSpace(action))
				switch action {
				case "":
					return "", errors.New("self_config: action is required (available: get, validate, apply)")
				case "get":
					return r.selfConfigGet()
				case "validate":
					res, _, err := r.selfConfigValidate(ctx, args)
					if err != nil {
						return "", err
					}
					return marshalSelfConfigJSON(res)
				case "apply":
					if isReadOnlyRole(tctx.Role) {
						return "", fmt.Errorf("self_config: role %q is read-only; apply is not allowed", tctx.Role)
					}
					return r.selfConfigApply(ctx, args)
				default:
					return "", fmt.Errorf("self_config: unknown action %q (available: get, validate, apply)", action)
				}
			}()
			if err != nil {
				return "", errors.New(sanitizeSelfConfigText(err.Error()))
			}
			return out, nil
		},
	}
}

type selfConfigRequest struct {
	configProvided bool
	configBytes    []byte
	settings       map[string]string
}

func parseSelfConfigRequest(args map[string]any) (*selfConfigRequest, error) {
	req := &selfConfigRequest{}
	if v, ok := args["config"]; ok && v != nil {
		var raw []byte
		switch t := v.(type) {
		case map[string]any:
			b, err := json.Marshal(t)
			if err != nil {
				return nil, fmt.Errorf("self_config: invalid config: %w", err)
			}
			raw = b
		case json.RawMessage:
			trimmed := bytes.TrimSpace(t)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				raw = append([]byte(nil), trimmed...)
			}
		case []byte:
			trimmed := bytes.TrimSpace(t)
			if len(trimmed) > 0 && !bytes.Equal(trimmed, []byte("null")) {
				raw = append([]byte(nil), trimmed...)
			}
		default:
			return nil, errors.New("self_config: config must be a JSON object")
		}
		if raw != nil {
			trimmed := bytes.TrimSpace(raw)
			if len(trimmed) == 0 || trimmed[0] != '{' {
				return nil, errors.New("self_config: config must be a JSON object")
			}
			req.configProvided = true
			req.configBytes = raw
		}
	}
	if v, ok := args["settings"]; ok && v != nil {
		parsed := map[string]string{}
		switch t := v.(type) {
		case map[string]any:
			for k, val := range t {
				s, ok := val.(string)
				if !ok {
					return nil, fmt.Errorf("self_config: settings[%q] must be a string", k)
				}
				parsed[k] = s
			}
		case map[string]string:
			for k, val := range t {
				parsed[k] = val
			}
		default:
			return nil, errors.New("self_config: settings must be an object of string values")
		}
		keys := make([]string, 0, len(parsed))
		for k := range parsed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			if !selfConfigAllowedSettings[k] {
				return nil, fmt.Errorf("self_config: unsupported setting %q (allowed: %s)", k, strings.Join(selfConfigAllowedSettingNames, ", "))
			}
		}
		req.settings = parsed
	}
	if !req.configProvided && len(req.settings) == 0 {
		return nil, errors.New("self_config: requires config and/or settings")
	}
	return req, nil
}

func normalizeSelfConfigSettings(raw map[string]string) (map[string]string, []string) {
	out := map[string]string{}
	var errs []string
	keys := make([]string, 0, len(raw))
	for k := range raw {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		orig := raw[k]
		v := strings.TrimSpace(orig)
		switch k {
		case "ARES_PROVIDER":
			v = strings.ToLower(v)
			if !config.ValidProvider(v) {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (available: openai, anthropic)", k, orig)))
				continue
			}
		case "ARES_MODEL":
			if v == "" {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: %s must not be empty", k)))
				continue
			}
		case "ARES_BASE_URL":
			v = strings.TrimRight(v, "/")
			u, err := url.Parse(v)
			if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (expected http(s) URL)", k, orig)))
				continue
			}
		case "ARES_REASONING_EFFORT":
			v = strings.ToLower(v)
			if !config.ValidReasoningEffort(v) {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (available: minimal, low, medium, high, xhigh, max or empty)", k, orig)))
				continue
			}
		case "ARES_LANG":
			v = strings.ToLower(v)
			if v != i18n.LangEN && v != i18n.LangRU {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (available: en, ru)", k, orig)))
				continue
			}
		case "ARES_LLM_TIMEOUT", "ARES_CONTEXT_WINDOW", "ARES_COMPACT_RESERVE", "ARES_COMPACT_KEEP_TOKENS":
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: %s must be a positive integer, got %q", k, orig)))
				continue
			}
			v = strconv.Itoa(n)
		case "ARES_QUEUE_MODE":
			v = strings.ToLower(v)
			if v != config.QueueModeQueue && v != config.QueueModeSteer {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (available: queue, steer)", k, orig)))
				continue
			}
		case "ARES_STEERING_MODE", "ARES_FOLLOWUP_MODE":
			v = strings.ToLower(v)
			if v != config.QueuePollOneAtATime && v != config.QueuePollAll {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (available: one-at-a-time, all)", k, orig)))
				continue
			}
		case "ARES_TOOL_EXECUTION":
			v = strings.ToLower(v)
			if v != config.ToolExecutionParallel && v != config.ToolExecutionSequential {
				errs = append(errs, sanitizeSelfConfigText(fmt.Sprintf("settings: invalid %s %q (available: parallel, sequential)", k, orig)))
				continue
			}
		}
		out[k] = v
	}
	return out, errs
}

type selfConfigAgent struct {
	Name            string   `json:"name"`
	Mode            string   `json:"mode"`
	Hidden          bool     `json:"hidden"`
	Description     string   `json:"description"`
	Provider        string   `json:"provider"`
	Model           string   `json:"model"`
	BaseURL         string   `json:"base_url"`
	ReasoningEffort string   `json:"reasoning_effort"`
	CanDelegate     bool     `json:"can_delegate"`
	DelegateTo      []string `json:"delegate_to"`
	MaxSteps        int      `json:"max_steps"`
}

func (r *Runtime) selfConfigGet() (string, error) {
	env := r.runtimeEnv()
	snap := r.SnapshotSettings()
	if snap.Roles == nil {
		return "", errors.New("self_config: roles are not loaded")
	}
	path, exists, err := roles.AgentsFilePath(r.SettingsDir, snap.Config.DataDir, env)
	if err != nil {
		return "", fmt.Errorf("self_config: %w", err)
	}
	var content any
	contentMasked := false
	warnings := []string{}
	if exists {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", fmt.Errorf("self_config: read agents.json: %w", err)
		}
		if err := json.Unmarshal(data, &content); err != nil {
			content = nil
		} else if content != nil {
			content, contentMasked = maskSelfConfigContent(content)
			if contentMasked {
				warnings = append(warnings, "agents.json contained credentials in URL (base_url); they were masked in this output and must be re-entered on apply")
			}
		}
	}
	agents := make([]selfConfigAgent, 0, len(snap.Roles.Order))
	for _, name := range snap.Roles.Order {
		rc := snap.Roles.Role(name)
		if rc == nil {
			continue
		}
		delegateTo := append([]string{}, rc.DelegateTo...)
		agents = append(agents, selfConfigAgent{
			Name:            rc.Name,
			Mode:            rc.Mode,
			Hidden:          rc.Hidden,
			Description:     rc.Description,
			Provider:        rc.Provider,
			Model:           rc.Model,
			BaseURL:         security.MaskURL(rc.BaseURL),
			ReasoningEffort: rc.ReasoningEffort,
			CanDelegate:     rc.CanDelegate,
			DelegateTo:      delegateTo,
			MaxSteps:        rc.MaxSteps,
		})
	}
	cfg := snap.Config
	settingsOut := map[string]string{
		"ARES_PROVIDER":            cfg.Provider,
		"ARES_MODEL":               cfg.Model,
		"ARES_BASE_URL":            security.MaskURL(cfg.BaseURL),
		"ARES_REASONING_EFFORT":    cfg.ReasoningEffort,
		"ARES_LANG":                cfg.Lang,
		"ARES_LLM_TIMEOUT":         strconv.Itoa(cfg.LLMTimeout),
		"ARES_CONTEXT_WINDOW":      strconv.Itoa(cfg.ContextWindow),
		"ARES_COMPACT_RESERVE":     strconv.Itoa(cfg.CompactReserve),
		"ARES_COMPACT_KEEP_TOKENS": strconv.Itoa(cfg.CompactKeepTokens),
		"ARES_QUEUE_MODE":          cfg.QueueMode,
		"ARES_STEERING_MODE":       cfg.SteeringMode,
		"ARES_FOLLOWUP_MODE":       cfg.FollowUpMode,
		"ARES_TOOL_EXECUTION":      cfg.ToolExecution,
	}
	out := map[string]any{
		"agents_file": map[string]any{
			"path":           path,
			"exists":         exists,
			"content":        content,
			"content_masked": contentMasked,
		},
		"default_agent": snap.Roles.Primary,
		"agents":        agents,
		"settings":      settingsOut,
		"warnings":      warnings,
	}
	return marshalSelfConfigJSON(out)
}

// maskSelfConfigContent рекурсивно маскирует userinfo только в настоящих URL-строках
// (содержат "://", успешно парсятся url.Parse и имеют userinfo); остальные строки не трогает.
func maskSelfConfigContent(v any) (any, bool) {
	switch x := v.(type) {
	case string:
		if !strings.Contains(x, "://") {
			return x, false
		}
		u, err := url.Parse(x)
		if err != nil || u.User == nil {
			return x, false
		}
		masked := security.MaskURL(x)
		if masked == x {
			return x, false
		}
		return masked, true
	case []any:
		changed := false
		out := make([]any, len(x))
		for i, item := range x {
			var c bool
			out[i], c = maskSelfConfigContent(item)
			changed = changed || c
		}
		return out, changed
	case map[string]any:
		changed := false
		out := make(map[string]any, len(x))
		for k, item := range x {
			var c bool
			out[k], c = maskSelfConfigContent(item)
			changed = changed || c
		}
		return out, changed
	default:
		return v, false
	}
}

type selfConfigCandidate struct {
	updates     map[string]string
	cfg         config.Config
	roles       *roles.Config
	configBytes []byte
}

type selfConfigProbeTarget struct {
	Provider string
	BaseURL  string
	Model    string
	APIKey   string
	Timeout  int
	// Runtime — рантайм-настройки модели из models.json (headers/bearerAuth/
	// maxTokensField/disableReasoningEffort/...); nil — прежнее поведение self_config.
	Runtime *providers.ModelRuntimeSettings
	// SessionID — x-opencode-session для пробы (пусто — свежий "ses_probe_"+hex).
	SessionID string
}

type selfConfigProbeResult struct {
	Provider string `json:"provider"`
	BaseURL  string `json:"base_url"`
	Model    string `json:"model"`
	OK       bool   `json:"ok"`
	Error    string `json:"error,omitempty"`
}

type selfConfigValidation struct {
	OK           bool                    `json:"ok"`
	Errors       []string                `json:"errors"`
	Warnings     []string                `json:"warnings"`
	Probed       []selfConfigProbeResult `json:"probed"`
	DefaultAgent string                  `json:"default_agent"`
	AgentsCount  int                     `json:"agents_count"`
}

func (r *Runtime) buildSelfConfigCandidate(updates map[string]string, configBytes []byte) (*selfConfigCandidate, []string) {
	env := r.runtimeEnv()
	for k, v := range updates {
		env[k] = v
	}
	cfg := config.LoadConfig(env, r.SettingsDir)
	keyResolver, err := newProviderKeyResolver(r.SettingsDir)
	if err != nil {
		return nil, []string{err.Error()}
	}
	defer keyResolver.close()
	if err := keyResolver.applyConfigKey(&cfg, env); err != nil {
		return nil, []string{err.Error()}
	}
	if len(r.ScopedModelsOverride) > 0 {
		cfg.ScopedModels = append([]string(nil), r.ScopedModelsOverride...)
	}
	available := roles.ToolNames(r.Tools)
	var rolesCfg *roles.Config
	if configBytes != nil {
		rolesCfg, err = roles.ValidateAgentsContent(&cfg, r.SettingsDir, env, available, configBytes)
	} else {
		rolesCfg, err = roles.Load(&cfg, r.SettingsDir, env, available)
	}
	if err != nil {
		return nil, []string{err.Error()}
	}
	if err := keyResolver.applyRoleKeys(&cfg, rolesCfg, env); err != nil {
		return nil, []string{err.Error()}
	}
	lang := cfg.Lang
	if strings.TrimSpace(lang) == "" {
		lang = i18n.Lang()
	}
	if err := applyToolFilter(rolesCfg, r.ToolFilter, available, lang); err != nil {
		return nil, []string{err.Error()}
	}
	return &selfConfigCandidate{
		updates:     updates,
		cfg:         cfg,
		roles:       rolesCfg,
		configBytes: append([]byte(nil), configBytes...),
	}, nil
}

func (r *Runtime) collectSelfConfigProbes(cand *selfConfigCandidate, configProvided bool) []selfConfigProbeTarget {
	var out []selfConfigProbeTarget
	seen := map[string]bool{}
	add := func(provider, baseURL, model, key string, timeout int) {
		id := strings.ToLower(strings.TrimSpace(provider)) + "\x00" + normalizeEndpointURL(baseURL) + "\x00" + strings.TrimSpace(model) + "\x00" + key
		if seen[id] {
			return
		}
		seen[id] = true
		out = append(out, selfConfigProbeTarget{Provider: provider, BaseURL: baseURL, Model: model, APIKey: key, Timeout: timeout})
	}
	if configProvided {
		for _, name := range cand.roles.Order {
			rc := cand.roles.Role(name)
			if rc == nil {
				continue
			}
			add(rc.Provider, rc.BaseURL, rc.Model, rc.APIKey, rc.LLMTimeout)
		}
		return out
	}
	add(cand.cfg.Provider, cand.cfg.BaseURL, cand.cfg.Model, cand.cfg.APIKey, cand.cfg.LLMTimeout)
	if rc := cand.roles.PrimaryRole(); rc != nil {
		add(rc.Provider, rc.BaseURL, rc.Model, rc.APIKey, rc.LLMTimeout)
	}
	return out
}

func (r *Runtime) probeSelfConfigModel(ctx context.Context, t selfConfigProbeTarget) selfConfigProbeResult {
	res := selfConfigProbeResult{
		Provider: sanitizeSelfConfigText(t.Provider),
		BaseURL:  sanitizeSelfConfigText(t.BaseURL),
		Model:    sanitizeSelfConfigText(t.Model),
	}
	timeout := t.Timeout
	if timeout <= 0 || timeout > 60 {
		timeout = 60
	}
	d := time.Duration(timeout) * time.Second
	if ctx == nil {
		ctx = context.Background()
	}
	pctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	// OpenCode Go rejects requests without x-opencode-session (400) before checking the
	// key; the session id goes through context so an explicit header from models.json wins.
	sid := strings.TrimSpace(t.SessionID)
	if sid == "" {
		sid = "ses_probe_" + fsutil.RandomHex(8)
	}
	pctx = llm.WithSessionID(pctx, sid)
	if strings.TrimSpace(t.APIKey) != "" {
		security.RegisterSecret(t.APIKey)
	}
	client := &llm.Client{
		Provider:        t.Provider,
		APIKey:          t.APIKey,
		BaseURL:         t.BaseURL,
		Model:           t.Model,
		MaxTokens:       8,
		OpenAIMaxTokens: 8,
		HTTPClient:      r.httpClient,
		Timeout:         d,
	}
	if t.Runtime != nil {
		// Те же рантайм-настройки, что у AgentSystem.buildLLM (headers/bearerAuth/
		// maxTokensField/reasoning), но лимит ответа пробы остаётся маленьким (8).
		client.Headers = t.Runtime.Headers
		client.BearerAuth = t.Runtime.AnthropicBearerAuth
		client.MaxTokensField = t.Runtime.MaxTokensField
		client.DisableReasoningEffort = t.Runtime.DisableReasoningEffort
		client.ReasoningEffortMap = t.Runtime.ThinkingLevelMap
		client.PromptCaching = t.Runtime.PromptCachingEnabled
	}
	resp, err := client.Chat(pctx, []llm.Message{{Role: "user", Content: "Reply with OK"}}, llm.ChatOptions{Model: t.Model})
	if err == nil && resp == nil {
		err = errors.New("empty response")
	}
	if err != nil {
		res.Error = sanitizeSelfConfigText(err.Error())
		return res
	}
	res.OK = true
	return res
}

func (r *Runtime) selfConfigValidate(ctx context.Context, args map[string]any) (*selfConfigValidation, *selfConfigCandidate, error) {
	req, err := parseSelfConfigRequest(args)
	if err != nil {
		return nil, nil, err
	}
	updates, verrs := normalizeSelfConfigSettings(req.settings)
	res := &selfConfigValidation{Errors: []string{}, Warnings: []string{}, Probed: []selfConfigProbeResult{}}
	if len(verrs) > 0 {
		for _, e := range verrs {
			res.Errors = append(res.Errors, sanitizeSelfConfigText(e))
		}
		return res, nil, nil
	}
	cand, cerrs := r.buildSelfConfigCandidate(updates, req.configBytes)
	if cand == nil {
		for _, e := range cerrs {
			res.Errors = append(res.Errors, sanitizeSelfConfigText(e))
		}
		return res, nil, nil
	}
	res.DefaultAgent = cand.roles.Primary
	res.AgentsCount = len(cand.roles.Order)
	for _, t := range r.collectSelfConfigProbes(cand, req.configProvided) {
		pr := r.probeSelfConfigModel(ctx, t)
		res.Probed = append(res.Probed, pr)
		if !pr.OK {
			res.Errors = append(res.Errors, sanitizeSelfConfigText(fmt.Sprintf("probe failed for %s/%s at %s: %s", pr.Provider, pr.Model, pr.BaseURL, pr.Error)))
		}
	}
	res.OK = len(res.Errors) == 0
	return res, cand, nil
}

func (r *Runtime) selfConfigApply(ctx context.Context, args map[string]any) (string, error) {
	req, err := parseSelfConfigRequest(args)
	if err != nil {
		return "", err
	}
	res, cand, err := r.selfConfigValidate(ctx, args)
	if err != nil {
		return "", err
	}
	if !res.OK {
		return marshalSelfConfigJSON(res)
	}

	env := r.runtimeEnv()
	snap := r.SnapshotSettings()
	agentsPath := ""
	var oldBytes []byte
	oldFileExists := false
	if req.configProvided {
		path, exists, err := roles.AgentsFilePath(r.SettingsDir, snap.Config.DataDir, env)
		if err != nil {
			return "", fmt.Errorf("self_config: %w", err)
		}
		agentsPath = path
		oldFileExists = exists
		if exists {
			oldBytes, err = os.ReadFile(path)
			if err != nil {
				return "", fmt.Errorf("self_config: backup agents.json: %w", err)
			}
		}
	}
	oldSettings := map[string]string{}
	oldSettingExists := map[string]bool{}
	type envSnapshot struct {
		value  string
		exists bool
	}
	oldProcEnv := map[string]envSnapshot{}
	oldRuntimeEnv := map[string]envSnapshot{}
	if len(cand.updates) > 0 {
		oldSettings, oldSettingExists, err = snapshotSelfConfigSettings(r.SettingsDir, cand.updates)
		if err != nil {
			return "", fmt.Errorf("self_config: snapshot settings: %w", err)
		}
		for k := range cand.updates {
			v, ok := os.LookupEnv(k)
			oldProcEnv[k] = envSnapshot{value: v, exists: ok}
		}
		r.settingsMu.Lock()
		for k := range cand.updates {
			if r.Env != nil {
				v, ok := r.Env[k]
				oldRuntimeEnv[k] = envSnapshot{value: v, exists: ok}
			}
		}
		r.settingsMu.Unlock()
	}

	mutatedFile := false
	mutatedSettings := false
	runtimeTouched := false
	rollback := func() {
		if mutatedFile {
			if oldFileExists {
				_ = fsutil.WriteFileAtomic(agentsPath, oldBytes, 0o644)
			} else {
				_ = os.Remove(agentsPath)
			}
		}
		if mutatedSettings {
			restoreUpdates := map[string]string{}
			var restoreDeletes []string
			for k := range cand.updates {
				if oldSettingExists[k] {
					restoreUpdates[k] = oldSettings[k]
				} else {
					restoreDeletes = append(restoreDeletes, k)
				}
			}
			_ = r.PersistSettings(restoreUpdates, restoreDeletes)
			// Откат process env и r.Env — под r.settingsMu (PersistSettings выше уже отпустил лок).
			r.settingsMu.Lock()
			for k := range cand.updates {
				if o := oldProcEnv[k]; o.exists {
					_ = os.Setenv(k, o.value)
				} else {
					_ = os.Unsetenv(k)
				}
				if r.Env != nil {
					if o := oldRuntimeEnv[k]; o.exists {
						r.Env[k] = o.value
					} else {
						delete(r.Env, k)
					}
				}
			}
			r.settingsMu.Unlock()
		}
		if runtimeTouched || mutatedSettings {
			_ = r.PersistSettings(nil, nil)
		}
	}

	if req.configProvided {
		if err := roles.WriteAgentsContent(agentsPath, cand.configBytes); err != nil {
			return "", fmt.Errorf("self_config: write agents.json: %w", err)
		}
		mutatedFile = true
		if err := r.selfConfigHookCall("write"); err != nil {
			rollback()
			return "", err
		}
	}
	var updates map[string]string
	if len(cand.updates) > 0 {
		updates = cand.updates
	}
	if err := r.PersistSettings(updates, nil); err != nil {
		rollback()
		return "", fmt.Errorf("self_config: apply failed: %w", err)
	}
	runtimeTouched = true
	if updates != nil {
		mutatedSettings = true
	}
	if err := r.selfConfigHookCall("settings"); err != nil {
		rollback()
		return "", err
	}
	reloaded := r.SnapshotSettings()
	if reloaded.Roles == nil || reloaded.Roles.Primary == "" || reloaded.Roles.PrimaryRole() == nil {
		rollback()
		return "", errors.New("self_config: reloaded roles are invalid")
	}
	if err := r.selfConfigHookCall("reload"); err != nil {
		rollback()
		return "", err
	}

	changed := map[string]string{}
	for k, v := range cand.updates {
		changed[k] = v
	}
	applied := map[string]any{
		"settings": changed,
		"probed":   res.Probed,
	}
	if req.configProvided {
		applied["agents_file"] = agentsPath
	}
	out := map[string]any{
		"ok":            true,
		"applied":       applied,
		"default_agent": reloaded.Primary,
		"note":          "changes take effect from the next turn",
	}
	return marshalSelfConfigJSON(out)
}

func (r *Runtime) selfConfigHookCall(stage string) error {
	if r != nil && r.selfConfigHook != nil {
		return r.selfConfigHook(stage)
	}
	return nil
}

func snapshotSelfConfigSettings(settingsDir string, keys map[string]string) (map[string]string, map[string]bool, error) {
	values := map[string]string{}
	exists := map[string]bool{}
	if strings.TrimSpace(settingsDir) == "" {
		return values, exists, nil
	}
	dbPath := config.SettingsDBPath(settingsDir)
	if _, err := os.Stat(dbPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return values, exists, nil
		}
		return nil, nil, err
	}
	db, err := settings.Open(dbPath)
	if err != nil {
		return nil, nil, err
	}
	defer func() { _ = db.Close() }()
	for k := range keys {
		v, ok, err := db.Get(k)
		if err != nil {
			return nil, nil, err
		}
		values[k] = v
		exists[k] = ok
	}
	return values, exists, nil
}

func marshalSelfConfigJSON(v any) (string, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return "", err
	}
	return strings.TrimRight(buf.String(), "\n"), nil
}
