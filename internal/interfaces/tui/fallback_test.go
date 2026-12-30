package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"ares/internal/i18n"
	"ares/internal/roles"
	"ares/internal/term"
)

// readTUIAgentsDoc читает agents.json и возвращает сырой текст и fallback-цепочку агента.
func readTUIAgentsFallback(t *testing.T, dir, agent string) (string, []string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, "agents.json"))
	if err != nil {
		t.Fatalf("read agents.json: %v", err)
	}
	var doc struct {
		Agents map[string]struct {
			Fallback []string `json:"fallback"`
		} `json:"agents"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatalf("parse agents.json: %v\n%s", err, data)
	}
	return string(data), doc.Agents[agent].Fallback
}

func writeTUIAgents(t *testing.T, dir, content string) string {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// firstProviderModelSpec возвращает "preset/model" первой модели провайдера из каталога.
func firstProviderModelSpec(t *testing.T, a *fsApp, providerID string) string {
	t.Helper()
	for _, p := range a.providerList() {
		if p.ID != providerID {
			continue
		}
		if len(p.Models) == 0 {
			break
		}
		return p.ID + "/" + p.Models[0].ID
	}
	t.Fatalf("provider %q has no models in catalog", providerID)
	return ""
}

// TestFallbackScreenAddReorderRemove: полный поток /settings → Fallback: список агентов
// (primary первым), добавление моделей из пикера (подключённые/видимые), перепорядок
// вверх/вниз, удаление, сохранение в agents.json с сохранением прочих полей.
func TestFallbackScreenAddReorderRemove(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-fb-deep-1111"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.rt.SaveProviderKey("groq", "", "sk-fb-groq-2222"); err != nil {
		t.Fatal(err)
	}
	// Прочие поля записи агента не должны потеряться при записи fallback.
	writeTUIAgents(t, dir, `{"agents":{"orchestrator_smart":{"description":"keep me","thinking":"high"}}}`)
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	groqSpec := firstProviderModelSpec(t, a, "groq")

	a.runCommand(Command{Name: "settings"})
	d := openSelectDialog(t, a)
	fbItem, ok := findSelectItem(d.items, "fallback")
	if !ok || fbItem.Label != "Fallback" || fbItem.Desc != "none" {
		t.Fatalf("fallback item = %+v (ok=%v)", fbItem, ok)
	}
	pickValue(t, a, "fallback")

	// Список агентов: primary первым, остальные агенты и back.
	ad := openSelectDialog(t, a)
	if ad.Title() != "Fallback models: choose agent" {
		t.Fatalf("agents title = %q", ad.Title())
	}
	if len(ad.items) < 2 || ad.items[0].Value != "agent:orchestrator_smart" {
		t.Fatalf("first agent item = %+v", ad.items[0])
	}
	if !strings.Contains(ad.items[0].Label, "orchestrator_smart") {
		t.Errorf("primary label = %q", ad.items[0].Label)
	}
	for _, v := range []string{"agent:worker", "agent:reviewer", "back"} {
		if _, ok := findSelectItem(ad.items, v); !ok {
			t.Errorf("agent picker missing %q: %v", v, matchedValues(ad))
		}
	}

	pickValue(t, a, "agent:orchestrator_smart")
	ed := openSelectDialog(t, a)
	if ed.Title() != "Fallback: orchestrator_smart" {
		t.Fatalf("editor title = %q", ed.Title())
	}
	if len(ed.items) != 2 {
		t.Fatalf("empty editor items = %v, want add+back", matchedValues(ed))
	}
	if _, ok := findSelectItem(ed.items, "add"); !ok {
		t.Errorf("editor missing add: %v", matchedValues(ed))
	}
	if _, ok := findSelectItem(ed.items, "item:0"); ok {
		t.Errorf("empty chain must not have item:0")
	}
	if len(ed.bodyLines) == 0 {
		t.Errorf("empty editor must show hint in bodyLines")
	}

	// Esc/back: редактор → список агентов → /settings.
	pickValue(t, a, "back")
	if ad = openSelectDialog(t, a); ad.Title() != "Fallback models: choose agent" {
		t.Fatalf("back from editor title = %q", ad.Title())
	}
	pickValue(t, a, "back")
	if d = openSelectDialog(t, a); d.Title() != "Settings" {
		t.Fatalf("back from agents title = %q", d.Title())
	}

	// Снова зайти и добавить первую модель.
	pickValue(t, a, "fallback")
	pickValue(t, a, "agent:orchestrator_smart")
	pickValue(t, a, "add")
	mp := openSelectDialog(t, a)
	if mp.Title() != "Add fallback model: orchestrator_smart" {
		t.Fatalf("picker title = %q", mp.Title())
	}
	if _, ok := findSelectItem(mp.items, "preset/deepseek/deepseek-flash"); !ok {
		t.Fatalf("picker missing deepseek model: %v", matchedValues(mp))
	}
	if _, ok := findSelectItem(mp.items, "preset/openai/gpt-4o-mini"); ok {
		t.Errorf("picker must not offer models of unconnected openai")
	}
	if _, ok := findSelectItem(mp.items, "preset/groq/"+strings.TrimPrefix(groqSpec, "groq/")); !ok {
		t.Errorf("picker missing groq model %q: %v", groqSpec, matchedValues(mp))
	}
	pickValue(t, a, "preset/deepseek/deepseek-flash")

	raw, fb := readTUIAgentsFallback(t, dir, "orchestrator_smart")
	if strings.Join(fb, ",") != "deepseek/deepseek-flash" {
		t.Fatalf("agents.json fallback = %v\n%s", fb, raw)
	}
	for _, want := range []string{`"description": "keep me"`, `"thinking": "high"`} {
		if !strings.Contains(raw, want) {
			t.Errorf("agents.json lost %s:\n%s", want, raw)
		}
	}
	if got := a.rt.Roles.Role("orchestrator_smart").FallbackModels; strings.Join(got, ",") != "deepseek/deepseek-flash" {
		t.Errorf("role FallbackModels = %v", got)
	}
	if a.status != "Fallback of orchestrator_smart saved (1)" {
		t.Errorf("status = %q", a.status)
	}
	ed = openSelectDialog(t, a)
	if ed.Title() != "Fallback: orchestrator_smart" {
		t.Fatalf("editor not reopened: %q", ed.Title())
	}
	if it, ok := findSelectItem(ed.items, "item:0"); !ok || it.Label != "1. deepseek/deepseek-flash" {
		t.Errorf("editor item:0 = %+v (ok=%v)", it, ok)
	}

	// Вторая модель: уже добавленная не предлагается, добавляем groq.
	pickValue(t, a, "add")
	mp = openSelectDialog(t, a)
	if _, ok := findSelectItem(mp.items, "preset/deepseek/deepseek-flash"); ok {
		t.Errorf("picker must not offer already-added model")
	}
	pickValue(t, a, "preset/"+groqSpec)
	raw, fb = readTUIAgentsFallback(t, dir, "orchestrator_smart")
	if strings.Join(fb, ",") != "deepseek/deepseek-flash,"+groqSpec {
		t.Fatalf("agents.json fallback = %v\n%s", fb, raw)
	}
	if got := a.rt.Roles.Role("orchestrator_smart").FallbackModels; strings.Join(got, ",") != "deepseek/deepseek-flash,"+groqSpec {
		t.Errorf("role FallbackModels = %v", got)
	}
	ed = openSelectDialog(t, a)
	if it, ok := findSelectItem(ed.items, "item:1"); !ok || it.Label != "2. "+groqSpec {
		t.Errorf("editor item:1 = %+v (ok=%v)", it, ok)
	}

	// Переместить вверх (последний → без move down).
	pickValue(t, a, "item:1")
	act := openSelectDialog(t, a)
	if act.Title() != "Fallback model: "+groqSpec {
		t.Fatalf("item actions title = %q", act.Title())
	}
	if _, ok := findSelectItem(act.items, "up"); !ok {
		t.Errorf("actions missing up: %v", matchedValues(act))
	}
	if _, ok := findSelectItem(act.items, "down"); ok {
		t.Errorf("last item must not have down: %v", matchedValues(act))
	}
	if _, ok := findSelectItem(act.items, "remove"); !ok {
		t.Errorf("actions missing remove: %v", matchedValues(act))
	}
	pickValue(t, a, "up")
	raw, fb = readTUIAgentsFallback(t, dir, "orchestrator_smart")
	if strings.Join(fb, ",") != groqSpec+",deepseek/deepseek-flash" {
		t.Fatalf("agents.json fallback after up = %v\n%s", fb, raw)
	}
	if strings.Index(raw, "deepseek/deepseek-flash") < strings.Index(raw, groqSpec) {
		t.Errorf("raw order not updated after move up:\n%s", raw)
	}
	ed = openSelectDialog(t, a)
	if it, ok := findSelectItem(ed.items, "item:0"); !ok || it.Label != "1. "+groqSpec {
		t.Errorf("editor item:0 after up = %+v (ok=%v)", it, ok)
	}

	// Переместить вниз (первый → без move up).
	pickValue(t, a, "item:0")
	act = openSelectDialog(t, a)
	if _, ok := findSelectItem(act.items, "down"); !ok {
		t.Errorf("actions missing down: %v", matchedValues(act))
	}
	if _, ok := findSelectItem(act.items, "up"); ok {
		t.Errorf("first item must not have up: %v", matchedValues(act))
	}
	pickValue(t, a, "down")
	if got := a.rt.Roles.Role("orchestrator_smart").FallbackModels; strings.Join(got, ",") != "deepseek/deepseek-flash,"+groqSpec {
		t.Errorf("FallbackModels after down = %v", got)
	}

	// Удалить вторую модель.
	pickValue(t, a, "item:1")
	pickValue(t, a, "remove")
	raw, fb = readTUIAgentsFallback(t, dir, "orchestrator_smart")
	if strings.Join(fb, ",") != "deepseek/deepseek-flash" {
		t.Fatalf("agents.json fallback after remove = %v\n%s", fb, raw)
	}
	if got := a.rt.Roles.Role("orchestrator_smart").FallbackModels; strings.Join(got, ",") != "deepseek/deepseek-flash" {
		t.Errorf("role FallbackModels after remove = %v", got)
	}
	ed = openSelectDialog(t, a)
	if len(ed.items) != 3 { // item:0, add, back
		t.Errorf("editor items after remove = %v", matchedValues(ed))
	}
}

// TestFallbackLimitEightAndNineRejected: при 8 моделях пункт «Add model…» показывает
// «maximum 8 reached», выбор add → ошибка и возврат в редактор (пикер не открыт),
// agents.json не меняется; удаление одной снова позволяет добавить до 8.
func TestFallbackLimitEightAndNineRejected(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	t.Setenv("ARES_LANG", "en")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-fb-deep-5555"); err != nil {
		t.Fatal(err)
	}
	// Восемь уникальных валидных спецификаций из каталога пресетов.
	var eight []string
	for _, p := range a.providerList() {
		if p.ID == "custom" || strings.TrimSpace(p.BaseURL) == "" {
			continue
		}
		for _, m := range p.Models {
			spec := p.ID + "/" + m.ID
			dup := false
			for _, e := range eight {
				if e == spec {
					dup = true
					break
				}
			}
			if dup {
				continue
			}
			eight = append(eight, spec)
			if len(eight) == maxFallbackModels {
				break
			}
		}
		if len(eight) == maxFallbackModels {
			break
		}
	}
	if len(eight) != maxFallbackModels {
		t.Fatalf("not enough models in catalog: %v", eight)
	}
	path := filepath.Join(dir, "agents.json")
	if err := roles.SetAgentFallback(path, "orchestrator_smart", eight); err != nil {
		t.Fatalf("SetAgentFallback: %v", err)
	}
	if err := a.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "fallback")
	pickValue(t, a, "agent:orchestrator_smart")
	ed := openSelectDialog(t, a)
	if ed.Title() != "Fallback: orchestrator_smart" {
		t.Fatalf("editor title = %q", ed.Title())
	}
	addItem, ok := findSelectItem(ed.items, "add")
	if !ok || addItem.Desc != "maximum 8 reached" {
		t.Fatalf("add item at limit = %+v (ok=%v)", addItem, ok)
	}
	pickValue(t, a, "add")
	if kind, text := lastBlockText(a); kind != blockError || !strings.Contains(text, "maximum 8") {
		t.Errorf("limit error block = %v %q", kind, text)
	}
	ed = openSelectDialog(t, a)
	if ed.Title() != "Fallback: orchestrator_smart" {
		t.Errorf("editor not reopened after limit: %q", ed.Title())
	}
	_, fb := readTUIAgentsFallback(t, dir, "orchestrator_smart")
	if len(fb) != maxFallbackModels {
		t.Errorf("agents.json fallback len = %d, want 8", len(fb))
	}

	// Удалить одну → добавить снова → снова 8.
	pickValue(t, a, "item:0")
	pickValue(t, a, "remove")
	if len(a.rt.Roles.Role("orchestrator_smart").FallbackModels) != maxFallbackModels-1 {
		t.Fatalf("after remove fallback = %v", a.rt.Roles.Role("orchestrator_smart").FallbackModels)
	}
	pickValue(t, a, "add")
	mp := openSelectDialog(t, a)
	if mp.Title() != "Add fallback model: orchestrator_smart" {
		t.Fatalf("picker not opened after removing = %q", mp.Title())
	}
	pickValue(t, a, "preset/"+eight[0])
	if got := a.rt.Roles.Role("orchestrator_smart").FallbackModels; len(got) != maxFallbackModels {
		t.Errorf("fallback after re-add len = %d, want 8 (%v)", len(got), got)
	}
}

// TestFallbackPickerFiltersConnectedAndVisible: пикер fallback показывает только
// подключённые провайдеры и видимые модели (ui-hidden и hidden в models.json скрыты);
// при отсутствии доступных моделей — статус и возврат в редактор.
func TestFallbackPickerFiltersConnectedAndVisible(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-fb-deep-6666"); err != nil {
		t.Fatal(err)
	}
	if err := a.rt.SetProviderModelsHidden("deepseek", []string{"deepseek-flash"}, true); err != nil {
		t.Fatal(err)
	}
	writeTUImodelsJSON(t, dir, `{"providers":{"deepseek":{"models":[{"id":"deepseek-flash"},{"id":"secret-m","hidden":true},{"id":"visible-extra"}]}}}`)

	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "fallback")
	pickValue(t, a, "agent:orchestrator_smart")
	pickValue(t, a, "add")
	mp := openSelectDialog(t, a)
	if mp.Title() != "Add fallback model: orchestrator_smart" {
		t.Fatalf("picker title = %q", mp.Title())
	}
	if _, ok := findSelectItem(mp.items, "preset/deepseek/deepseek-flash"); ok {
		t.Errorf("ui-hidden model offered: %v", matchedValues(mp))
	}
	if _, ok := findSelectItem(mp.items, "preset/deepseek/secret-m"); ok {
		t.Errorf("models.json hidden model offered: %v", matchedValues(mp))
	}
	if _, ok := findSelectItem(mp.items, "preset/deepseek/visible-extra"); !ok {
		t.Errorf("visible model missing: %v", matchedValues(mp))
	}
	if _, ok := findSelectItem(mp.items, "preset/openai/gpt-4o-mini"); ok {
		t.Errorf("unconnected provider model offered: %v", matchedValues(mp))
	}

	// Нет подключённых провайдеров: «No models available to add» и возврат в редактор.
	b, _ := newMenuApp(t)
	b.runCommand(Command{Name: "settings"})
	pickValue(t, b, "fallback")
	pickValue(t, b, "agent:orchestrator_smart")
	pickValue(t, b, "add")
	if b.status != "No models available to add" {
		t.Errorf("no-models status = %q", b.status)
	}
	ed := openSelectDialog(t, b)
	if ed.Title() != "Fallback: orchestrator_smart" {
		t.Errorf("editor not reopened after no models: %q", ed.Title())
	}
}

// TestFallbackModelsActionsUseSelectedAgent: Providers → Models помечает модели
// fallback выбранного агента и даёт действия Add/Remove to fallback; по умолчанию
// применяется primary-агент; основная модель самого агента не предлагается.
func TestFallbackModelsActionsUseSelectedAgent(t *testing.T) {
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-fb-deep-3333"); err != nil {
		t.Fatal(err)
	}

	// Выбрать агента worker в экране Fallback и выйти к /settings.
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "fallback")
	pickValue(t, a, "agent:worker")
	if a.fallbackAgent != "worker" {
		t.Fatalf("fallbackAgent = %q, want worker", a.fallbackAgent)
	}
	if ed := openSelectDialog(t, a); ed.Title() != "Fallback: worker" {
		t.Fatalf("worker editor title = %q", ed.Title())
	}
	pickValue(t, a, "back")
	pickValue(t, a, "back")

	pickValue(t, a, "providers")
	pickValue(t, a, "models")
	pickValue(t, a, "mp:deepseek")
	pickValue(t, a, "m:deepseek-flash")
	act := openSelectDialog(t, a)
	addItem, ok := findSelectItem(act.items, "fb_add")
	if !ok {
		t.Fatalf("actions missing fb_add: %v", matchedValues(act))
	}
	if addItem.Label != "Add to fallback" || !strings.Contains(addItem.Desc, "worker") {
		t.Errorf("fb_add item = %+v", addItem)
	}
	if _, ok := findSelectItem(act.items, "fb_remove"); ok {
		t.Errorf("fb_remove must not be present before add")
	}
	pickValue(t, a, "fb_add")
	raw, fb := readTUIAgentsFallback(t, dir, "worker")
	if strings.Join(fb, ",") != "deepseek/deepseek-flash" {
		t.Fatalf("agents.json worker fallback = %v\n%s", fb, raw)
	}
	if got := a.rt.Roles.Role("worker").FallbackModels; strings.Join(got, ",") != "deepseek/deepseek-flash" {
		t.Errorf("worker role fallback = %v", got)
	}
	if a.status != "Fallback of worker saved (1)" {
		t.Errorf("status = %q", a.status)
	}
	vis := openSelectDialog(t, a)
	if vis.Title() != "Models: DeepSeek" {
		t.Fatalf("visibility not reopened: %q", vis.Title())
	}
	flash, ok := findSelectItem(vis.items, "m:deepseek-flash")
	if !ok || !strings.Contains(flash.Desc, "fallback (worker)") {
		t.Errorf("visibility fallback marker = %+v (ok=%v)", flash, ok)
	}

	// Повторно открыть действия модели: теперь Remove from fallback.
	pickValue(t, a, "m:deepseek-flash")
	act = openSelectDialog(t, a)
	rmItem, ok := findSelectItem(act.items, "fb_remove")
	if !ok || rmItem.Label != "Remove from fallback" || !strings.Contains(rmItem.Desc, "worker") {
		t.Fatalf("fb_remove item = %+v (ok=%v)", rmItem, ok)
	}
	if _, ok := findSelectItem(act.items, "fb_add"); ok {
		t.Errorf("fb_add must not be present after add")
	}
	pickValue(t, a, "fb_remove")
	raw, fb = readTUIAgentsFallback(t, dir, "worker")
	if len(fb) != 0 || strings.Contains(raw, "deepseek/deepseek-flash") {
		t.Errorf("worker fallback not cleared:\n%s", raw)
	}
	if got := a.rt.Roles.Role("worker").FallbackModels; len(got) != 0 {
		t.Errorf("worker role fallback after remove = %v", got)
	}
	vis = openSelectDialog(t, a)
	flash, _ = findSelectItem(vis.items, "m:deepseek-flash")
	if strings.Contains(flash.Desc, "fallback") {
		t.Errorf("fallback marker still present: %+v", flash)
	}

	// По умолчанию (экран Fallback не открывался) — primary-агент.
	b, env2 := newMenuApp(t)
	dir2 := env2["ARES_HOME"]
	if _, err := b.rt.SaveProviderKey("deepseek", "", "sk-fb-deep-4444"); err != nil {
		t.Fatal(err)
	}
	b.runCommand(Command{Name: "settings"})
	pickValue(t, b, "providers")
	pickValue(t, b, "models")
	pickValue(t, b, "mp:deepseek")
	pickValue(t, b, "m:deepseek-flash")
	act = openSelectDialog(t, b)
	addItem, ok = findSelectItem(act.items, "fb_add")
	if !ok || !strings.Contains(addItem.Desc, "orchestrator_smart") {
		t.Fatalf("primary fb_add item = %+v (ok=%v)", addItem, ok)
	}
	pickValue(t, b, "fb_add")
	_, fb = readTUIAgentsFallback(t, dir2, "orchestrator_smart")
	if strings.Join(fb, ",") != "deepseek/deepseek-flash" {
		t.Fatalf("agents.json primary fallback = %v", fb)
	}
	if got := b.rt.Roles.Role("orchestrator_smart").FallbackModels; strings.Join(got, ",") != "deepseek/deepseek-flash" {
		t.Errorf("primary role fallback = %v", got)
	}

	// Основная модель самого агента не предлагается к добавлению.
	c, env3 := newMenuApp(t)
	dir3 := env3["ARES_HOME"]
	if _, err := c.rt.SaveProviderKey("deepseek", "", "sk-fb-deep-7777"); err != nil {
		t.Fatal(err)
	}
	writeTUIAgents(t, dir3, `{"agents":{"orchestrator_smart":{"model":"deepseek/deepseek-flash"}}}`)
	if err := c.rt.PersistSettings(nil, nil); err != nil {
		t.Fatalf("PersistSettings: %v", err)
	}
	c.runCommand(Command{Name: "settings"})
	pickValue(t, c, "providers")
	pickValue(t, c, "models")
	pickValue(t, c, "mp:deepseek")
	pickValue(t, c, "m:deepseek-flash")
	act = openSelectDialog(t, c)
	if _, ok := findSelectItem(act.items, "fb_add"); ok {
		t.Errorf("primary model must not offer fb_add: %v", matchedValues(act))
	}
	for _, v := range []string{"default", "hide"} {
		if _, ok := findSelectItem(act.items, v); !ok {
			t.Errorf("actions missing %q: %v", v, matchedValues(act))
		}
	}
	// Закрыть диалоги до /settings и открыть Fallback → пикер без основной модели.
	for i := 0; i < 4; i++ {
		c.handleKey(kKind(term.KeyEsc))
	}
	if sd := openSelectDialog(t, c); sd.Title() != "Settings" {
		t.Fatalf("after Esc title = %q, want Settings", sd.Title())
	}
	pickValue(t, c, "fallback")
	pickValue(t, c, "agent:orchestrator_smart")
	pickValue(t, c, "add")
	mp := openSelectDialog(t, c)
	if mp.Title() != "Add fallback model: orchestrator_smart" {
		t.Fatalf("picker title = %q", mp.Title())
	}
	if _, ok := findSelectItem(mp.items, "preset/deepseek/deepseek-flash"); ok {
		t.Errorf("primary model must not be offered in picker: %v", matchedValues(mp))
	}
	if _, ok := findSelectItem(mp.items, "preset/deepseek/deepseek-v4-pro"); !ok {
		t.Errorf("other visible model missing from picker: %v", matchedValues(mp))
	}
}

// TestFallbackSaveRollbackOnReloadFailure: если перезагрузка ролей после записи
// fallback не удалась, agents.json откатывается к исходному содержимому, а роли
// рантайма не меняются.
func TestFallbackSaveRollbackOnReloadFailure(t *testing.T) {
	t.Setenv("ARES_LANG", "en")
	t.Setenv("ARES_AGENTS_FILE", "")
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "agents.json")
	original := []byte("{\"agents\": {\"worker\": {\"description\": \"keep\"}}}\n")
	if err := os.WriteFile(path, original, 0o644); err != nil {
		t.Fatal(err)
	}
	// Битый legacy roles.json ломает roles.Load при перезагрузке.
	if err := os.WriteFile(filepath.Join(dir, "roles.json"), []byte("{broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	a.saveAgentFallback("worker", []string{"deepseek/deepseek-flash"}, func() {})
	if kind, text := lastBlockText(a); kind != blockError || text == "" {
		t.Errorf("reload failure block = %v %q", kind, text)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(original) {
		t.Errorf("agents.json not rolled back:\n%s", data)
	}
	if got := a.rt.Roles.Role("worker").FallbackModels; len(got) != 0 {
		t.Errorf("runtime role fallback changed after failed reload: %v", got)
	}
}

// TestFallbackRussianLabels: RU-переводы новых ключей fallback есть и форматируются без %!.
func TestFallbackRussianLabels(t *testing.T) {
	keys := []string{
		"tui.settings.item.fallback", "tui.settings.fallbackDesc",
		"tui.fallback.none", "tui.fallback.title", "tui.fallback.agentsTitle",
		"tui.fallback.agentDesc", "tui.fallback.empty", "tui.fallback.hint",
		"tui.fallback.add", "tui.fallback.addDesc", "tui.fallback.fullDesc",
		"tui.fallback.full", "tui.fallback.addTitle", "tui.fallback.noModels",
		"tui.fallback.itemDesc", "tui.fallback.itemActionsTitle",
		"tui.fallback.moveUp", "tui.fallback.moveUpDesc",
		"tui.fallback.moveDown", "tui.fallback.moveDownDesc",
		"tui.fallback.remove", "tui.fallback.removeDesc", "tui.fallback.saved",
		"tui.providers.modelFallbackAdd", "tui.providers.modelFallbackAddDesc",
		"tui.providers.modelFallbackRemove", "tui.providers.modelFallbackRemoveDesc",
		"tui.providers.modelInFallback",
		"roles.error.agentFallbackDuplicate",
	}
	for _, key := range keys {
		ru := i18n.T("ru", key)
		if ru == key || strings.TrimSpace(ru) == "" {
			t.Errorf("missing RU translation for %q", key)
		}
		en := i18n.T("en", key)
		if en == key || strings.TrimSpace(en) == "" {
			t.Errorf("missing EN translation for %q", key)
		}
		if strings.Contains(ru, "%!") {
			t.Errorf("RU format error for %q: %q", key, ru)
		}
	}
	// Форматирование с аргументами — без %!.
	for _, tc := range []struct {
		key  string
		args []any
	}{
		{"tui.settings.fallbackDesc", []any{2, "worker"}},
		{"tui.fallback.title", []any{"worker"}},
		{"tui.fallback.agentDesc", []any{2}},
		{"tui.fallback.fullDesc", []any{8}},
		{"tui.fallback.full", []any{8}},
		{"tui.fallback.addTitle", []any{"worker"}},
		{"tui.fallback.itemDesc", []any{1, 2}},
		{"tui.fallback.itemActionsTitle", []any{"groq/llama"}},
		{"tui.fallback.saved", []any{"worker", 1}},
		{"tui.providers.modelFallbackAddDesc", []any{"worker"}},
		{"tui.providers.modelFallbackRemoveDesc", []any{"worker"}},
		{"tui.providers.modelInFallback", []any{"worker"}},
		{"roles.error.agentFallbackDuplicate", []any{"worker", "groq/llama"}},
	} {
		if ru := i18n.T("ru", tc.key, tc.args...); strings.Contains(ru, "%!") {
			t.Errorf("RU %s format error: %q", tc.key, ru)
		}
		if en := i18n.T("en", tc.key, tc.args...); strings.Contains(en, "%!") {
			t.Errorf("EN %s format error: %q", tc.key, en)
		}
	}
}
