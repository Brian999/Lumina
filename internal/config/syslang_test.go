package config

import "testing"

func TestNormaliseLanguage(t *testing.T) {
	cases := map[string]string{
		"en-US": "en", "en_GB": "en",
		"zh-CN": "zh-CN", "zh-Hans-CN": "zh-CN", "zh-SG": "zh-CN",
		"zh-TW": "zh-TW", "zh-HK": "zh-TW", "zh-Hant": "zh-TW",
		"ja-JP": "ja", "ko-KR": "ko",
		"es-ES": "es", "pt-PT": "pt-BR", "pt-BR": "pt-BR",
		"de-DE": "de", "fr-FR": "fr", "it-IT": "it",
		"nl-NL": "nl", "pl-PL": "pl", "tr-TR": "tr",
		"uk-UA": "uk", "sv-SE": "sv", "da-DK": "da", "nb-NO": "nb", "no": "nb",
		"fi-FI": "fi", "cs-CZ": "cs", "sk-SK": "sk", "hu-HU": "hu",
		"ro-RO": "ro", "bg-BG": "bg", "el-GR": "el", "hr-HR": "hr",
		"sr-Latn-RS": "sr", "ar-SA": "ar", "he-IL": "he", "fa-IR": "fa",
		"hi-IN": "hi", "bn-BD": "bn", "th-TH": "th", "vi-VN": "vi",
		"id-ID": "id", "in": "id", "ms-MY": "ms", "ca-ES": "ca",
	}
	for in, want := range cases {
		if got := NormaliseLanguage(in); got != want {
			t.Errorf("NormaliseLanguage(%q) = %q, want %q", in, got, want)
		}
	}
	if len(SupportedLanguages) < 30 {
		t.Fatalf("expected at least 30 supported languages, got %d", len(SupportedLanguages))
	}
	if NormaliseLanguage("xx-YY") != "" {
		t.Fatal("unknown language should map to empty string")
	}
}
