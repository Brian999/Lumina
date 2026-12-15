package config

import (
	"encoding/json"
	"testing"
)

func TestEQPresetAcceptsLegacyArrayAndObject(t *testing.T) {
	var legacy struct {
		Custom map[string]EQPreset `json:"custom"`
	}
	if err := json.Unmarshal([]byte(`{"custom":{"old":[1,2,3,4,5,6,7,8,9,10]}}`), &legacy); err != nil {
		t.Fatalf("legacy unmarshal: %v", err)
	}
	p := legacy.Custom["old"]
	if len(p.Bands) != 10 || p.Bands[0] != 1 || p.Bands[9] != 10 || !p.Limiter {
		t.Fatalf("legacy preset = %+v", p)
	}
	var modern struct {
		Custom map[string]EQPreset `json:"custom"`
	}
	if err := json.Unmarshal([]byte(`{"custom":{"mine":{"bands":[3,3,3,3,3,3,3,3,3,3],"preamp":-2,"balance":0.5,"mono":true,"limiter":false}}}`), &modern); err != nil {
		t.Fatalf("object unmarshal: %v", err)
	}
	m := modern.Custom["mine"]
	if m.Preamp != -2 || m.Balance != 0.5 || !m.Mono || m.Limiter || len(m.Bands) != 10 {
		t.Fatalf("modern preset = %+v", m)
	}
}

func TestCleanEQPresetsBoundsAndLimits(t *testing.T) {
	in := map[string]EQPreset{
		"  bad  ": {Bands: []float64{99, -99}, Preamp: 50, Balance: -5},
		"":        {Bands: []float64{1}},
	}
	out := CleanEQPresets(in)
	if _, ok := out[""]; ok {
		t.Fatal("empty preset name should be dropped")
	}
	p, ok := out["bad"]
	if !ok {
		t.Fatalf("trimmed name missing: %+v", out)
	}
	if len(p.Bands) != EQBandCount || p.Bands[0] != 12 || p.Bands[1] != -12 || p.Preamp != 12 || p.Balance != -1 {
		t.Fatalf("bounds not applied: %+v", p)
	}
}
