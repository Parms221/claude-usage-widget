// Package api talks to Anthropic's OAuth usage endpoint — the same source the
// official /usage screen uses (utilization is already a 0–100 percentage).
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const usageURL = "https://api.anthropic.com/api/oauth/usage"

// userAgent identifies the widget instead of Go's default "Go-http-client/1.1".
const userAgent = "claude-usage-widget (+https://github.com/Parms221/claude-usage-widget)"

// ErrAuth signals a 401/403: the token is invalid and needs a CLI refresh.
var ErrAuth = errors.New("token rechazado por el endpoint de uso")

// ErrRateLimited signals a transient 429 from the usage endpoint. Compare with
// errors.Is: the concrete error is *RateLimitError, which carries Retry-After.
var ErrRateLimited = errors.New("endpoint de uso limitado (429)")

// RateLimitError is the 429 returned by the usage endpoint. RetryAfter mirrors
// the header when the server sent a usable one (it often sends "0", which we
// treat as "no hint" — the caller applies its own backoff).
type RateLimitError struct {
	RetryAfter time.Duration
	Body       string
}

func (e *RateLimitError) Error() string {
	if e.RetryAfter > 0 {
		return fmt.Sprintf("%v (Retry-After %v)", ErrRateLimited, e.RetryAfter.Round(time.Second))
	}
	return ErrRateLimited.Error()
}

// Is makes errors.Is(err, ErrRateLimited) work for the typed error.
func (e *RateLimitError) Is(target error) bool { return target == ErrRateLimited }

// Bucket is one rate-limit window as reported by the endpoint.
type Bucket struct {
	Utilization float64    `json:"utilization"` // 0–100
	ResetsAt    *time.Time `json:"resetsAt,omitempty"`
}

type rawBucket struct {
	Utilization float64 `json:"utilization"`
	ResetsAt    *string `json:"resets_at"`
}

// Limit is one entry of the plan's limit list: the 5-hour session, the weekly
// limit for every model, or a weekly limit scoped to one model.
type Limit struct {
	Kind     string     `json:"kind"`            // session | weekly_all | weekly_scoped
	Scope    string     `json:"scope,omitempty"` // model the limit applies to ("Fable")
	Percent  float64    `json:"percent"`         // 0–100 of this limit
	ResetsAt *time.Time `json:"resetsAt,omitempty"`
	Active   bool       `json:"active"`
	Severity string     `json:"severity,omitempty"`
	// For scoped limits: how much of the weekly allowance the scope may take,
	// and how much of it is used (both in % of the whole week). Zero = unknown.
	AllowancePct float64 `json:"allowancePct,omitempty"`
	WeeklyPct    float64 `json:"weeklyPct,omitempty"`
}

// Limit kinds.
const (
	KindSession      = "session"
	KindWeeklyAll    = "weekly_all"
	KindWeeklyScoped = "weekly_scoped"
)

// Surface is the share of the weekly usage spent through one product
// (Claude Code, chats, Cowork…).
type Surface struct {
	Key     string  `json:"key"`
	Name    string  `json:"name"`
	Percent float64 `json:"percent"`           // share of the usage, 0–100
	OfLimit float64 `json:"ofLimit,omitempty"` // share of the weekly limit, 0–100
}

// Usage aggregates what the widget displays. It is also what the on-disk
// cache stores, hence the JSON tags.
type Usage struct {
	FiveHour *Bucket `json:"fiveHour,omitempty"`
	SevenDay *Bucket `json:"sevenDay,omitempty"`
	// Limits is the detailed list when the endpoint sends one; FiveHour and
	// SevenDay are always the source of truth for the two main windows.
	Limits   []Limit   `json:"limits,omitempty"`
	Surfaces []Surface `json:"surfaces,omitempty"`
	// Percentages from which the official meter turns amber and red.
	WarnAt     float64   `json:"warnAt,omitempty"`
	CriticalAt float64   `json:"criticalAt,omitempty"`
	FetchedAt  time.Time `json:"fetchedAt"`
}

type rawUsage struct {
	FiveHour *rawBucket `json:"five_hour"`
	SevenDay *rawBucket `json:"seven_day"`
}

// rawExtras holds the newer, richer parts of the response. They are decoded
// apart from the two main windows so a change in their shape can never take
// the basic reading down with it.
type rawExtras struct {
	Limits []struct {
		Kind     string  `json:"kind"`
		IsActive *bool   `json:"is_active"`
		Percent  float64 `json:"percent"`
		ResetsAt *string `json:"resets_at"`
		Severity string  `json:"severity"`
		Scope    *struct {
			Model *struct {
				DisplayName string `json:"display_name"`
				ID          string `json:"id"`
			} `json:"model"`
		} `json:"scope"`
	} `json:"limits"`
	Shares []struct {
		LimitIndex   *int    `json:"limit_index"`
		AllowancePct float64 `json:"allowance_percent_of_weekly"`
		UsedPct      float64 `json:"used_percent_of_weekly"`
	} `json:"weekly_scoped_shares"`
	Breakdown *struct {
		Rows []struct {
			Key         string  `json:"key"`
			DisplayName string  `json:"display_name"`
			Percent     float64 `json:"percent"`
			OfLimit     float64 `json:"percent_of_limit"`
		} `json:"rows"`
	} `json:"seven_day_breakdown"`
	Meter *struct {
		Warning  float64 `json:"warning"`
		Critical float64 `json:"critical"`
	} `json:"meter"`
}

var client = &http.Client{Timeout: 30 * time.Second}

// FetchUsage queries the endpoint with the Claude Code bearer token.
func FetchUsage(ctx context.Context, accessToken string) (*Usage, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, usageURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+accessToken)
	req.Header.Set("anthropic-beta", "oauth-2025-04-20")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", userAgent)

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
		return nil, ErrAuth
	}
	if resp.StatusCode == http.StatusTooManyRequests {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, &RateLimitError{
			RetryAfter: ParseRetryAfter(resp.Header.Get("Retry-After"), time.Now()),
			Body:       strings.TrimSpace(string(body)),
		}
	}
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return nil, fmt.Errorf("endpoint de uso devolvió %d: %s", resp.StatusCode, string(body))
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	return parseUsage(body, time.Now())
}

// ParseRetryAfter reads the header in both allowed forms (delta-seconds or an
// HTTP date). Anything missing, malformed or non-positive yields 0.
func ParseRetryAfter(h string, now time.Time) time.Duration {
	h = strings.TrimSpace(h)
	if h == "" {
		return 0
	}
	if secs, err := strconv.Atoi(h); err == nil {
		if secs <= 0 {
			return 0
		}
		return time.Duration(secs) * time.Second
	}
	if t, err := http.ParseTime(h); err == nil {
		if d := t.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

func convert(rb *rawBucket) *Bucket {
	if rb == nil {
		return nil
	}
	return &Bucket{Utilization: rb.Utilization, ResetsAt: parseTime(rb.ResetsAt)}
}

// parseUsage decodes a response body. Only the two main windows are
// required; everything else is best effort.
func parseUsage(body []byte, now time.Time) (*Usage, error) {
	var raw rawUsage
	if err := json.Unmarshal(body, &raw); err != nil {
		return nil, err
	}
	u := &Usage{FetchedAt: now}
	u.FiveHour = convert(raw.FiveHour)
	u.SevenDay = convert(raw.SevenDay)

	var ex rawExtras
	if json.Unmarshal(body, &ex) != nil {
		return u, nil
	}
	for i, l := range ex.Limits {
		lim := Limit{
			Kind:     l.Kind,
			Percent:  l.Percent,
			ResetsAt: parseTime(l.ResetsAt),
			Active:   l.IsActive == nil || *l.IsActive,
			Severity: l.Severity,
		}
		if l.Scope != nil && l.Scope.Model != nil {
			lim.Scope = l.Scope.Model.DisplayName
			if lim.Scope == "" {
				lim.Scope = l.Scope.Model.ID
			}
		}
		for _, sh := range ex.Shares {
			if sh.LimitIndex != nil && *sh.LimitIndex == i {
				lim.AllowancePct, lim.WeeklyPct = sh.AllowancePct, sh.UsedPct
			}
		}
		u.Limits = append(u.Limits, lim)
	}
	if ex.Breakdown != nil {
		for _, r := range ex.Breakdown.Rows {
			name := r.DisplayName
			if name == "" {
				name = r.Key
			}
			u.Surfaces = append(u.Surfaces, Surface{Key: r.Key, Name: name, Percent: r.Percent, OfLimit: r.OfLimit})
		}
	}
	if ex.Meter != nil {
		u.WarnAt, u.CriticalAt = ex.Meter.Warning, ex.Meter.Critical
	}
	return u, nil
}

func parseTime(s *string) *time.Time {
	if s == nil {
		return nil
	}
	t, err := time.Parse(time.RFC3339Nano, *s)
	if err != nil {
		return nil
	}
	return &t
}
