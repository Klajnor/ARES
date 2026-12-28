package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

func readModelsTop(settingsDir string) (map[string]json.RawMessage, error) {
	if strings.TrimSpace(settingsDir) == "" {
		return nil, errors.New("providers: empty settings dir")
	}
	path := filepath.Join(settingsDir, "models.json")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]json.RawMessage{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("providers: read models.json: %w", err)
	}
	top := map[string]json.RawMessage{}
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, fmt.Errorf("providers: invalid models.json: %w", err)
	}
	return top, nil
}

func readProvidersMap(top map[string]json.RawMessage) (map[string]json.RawMessage, error) {
	out := map[string]json.RawMessage{}
	raw, ok := top["providers"]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return out, nil
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("providers: invalid models.json: %w", err)
	}
	return out, nil
}

// ExistingProviderFields возвращает сырые JSON-поля существующей записи провайдера в
// models.json (пустая map, если записи нет). Ошибка чтения/разбора — ошибка models.json.
func ExistingProviderFields(settingsDir, providerID string) (map[string]json.RawMessage, error) {
	top, err := readModelsTop(settingsDir)
	if err != nil {
		return nil, err
	}
	provs, err := readProvidersMap(top)
	if err != nil {
		return nil, err
	}
	fields := map[string]json.RawMessage{}
	raw, ok := provs[providerID]
	if !ok || len(raw) == 0 || string(raw) == "null" {
		return fields, nil
	}
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("providers: invalid models.json: %w", err)
	}
	return fields, nil
}

// BuildMergedModelsJSON мержит providerPatches поле-в-поле в models.json (неизвестные
// поля существующих записей и верхнеуровневые ключи сохраняются), валидирует результат
// тем же путём, что Load (applyModelsData), и возвращает готовые байты для атомарной
// записи. На диск ничего не пишет.
func BuildMergedModelsJSON(settingsDir string, providerPatches map[string]map[string]any) ([]byte, error) {
	top, err := readModelsTop(settingsDir)
	if err != nil {
		return nil, err
	}
	provs, err := readProvidersMap(top)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(providerPatches))
	for id := range providerPatches {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if !validProviderID.MatchString(id) {
			return nil, fmt.Errorf("providers: invalid provider id %q in models.json", id)
		}
		fields := map[string]json.RawMessage{}
		if raw, ok := provs[id]; ok && len(raw) > 0 && string(raw) != "null" {
			if err := json.Unmarshal(raw, &fields); err != nil {
				return nil, fmt.Errorf("providers: invalid models.json: %w", err)
			}
		}
		patch := providerPatches[id]
		names := make([]string, 0, len(patch))
		for name := range patch {
			names = append(names, name)
		}
		sort.Strings(names)
		for _, name := range names {
			if strings.TrimSpace(name) == "" {
				return nil, fmt.Errorf("providers: provider %q: empty field name", id)
			}
			raw, err := json.Marshal(patch[name])
			if err != nil {
				return nil, fmt.Errorf("providers: provider %q field %q: %w", id, name, err)
			}
			fields[name] = raw
		}
		raw, err := json.Marshal(fields)
		if err != nil {
			return nil, fmt.Errorf("providers: provider %q: %w", id, err)
		}
		provs[id] = raw
	}
	provRaw, err := json.Marshal(provs)
	if err != nil {
		return nil, fmt.Errorf("providers: providers: %w", err)
	}
	top["providers"] = provRaw
	out, err := json.MarshalIndent(top, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("providers: marshal models.json: %w", err)
	}
	out = append(out, '\n')
	if _, err := applyModelsData(Presets(), out); err != nil {
		return nil, err
	}
	return out, nil
}
