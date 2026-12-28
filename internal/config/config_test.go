package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func unsetEnv(t *testing.T, key string) {
	t.Helper()
	old, existed := os.LookupEnv(key)
	t.Cleanup(func() {
		if existed {
			_ = os.Setenv(key, old)
		} else {
			_ = os.Unsetenv(key)
		}
	})
	_ = os.Unsetenv(key)
}

func TestValidReasoningEffort(t *testing.T) {
	for _, level := range []string{"", "minimal", "low", "medium", "high", "xhigh", "max"} {
		if !ValidReasoningEffort(level) {
			t.Errorf("ValidReasoningEffort(%q) = false, want true", level)
		}
	}
	for _, level := range []string{"off", "none", "unset", "extreme", "turbo", "HIGH", " min "} {
		if ValidReasoningEffort(level) {
			t.Errorf("ValidReasoningEffort(%q) = true, want false", level)
		}
	}
}

func TestLoadDotEnv(t *testing.T) {
	dir := t.TempDir()
	content := "\ufeff# comment\n" +
		"ARES_DOTENV_NEW=from-file\n" +
		"export ARES_DOTENV_EXPORTED=\"quoted value\"\n" +
		"ARES_DOTENV_SINGLE='single'\n" +
		"ARES_DOTENV_EXISTING=from-file\n" +
		"INVALID LINE WITHOUT EQUALS\n" +
		"\n" +
		"ARES_DOTENV_EMPTY=\n"
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	unsetEnv(t, "ARES_DOTENV_NEW")
	unsetEnv(t, "ARES_DOTENV_EXPORTED")
	unsetEnv(t, "ARES_DOTENV_SINGLE")
	unsetEnv(t, "ARES_DOTENV_EMPTY")
	t.Setenv("ARES_DOTENV_EXISTING", "from-env")

	if err := LoadDotEnv(dir); err != nil {
		t.Fatalf("LoadDotEnv: %v", err)
	}
	checks := map[string]string{
		"ARES_DOTENV_NEW":      "from-file",
		"ARES_DOTENV_EXPORTED": "quoted value",
		"ARES_DOTENV_SINGLE":   "single",
		"ARES_DOTENV_EXISTING": "from-env",
		"ARES_DOTENV_EMPTY":    "",
	}
	for key, want := range checks {
		if got := os.Getenv(key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
}

func TestLoadDotEnvMissingFile(t *testing.T) {
	if err := LoadDotEnv(t.TempDir()); err != nil {
		t.Fatalf("отсутствующий .env не должен быть ошибкой: %v", err)
	}
}

func TestParseDotEnv(t *testing.T) {
	got := ParseDotEnv("export A=1\r\n# x\r\nB=\"line\\nnext\"\r\nC='a b'\r\n")
	if got["A"] != "1" || got["B"] != "line\nnext" || got["C"] != "a b" {
		t.Fatalf("ParseDotEnv = %#v", got)
	}
}

func TestLoadConfigDefaults(t *testing.T) {
	dir := t.TempDir()
	cfg := LoadConfig(map[string]string{}, dir)
	base, _ := filepath.Abs(dir)
	if cfg.Model != "deepseek-flash" || cfg.BaseURL != "https://api.deepseek.com" {
		t.Fatalf("defaults model/baseURL: %+v", cfg)
	}
	if cfg.Provider != "openai" || cfg.MaxTokens != 8192 || cfg.ReasoningEffort != "" {
		t.Errorf("defaults provider/maxTokens/reasoning: %+v", cfg)
	}
	if cfg.DataDir != filepath.Join(base, "data") {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if cfg.KnowledgeDir != filepath.Join(base, "data", "knowledge") {
		t.Errorf("KnowledgeDir = %q", cfg.KnowledgeDir)
	}
	if cfg.MaxSteps != 0 || cfg.Port != 5887 || cfg.Host != "127.0.0.1" || cfg.LLMTimeout != DefaultLLMTimeoutSeconds {
		t.Errorf("defaults steps/port/host/timeout: %+v", cfg)
	}
	if cfg.LLMRetries != DefaultLLMRetries {
		t.Errorf("default LLMRetries = %d, want %d", cfg.LLMRetries, DefaultLLMRetries)
	}
	if cfg.ContextWindow != DefaultContextWindow || cfg.ContextWindowExplicit || cfg.CompactReserve != DefaultCompactReserve || cfg.CompactKeepTokens != DefaultCompactKeepTokens {
		t.Errorf("defaults compaction: context=%d explicit=%v reserve=%d keep=%d", cfg.ContextWindow, cfg.ContextWindowExplicit, cfg.CompactReserve, cfg.CompactKeepTokens)
	}
	if !cfg.StatusContext {
		t.Error("default StatusContext = false, ожидалось true")
	}
	if !cfg.ModelContextDetect {
		t.Error("default ModelContextDetect = false, ожидалось true")
	}
	if len(cfg.Roles) != len(RoleNames) {
		t.Fatalf("roles = %d, want %d", len(cfg.Roles), len(RoleNames))
	}
	for _, role := range RoleNames {
		r := cfg.Roles[role]
		if r.Model != "deepseek-flash" || r.BaseURL != "https://api.deepseek.com" || r.APIKey != "" || r.Provider != "openai" || r.ReasoningEffort != "" || r.LLMTimeout != DefaultLLMTimeoutSeconds {
			t.Errorf("role %s defaults = %+v", role, r)
		}
	}
}

// TestLoadConfigStatusContext: ARES_STATUS_CONTEXT — 0/false/off/no выключают
// строку контекста, пусто/прочее/on — включают (по умолчанию on).
func TestLoadConfigStatusContext(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want bool
	}{
		{"", true},
		{"on", true},
		{"1", true},
		{"0", false},
		{"false", false},
		{"off", false},
		{"OFF", false},
		{" no ", false},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_STATUS_CONTEXT"] = tc.raw
		}
		if got := LoadConfig(env, dir).StatusContext; got != tc.want {
			t.Errorf("ARES_STATUS_CONTEXT=%q: StatusContext = %v, ожидалось %v", tc.raw, got, tc.want)
		}
	}
}

// TestLoadConfigModelContextDetect: ARES_MODEL_CONTEXT_DETECT — 0/false/off/no выключают
// автоопределение окна у провайдера, пусто/прочее/on — включают (по умолчанию on).
func TestLoadConfigModelContextDetect(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want bool
	}{
		{"", true},
		{"on", true},
		{"1", true},
		{"0", false},
		{"false", false},
		{"off", false},
		{"OFF", false},
		{" no ", false},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_MODEL_CONTEXT_DETECT"] = tc.raw
		}
		if got := LoadConfig(env, dir).ModelContextDetect; got != tc.want {
			t.Errorf("ARES_MODEL_CONTEXT_DETECT=%q: ModelContextDetect = %v, ожидалось %v", tc.raw, got, tc.want)
		}
	}
}

// TestLoadConfigMouse: ARES_MOUSE — 0/false/off/no выключают мышь в TUI,
// пусто/прочее/on — включают (по умолчанию on).
func TestLoadConfigMouse(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want bool
	}{
		{"", true},
		{"on", true},
		{"1", true},
		{"0", false},
		{"false", false},
		{"off", false},
		{"OFF", false},
		{" no ", false},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_MOUSE"] = tc.raw
		}
		if got := LoadConfig(env, dir).Mouse; got != tc.want {
			t.Errorf("ARES_MOUSE=%q: Mouse = %v, ожидалось %v", tc.raw, got, tc.want)
		}
	}
}

func TestLoadConfigOverrides(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{
		"ARES_API_KEY":                             "sk-ares",
		"AI_API_KEY":                               "sk-ai",
		"ARES_PROVIDER":                            "openai",
		"ARES_MAX_TOKENS":                          "4096",
		"ARES_LLM_TIMEOUT":                         "300",
		"ARES_WORKER_LLM_TIMEOUT":                  "45",
		"ARES_REASONING_EFFORT":                    "medium",
		"ARES_WORKER_REASONING_EFFORT":             "high",
		"ARES_REVIEWER_PROVIDER":                   "anthropic",
		"ARES_MODEL":                               "orch-model",
		"ARES_BASE_URL":                            "https://orchestrator.example///",
		"ARES_WORKER_MODEL":                        "worker-model",
		"ARES_WORKER_BASE_URL":                     "https://worker.example/v1/",
		"ARES_REVIEWER_MODEL":                      "reviewer-model",
		"ARES_REVIEWER_API_KEY":                    "sk-reviewer",
		"ARES_VERY_SMART_MODEL":                    "smart-model",
		"ARES_VERY_SMART_API_KEY":                  "sk-smart",
		"ARES_DATA_DIR":                            "./mydata",
		"ARES_KNOWLEDGE_DIR":                       "../shared-knowledge",
		"ARES_MAX_STEPS":                           "7",
		"ARES_PORT":                                "6000",
		"ARES_HOST":                                "0.0.0.0",
		"ARES_ORCHESTRATOR_BASE_URL":               "https://orch2.example/",
		"ARES_ORCHESTRATOR_API_KEY":                "sk-orch",
		"ARES_ORCHESTRATOR_SMART_MODEL":            "smart-orch-model",
		"ARES_ORCHESTRATOR_SMART_REASONING_EFFORT": "xhigh",
		"ARES_ORCHESTRATOR_SMART_BASE_URL":         "https://smart.example/",
		"ARES_ORCHESTRATOR_SMART_API_KEY":          "sk-smart-orch",
		"ARES_CONTEXT_WINDOW":                      "64000",
		"ARES_COMPACT_RESERVE":                     "8192",
		"ARES_COMPACT_KEEP_TOKENS":                 "9000",
		"ARES_UNRELATED_SOMETHING_XX":              "x",
	}
	cfg := LoadConfig(env, dir)
	base, _ := filepath.Abs(dir)
	if cfg.APIKey != "sk-ai" {
		t.Errorf("APIKey = %q", cfg.APIKey)
	}
	if cfg.MaxTokens != 4096 || cfg.ReasoningEffort != "medium" || cfg.Provider != "openai" || cfg.LLMTimeout != 300 {
		t.Errorf("provider/maxTokens/reasoning/timeout = %+v", cfg)
	}
	if cfg.BaseURL != "https://orchestrator.example" {
		t.Errorf("BaseURL = %q", cfg.BaseURL)
	}
	if cfg.DataDir != filepath.Join(base, "mydata") {
		t.Errorf("DataDir = %q", cfg.DataDir)
	}
	if cfg.KnowledgeDir != filepath.Join(base, "..", "shared-knowledge") {
		t.Errorf("KnowledgeDir = %q", cfg.KnowledgeDir)
	}
	if cfg.MaxSteps != 7 || cfg.Port != 6000 || cfg.Host != "0.0.0.0" {
		t.Errorf("steps/port/host = %d/%d/%q", cfg.MaxSteps, cfg.Port, cfg.Host)
	}
	if cfg.ContextWindow != 64000 || !cfg.ContextWindowExplicit || cfg.CompactReserve != 8192 || cfg.CompactKeepTokens != 9000 {
		t.Errorf("compaction overrides = %d (explicit=%v)/%d/%d", cfg.ContextWindow, cfg.ContextWindowExplicit, cfg.CompactReserve, cfg.CompactKeepTokens)
	}
	orch := cfg.Roles[RoleOrchestrator]
	if orch.Model != "orch-model" || orch.BaseURL != "https://orch2.example" || orch.APIKey != "sk-orch" || orch.Provider != "openai" || orch.ReasoningEffort != "medium" {
		t.Errorf("orchestrator = %+v", orch)
	}
	smartOrch := cfg.Roles[RoleOrchestratorSmart]
	if smartOrch.Model != "smart-orch-model" || smartOrch.BaseURL != "https://smart.example" || smartOrch.APIKey != "sk-smart-orch" || smartOrch.Provider != "openai" || smartOrch.ReasoningEffort != "xhigh" {
		t.Errorf("orchestrator_smart = %+v", smartOrch)
	}
	if RoleEnvPrefix(RoleOrchestratorSmart) != "ORCHESTRATOR_SMART" {
		t.Errorf("RoleEnvPrefix(orchestrator_smart) = %q", RoleEnvPrefix(RoleOrchestratorSmart))
	}
	if IsSubagentRole(RoleOrchestratorSmart) || IsSubagentRole(RoleBuild) || IsSubagentRole(RolePlan) || !IsSubagentRole(RoleWorker) {
		t.Error("IsSubagentRole for new roles is wrong")
	}
	worker := cfg.Roles[RoleWorker]
	if worker.Model != "worker-model" || worker.BaseURL != "https://worker.example/v1" || worker.APIKey != "sk-ai" || worker.Provider != "openai" || worker.ReasoningEffort != "high" || worker.LLMTimeout != 45 {
		t.Errorf("worker = %+v", worker)
	}
	reviewer := cfg.Roles[RoleReviewer]
	if reviewer.Model != "reviewer-model" || reviewer.BaseURL != "https://orchestrator.example" || reviewer.APIKey != "sk-reviewer" || reviewer.Provider != "anthropic" || reviewer.ReasoningEffort != "medium" {
		t.Errorf("reviewer = %+v", reviewer)
	}
	smart := cfg.Roles[RoleWorkerVerySmart]
	if smart.Model != "smart-model" || smart.BaseURL != "https://orchestrator.example" || smart.APIKey != "sk-smart" || smart.Provider != "openai" {
		t.Errorf("very-smart = %+v", smart)
	}
	if orch.LLMTimeout != 300 || reviewer.LLMTimeout != 300 || smart.LLMTimeout != 300 {
		t.Errorf("inherited llm timeout: orch=%d reviewer=%d smart=%d", orch.LLMTimeout, reviewer.LLMTimeout, smart.LLMTimeout)
	}
}

func TestLoadConfigARESAPIKeyFallbackAndInvalidInts(t *testing.T) {
	cfg := LoadConfig(map[string]string{
		"ARES_API_KEY":             "sk-only-ares",
		"ARES_MAX_STEPS":           "-5",
		"ARES_PORT":                "not-a-number",
		"ARES_LLM_TIMEOUT":         "bad",
		"ARES_CONTEXT_WINDOW":      "0",
		"ARES_COMPACT_RESERVE":     "-3",
		"ARES_COMPACT_KEEP_TOKENS": "abc",
		"ARES_KNOWLEDGE_DIR":       "",
	}, t.TempDir())
	if cfg.APIKey != "sk-only-ares" || cfg.Roles[RoleWorker].APIKey != "sk-only-ares" {
		t.Errorf("fallback ARES_API_KEY не сработал: %+v", cfg)
	}
	if cfg.MaxSteps != 0 || cfg.Port != 5887 || cfg.LLMTimeout != DefaultLLMTimeoutSeconds {
		t.Errorf("невалидные числа должны давать дефолт: steps=%d port=%d timeout=%d", cfg.MaxSteps, cfg.Port, cfg.LLMTimeout)
	}
	if cfg.ContextWindow != DefaultContextWindow || cfg.ContextWindowExplicit || cfg.CompactReserve != DefaultCompactReserve || cfg.CompactKeepTokens != DefaultCompactKeepTokens {
		t.Errorf("невалидные числа сжатия должны давать дефолт: %d (explicit=%v)/%d/%d", cfg.ContextWindow, cfg.ContextWindowExplicit, cfg.CompactReserve, cfg.CompactKeepTokens)
	}
}

// TestLoadConfigContextWindowExplicit: явный ARES_CONTEXT_WINDOW (валидное положительное число)
// выставляет ContextWindowExplicit; пусто/невалидное — false (разрешено автоопределение).
func TestLoadConfigContextWindowExplicit(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw      string
		set      bool
		want     int
		explicit bool
	}{
		{"", false, DefaultContextWindow, false},
		{"   ", true, DefaultContextWindow, false},
		{"0", true, DefaultContextWindow, false},
		{"-100", true, DefaultContextWindow, false},
		{"abc", true, DefaultContextWindow, false},
		{" 256000 ", true, 256000, true},
		{"200000", true, 200000, true},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.set {
			env["ARES_CONTEXT_WINDOW"] = tc.raw
		}
		cfg := LoadConfig(env, dir)
		if cfg.ContextWindow != tc.want || cfg.ContextWindowExplicit != tc.explicit {
			t.Errorf("ARES_CONTEXT_WINDOW=%q: window=%d explicit=%v, want %d/%v", tc.raw, cfg.ContextWindow, cfg.ContextWindowExplicit, tc.want, tc.explicit)
		}
	}
}

// TestLoadConfigMaxTokensExplicit: явный ARES_MAX_TOKENS (валидное положительное число)
// выставляет MaxTokensExplicit; пусто/невалидное — false (дефолт 8192).
func TestLoadConfigMaxTokensExplicit(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw      string
		set      bool
		want     int
		explicit bool
	}{
		{"", false, 8192, false},
		{"   ", true, 8192, false},
		{"0", true, 8192, false},
		{"-5", true, 8192, false},
		{"abc", true, 8192, false},
		{" 16384 ", true, 16384, true},
		{"100000", true, 100000, true},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.set {
			env["ARES_MAX_TOKENS"] = tc.raw
		}
		cfg := LoadConfig(env, dir)
		if cfg.MaxTokens != tc.want || cfg.MaxTokensExplicit != tc.explicit {
			t.Errorf("ARES_MAX_TOKENS=%q: maxTokens=%d explicit=%v, want %d/%v", tc.raw, cfg.MaxTokens, cfg.MaxTokensExplicit, tc.want, tc.explicit)
		}
	}
}

func TestLoadConfigMaxStepsZeroUnlimited(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		want int
	}{
		{"unset", map[string]string{}, 0},
		{"zero", map[string]string{"ARES_MAX_STEPS": "0"}, 0},
		{"positive", map[string]string{"ARES_MAX_STEPS": "7"}, 7},
		{"negative", map[string]string{"ARES_MAX_STEPS": "-5"}, 0},
		{"invalid", map[string]string{"ARES_MAX_STEPS": "abc"}, 0},
	}
	for _, tc := range cases {
		cfg := LoadConfig(tc.env, t.TempDir())
		if cfg.MaxSteps != tc.want {
			t.Errorf("%s: MaxSteps = %d, want %d", tc.name, cfg.MaxSteps, tc.want)
		}
	}
}

func TestLoadConfigMaxCostUSDBudget(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want float64
	}{
		{"", 0},
		{"0", 0},
		{"0.25", 0.25},
		{" 1.5 ", 1.5},
		{"-1", 0},
		{"abc", 0},
		{"NaN", 0},
		{"+Inf", 0},
		{"Infinity", 0},
		{"-Inf", 0},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_MAX_COST_USD"] = tc.raw
		}
		if got := LoadConfig(env, dir).MaxCostUSD; got != tc.want {
			t.Errorf("ARES_MAX_COST_USD=%q: MaxCostUSD = %v, ожидалось %v", tc.raw, got, tc.want)
		}
	}
}

// TestLoadConfigKnowledgeAutoContext: ARES_KNOWLEDGE_AUTO_CONTEXT — 0/false/off/no выключают
// авто-память, пусто/on/прочее — включают (по умолчанию on).
func TestLoadConfigKnowledgeAutoContext(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want bool
	}{
		{"", true},
		{"1", true},
		{"true", true},
		{"yes", true},
		{"on", true},
		{"0", false},
		{"false", false},
		{"off", false},
		{"no", false},
		{"OFF", false},
		{" no ", false},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_KNOWLEDGE_AUTO_CONTEXT"] = tc.raw
		}
		if got := LoadConfig(env, dir).KnowledgeAutoContext; got != tc.want {
			t.Errorf("ARES_KNOWLEDGE_AUTO_CONTEXT=%q: KnowledgeAutoContext = %v, ожидалось %v", tc.raw, got, tc.want)
		}
	}
}

func TestLangConfig(t *testing.T) {
	dir := t.TempDir()
	if cfg := LoadConfig(map[string]string{}, dir); cfg.Lang != "en" {
		t.Errorf("Lang default = %q, want en", cfg.Lang)
	}
	if cfg := LoadConfig(map[string]string{"ARES_LANG": "ru"}, dir); cfg.Lang != "ru" {
		t.Errorf("Lang ru = %q", cfg.Lang)
	}
	if cfg := LoadConfig(map[string]string{"ARES_LANG": "RU-ru"}, dir); cfg.Lang != "ru" {
		t.Errorf("Lang RU-ru = %q", cfg.Lang)
	}
	if cfg := LoadConfig(map[string]string{"ARES_LANG": "de"}, dir); cfg.Lang != "en" {
		t.Errorf("неизвестный ARES_LANG должен давать en, получено %q", cfg.Lang)
	}
}

func TestQueueModeConfig(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want string
	}{
		{"", QueueModeQueue},
		{"steer", QueueModeSteer},
		{"  STEER  ", QueueModeSteer},
		{"Steer", QueueModeSteer},
		{"queue", QueueModeQueue},
		{" QUEUE ", QueueModeQueue},
		{"bogus", QueueModeQueue},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_QUEUE_MODE"] = tc.raw
		}
		if got := LoadConfig(env, dir).QueueMode; got != tc.want {
			t.Errorf("ARES_QUEUE_MODE=%q: QueueMode = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if cfg := LoadConfig(map[string]string{}, dir); cfg.QueueMode != QueueModeQueue {
		t.Errorf("default QueueMode = %q, want %q", cfg.QueueMode, QueueModeQueue)
	}
}

func TestToolExecutionConfig(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want string
	}{
		{"", ToolExecutionParallel},
		{"parallel", ToolExecutionParallel},
		{"sequential", ToolExecutionSequential},
		{"  SEQUENTIAL  ", ToolExecutionSequential},
		{"Sequential", ToolExecutionSequential},
		{"bogus", ToolExecutionParallel},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_TOOL_EXECUTION"] = tc.raw
		}
		if got := LoadConfig(env, dir).ToolExecution; got != tc.want {
			t.Errorf("ARES_TOOL_EXECUTION=%q: ToolExecution = %q, want %q", tc.raw, got, tc.want)
		}
	}
	if cfg := LoadConfig(map[string]string{}, dir); cfg.ToolExecution != ToolExecutionParallel {
		t.Errorf("default ToolExecution = %q, want %q", cfg.ToolExecution, ToolExecutionParallel)
	}
}

func TestQueuePollModesConfig(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want string
	}{
		{"", QueuePollOneAtATime},
		{"one-at-a-time", QueuePollOneAtATime},
		{"  ONE-AT-A-TIME  ", QueuePollOneAtATime},
		{"all", QueuePollAll},
		{"  ALL  ", QueuePollAll},
		{"All", QueuePollAll},
		{"bogus", QueuePollOneAtATime},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_STEERING_MODE"] = tc.raw
			env["ARES_FOLLOWUP_MODE"] = tc.raw
		}
		cfg := LoadConfig(env, dir)
		if cfg.SteeringMode != tc.want {
			t.Errorf("ARES_STEERING_MODE=%q: SteeringMode = %q, want %q", tc.raw, cfg.SteeringMode, tc.want)
		}
		if cfg.FollowUpMode != tc.want {
			t.Errorf("ARES_FOLLOWUP_MODE=%q: FollowUpMode = %q, want %q", tc.raw, cfg.FollowUpMode, tc.want)
		}
	}
	cfg := LoadConfig(map[string]string{"ARES_STEERING_MODE": "", "ARES_FOLLOWUP_MODE": ""}, dir)
	if cfg.SteeringMode != QueuePollOneAtATime || cfg.FollowUpMode != QueuePollOneAtATime {
		t.Errorf("empty modes = %q/%q, want %q/%q", cfg.SteeringMode, cfg.FollowUpMode, QueuePollOneAtATime, QueuePollOneAtATime)
	}
}

func TestLLMRetriesConfig(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		raw  string
		want int
	}{
		{"", DefaultLLMRetries},
		{"0", 0},
		{"3", 3},
		{"-1", DefaultLLMRetries},
		{"abc", DefaultLLMRetries},
	}
	for _, tc := range cases {
		env := map[string]string{}
		if tc.raw != "" {
			env["ARES_LLM_RETRIES"] = tc.raw
		}
		if got := LoadConfig(env, dir).LLMRetries; got != tc.want {
			t.Errorf("ARES_LLM_RETRIES=%q: LLMRetries = %d, want %d", tc.raw, got, tc.want)
		}
	}
	if got := LoadConfig(map[string]string{"ARES_LLM_RETRIES": ""}, dir).LLMRetries; got != DefaultLLMRetries {
		t.Errorf("empty ARES_LLM_RETRIES = %d, want %d", got, DefaultLLMRetries)
	}
}

func TestParseScopedModels(t *testing.T) {
	if got := ParseScopedModels(""); len(got) != 0 {
		t.Errorf("ParseScopedModels(\"\") = %v, want empty", got)
	}
	if got := ParseScopedModels("  , ,"); len(got) != 0 {
		t.Errorf("ParseScopedModels(only commas) = %v, want empty", got)
	}
	got := ParseScopedModels(" DeepSeek* , openrouter/openai/gpt-4o-mini ,deepseek*, ,GPT-4o?,OpenRouter/*, ")
	want := []string{"DeepSeek*", "openrouter/openai/gpt-4o-mini", "GPT-4o?", "OpenRouter/*"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("ParseScopedModels = %v, want %v", got, want)
	}
}

func TestLoadConfigScopedModels(t *testing.T) {
	dir := t.TempDir()
	if cfg := LoadConfig(map[string]string{}, dir); len(cfg.ScopedModels) != 0 {
		t.Errorf("ScopedModels default = %v, want empty", cfg.ScopedModels)
	}
	if cfg := LoadConfig(map[string]string{"ARES_SCOPED_MODELS": "  "}, dir); len(cfg.ScopedModels) != 0 {
		t.Errorf("ScopedModels blank = %v, want empty", cfg.ScopedModels)
	}
	cfg := LoadConfig(map[string]string{"ARES_SCOPED_MODELS": "deepseek-chat, openrouter/* , DEEPSEEK-CHAT"}, dir)
	want := []string{"deepseek-chat", "openrouter/*"}
	if !reflect.DeepEqual(cfg.ScopedModels, want) {
		t.Errorf("ScopedModels = %v, want %v", cfg.ScopedModels, want)
	}
}

func TestFindRootUp(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n\ngo 1.27\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "cmd", "ares")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	got, ok := FindRootUp(nested)
	if !ok || got != root {
		t.Fatalf("FindRootUp = %q, %v; want %q", got, ok, root)
	}
}

func TestFindRootUpIgnoresOtherModules(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "sub")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, ok := FindRootUp(nested); ok {
		t.Fatalf("чужой go.mod не должен считаться корнем ARES: %q", got)
	}
}

func TestFindRootDirInRepo(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "go.mod"), []byte("module ares\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	nested := filepath.Join(root, "internal")
	if err := os.MkdirAll(nested, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(nested)
	got := FindRootDir()
	if !strings.EqualFold(got, root) {
		t.Fatalf("FindRootDir = %q, want %q", got, root)
	}
}
