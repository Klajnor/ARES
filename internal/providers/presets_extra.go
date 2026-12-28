package providers

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"strings"
)

// presets_extra.json — встроенный сгенерированный каталог дополнительных пресетов
// (источник данных: models.dev/api.json и Pi; сеть в рантайме не используется).
//
//go:embed presets_extra.json
var presetsExtraJSON []byte

// presetExtraEntry — элемент presets[] из presets_extra.json: id провайдера + providerFile.
type presetExtraEntry struct {
	ID string `json:"id"`
	providerFile
}

type presetsExtraFile struct {
	Presets                []presetExtraEntry     `json:"presets"`
	ExistingModelAdditions map[string][]modelFile `json:"existingModelAdditions"`
}

// init дополняет базовые пресеты моделями из existingModelAdditions: существующие id
// обновляются заданными в дополнении полями (порядок и id сохраняются), новые — в конец
// списка; новые пресеты добавляются перед "custom" (он всегда последний).
func init() {
	var extra presetsExtraFile
	if err := json.Unmarshal(presetsExtraJSON, &extra); err != nil {
		panic(fmt.Sprintf("providers: invalid embedded presets_extra.json: %v", err))
	}
	index := make(map[string]int, len(presets))
	for i := range presets {
		index[presets[i].ID] = i
	}
	for id, models := range extra.ExistingModelAdditions {
		idx, ok := index[id]
		if !ok || id == "custom" {
			panic(fmt.Sprintf("providers: presets_extra.json: unknown existing preset %q", id))
		}
		existing := make(map[string]int, len(presets[idx].Models))
		for i, m := range presets[idx].Models {
			existing[m.ID] = i
		}
		for _, mf := range models {
			mi, err := modelInfoFromFile(mf)
			if err != nil {
				panic(fmt.Sprintf("providers: presets_extra.json: %s model %q: %v", id, strings.TrimSpace(mf.ID), err))
			}
			if mi.ID == "" {
				continue
			}
			if i, ok := existing[mi.ID]; ok {
				mergeModelAddition(&presets[idx].Models[i], mi, mf)
				continue
			}
			existing[mi.ID] = len(presets[idx].Models)
			presets[idx].Models = append(presets[idx].Models, mi)
		}
	}
	if presets[len(presets)-1].ID != "custom" {
		panic("providers: embedded presets must end with custom")
	}
	base := make([]Provider, 0, len(presets)+len(extra.Presets))
	for _, p := range presets[:len(presets)-1] {
		base = append(base, p)
	}
	seen := make(map[string]bool, len(presets)+len(extra.Presets))
	for _, p := range presets {
		seen[p.ID] = true
	}
	for _, entry := range extra.Presets {
		id := strings.TrimSpace(entry.ID)
		if !validProviderID.MatchString(id) {
			panic(fmt.Sprintf("providers: presets_extra.json: invalid provider id %q", entry.ID))
		}
		if seen[id] {
			panic(fmt.Sprintf("providers: presets_extra.json: duplicate provider id %q", id))
		}
		p, err := providerFromFile(id, entry.providerFile)
		if err != nil {
			panic(fmt.Sprintf("providers: presets_extra.json: %v", err))
		}
		if p.DefaultModel == "" || len(p.Models) == 0 {
			panic(fmt.Sprintf("providers: presets_extra.json: preset %q has no models", id))
		}
		seen[id] = true
		base = append(base, p)
	}
	base = append(base, presets[len(presets)-1]) // custom — всегда последний
	presets = base
}

// mergeModelAddition обновляет существующую модель пресета полями дополнения из
// existingModelAdditions: только явно заданные в modelFile непустые значения не затирают
// уже заполненное (id и позиция в списке сохраняются).
func mergeModelAddition(dst *ModelInfo, src ModelInfo, mf modelFile) {
	if src.Desc != "" {
		dst.Desc = src.Desc
	}
	if src.Context > 0 {
		dst.Context = src.Context
	}
	if src.MaxTokens > 0 {
		dst.MaxTokens = src.MaxTokens
	}
	if mf.Reasoning != nil || mf.NoReasoningEffort {
		dst.NoReasoningEffort = src.NoReasoningEffort
	}
	if src.ThinkingLevelMap != nil {
		dst.ThinkingLevelMap = src.ThinkingLevelMap
	}
	if mf.Cost != nil {
		dst.Cost = src.Cost
	}
	if src.Hidden {
		dst.Hidden = true
	}
}
