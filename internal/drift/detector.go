package drift

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/llm-d/llm-d-gui/internal/helm"
	"github.com/llm-d/llm-d-gui/internal/presets"
)

type DriftReport struct {
	ReleaseName string         `json:"releaseName"`
	PresetID    string         `json:"presetId"`
	HasDrift    bool           `json:"hasDrift"`
	Differences []string       `json:"differences"`
	Current     map[string]any `json:"current,omitempty"`
	Expected    map[string]any `json:"expected,omitempty"`
}

type Detector struct {
	helm   *helm.Client
	presets *presets.Engine
}

func New(helmClient *helm.Client, presetEngine *presets.Engine) *Detector {
	return &Detector{helm: helmClient, presets: presetEngine}
}

func (d *Detector) Detect(ctx context.Context, namespace, releaseName, presetID string) (*DriftReport, error) {
	current, err := d.helm.GetReleaseValues(ctx, namespace, releaseName)
	if err != nil {
		return nil, err
	}
	bundle, err := d.presets.Get(presetID)
	if err != nil {
		return &DriftReport{
			ReleaseName: releaseName,
			PresetID:    presetID,
			HasDrift:    true,
			Differences: []string{"preset not found for comparison"},
			Current:     current,
		}, nil
	}
	diffs := compareMaps(bundle.Values, current, "")
	report := &DriftReport{
		ReleaseName: releaseName,
		PresetID:    presetID,
		HasDrift:    len(diffs) > 0,
		Differences: diffs,
		Current:     current,
		Expected:    bundle.Values,
	}
	return report, nil
}

func compareMaps(expected, actual map[string]any, prefix string) []string {
	var diffs []string
	for k, ev := range expected {
		path := k
		if prefix != "" {
			path = prefix + "." + k
		}
		av, ok := actual[k]
		if !ok {
			diffs = append(diffs, fmt.Sprintf("missing key %s", path))
			continue
		}
		em, eok := ev.(map[string]any)
		am, aok := av.(map[string]any)
		if eok && aok {
			diffs = append(diffs, compareMaps(em, am, path)...)
			continue
		}
		eb, _ := json.Marshal(ev)
		ab, _ := json.Marshal(av)
		if string(eb) != string(ab) {
			diffs = append(diffs, fmt.Sprintf("%s: expected %s, got %s", path, string(eb), string(ab)))
		}
	}
	return diffs
}
