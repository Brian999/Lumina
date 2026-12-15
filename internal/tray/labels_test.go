package tray

import "testing"

func TestLabelsForAllLanguages(t *testing.T) {
	if len(localizedLabels) < 37 {
		t.Fatalf("expected at least 37 tray locales, got %d", len(localizedLabels))
	}
	for id, lb := range localizedLabels {
		if lb.Tooltip == "" || lb.Show == "" || lb.PlayPause == "" || lb.Next == "" || lb.Previous == "" || lb.Overlay == "" || lb.Quit == "" {
			t.Errorf("incomplete tray labels for %q: %+v", id, lb)
		}
	}
	if got := LabelsFor("zh-CN").Show; got != "显示 Lumina" {
		t.Errorf("zh-CN Show = %q", got)
	}
	if got := LabelsFor("zh-TW").PlayPause; got != "播放 / 暫停" {
		t.Errorf("zh-TW PlayPause = %q", got)
	}
	if got := LabelsFor("en").Quit; got != "Quit Lumina" {
		t.Errorf("en Quit = %q", got)
	}
	// Unknown locales fall back to English, and regional Chinese falls back to Chinese.
	if got := LabelsFor("xx-YY").Show; got != "Show Lumina" {
		t.Errorf("fallback Show = %q", got)
	}
	if got := LabelsFor("zh").Next; got != "下一首" {
		t.Errorf("zh Next = %q", got)
	}
}
