package tui

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"ares/internal/term"
)

// modelValues — значения элементов диалога, начинающиеся с prefix (порядок сохраняется).
func modelValues(d *selectDialog, prefix string) []string {
	var out []string
	for _, it := range d.items {
		if strings.HasPrefix(it.Value, prefix) {
			out = append(out, it.Value)
		}
	}
	return out
}

// TestModelListsSortedAlphabetically: модели внутри провайдера/группы во всех пикерах TUI
// отсортированы по алфавиту без учёта регистра (по ID модели); порядок групп, строк
// current/inherit/custom и служебных пунктов не меняется.
func TestModelListsSortedAlphabetically(t *testing.T) {
	a, env := newMenuApp(t)
	dir := env["ARES_HOME"]
	writeTUImodelsJSON(t, dir, `{"providers": {"deepseek": {"models": [{"id": "qwen4-max"}, {"id": "GLM-5.4"}, {"id": "MiniMax-M2.5"}, {"id": "kimi-k2.5"}, {"id": "deepseek-v4-pro"}, {"id": "Qwen3.8-Max"}]}}}`)
	if _, err := a.rt.SaveProviderKey("deepseek", "", "sk-sort-deep-1111"); err != nil {
		t.Fatal(err)
	}
	// qwen3.8-max < qwen4-max ('3' < '4') при сравнении без учёта регистра.
	wantPresets := []string{
		"preset/deepseek/deepseek-v4-pro",
		"preset/deepseek/GLM-5.4",
		"preset/deepseek/kimi-k2.5",
		"preset/deepseek/MiniMax-M2.5",
		"preset/deepseek/Qwen3.8-Max",
		"preset/deepseek/qwen4-max",
	}
	wantIDs := []string{"deepseek-v4-pro", "GLM-5.4", "kimi-k2.5", "MiniMax-M2.5", "Qwen3.8-Max", "qwen4-max"}

	// (1) /model: current первой (текущая модель не из списка), модели провайдера — по алфавиту, custom последним.
	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	if got := modelValues(d, "preset/deepseek/"); !reflect.DeepEqual(got, wantPresets) {
		t.Errorf("/model: deepseek models = %v, want %v", got, wantPresets)
	}
	if len(d.items) == 0 || d.items[0].Value != "current" {
		t.Errorf("/model: first item = %+v, want current", d.items[0])
	}
	if last := d.items[len(d.items)-1]; last.Value != "custom" {
		t.Errorf("/model: last item = %+v, want custom", last)
	}
	a.handleKey(kKind(term.KeyEsc))

	// (2) /settings → Default model: модели по алфавиту, back последним.
	a.runCommand(Command{Name: "settings"})
	pickValue(t, a, "defaultmodel")
	d = openSelectDialog(t, a)
	if got := modelValues(d, "preset/deepseek/"); !reflect.DeepEqual(got, wantPresets) {
		t.Errorf("default model picker: deepseek models = %v, want %v", got, wantPresets)
	}
	if last := d.items[len(d.items)-1]; last.Value != "back" {
		t.Errorf("default model picker: last item = %+v, want back", last)
	}
	a.handleKey(kKind(term.KeyEsc)) // назад в Settings
	a.handleKey(kKind(term.KeyEsc)) // закрыть Settings

	// (3) Пикер модели агента: inherit первым, модели по алфавиту.
	a.openAgentModelPickerBack("worker", func() {})
	d = openSelectDialog(t, a)
	if len(d.items) == 0 || d.items[0].Value != "inherit" {
		t.Errorf("agent model picker: first item = %+v, want inherit", d.items[0])
	}
	if got := modelValues(d, "preset/deepseek/"); !reflect.DeepEqual(got, wantPresets) {
		t.Errorf("agent model picker: deepseek models = %v, want %v", got, wantPresets)
	}
	a.handleKey(kKind(term.KeyEsc))

	// (4) Fallback picker добавления модели: по алфавиту, back последним.
	a.openFallbackModelPicker("worker", func() {})
	d = openSelectDialog(t, a)
	if got := modelValues(d, "preset/deepseek/"); !reflect.DeepEqual(got, wantPresets) {
		t.Errorf("fallback picker: deepseek models = %v, want %v", got, wantPresets)
	}
	if last := d.items[len(d.items)-1]; last.Value != "back" {
		t.Errorf("fallback picker: last item = %+v, want back", last)
	}
	a.handleKey(kKind(term.KeyEsc))

	// (5) Видимость моделей провайдера: служебные refresh/hide_all/show_all первыми, модели по алфавиту, back последним.
	a.openProviderModelsVisibility("deepseek", func() {})
	d = openSelectDialog(t, a)
	if len(d.items) < 4 || d.items[0].Value != "refresh" || d.items[1].Value != "hide_all" || d.items[2].Value != "show_all" {
		t.Errorf("visibility: first items = %+v, want refresh/hide_all/show_all", d.items[:3])
	}
	wantM := []string{"m:deepseek-v4-pro", "m:GLM-5.4", "m:kimi-k2.5", "m:MiniMax-M2.5", "m:Qwen3.8-Max", "m:qwen4-max"}
	if got := modelValues(d, "m:"); !reflect.DeepEqual(got, wantM) {
		t.Errorf("visibility: models = %v, want %v", got, wantM)
	}
	if last := d.items[len(d.items)-1]; last.Value != "back" {
		t.Errorf("visibility: last item = %+v, want back", last)
	}
	a.handleKey(kKind(term.KeyEsc))

	// (6) Use in current session: значения — ID моделей по алфавиту.
	s, err := a.rt.Storage.CreateSession("sort-sess", "orchestrator_smart", "")
	if err != nil {
		t.Fatal(err)
	}
	a.current = &s
	p, ok := findProvider(a.providerList(), "deepseek")
	if !ok {
		t.Fatal("deepseek preset missing")
	}
	a.useProviderInSession(p, func() {})
	d = openSelectDialog(t, a)
	values := make([]string, 0, len(d.items))
	for _, it := range d.items {
		values = append(values, it.Value)
	}
	if !reflect.DeepEqual(values, wantIDs) {
		t.Errorf("useProviderInSession models = %v, want %v", values, wantIDs)
	}
	a.handleKey(kKind(term.KeyEsc))

	// (7) Пикер пробы провайдера: default-модель первой, остальные по алфавиту, back последним.
	a.openProviderProbeModelPicker("deepseek", func() {})
	d = openSelectDialog(t, a)
	if last := d.items[len(d.items)-1]; last.Value != "back" {
		t.Errorf("probe picker: last item = %+v, want back", last)
	}
	rest := d.items[:len(d.items)-1]
	if len(rest) == 0 {
		t.Fatal("probe picker: empty list")
	}
	if p.DefaultModel != "" && rest[0].Value != p.DefaultModel {
		t.Errorf("probe picker: first item = %q, want default model %q", rest[0].Value, p.DefaultModel)
	}
	tail := make([]string, 0, len(rest))
	for _, it := range rest[1:] {
		tail = append(tail, it.Value)
	}
	lowerSorted := func(vals []string) bool {
		return sort.SliceIsSorted(vals, func(i, j int) bool {
			li, lj := strings.ToLower(vals[i]), strings.ToLower(vals[j])
			if li != lj {
				return li < lj
			}
			return vals[i] < vals[j]
		})
	}
	if !lowerSorted(tail) {
		t.Errorf("probe picker: rest not sorted alphabetically: %v", tail)
	}
	if len(tail) != 6 || !reflect.DeepEqual(tail, wantIDs) {
		t.Errorf("probe picker: rest = %v, want %v", tail, wantIDs)
	}
	a.handleKey(kKind(term.KeyEsc))

	// (8) Connect: шаг выбора модели — по алфавиту, затем __custom и back.
	a.openConnectModelStep(connectFlow{p: p}, a.connectNavFor(nil))
	d = openSelectDialog(t, a)
	wantM8 := make([]string, 0, len(wantIDs))
	for _, id := range wantIDs {
		wantM8 = append(wantM8, "m:"+id)
	}
	if got := modelValues(d, "m:"); !reflect.DeepEqual(got, wantM8) {
		t.Errorf("connect model step: models = %v, want %v", got, wantM8)
	}
	if len(d.items) != len(wantM8)+2 || d.items[len(d.items)-2].Value != "__custom" || d.items[len(d.items)-1].Value != "back" {
		t.Errorf("connect model step: trailing items = %+v, want __custom, back", d.items)
	}
	a.dlg = nil
}

// TestModelListsSortedCaseInsensitiveWithPreset: реальный пресет alibaba-token-plan
// (модели с разным регистром: GLM-5.4, MiniMax-M2.5, kimi-k2.5, qwen4-max, ...):
// /model показывает все 25 моделей по алфавиту без учёта регистра.
func TestModelListsSortedCaseInsensitiveWithPreset(t *testing.T) {
	a, _ := newMenuApp(t)
	if _, err := a.rt.SaveProviderKey("alibaba-token-plan", "", "sk-sort-tp-2222"); err != nil {
		t.Fatal(err)
	}
	a.runCommand(Command{Name: "model"})
	d := openSelectDialog(t, a)
	vals := modelValues(d, "preset/alibaba-token-plan/")
	if len(vals) != 25 {
		t.Fatalf("alibaba-token-plan models = %d, want 25: %v", len(vals), vals)
	}
	ids := make([]string, 0, len(vals))
	for _, v := range vals {
		ids = append(ids, strings.TrimPrefix(v, "preset/alibaba-token-plan/"))
	}
	ok := sort.SliceIsSorted(ids, func(i, j int) bool {
		li, lj := strings.ToLower(ids[i]), strings.ToLower(ids[j])
		if li != lj {
			return li < lj
		}
		return ids[i] < ids[j]
	})
	if !ok {
		t.Errorf("alibaba-token-plan models not sorted case-insensitively: %v", ids)
	}
	idx := map[string]int{}
	for i, id := range ids {
		idx[id] = i
	}
	for _, id := range []string{"glm-5.4", "MiniMax-M2.5", "kimi-k2.5", "qwen4-max"} {
		if _, found := idx[id]; !found {
			t.Errorf("alibaba-token-plan model %q missing from picker: %v", id, ids)
		}
	}
	if g, km, mm, q := idx["glm-5.4"], idx["kimi-k2.5"], idx["MiniMax-M2.5"], idx["qwen4-max"]; !(g < km && km < mm && mm < q) {
		t.Errorf("unexpected lowercase order glm-5.4=%d kimi-k2.5=%d MiniMax-M2.5=%d qwen4-max=%d", g, km, mm, q)
	}
	a.handleKey(kKind(term.KeyEsc))
}
