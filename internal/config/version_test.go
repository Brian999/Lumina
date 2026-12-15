package config

import "testing"

func TestVersionAndFirstRunDefaults(t *testing.T) {
	if AppVersion != "1.1.5" {
		t.Fatalf("AppVersion = %q, want 1.1.5", AppVersion)
	}
	if AppVersionShort() != "1.1" {
		t.Fatalf("AppVersionShort() = %q, want 1.1", AppVersionShort())
	}
	d := DefaultSettings()
	if d.UIStyle != "win11" {
		t.Errorf("first-run UI style = %q, want win11", d.UIStyle)
	}
	if d.Language != "" {
		t.Errorf("first-run language = %q, want follow system", d.Language)
	}
	if NormaliseLanguage("xx-YY") != "" {
		t.Errorf("unknown locale should not normalise")
	}
	if SystemLanguage() == "" {
		t.Errorf("SystemLanguage should fall back to en, got empty")
	}
}
