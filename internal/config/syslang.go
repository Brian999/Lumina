package config

import (
	"runtime"
	"strings"
)

// SupportedLanguages lists the locales the UI is translated into, in display order.
var SupportedLanguages = []string{
	"en", "zh-CN", "zh-TW", "ja", "ko",
	"es", "pt-BR", "ru", "de", "fr", "it", "nl", "pl", "tr",
	"uk", "sv", "da", "nb", "fi", "cs", "sk", "hu", "ro", "bg",
	"el", "hr", "sr", "ar", "he", "fa", "hi", "bn", "th", "vi",
	"id", "ms", "ca",
}

var primaryLanguage = map[string]string{
	"en": "en", "ja": "ja", "ko": "ko", "es": "es", "ru": "ru",
	"de": "de", "fr": "fr", "it": "it", "nl": "nl", "pl": "pl",
	"tr": "tr", "uk": "uk", "sv": "sv", "da": "da", "fi": "fi",
	"cs": "cs", "sk": "sk", "hu": "hu", "ro": "ro", "bg": "bg",
	"el": "el", "hr": "hr", "sr": "sr", "ar": "ar", "he": "he",
	"fa": "fa", "hi": "hi", "bn": "bn", "th": "th", "vi": "vi",
	"id": "id", "ms": "ms", "ca": "ca",
	// Legacy ISO codes still reported by some systems.
	"iw": "he", "in": "id", "no": "nb", "nn": "nb", "nb": "nb",
}

// NormaliseLanguage maps an arbitrary BCP-47/LCID-ish value onto a supported locale.
func NormaliseLanguage(tag string) string {
	t := strings.ToLower(strings.TrimSpace(tag))
	if t == "" {
		return ""
	}
	t = strings.ReplaceAll(t, "_", "-")
	switch {
	case strings.HasPrefix(t, "zh"):
		if strings.Contains(t, "tw") || strings.Contains(t, "hk") || strings.Contains(t, "mo") ||
			strings.Contains(t, "hant") || strings.Contains(t, "traditional") {
			return "zh-TW"
		}
		return "zh-CN"
	case strings.HasPrefix(t, "pt"):
		return "pt-BR"
	}
	primary := t
	if i := strings.IndexByte(t, '-'); i > 0 {
		primary = t[:i]
	}
	if id, ok := primaryLanguage[primary]; ok {
		return id
	}
	return ""
}

// SystemLanguage returns the preferred UI language of the current user.
func SystemLanguage() string {
	lang := systemLanguage()
	if n := NormaliseLanguage(lang); n != "" {
		return n
	}
	_ = runtime.GOOS
	return "en"
}
