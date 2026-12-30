package providers_test

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"ares/internal/providers"
)

func presetByID(t *testing.T, list []providers.Provider, id string) providers.Provider {
	t.Helper()
	for _, p := range list {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("пресет %q не найден", id)
	return providers.Provider{}
}

// TestPresetsExtraCatalog: встроенный расширенный каталог (presets_extra.json) собран корректно:
// уникальные ID, custom строго последний, все ожидаемые пресеты на месте, модели валидны.
func TestPresetsExtraCatalog(t *testing.T) {
	list := providers.Presets()
	if list[len(list)-1].ID != "custom" {
		t.Fatalf("последний пресет = %q, want custom", list[len(list)-1].ID)
	}
	wantNew := []string{
		"cerebras", "together", "fireworks", "huggingface", "nvidia", "baseten", "deepinfra",
		"siliconflow", "siliconflow-cn", "alibaba", "alibaba-cn", "zai", "zai-coding-plan",
		"zhipuai", "moonshotai", "moonshotai-cn", "kimi-code", "minimax", "minimax-cn",
		"minimax-coding-plan", "stepfun", "chutes", "requesty", "vercel-gateway",
		"alibaba-token-plan", "alibaba-token-plan-cn",
	}
	seen := map[string]bool{}
	for _, p := range list {
		if seen[strings.ToLower(p.ID)] {
			t.Errorf("дублирующийся ID пресета: %q", p.ID)
		}
		seen[strings.ToLower(p.ID)] = true
		if p.ID == "custom" {
			continue
		}
		if p.API != "openai" && p.API != "anthropic" {
			t.Errorf("%s: API = %q", p.ID, p.API)
		}
		if !strings.HasPrefix(p.BaseURL, "https://") && !strings.HasPrefix(p.BaseURL, "http://") {
			t.Errorf("%s: BaseURL = %q, want http(s)", p.ID, p.BaseURL)
		}
		if len(p.Models) == 0 {
			t.Errorf("%s: нет моделей", p.ID)
			continue
		}
		if p.DefaultModel == "" {
			t.Errorf("%s: пустой DefaultModel", p.ID)
		}
		modelIDs := map[string]bool{}
		foundDefault := false
		for _, m := range p.Models {
			if modelIDs[m.ID] {
				t.Errorf("%s: дублирующаяся модель %q", p.ID, m.ID)
			}
			modelIDs[m.ID] = true
			if m.ID == p.DefaultModel {
				foundDefault = true
			}
			if m.Context < 0 || m.MaxTokens < 0 {
				t.Errorf("%s/%s: отрицательные Context/MaxTokens: %+v", p.ID, m.ID, m)
			}
			if m.Cost.Input < 0 || m.Cost.Output < 0 || m.Cost.CacheRead < 0 || m.Cost.CacheWrite < 0 {
				t.Errorf("%s/%s: отрицательная Cost: %+v", p.ID, m.ID, m.Cost)
			}
			for key, val := range m.ThinkingLevelMap {
				switch key {
				case "minimal", "low", "medium", "high", "xhigh", "max":
				default:
					t.Errorf("%s/%s: чужой ключ thinkingLevelMap %q", p.ID, m.ID, key)
				}
				if strings.ContainsAny(val, "\r\n") {
					t.Errorf("%s/%s: управляющий символ в thinkingLevelMap[%q]", p.ID, m.ID, key)
				}
			}
		}
		if p.DefaultModel != "" && !foundDefault {
			t.Errorf("%s: DefaultModel %q отсутствует в Models", p.ID, p.DefaultModel)
		}
	}
	// Дефолтная модель каждого нового пресета должна быть полноценной текстовой моделью
	// (не аудио/эмбеддинг/видео-only) с известными context и maxTokens.
	forbiddenDefaultSubstrings := []string{"audio", "tts", "whisper", "embedding", "video", "image"}
	for _, id := range wantNew {
		p := presetByID(t, list, id)
		if len(p.Models) == 0 {
			t.Errorf("%s: пустой каталог моделей", id)
		}
		hasContext, hasMaxTokens := false, false
		var defaultModel *providers.ModelInfo
		for i := range p.Models {
			m := &p.Models[i]
			if m.Context > 0 {
				hasContext = true
			}
			if m.MaxTokens > 0 {
				hasMaxTokens = true
			}
			if m.ID == p.DefaultModel {
				defaultModel = m
			}
		}
		if !hasContext || !hasMaxTokens {
			t.Errorf("%s: у сгенерированных моделей нет Context/MaxTokens (ctx=%v max=%v)", id, hasContext, hasMaxTokens)
		}
		if defaultModel == nil {
			t.Errorf("%s: DefaultModel %q отсутствует в Models", id, p.DefaultModel)
		} else if defaultModel.Context <= 0 || defaultModel.MaxTokens <= 0 {
			t.Errorf("%s: DefaultModel %q без Context/MaxTokens (context=%d maxTokens=%d)", id, p.DefaultModel, defaultModel.Context, defaultModel.MaxTokens)
		}
		lowerDefault := strings.ToLower(p.DefaultModel)
		for _, bad := range forbiddenDefaultSubstrings {
			if strings.Contains(lowerDefault, bad) {
				t.Errorf("%s: DefaultModel %q содержит запрещённую подстроку %q (не текстовая чат-модель)", id, p.DefaultModel, bad)
			}
		}
	}
	if p := presetByID(t, list, "stepfun"); p.DefaultModel != "step-5" {
		t.Errorf("stepfun DefaultModel = %q, want step-5", p.DefaultModel)
	}
	// Ключевые проверки сгенерированных данных.
	cerebras := presetByID(t, list, "cerebras")
	if cerebras.BaseURL != "https://api.cerebras.ai/v1" || cerebras.KeyEnv != "CEREBRAS_API_KEY" {
		t.Errorf("cerebras = %+v", cerebras)
	}
	if !reflect.DeepEqual(cerebras.KeyEnvList(), []string{"CEREBRAS_API_KEY"}) {
		t.Errorf("cerebras KeyEnvList = %v", cerebras.KeyEnvList())
	}
	var inkling *providers.ModelInfo
	for i := range cerebras.Models {
		if cerebras.Models[i].ID == "inkling-2-small" {
			inkling = &cerebras.Models[i]
		}
	}
	if inkling == nil || inkling.Context != 262144 || inkling.MaxTokens != 40960 || inkling.Desc != "reasoning" {
		t.Errorf("cerebras/inkling-2-small = %+v", inkling)
	}
	if inkling != nil && inkling.Cost.Input == 0 && inkling.Cost.Output == 0 {
		t.Errorf("cerebras/inkling-2-small: cost не заполнен: %+v", inkling.Cost)
	}
	if !presetByID(t, list, "together").DisableReasoningEffort {
		t.Error("together: ожидался DisableReasoningEffort")
	}
	if !presetByID(t, list, "nvidia").DisableReasoningEffort {
		t.Error("nvidia: ожидался DisableReasoningEffort")
	}
	if !presetByID(t, list, "zhipuai").DisableReasoningEffort {
		t.Error("zhipuai: ожидался DisableReasoningEffort")
	}
	if got := presetByID(t, list, "zai").KeyEnvList(); !reflect.DeepEqual(got, []string{"ZHIPU_API_KEY", "ZAI_API_KEY"}) {
		t.Errorf("zai KeyEnvList = %v", got)
	}
	if got := presetByID(t, list, "minimax-cn").KeyEnvList(); !reflect.DeepEqual(got, []string{"MINIMAX_API_KEY", "MINIMAX_CN_API_KEY"}) {
		t.Errorf("minimax-cn KeyEnvList = %v", got)
	}
	minimax := presetByID(t, list, "minimax")
	if minimax.API != "anthropic" || !minimax.BearerAuth || minimax.BaseURL != "https://api.minimax.io/anthropic/v1" {
		t.Errorf("minimax = api %q bearer %v base %q", minimax.API, minimax.BearerAuth, minimax.BaseURL)
	}
	if vc := presetByID(t, list, "minimax-coding-plan"); vc.API != "anthropic" || !vc.BearerAuth {
		t.Errorf("minimax-coding-plan = api %q bearer %v", vc.API, vc.BearerAuth)
	}
	vercel := presetByID(t, list, "vercel-gateway")
	if vercel.API != "anthropic" || vercel.BaseURL != "https://ai-gateway.vercel.sh" || vercel.BearerAuth || vercel.KeyEnv != "AI_GATEWAY_API_KEY" {
		t.Errorf("vercel-gateway = %+v", vercel)
	}
	if chutes := presetByID(t, list, "chutes"); chutes.MaxTokensField != "max_tokens" {
		t.Errorf("chutes MaxTokensField = %q", chutes.MaxTokensField)
	}
	// Базовые пресеты сохранили свои KeyEnv/KeyEnvs.
	for id, want := range map[string][]string{
		"deepseek":    {"DEEPSEEK_API_KEY"},
		"openai":      {"OPENAI_API_KEY"},
		"anthropic":   {"ANTHROPIC_API_KEY"},
		"openrouter":  {"OPENROUTER_API_KEY"},
		"google":      {"GEMINI_API_KEY", "GOOGLE_API_KEY"},
		"groq":        {"GROQ_API_KEY"},
		"mistral":     {"MISTRAL_API_KEY"},
		"xai":         {"XAI_API_KEY"},
		"opencode-go": {"OPENCODE_API_KEY"},
	} {
		if got := presetByID(t, list, id).KeyEnvList(); !reflect.DeepEqual(got, want) {
			t.Errorf("%s KeyEnvList = %v, want %v", id, got, want)
		}
	}
	// Дополнения к базовым пресетам: существующие id обновляются (порядок сохраняется),
	// новые идут в конец списка.
	ds := presetByID(t, list, "deepseek")
	if len(ds.Models) != 2 || ds.Models[0].ID != "deepseek-flash" || ds.Models[1].ID != "deepseek-v4-pro" {
		t.Errorf("deepseek: модели/порядок = %+v, want [deepseek-flash deepseek-v4-pro]", modelIDs(ds.Models))
	}
	// deepseek-flash обновлён дополнением из existingModelAdditions (не пропущен как дубликат).
	dsFlash := ds.Models[0]
	if dsFlash.Context != 1048576 || dsFlash.MaxTokens != 393216 {
		t.Errorf("deepseek-flash Context/MaxTokens = %d/%d, want 1048576/393216", dsFlash.Context, dsFlash.MaxTokens)
	}
	if dsFlash.Cost.Input != 0.15 || dsFlash.Cost.Output != 0.6 || dsFlash.Cost.CacheRead != 0.003 {
		t.Errorf("deepseek-flash Cost = %+v, want input 0.15/output 0.6/cacheRead 0.003", dsFlash.Cost)
	}
	if dsFlash.Desc != "reasoning" || len(dsFlash.ThinkingLevelMap) == 0 {
		t.Errorf("deepseek-flash Desc/ThinkingLevelMap = %q/%v, want reasoning + map", dsFlash.Desc, dsFlash.ThinkingLevelMap)
	}
	// У дополненной модели есть MaxTokens/Cost/ThinkingLevelMap.
	var dsPro *providers.ModelInfo
	for i := range ds.Models {
		if ds.Models[i].ID == "deepseek-v4-pro" {
			dsPro = &ds.Models[i]
		}
	}
	if dsPro == nil || dsPro.MaxTokens != 393216 || dsPro.Cost.Input <= 0 || len(dsPro.ThinkingLevelMap) == 0 {
		t.Errorf("deepseek-v4-pro = %+v, want заполненные maxTokens/cost/thinkingLevelMap", dsPro)
	}
	// Существующая модель mistral-large-latest тоже обновляется дополнением.
	ms := presetByID(t, list, "mistral")
	if ms.Models[0].ID != "mistral-large-latest" {
		t.Fatalf("mistral: порядок изменён: %v", modelIDs(ms.Models))
	}
	if ms.Models[0].Context != 1048576 || ms.Models[0].MaxTokens != 262144 || ms.Models[0].Cost.Input != 0.7 {
		t.Errorf("mistral-large-latest = %+v, want Context 1048576/MaxTokens 262144/Cost.Input 0.7", ms.Models[0])
	}
	op := presetByID(t, list, "openai")
	if len(op.Models) <= 6 || op.Models[0].ID != "gpt-4o-mini" || op.Models[5].ID != "o3" {
		t.Errorf("openai: исходные модели/порядок изменены: %v", modelIDs(op.Models))
	}
	// ollama/lmstudio не дополнялись.
	if models := presetByID(t, list, "ollama").Models; len(models) != 3 {
		t.Errorf("ollama models = %v, want 3 исходные", modelIDs(models))
	}
	if models := presetByID(t, list, "lmstudio").Models; len(models) != 1 {
		t.Errorf("lmstudio models = %v, want 1", modelIDs(models))
	}
}

func modelIDs(models []providers.ModelInfo) []string {
	out := make([]string, 0, len(models))
	for _, m := range models {
		out = append(out, m.ID)
	}
	return out
}

// TestPresetsDeepCopy: мутация результата Presets()/Find()/Load() не портит глобальный каталог
// (включая вложенные map/срезы/указатели).
func TestPresetsDeepCopy(t *testing.T) {
	list := providers.Presets()
	kimi := presetByID(t, list, "kimi-code")
	// Ищем модель с непустым ThinkingLevelMap.
	mapModelIdx := -1
	for i, m := range kimi.Models {
		if len(m.ThinkingLevelMap) > 0 {
			mapModelIdx = i
			break
		}
	}
	if mapModelIdx < 0 {
		t.Fatal("kimi-code: нет модели с ThinkingLevelMap")
	}
	origMap := map[string]string{}
	for k, v := range kimi.Models[mapModelIdx].ThinkingLevelMap {
		origMap[k] = v
	}
	origKey := ""
	for k := range origMap {
		origKey = k
		break
	}
	kimi.Models[mapModelIdx].ThinkingLevelMap[origKey] = "MUTATED"
	kimi.Models[mapModelIdx].ThinkingLevelMap["zzz"] = "y"
	google := presetByID(t, list, "google")
	google.KeyEnvs = append(google.KeyEnvs, "MUTATED")
	google.Models[0].ID = "mutated-model"

	again := providers.Presets()
	kimi2 := presetByID(t, again, "kimi-code")
	if got := kimi2.Models[mapModelIdx].ThinkingLevelMap[origKey]; got != origMap[origKey] {
		t.Errorf("глобальный ThinkingLevelMap испорчен: %q, want %q", got, origMap[origKey])
	}
	if _, exists := kimi2.Models[mapModelIdx].ThinkingLevelMap["zzz"]; exists {
		t.Error("Presets() вернул разделяемую map ThinkingLevelMap")
	}
	if got := presetByID(t, again, "google").KeyEnvs; len(got) != 1 || got[0] != "GOOGLE_API_KEY" {
		t.Errorf("глобальный KeyEnvs испорчен: %v", got)
	}
	if got := presetByID(t, again, "google").Models[0].ID; got != "gemini-2.5-flash" {
		t.Errorf("глобальные Models испорчены: %q", got)
	}
	// Find тоже возвращает глубокую копию.
	found, ok := providers.Find("kimi-code")
	if !ok {
		t.Fatal("Find(kimi-code) = false")
	}
	for i, m := range found.Models {
		if len(m.ThinkingLevelMap) > 0 {
			m.ThinkingLevelMap[origKey] = "MUTATED2"
			found.Models[i] = m
		}
	}
	if got := presetByID(t, providers.Presets(), "kimi-code").Models[mapModelIdx].ThinkingLevelMap[origKey]; got != origMap[origKey] {
		t.Errorf("Find вернул разделяемую map: %q", got)
	}
}

// TestKeyEnvList: KeyEnv первым, затем KeyEnvs, без пустых и дубликатов.
func TestKeyEnvList(t *testing.T) {
	cases := []struct {
		name string
		p    providers.Provider
		want []string
	}{
		{"empty", providers.Provider{}, nil},
		{"only keyEnv", providers.Provider{KeyEnv: " A_KEY "}, []string{"A_KEY"}},
		{"order and dedupe", providers.Provider{KeyEnv: "A", KeyEnvs: []string{"B", "A", "", "  ", "B", "C"}}, []string{"A", "B", "C"}},
		{"only keyEnvs", providers.Provider{KeyEnvs: []string{"X", "X", ""}}, []string{"X"}},
		{"empty keyEnv with keyEnvs", providers.Provider{KeyEnv: "   ", KeyEnvs: []string{"Y"}}, []string{"Y"}},
	}
	for _, tc := range cases {
		got := tc.p.KeyEnvList()
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: KeyEnvList() = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestLoadModelsJSONNewFields: новые поля провайдера и модели в models.json — для нового
// провайдера и для переопределения существующего.
func TestLoadModelsJSONNewFields(t *testing.T) {
	t.Setenv("ARES_TEST_HDR_ENV", "Bearer from-env")
	dir := writeModelsJSON(t, `{
		"providers": {
			"acme": {
				"name": "Acme",
				"api": "anthropic",
				"baseUrl": "https://acme.example",
				"keyEnv": "ACME_API_KEY",
				"keyEnvs": ["ACME_ALT_KEY", "", "ACME_API_KEY", "ACME_THIRD_KEY"],
				"headers": {"X-Org": "acme", "Authorization": "${ARES_TEST_HDR_ENV}"},
				"disableReasoningEffort": true,
				"maxTokensField": "max_completion_tokens",
				"bearerAuth": true,
				"promptCaching": true,
				"models": [
					{
						"id": "m1",
						"desc": " reasoning ",
						"context": 200000,
						"maxTokens": 64000,
						"thinkingLevelMap": {"xhigh": "high", "max": ""},
						"cost": {"input": 1.5, "output": 6, "cache_read": 0.15, "cacheWrite": 2.0}
					},
					{"id": "m2", "reasoning": false},
					{"id": "m3", "noReasoningEffort": true},
					{"id": "m4", "cost": {"input": 2, "output": 4, "cacheRead": 0.2, "cache_write": 2.5}}
				]
			},
			"deepseek": {
				"name": "DeepSeek Proxy",
				"keyEnv": "OTHER_DS_KEY",
				"keyEnvs": ["DS_ALT_KEY"],
				"headers": {"X-Proxy": "1"},
				"disableReasoningEffort": false,
				"maxTokensField": "max_tokens",
				"bearerAuth": true,
				"promptCaching": false,
				"models": [{"id": "ds-new", "maxTokens": 1000, "cost": {"input": 0.1}}]
			}
		}
	}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	acme, ok := providers.MatchIn(list, "anthropic", "https://acme.example")
	if !ok {
		t.Fatal("MatchIn(acme) = false")
	}
	if acme.Name != "Acme" || acme.KeyEnv != "ACME_API_KEY" || !reflect.DeepEqual(acme.KeyEnvs, []string{"ACME_ALT_KEY", "ACME_API_KEY", "ACME_THIRD_KEY"}) {
		t.Errorf("acme key fields = KeyEnv %q KeyEnvs %v", acme.KeyEnv, acme.KeyEnvs)
	}
	if !reflect.DeepEqual(acme.KeyEnvList(), []string{"ACME_API_KEY", "ACME_ALT_KEY", "ACME_THIRD_KEY"}) {
		t.Errorf("acme KeyEnvList = %v", acme.KeyEnvList())
	}
	if acme.Headers["X-Org"] != "acme" || acme.Headers["Authorization"] != "Bearer from-env" {
		t.Errorf("acme headers = %v", acme.Headers)
	}
	if !acme.DisableReasoningEffort || acme.MaxTokensField != "max_completion_tokens" || !acme.BearerAuth || acme.PromptCaching == nil || !*acme.PromptCaching {
		t.Errorf("acme provider opts = %+v", acme)
	}
	if len(acme.Models) != 4 {
		t.Fatalf("acme models = %d, want 4", len(acme.Models))
	}
	m1 := acme.Models[0]
	if m1.ID != "m1" || m1.Desc != "reasoning" || m1.Context != 200000 || m1.MaxTokens != 64000 || m1.NoReasoningEffort {
		t.Errorf("m1 = %+v", m1)
	}
	if !reflect.DeepEqual(m1.ThinkingLevelMap, map[string]string{"xhigh": "high", "max": ""}) {
		t.Errorf("m1 ThinkingLevelMap = %v", m1.ThinkingLevelMap)
	}
	if m1.Cost != (providers.ModelCost{Input: 1.5, Output: 6, CacheRead: 0.15, CacheWrite: 2.0}) {
		t.Errorf("m1 Cost = %+v", m1.Cost)
	}
	if !acme.Models[1].NoReasoningEffort || !acme.Models[2].NoReasoningEffort {
		t.Errorf("reasoning:false / noReasoningEffort не выставили NoReasoningEffort: %+v / %+v", acme.Models[1], acme.Models[2])
	}
	m4 := acme.Models[3]
	if m4.Cost != (providers.ModelCost{Input: 2, Output: 4, CacheRead: 0.2, CacheWrite: 2.5}) {
		t.Errorf("m4 Cost = %+v (ожидались cacheRead/cache_write)", m4.Cost)
	}
	if m4.NoReasoningEffort {
		t.Errorf("m4 NoReasoningEffort = true, want false (reasoning не указан)")
	}

	// Переопределение существующего пресета deepseek.
	ds, ok := providers.MatchIn(list, "openai", "https://api.deepseek.com")
	if !ok || ds.Name != "DeepSeek Proxy" {
		t.Fatalf("deepseek override = %+v, %v", ds, ok)
	}
	if ds.KeyEnv != "OTHER_DS_KEY" || !reflect.DeepEqual(ds.KeyEnvs, []string{"DS_ALT_KEY"}) {
		t.Errorf("deepseek key fields = %q %v", ds.KeyEnv, ds.KeyEnvs)
	}
	if ds.Headers["X-Proxy"] != "1" || len(ds.Headers) != 1 {
		t.Errorf("deepseek headers = %v", ds.Headers)
	}
	if ds.DisableReasoningEffort || ds.MaxTokensField != "max_tokens" || !ds.BearerAuth || ds.PromptCaching == nil || *ds.PromptCaching {
		t.Errorf("deepseek provider opts = %+v", ds)
	}
	if len(ds.Models) != 1 || ds.Models[0].ID != "ds-new" || ds.Models[0].MaxTokens != 1000 || ds.Models[0].Cost.Input != 0.1 {
		t.Errorf("deepseek models = %+v", ds.Models)
	}

	// Мутация результата Load (включая вложенные map/указатель) не портит глобальные пресеты.
	ds.Headers["X-Proxy"] = "mutated"
	*ds.PromptCaching = true
	acme.Headers["X-Org"] = "mutated"
	acme.Models[0].ThinkingLevelMap["xhigh"] = "mutated"
	list2, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load 2: %v", err)
	}
	acme2, _ := providers.MatchIn(list2, "anthropic", "https://acme.example")
	ds2, _ := providers.MatchIn(list2, "openai", "https://api.deepseek.com")
	if acme2.Headers["X-Org"] != "acme" || acme2.Models[0].ThinkingLevelMap["xhigh"] != "high" || ds2.Headers["X-Proxy"] != "1" || *ds2.PromptCaching {
		t.Errorf("мутация результата Load повлияла на повторную загрузку: acme=%v ds=%v", acme2.Headers, ds2.Headers)
	}
	if ps := presetByID(t, providers.Presets(), "deepseek"); ps.Headers != nil || ps.DisableReasoningEffort || ps.KeyEnv != "DEEPSEEK_API_KEY" {
		t.Errorf("глобальный deepseek испорчен: %+v", ps)
	}
}

// TestLoadModelsJSONNewFieldsValidate: негативные кейсы новых полей — Load возвращает ошибку, не паникует.
func TestLoadModelsJSONNewFieldsValidate(t *testing.T) {
	cases := []struct {
		name     string
		provider string
		wantMsg  string
	}{
		{"bad maxTokensField new", `{"baseUrl":"https://x.example/v1","maxTokensField":"bad_field"}`, "invalid maxTokensField"},
		{"bad maxTokensField existing", `{"maxTokensField":"bad_field"}`, "invalid maxTokensField"},
		{"negative maxTokens", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","maxTokens":-1}]}`, "invalid maxTokens"},
		{"bad cost input", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","cost":{"input":-1}}]}`, "invalid cost"},
		{"bad cost cache_read", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","cost":{"cache_read":-0.1}}]}`, "invalid cost"},
		{"bad cost cacheWrite", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","cost":{"cacheWrite":-0.2}}]}`, "invalid cost"},
		{"bad cost cache_write", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","cost":{"cache_write":-0.3}}]}`, "invalid cost"},
		{"header crlf value", `{"baseUrl":"https://x.example/v1","headers":{"X-Test":"a\r\nb"}}`, "invalid header value"},
		{"header lf value", `{"baseUrl":"https://x.example/v1","headers":{"X-Test":"a\nb"}}`, "invalid header value"},
		{"header empty name", `{"baseUrl":"https://x.example/v1","headers":{"":"v"}}`, "invalid header name"},
		{"header space in name", `{"baseUrl":"https://x.example/v1","headers":{"Bad Name":"v"}}`, "invalid header name"},
		{"header colon in name", `{"baseUrl":"https://x.example/v1","headers":{"X:Y":"v"}}`, "invalid header name"},
		{"header crlf name", `{"baseUrl":"https://x.example/v1","headers":{"X\r\nY":"v"}}`, "invalid header name"},
		{"header bad on existing", `{"headers":{"Bad Name":"v"}}`, "invalid header name"},
		{"keyEnvs bad name", `{"baseUrl":"https://x.example/v1","keyEnvs":["bad-name!"]}`, "invalid keyEnvs"},
		{"keyEnv bad name", `{"baseUrl":"https://x.example/v1","keyEnv":"bad-name!"}`, "invalid keyEnv"},
		{"keyEnv bad on existing", `{"keyEnv":"bad-name!"}`, "invalid keyEnv"},
		{"thinking map bad key", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","thinkingLevelMap":{"wrong":"high"}}]}`, "invalid thinkingLevelMap key"},
		{"thinking map empty key", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","thinkingLevelMap":{"":"high"}}]}`, "invalid thinkingLevelMap key"},
		{"thinking map control value", `{"baseUrl":"https://x.example/v1","models":[{"id":"m","thinkingLevelMap":{"high":"a\nb"}}]}`, "invalid thinkingLevelMap value"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := writeModelsJSON(t, `{"providers":{"deepseek":`+tc.provider+`}}`)
			_, err := providers.Load(dir)
			if err == nil {
				t.Fatalf("Load = nil error, want error (%s)", tc.wantMsg)
			}
			if !strings.HasPrefix(err.Error(), "providers: ") || !strings.Contains(err.Error(), tc.wantMsg) {
				t.Errorf("err = %q, want prefix providers: and %q", err.Error(), tc.wantMsg)
			}
		})
	}
	// Валидные пустые значения допустимы.
	for _, okJSON := range []string{
		`{"baseUrl":"https://x.example/v1","keyEnvs":[],"headers":{},"maxTokensField":"","models":[{"id":"m","maxTokens":0,"reasoning":false,"thinkingLevelMap":{}}]}`,
		`{"baseUrl":"https://x.example/v1","models":[{"id":"m","cost":{"input":0,"output":0,"cache_read":0,"cache_write":0}}]}`,
	} {
		dir := writeModelsJSON(t, `{"providers":{"acme":`+okJSON+`}}`)
		if _, err := providers.Load(dir); err != nil {
			t.Errorf("Load(%s) error: %v", okJSON, err)
		}
	}
}

// TestLoadModelsJSONDeepseekOverrideCheck verifies что models.json пустые headers/keyEnvs
// у существующего пресета не затирают встроенные значения, а явные — заменяют.
func TestLoadExistingPresetEmptyFieldsKeepBuiltin(t *testing.T) {
	dir := writeModelsJSON(t, `{"providers":{"deepseek":{"name":"DS2"}}}`)
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	ds, _ := providers.MatchIn(list, "openai", "https://api.deepseek.com")
	if ds.KeyEnv != "DEEPSEEK_API_KEY" || ds.Headers != nil || ds.DisableReasoningEffort || ds.MaxTokensField != "" || ds.BearerAuth || ds.PromptCaching != nil {
		t.Errorf("частичное переопределение затёрло встроенные поля: %+v", ds)
	}
	// Явный headers у существующего пресета применяется.
	dir2 := writeModelsJSON(t, `{"providers":{"zai":{"name":"Z1","headers":{"X-A":"1"}}}}`)
	list2, err := providers.Load(dir2)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	z, _ := providers.MatchIn(list2, "openai", "https://api.z.ai/api/paas/v4")
	if z.Headers["X-A"] != "1" {
		t.Errorf("zai headers = %v", z.Headers)
	}
	// maxTokensField: отсутствие поля оставляет встроенное значение (chutes → "max_tokens"),
	// явное "" сбрасывает в авто.
	dir3 := writeModelsJSON(t, `{"providers":{"chutes":{"name":"Chutes Custom"}}}`)
	list3, err := providers.Load(dir3)
	if err != nil {
		t.Fatalf("Load chutes partial: %v", err)
	}
	ch, _ := providers.MatchIn(list3, "openai", "https://llm.chutes.ai/v1")
	if ch.MaxTokensField != "max_tokens" {
		t.Errorf("chutes без поля maxTokensField: %q, want встроенный max_tokens", ch.MaxTokensField)
	}
	dir4 := writeModelsJSON(t, `{"providers":{"chutes":{"maxTokensField":""}}}`)
	list4, err := providers.Load(dir4)
	if err != nil {
		t.Fatalf("Load chutes reset: %v", err)
	}
	ch, _ = providers.MatchIn(list4, "openai", "https://llm.chutes.ai/v1")
	if ch.MaxTokensField != "" {
		t.Errorf("chutes с maxTokensField \"\": %q, want авто (пусто)", ch.MaxTokensField)
	}
}

// TestResolveModelRuntimeSettings: разрешение настроек провайдера/модели для рантайма.
func TestResolveModelRuntimeSettings(t *testing.T) {
	trueVal, falseVal := true, false
	list := []providers.Provider{
		{
			ID: "acme", API: "openai", BaseURL: "https://acme.example/v1",
			Headers:                map[string]string{"X-Org": "acme"},
			DisableReasoningEffort: true,
			MaxTokensField:         "max_completion_tokens",
			BearerAuth:             true,
			Models: []providers.ModelInfo{
				{
					ID: "acme/pro-model", MaxTokens: 32000, ThinkingLevelMap: map[string]string{"xhigh": "high"},
					Cost: providers.ModelCost{Input: 1, Output: 2, CacheRead: 0.1, CacheWrite: 1.25},
				},
				{ID: "acme/small", MaxTokens: 4096, NoReasoningEffort: true},
			},
		},
		{
			ID: "anth", API: "anthropic", BaseURL: "https://api.anthropic.com",
			Models: []providers.ModelInfo{{ID: "claude-x", MaxTokens: 1000}},
		},
		{
			ID: "anth-off", API: "anthropic", BaseURL: "https://anthropic-off.example",
			PromptCaching: &falseVal,
			Models:        []providers.ModelInfo{{ID: "claude-x"}},
		},
		{
			ID: "anth-proxy", API: "anthropic", BaseURL: "https://proxy.example",
			PromptCaching: &trueVal,
		},
	}
	got := providers.ResolveModelRuntimeSettings(list, "openai", "https://acme.example/v1/", "acme/pro-model")
	if got.Headers["X-Org"] != "acme" || !got.DisableReasoningEffort || got.MaxTokensField != "max_completion_tokens" || !got.AnthropicBearerAuth {
		t.Errorf("provider-level settings = %+v", got)
	}
	if got.MaxTokens != 32000 || !reflect.DeepEqual(got.ThinkingLevelMap, map[string]string{"xhigh": "high"}) || got.Cost.Input != 1 || got.Cost.CacheWrite != 1.25 {
		t.Errorf("model-level settings = %+v", got)
	}
	if got.PromptCachingEnabled {
		t.Error("PromptCachingEnabled = true для openai, want false")
	}
	// Клон map: мутация не влияет на исходный список.
	got.Headers["X-Org"] = "mutated"
	got.ThinkingLevelMap["xhigh"] = "mutated"
	if list[0].Headers["X-Org"] != "acme" || list[0].Models[0].ThinkingLevelMap["xhigh"] != "high" {
		t.Error("ResolveModelRuntimeSettings вернул разделяемые map")
	}
	// Модель без учёта регистра.
	if r := providers.ResolveModelRuntimeSettings(list, "OpenAI", "HTTPS://ACME.EXAMPLE/V1", "ACME/Pro-Model"); r.MaxTokens != 32000 {
		t.Errorf("case-insensitive model lookup MaxTokens = %d", r.MaxTokens)
	}
	// Модель с неизвестным reasoning_options (NoReasoningEffort) усиливает запрет.
	if r := providers.ResolveModelRuntimeSettings(list, "openai", "https://acme.example/v1", "acme/small"); !r.DisableReasoningEffort || r.MaxTokens != 4096 || r.ThinkingLevelMap != nil {
		t.Errorf("small model = %+v", r)
	}
	// Свободный id модели: провайдерские настройки сохраняются, модель не найдена.
	if r := providers.ResolveModelRuntimeSettings(list, "openai", "https://acme.example/v1", "free-form-id"); !r.DisableReasoningEffort || r.MaxTokens != 0 || r.MaxTokensField != "max_completion_tokens" || r.Headers["X-Org"] != "acme" {
		t.Errorf("free-form model = %+v", r)
	}
	// Anthropic: prompt caching авто только для api.anthropic.com.
	if r := providers.ResolveModelRuntimeSettings(list, "anthropic", "https://api.anthropic.com", "claude-x"); !r.PromptCachingEnabled || r.MaxTokens != 1000 {
		t.Errorf("anthropic auto caching = %+v", r)
	}
	if r := providers.ResolveModelRuntimeSettings(list, "anthropic", "https://api.anthropic.com/", "claude-x"); !r.PromptCachingEnabled {
		t.Errorf("anthropic auto caching (slash) = %+v", r)
	}
	if r := providers.ResolveModelRuntimeSettings(list, "anthropic", "https://api.anthropic.com", "claude-x"); r.MaxTokensField != "" || r.AnthropicBearerAuth {
		t.Errorf("anthropic defaults = %+v", r)
	}
	// Явный false/true перекрывает авто.
	if r := providers.ResolveModelRuntimeSettings(list, "anthropic", "https://anthropic-off.example", "claude-x"); r.PromptCachingEnabled {
		t.Errorf("explicit promptCaching=false не сработал: %+v", r)
	}
	if r := providers.ResolveModelRuntimeSettings(list, "anthropic", "https://proxy.example", "any"); !r.PromptCachingEnabled {
		t.Errorf("explicit promptCaching=true не сработал: %+v", r)
	}
	// Неизвестный endpoint → безопасные дефолты.
	if r := providers.ResolveModelRuntimeSettings(list, "openai", "https://unknown.example/v1", "acme/pro-model"); !reflect.DeepEqual(r, providers.ModelRuntimeSettings{}) {
		t.Errorf("unknown endpoint settings = %+v, want zero", r)
	}
}

// TestResolveModelRuntimeSettingsRealPresets: реальные пресеты — anthropic кэш, новой модели deepseek.
func TestResolveModelRuntimeSettingsRealPresets(t *testing.T) {
	list := providers.Presets()
	r := providers.ResolveModelRuntimeSettings(list, "anthropic", "https://api.anthropic.com", "claude-sonnet-4-5")
	if !r.PromptCachingEnabled {
		t.Errorf("anthropic preset: PromptCachingEnabled = false, want true")
	}
	r = providers.ResolveModelRuntimeSettings(list, "anthropic", "https://proxy.example", "claude-sonnet-4-5")
	if r.PromptCachingEnabled {
		t.Errorf("anthropic на чужом baseURL: PromptCachingEnabled = true, want false")
	}
	r = providers.ResolveModelRuntimeSettings(list, "openai", "https://api.deepseek.com", "deepseek-v4-pro")
	if r.MaxTokens <= 0 || r.Cost.Input <= 0 || len(r.ThinkingLevelMap) == 0 {
		t.Errorf("deepseek-v4-pro runtime settings = %+v", r)
	}
	if r.DisableReasoningEffort || r.PromptCachingEnabled || r.AnthropicBearerAuth {
		t.Errorf("deepseek-v4-pro лишние флаги: %+v", r)
	}
	// Свободный id модели у deepseek (не в каталоге): провайдерские дефолты.
	r = providers.ResolveModelRuntimeSettings(list, "openai", "https://api.deepseek.com", "my-custom-model")
	if r.MaxTokens != 0 || r.DisableReasoningEffort || r.PromptCachingEnabled {
		t.Errorf("deepseek free model = %+v", r)
	}
	// Минимакс: anthropic + bearer auth из пресета.
	r = providers.ResolveModelRuntimeSettings(list, "anthropic", "https://api.minimax.io/anthropic/v1", "MiniMax-M4")
	if !r.AnthropicBearerAuth {
		t.Errorf("minimax BearerAuth = false, want true")
	}
	// zai: DisableReasoningEffort из пресета.
	r = providers.ResolveModelRuntimeSettings(list, "openai", "https://api.z.ai/api/paas/v4", "glm-5.4")
	if !r.DisableReasoningEffort {
		t.Errorf("zai DisableReasoningEffort = false, want true")
	}
}

// TestPresetsExtraLoadFromDirWithModelsJSON: Load с models.json сохраняет встроенные новые пресеты.
func TestPresetsExtraLoadWithModelsJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "models.json"), []byte(`{"providers":{"acme":{"baseUrl":"https://acme.example/v1","models":[{"id":"a1"}]}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	list, err := providers.Load(dir)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if list[len(list)-1].ID != "custom" {
		t.Fatalf("last = %q, want custom", list[len(list)-1].ID)
	}
	// Новый из models.json идёт перед custom, встроенные новые пресеты — до него.
	if list[len(list)-2].ID != "acme" {
		t.Errorf("перед custom = %q, want acme", list[len(list)-2].ID)
	}
	if _, ok := providers.MatchIn(list, "openai", "https://api.cerebras.ai/v1"); !ok {
		t.Error("cerebras потерян после Load с models.json")
	}
	if _, ok := providers.MatchIn(list, "anthropic", "https://api.minimax.io/anthropic/v1"); !ok {
		t.Error("minimax потерян после Load с models.json")
	}
}

// TestAlibabaTokenPlanPresets: подписочные пресеты Alibaba Token Plan (intl и CN) — поля,
// ключи, полный каталог из 25 chat-моделей с tools (без image/decision), context/maxTokens,
// thinkingLevelMap / noReasoningEffort, одинаковый список моделей и матчинг по URL.
func TestAlibabaTokenPlanPresets(t *testing.T) {
	list := providers.Presets()
	const (
		intlURL = "https://token-plan.maas.qwencloudapi.com/compatible-mode/v1"
		cnURL   = "https://token-plan.maas.qianwenaiapi.com/compatible-mode/v1"
	)
	cases := []struct {
		id      string
		name    string
		baseURL string
		cn      bool
	}{
		{"alibaba-token-plan", "Alibaba Token Plan", intlURL, false},
		{"alibaba-token-plan-cn", "Alibaba Token Plan (China)", cnURL, true},
	}
	wantIDs := []string{
		"qwen4-max", "deepseek-v4-pro-0813", "glm-5.4", "qwen3.7-plus", "qwen3.8-max",
		"kimi-k2.7-code", "qwen3.6-plus", "kimi-k2.5", "glm-5.2", "deepseek-v4.1-flash",
		"glm-5.3", "MiniMax-M2.5", "qwen4-max-preview", "glm-5.1", "qwen3.8-flash",
		"qwen3.6-flash", "deepseek-v4-pro", "deepseek-v4-flash-0731", "glm-5",
		"deepseek-v4.1-flash-1214", "qwen3.7-max", "qwen4-35b-a3b", "kimi-k3.1-pro",
		"kimi-k2.6", "deepseek-v4.1-flash-1017",
	}
	high4 := map[string]string{"minimal": "high", "low": "high", "medium": "high", "xhigh": "high"}
	type modelWant struct {
		context, maxTokens int
		mapWant            map[string]string
		noReasoningEffort  bool
	}
	spot := map[string]modelWant{
		"qwen4-max":                {1000000, 262144, map[string]string{"minimal": "low", "medium": "low", "max": "xhigh"}, false},
		"deepseek-v4-pro-0813":     {1000000, 384000, map[string]string{"minimal": "low", "medium": "low", "xhigh": "high"}, false},
		"glm-5.4":                  {1048576, 131072, map[string]string{"minimal": "low", "medium": "low", "xhigh": "high"}, false},
		"qwen3.7-plus":             {1000000, 65536, high4, false},
		"qwen3.8-max":              {1000000, 131072, map[string]string{"minimal": "low", "high": "medium", "max": "xhigh"}, false},
		"kimi-k2.7-code":           {262144, 16384, high4, false},
		"glm-5.2":                  {1000000, 131072, high4, false},
		"qwen4-max-preview":        {1000000, 393216, map[string]string{"minimal": "low", "high": "medium", "max": "xhigh"}, false},
		"glm-5.1":                  {202752, 128000, nil, true},
		"glm-5":                    {202752, 16384, nil, true},
		"MiniMax-M2.5":             {196608, 32768, nil, true},
		"kimi-k3.1-pro":            {1048576, 1048576, map[string]string{"minimal": "low", "xhigh": "high"}, false},
		"deepseek-v4.1-flash-1214": {1000000, 384000, map[string]string{"minimal": "low", "medium": "low", "xhigh": "high"}, false},
		"deepseek-v4-pro":          {1000000, 384000, high4, false},
		"qwen4-35b-a3b":            {1000000, 262144, map[string]string{"minimal": "low", "medium": "low", "max": "xhigh"}, false},
		"kimi-k2.6":                {262144, 262144, high4, false},
		"qwen3.8-flash":            {1000000, 131072, map[string]string{"minimal": "low", "high": "medium", "max": "xhigh"}, false},
		"qwen3.6-flash":            {1000000, 65536, high4, false},
	}
	allowedLevels := map[string]bool{"low": true, "medium": true, "high": true, "xhigh": true, "max": true}
	for _, tc := range cases {
		p := presetByID(t, list, tc.id)
		if p.Name != tc.name || p.API != "openai" || p.BaseURL != tc.baseURL {
			t.Errorf("%s: Name/API/BaseURL = %q/%q/%q", tc.id, p.Name, p.API, p.BaseURL)
		}
		if p.DefaultModel != "qwen4-max" || !p.NeedsKey || p.KeyEnv != "ALIBABA_TOKEN_PLAN_API_KEY" || p.KeyHint == "" {
			t.Errorf("%s: DefaultModel/NeedsKey/KeyEnv/KeyHint = %q/%v/%q/%q", tc.id, p.DefaultModel, p.NeedsKey, p.KeyEnv, p.KeyHint)
		}
		if got := p.KeyEnvList(); !reflect.DeepEqual(got, []string{"ALIBABA_TOKEN_PLAN_API_KEY", "QWEN_TOKEN_PLAN_API_KEY"}) {
			t.Errorf("%s: KeyEnvList = %v", tc.id, got)
		}
		if got := modelIDs(p.Models); !reflect.DeepEqual(got, wantIDs) {
			t.Errorf("%s: моделей %d, want %d; порядок/состав: %v", tc.id, len(got), len(wantIDs), got)
		}
		byID := make(map[string]providers.ModelInfo, len(p.Models))
		for _, m := range p.Models {
			byID[m.ID] = m
			lower := strings.ToLower(m.ID)
			if strings.Contains(lower, "image") || strings.Contains(lower, "decision") {
				t.Errorf("%s: лишняя модель %q (image/decision)", tc.id, m.ID)
			}
			if m.Context <= 0 || m.MaxTokens <= 0 {
				t.Errorf("%s/%s: Context/MaxTokens = %d/%d", tc.id, m.ID, m.Context, m.MaxTokens)
			}
			if m.Cost.Input != 0 || m.Cost.Output != 0 || m.Cost.CacheRead != 0 || m.Cost.CacheWrite != 0 {
				t.Errorf("%s/%s: Cost должен быть нулевым (подписка): %+v", tc.id, m.ID, m.Cost)
			}
			if len(m.ThinkingLevelMap) == 0 && !m.NoReasoningEffort {
				t.Errorf("%s/%s: нет ни thinkingLevelMap, ни noReasoningEffort", tc.id, m.ID)
			}
			if len(m.ThinkingLevelMap) > 0 && m.NoReasoningEffort {
				t.Errorf("%s/%s: одновременно thinkingLevelMap и noReasoningEffort", tc.id, m.ID)
			}
			for key, val := range m.ThinkingLevelMap {
				switch key {
				case "minimal", "low", "medium", "high", "xhigh", "max":
				default:
					t.Errorf("%s/%s: чужой ключ thinkingLevelMap %q", tc.id, m.ID, key)
				}
				if !allowedLevels[val] {
					t.Errorf("%s/%s: thinkingLevelMap[%q] = %q, want один из low/medium/high/xhigh/max", tc.id, m.ID, key, val)
				}
				if val == key {
					t.Errorf("%s/%s: thinkingLevelMap[%q] тождественный (поддерживаемый уровень не должен мапиться)", tc.id, m.ID, key)
				}
			}
		}
		for id, want := range spot {
			m, ok := byID[id]
			if !ok {
				t.Errorf("%s: модель %q отсутствует", tc.id, id)
				continue
			}
			if m.Context != want.context || m.MaxTokens != want.maxTokens {
				t.Errorf("%s/%s: Context/MaxTokens = %d/%d, want %d/%d", tc.id, id, m.Context, m.MaxTokens, want.context, want.maxTokens)
			}
			if m.NoReasoningEffort != want.noReasoningEffort {
				t.Errorf("%s/%s: NoReasoningEffort = %v, want %v", tc.id, id, m.NoReasoningEffort, want.noReasoningEffort)
			}
			if want.mapWant == nil {
				if m.ThinkingLevelMap != nil {
					t.Errorf("%s/%s: ThinkingLevelMap = %v, want nil", tc.id, id, m.ThinkingLevelMap)
				}
			} else if !reflect.DeepEqual(m.ThinkingLevelMap, want.mapWant) {
				t.Errorf("%s/%s: ThinkingLevelMap = %v, want %v", tc.id, id, m.ThinkingLevelMap, want.mapWant)
			}
		}
	}
	// CN-пресет: те же модели, другой baseUrl.
	cn := presetByID(t, list, "alibaba-token-plan-cn")
	intl := presetByID(t, list, "alibaba-token-plan")
	if !reflect.DeepEqual(intl.Models, cn.Models) {
		t.Error("alibaba-token-plan и alibaba-token-plan-cn: списки моделей различаются")
	}
	if cn.BaseURL == intl.BaseURL {
		t.Error("alibaba-token-plan-cn: BaseURL совпадает с международным")
	}
	// Матчинг по (api, baseUrl) без учёта регистра и концевого '/'.
	if p, ok := providers.MatchIn(list, "openai", intlURL); !ok || p.ID != "alibaba-token-plan" {
		t.Errorf("MatchIn(intl) = %q, %v", p.ID, ok)
	}
	if p, ok := providers.MatchIn(list, "openai", intlURL+"/"); !ok || p.ID != "alibaba-token-plan" {
		t.Errorf("MatchIn(intl/) = %q, %v", p.ID, ok)
	}
	if p, ok := providers.MatchIn(list, "openai", cnURL); !ok || p.ID != "alibaba-token-plan-cn" {
		t.Errorf("MatchIn(cn) = %q, %v", p.ID, ok)
	}
	if got := providers.Ref(list, "openai", intlURL); got != "alibaba-token-plan" {
		t.Errorf("Ref(intl) = %q, want alibaba-token-plan", got)
	}
	if _, ok := providers.Find("alibaba-token-plan"); !ok {
		t.Error("Find(alibaba-token-plan) = false")
	}
	if _, ok := providers.Find("Alibaba-Token-Plan"); !ok {
		t.Error("Find(Alibaba-Token-Plan) = false (ожидался поиск без учёта регистра)")
	}
	found := false
	for _, m := range providers.ModelsForIn(list, "openai", intlURL) {
		if m.ID == "qwen4-max" {
			found = true
			break
		}
	}
	if !found {
		t.Error("ModelsForIn(intl) не содержит qwen4-max")
	}
}
