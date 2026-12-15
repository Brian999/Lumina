// Code generated from web/js/i18n.js tray.* translations; run scripts/translate.mjs and regenerate after editing translations.

package tray

import "strings"

var localizedLabels = map[string]Labels{
	"en":    {Tooltip: "Lumina", Show: "Show Lumina", PlayPause: "Play / Pause", Next: "Next", Previous: "Previous", Overlay: "Floating controls", Quit: "Quit Lumina"},
	"zh-CN": {Tooltip: "Lumina", Show: "显示 Lumina", PlayPause: "播放 / 暂停", Next: "下一首", Previous: "上一首", Overlay: "悬浮播放控件", Quit: "退出 Lumina"},
	"zh-TW": {Tooltip: "Lumina", Show: "顯示 Lumina", PlayPause: "播放 / 暫停", Next: "下一首", Previous: "上一首", Overlay: "懸浮播放控制項", Quit: "結束 Lumina"},
	"ja":    {Tooltip: "Lumina", Show: "ルミナを表示", PlayPause: "再生/一時停止", Next: "次", Previous: "前の", Overlay: "フローティングコントロール", Quit: "ルミナをやめる"},
	"ko":    {Tooltip: "Lumina", Show: "쇼루미나", PlayPause: "재생/일시 정지", Next: "다음", Previous: "이전의", Overlay: "플로팅 컨트롤", Quit: "루미나 종료"},
	"es":    {Tooltip: "Lumina", Show: "Mostrar Lumina", PlayPause: "Reproducir/Pausar", Next: "Próximo", Previous: "Anterior", Overlay: "Controles flotantes", Quit: "Salir de Lumina"},
	"pt-BR": {Tooltip: "Lumina", Show: "Mostrar Lumina", PlayPause: "Reproduzir/Pausar", Next: "Próximo", Previous: "Anterior", Overlay: "Controles flutuantes", Quit: "Sair da Lumina"},
	"ru":    {Tooltip: "Lumina", Show: "Показать Люмину", PlayPause: "Воспроизведение / Пауза", Next: "Следующий", Previous: "Предыдущий", Overlay: "Плавающие элементы управления", Quit: "Выйти из Люмины"},
	"de":    {Tooltip: "Lumina", Show: "Lumina anzeigen", PlayPause: "Abspielen/Pause", Next: "Nächste", Previous: "Vorherige", Overlay: "Schwebende Steuerelemente", Quit: "Beenden Sie Lumina"},
	"fr":    {Tooltip: "Lumina", Show: "Afficher Lumina", PlayPause: "Lecture/Pause", Next: "Suivant", Previous: "Précédent", Overlay: "Contrôles flottants", Quit: "Quitter Lumina"},
	"it":    {Tooltip: "Lumina", Show: "Mostra Lumina", PlayPause: "Riproduci/Pausa", Next: "Prossimo", Previous: "Precedente", Overlay: "Controlli mobili", Quit: "Esci da Lumina"},
	"nl":    {Tooltip: "Lumina", Show: "Laat Lumina zien", PlayPause: "Afspelen / pauzeren", Next: "Volgende", Previous: "Vorig", Overlay: "Zwevende bedieningselementen", Quit: "Stop met Lumina"},
	"pl":    {Tooltip: "Lumina", Show: "Pokaż Luminę", PlayPause: "Odtwórz/Wstrzymaj", Next: "Następny", Previous: "Poprzedni", Overlay: "Pływające elementy sterujące", Quit: "Odejdź od Luminy"},
	"tr":    {Tooltip: "Lumina", Show: "Lumina'yı göster", PlayPause: "Oynat / Duraklat", Next: "Sonraki", Previous: "Öncesi", Overlay: "Yüzen kontroller", Quit: "Lumina'dan çık"},
	"uk":    {Tooltip: "Lumina", Show: "Показати Lumina", PlayPause: "Відтворення / Пауза", Next: "Далі", Previous: "Попередній", Overlay: "Плаваючі елементи керування", Quit: "Вийти з Lumina"},
	"sv":    {Tooltip: "Lumina", Show: "Visa Lumina", PlayPause: "Spela / Pausa", Next: "Nästa", Previous: "Tidigare", Overlay: "Flytande kontroller", Quit: "Avsluta Lumina"},
	"da":    {Tooltip: "Lumina", Show: "Vis Lumina", PlayPause: "Afspil / pause", Next: "Næste", Previous: "Tidligere", Overlay: "Flydende kontroller", Quit: "Afslut Lumina"},
	"nb":    {Tooltip: "Lumina", Show: "Vis Lumina", PlayPause: "Spill / Pause", Next: "Neste", Previous: "Tidligere", Overlay: "Flytende kontroller", Quit: "Avslutt Lumina"},
	"fi":    {Tooltip: "Lumina", Show: "Näytä Lumina", PlayPause: "Toista/Tauko", Next: "Seuraavaksi", Previous: "Edellinen", Overlay: "Kelluvat säätimet", Quit: "Lopeta Lumina"},
	"cs":    {Tooltip: "Lumina", Show: "Ukaž Luminu", PlayPause: "Přehrát / Pozastavit", Next: "Další", Previous: "Předchozí", Overlay: "Plovoucí ovládání", Quit: "Ukončete Lumina"},
	"sk":    {Tooltip: "Lumina", Show: "Ukáž Luminu", PlayPause: "Prehrať / Pozastaviť", Next: "Ďalej", Previous: "Predchádzajúce", Overlay: "Plávajúce ovládacie prvky", Quit: "Ukončite Luminu"},
	"hu":    {Tooltip: "Lumina", Show: "Mutasd Lumina", PlayPause: "Lejátszás / Szünet", Next: "Következő", Previous: "Előző", Overlay: "Lebegő vezérlők", Quit: "Lépjen ki a Luminából"},
	"ro":    {Tooltip: "Lumina", Show: "Show Lumina", PlayPause: "Redare/Pauză", Next: "Următorul", Previous: "Anterior", Overlay: "Comenzi plutitoare", Quit: "Lasă Lumina"},
	"bg":    {Tooltip: "Lumina", Show: "Покажи Lumina", PlayPause: "Възпроизвеждане / Пауза", Next: "Следваща", Previous: "Предишен", Overlay: "Плаващи контроли", Quit: "Излезте от Lumina"},
	"el":    {Tooltip: "Lumina", Show: "Εμφάνιση Lumina", PlayPause: "Αναπαραγωγή / Παύση", Next: "Επόμενος", Previous: "Προηγούμενος", Overlay: "Πλωτά χειριστήρια", Quit: "Κλείστε το Lumina"},
	"hr":    {Tooltip: "Lumina", Show: "Prikaži Luminu", PlayPause: "Reproduciraj/pauziraj", Next: "Sljedeći", Previous: "Prethodno", Overlay: "Plutajuće kontrole", Quit: "Odustani od Lumine"},
	"sr":    {Tooltip: "Lumina", Show: "Схов Лумина", PlayPause: "Пусти / Пауза", Next: "Следеће", Previous: "Претходни", Overlay: "Плутајуће контроле", Quit: "Напусти Лумину"},
	"ar":    {Tooltip: "Lumina", Show: "عرض لومينا", PlayPause: "تشغيل / إيقاف مؤقت", Next: "التالي", Previous: "سابق", Overlay: "الضوابط العائمة", Quit: "قم بإنهاء لومينا"},
	"he":    {Tooltip: "Lumina", Show: "הצג את לומינה", PlayPause: "הפעל / השהה", Next: "הַבָּא", Previous: "קוֹדֵם", Overlay: "בקרות צפות", Quit: "עזוב את לומינה"},
	"fa":    {Tooltip: "Lumina", Show: "نمایش لومینا", PlayPause: "پخش / مکث", Next: "بعدی", Previous: "قبلی", Overlay: "کنترل های شناور", Quit: "Lumina را ترک کنید"},
	"hi":    {Tooltip: "Lumina", Show: "लुमिना दिखाओ", PlayPause: "चलाएं/रोकें", Next: "अगला", Previous: "पहले का", Overlay: "फ़्लोटिंग नियंत्रण", Quit: "लुमिना छोड़ो"},
	"bn":    {Tooltip: "Lumina", Show: "লুমিনা দেখান", PlayPause: "খেলা / বিরতি", Next: "পরবর্তী", Previous: "আগের", Overlay: "ভাসমান নিয়ন্ত্রণ", Quit: "লুমিনা ছেড়ে দিন"},
	"th":    {Tooltip: "Lumina", Show: "โชว์ลูมิน่า.", PlayPause: "เล่น / หยุดชั่วคราว", Next: "ต่อไป", Previous: "ก่อนหน้า", Overlay: "การควบคุมแบบลอยตัว", Quit: "ออกจากลูมิน่า"},
	"vi":    {Tooltip: "Lumina", Show: "Hiển thị Lumina", PlayPause: "Phát / Tạm dừng", Next: "Kế tiếp", Previous: "Trước", Overlay: "Điều khiển nổi", Quit: "Thoát khỏi Lumina"},
	"id":    {Tooltip: "Lumina", Show: "Tunjukkan Lumina", PlayPause: "Putar / Jeda", Next: "Berikutnya", Previous: "Sebelumnya", Overlay: "Kontrol mengambang", Quit: "Keluar dari Lumina"},
	"ms":    {Tooltip: "Lumina", Show: "Tunjukkan Lumina", PlayPause: "Main / Jeda", Next: "Seterusnya", Previous: "Sebelumnya", Overlay: "Kawalan terapung", Quit: "Berhenti Lumina"},
	"ca":    {Tooltip: "Lumina", Show: "Mostra Lumina", PlayPause: "Reproduir / Pausa", Next: "A continuació", Previous: "Anterior", Overlay: "Controls flotants", Quit: "Surt de Lumina"},
}

// LabelsFor returns the localised tray menu labels for a supported locale.
func LabelsFor(lang string) Labels {
	if lb, ok := localizedLabels[lang]; ok {
		return lb
	}
	low := strings.ToLower(strings.TrimSpace(lang))
	for id, lb := range localizedLabels {
		if strings.ToLower(id) == low {
			return lb
		}
	}
	if strings.HasPrefix(low, "zh") {
		if strings.Contains(low, "tw") || strings.Contains(low, "hk") || strings.Contains(low, "mo") {
			return localizedLabels["zh-TW"]
		}
		return localizedLabels["zh-CN"]
	}
	if i := strings.IndexAny(low, "-_"); i > 0 {
		if lb, ok := localizedLabels[low[:i]]; ok {
			return lb
		}
	}
	return localizedLabels["en"]
}
