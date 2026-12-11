package config

import "testing"

func TestDecodeDefaults(t *testing.T) {
	cfg := decode([]byte(`{}`))
	if cfg != defaults() {
		t.Errorf("decode({}) = %+v, quiero defaults %+v", cfg, defaults())
	}
}

func TestDecodeToleratesBOM(t *testing.T) {
	// PowerShell 5.1 escribe UTF-8 con BOM; el loader no debe romperse.
	data := append([]byte{0xEF, 0xBB, 0xBF}, []byte(`{"theme":"light"}`)...)
	cfg := decode(data)
	if cfg.Theme != "light" {
		t.Errorf("Theme = %q, quiero light (el BOM rompió el parseo)", cfg.Theme)
	}
}

func TestDecodeInvalidJSONFallsBack(t *testing.T) {
	cfg := decode([]byte(`{esto no es json`))
	if cfg != defaults() {
		t.Errorf("JSON inválido debería devolver defaults, dio %+v", cfg)
	}
}

func TestDecodeClampsValues(t *testing.T) {
	cfg := decode([]byte(`{"theme":"banana","pollSeconds":1,"scanDays":2,"rangeDays":45,"marginX":-5}`))
	if cfg.Theme != "auto" {
		t.Errorf("Theme = %q, quiero auto", cfg.Theme)
	}
	if cfg.PollSeconds != MinPollSeconds {
		t.Errorf("PollSeconds = %d, quiero clamp a %d", cfg.PollSeconds, MinPollSeconds)
	}
	if cfg.ScanDays != MinScanDays {
		t.Errorf("ScanDays = %d, quiero clamp a %d", cfg.ScanDays, MinScanDays)
	}
	if cfg.RangeDays != 7 {
		t.Errorf("RangeDays = %d, quiero 7 (lo único que cabe en %d días)", cfg.RangeDays, cfg.ScanDays)
	}
	if cfg.MarginX != 0 {
		t.Errorf("MarginX = %d, quiero clamp a 0", cfg.MarginX)
	}
}

func TestDecodeKeepsValidValues(t *testing.T) {
	cfg := decode([]byte(`{"theme":"dark","pollSeconds":120,"overlayTaskbar":false,"planLabel":"Mi plan"}`))
	if cfg.Theme != "dark" || cfg.PollSeconds != 120 || cfg.OverlayTaskbar || cfg.PlanLabel != "Mi plan" {
		t.Errorf("valores válidos alterados: %+v", cfg)
	}
}

func TestClampRange(t *testing.T) {
	cases := []struct{ days, scan, want int }{
		{30, 90, 30},
		{90, 90, 90},
		{45, 90, 30}, // no es un rango ofrecido: el inmediatamente inferior
		{0, 90, 7},   // sin valor
		{90, 30, 30}, // no cabe en lo escaneado
		{9999, 90, 90},
		{30, 8, 7},
	}
	for _, c := range cases {
		if got := ClampRange(c.days, c.scan); got != c.want {
			t.Errorf("ClampRange(%d, %d) = %d, quiero %d", c.days, c.scan, got, c.want)
		}
	}
}

// Configs written by the WebView2 versions carry keys that no longer exist;
// they must load cleanly.
func TestDecodeIgnoresRetiredKeys(t *testing.T) {
	cfg := decode([]byte(`{"theme":"light","historyDays":15,"acrylic":true,"marginX":24}`))
	if cfg.Theme != "light" || cfg.MarginX != 24 || cfg.ScanDays != DefaultScanDays || cfg.RangeDays != 30 {
		t.Errorf("config heredada: %+v", cfg)
	}
}
