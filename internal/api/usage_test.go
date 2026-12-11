package api

import (
	"testing"
	"time"
)

func TestConvert(t *testing.T) {
	if convert(nil) != nil {
		t.Error("convert(nil) debería ser nil")
	}

	ts := "2026-08-14T10:59:59.513630+00:00" // formato real del endpoint
	b := convert(&rawBucket{Utilization: 24, ResetsAt: &ts})
	if b.Utilization != 24 {
		t.Errorf("Utilization = %v, quiero 24", b.Utilization)
	}
	if b.ResetsAt == nil {
		t.Fatal("ResetsAt no parseó el timestamp con offset +00:00")
	}
	if b.ResetsAt.UTC().Hour() != 10 || b.ResetsAt.UTC().Minute() != 59 {
		t.Errorf("ResetsAt = %v, hora inesperada", b.ResetsAt)
	}

	bad := "no es una fecha"
	if got := convert(&rawBucket{ResetsAt: &bad}); got.ResetsAt != nil {
		t.Error("un timestamp inválido debería dejar ResetsAt en nil, no fallar")
	}

	if got := convert(&rawBucket{Utilization: 15}); got.ResetsAt != nil {
		t.Error("sin resets_at el bucket debe quedar con ResetsAt nil")
	}
}

// Shape of a real response (trimmed), including the null placeholders the
// endpoint sends for features an account does not have.
const sampleBody = `{
  "extra_usage": {"is_enabled": false, "utilization": null},
  "five_hour": {"resets_at": "2026-12-11T17:50:00.745739+00:00", "utilization": 11, "utilization_precise": 10.2},
  "limits": [
    {"group": "session", "is_active": true, "kind": "session", "percent": 11, "resets_at": "2026-12-11T17:50:00.745739+00:00", "scope": null, "severity": "normal"},
    {"group": "weekly", "is_active": false, "kind": "weekly_all", "percent": 2, "resets_at": "2026-12-18T11:00:00.745758+00:00", "scope": null, "severity": "normal"},
    {"group": "weekly", "is_active": false, "kind": "weekly_scoped", "percent": 3, "resets_at": "2026-12-18T10:59:59.745888+00:00",
     "scope": {"model": {"display_name": "Fable", "id": null}, "surface": null}, "severity": "normal"}
  ],
  "meter": {"critical": 90, "show_from": 70, "warning": 75},
  "pace": null,
  "seven_day": {"resets_at": "2026-12-18T11:00:00.745758+00:00", "utilization": 2, "utilization_precise": 1.4},
  "seven_day_breakdown": {"as_of": "2026-12-11T17:32:21.758617+00:00", "rows": [
    {"display_name": "Claude Code", "key": "claude_code", "percent": 88, "percent_of_limit": 2},
    {"display_name": "Chats", "key": "chat", "percent": 12, "percent_of_limit": 0}
  ]},
  "weekly_scoped_shares": [{"allowance_percent_of_weekly": 50, "limit_index": 2, "used_percent_of_weekly": 2}]
}`

func TestParseUsage(t *testing.T) {
	now := time.Date(2026, 12, 11, 17, 32, 0, 0, time.UTC)
	u, err := parseUsage([]byte(sampleBody), now)
	if err != nil {
		t.Fatal(err)
	}
	if u.FiveHour == nil || u.FiveHour.Utilization != 11 || u.SevenDay == nil || u.SevenDay.Utilization != 2 {
		t.Fatalf("ventanas principales: %+v / %+v", u.FiveHour, u.SevenDay)
	}
	if !u.FetchedAt.Equal(now) {
		t.Errorf("FetchedAt = %v", u.FetchedAt)
	}
	if len(u.Limits) != 3 {
		t.Fatalf("len(Limits) = %d, quiero 3", len(u.Limits))
	}
	if l := u.Limits[0]; l.Kind != KindSession || !l.Active || l.Percent != 11 || l.ResetsAt == nil {
		t.Errorf("límite de sesión = %+v", l)
	}
	if l := u.Limits[1]; l.Kind != KindWeeklyAll || l.Active || l.Scope != "" {
		t.Errorf("límite semanal = %+v", l)
	}
	if l := u.Limits[2]; l.Kind != KindWeeklyScoped || l.Scope != "Fable" || l.Percent != 3 ||
		l.AllowancePct != 50 || l.WeeklyPct != 2 {
		t.Errorf("límite por modelo = %+v", l)
	}
	if len(u.Surfaces) != 2 || u.Surfaces[0].Name != "Claude Code" || u.Surfaces[0].Percent != 88 || u.Surfaces[0].OfLimit != 2 {
		t.Errorf("superficies = %+v", u.Surfaces)
	}
	if u.WarnAt != 75 || u.CriticalAt != 90 {
		t.Errorf("umbrales = %v/%v, quiero 75/90", u.WarnAt, u.CriticalAt)
	}
}

// The extras are best effort: a response without them, or with them in a
// shape we do not know, must still yield the two main windows.
func TestParseUsageToleratesUnknownExtras(t *testing.T) {
	now := time.Now()
	u, err := parseUsage([]byte(`{"five_hour":{"utilization":40},"seven_day":null}`), now)
	if err != nil || u.FiveHour == nil || u.FiveHour.Utilization != 40 || u.SevenDay != nil || len(u.Limits) != 0 {
		t.Errorf("respuesta mínima: %+v, %v", u, err)
	}

	u, err = parseUsage([]byte(`{"five_hour":{"utilization":40},"limits":"pronto","meter":[1,2]}`), now)
	if err != nil || u.FiveHour == nil || u.FiveHour.Utilization != 40 {
		t.Errorf("extras con otra forma: %+v, %v", u, err)
	}
	if len(u.Limits) != 0 || u.WarnAt != 0 {
		t.Errorf("extras ilegibles deben ignorarse enteros: %+v", u)
	}

	if _, err := parseUsage([]byte(`<html>502</html>`), now); err == nil {
		t.Error("un cuerpo que no es JSON debe ser un error")
	}
}
