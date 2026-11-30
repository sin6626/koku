package model

import "time"

// Provider identifies one of the three local official AI sources.
type Provider string

const (
	ProviderAll         Provider = ""
	ProviderClaude      Provider = "claude"
	ProviderCodex       Provider = "codex"
	ProviderAntigravity Provider = "antigravity"
)

// AllProviders returns the canonical display order of providers.
func AllProviders() []Provider {
	return []Provider{ProviderClaude, ProviderCodex, ProviderAntigravity}
}

// DisplayName returns the user-facing label for a provider.
func (p Provider) DisplayName() string {
	switch p {
	case ProviderClaude:
		return "Claude Code"
	case ProviderCodex:
		return "Codex"
	case ProviderAntigravity:
		return "Antigravity"
	default:
		return "全部"
	}
}

// TimeRange selects the aggregation time window.
type TimeRange string

const (
	RangeToday TimeRange = "today"
	RangeWeek  TimeRange = "week"
	RangeMonth TimeRange = "month"
	RangeAll   TimeRange = "all"
)

// UsageEvent represents one deduplicated billing/token event from a local log.
//
// Token accounting semantics (normalized across all providers):
//   - InputTokens: non-cached input tokens
//   - CacheReadTokens: input tokens served from prompt cache
//   - CacheWriteTokens: input tokens written into prompt cache
//   - OutputTokens: total generated output tokens (includes ReasoningTokens)
//   - ReasoningTokens: reasoning/thinking subset of OutputTokens (informational)
type UsageEvent struct {
	EventKey         string
	Provider         Provider
	SessionID        string
	ProjectName      string
	Model            string
	Timestamp        time.Time
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	CostUSD          float64
	SourcePath       string
}

// TotalTokens returns total billed tokens (Input + Output + CacheRead + CacheWrite).
// ReasoningTokens is a subset of OutputTokens and is not added again.
func (e UsageEvent) TotalTokens() int64 {
	return e.InputTokens + e.OutputTokens + e.CacheReadTokens + e.CacheWriteTokens
}

// QueryFilter controls dashboard aggregation queries.
type QueryFilter struct {
	Range       TimeRange
	Offset      int      // 0 = current day/week/month, -1 = previous, etc. (clamped <= 0)
	Provider    Provider // empty means all providers
	Model       string   // optional: filter summary, trend, and projects by one model
	ProjectName string   // optional: filter summary, trend, and models by one project
	Now         time.Time
}

// ProviderSummary aggregates token and cost totals for a single provider.
type ProviderSummary struct {
	Provider         Provider
	TotalTokens      int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	CostUSD          float64
	CacheSavedUSD    float64
	EventCount       int64
	SessionCount     int64
}

// Summary holds top-level dashboard KPI metrics.
type Summary struct {
	TotalTokens      int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	CostUSD          float64
	CacheSavedUSD    float64
	CacheHitRate     float64 // CacheRead / (Input + CacheRead + CacheWrite)
	EventCount       int64
	SessionCount     int64
	ByProvider       map[Provider]ProviderSummary
}

// PeriodComparison compares the active period against the immediately preceding
// equal-length period (previous day, previous calendar week, or previous month).
type PeriodComparison struct {
	HasPrev       bool
	PrevTokens    int64
	PrevCostUSD   float64
	TokenDeltaPct float64
	CostDeltaPct  float64
	Label         string // e.g. "较前日", "较上周", "较上月"
}

// BucketModelStat holds per-model usage inside a single trend bucket.
type BucketModelStat struct {
	Provider    Provider
	Model       string
	TotalTokens int64
	CostUSD     float64
}

// TrendBucket represents one bar (hour, day, week, or month) in the trend chart.
type TrendBucket struct {
	Key              string
	Label            string
	Granularity      string // "hour", "day", "week", "month"
	Start            time.Time
	TotalTokens      int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	CostUSD          float64
	EventCount       int64
	ByProvider       map[Provider]int64
	CostByProvider   map[Provider]float64
	Models           []BucketModelStat
}

// ModelStat aggregates usage for one (Provider, Model) pair.
type ModelStat struct {
	Provider         Provider
	Model            string
	TotalTokens      int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	CostUSD          float64
	Share            float64
	CostShare        float64
	EventCount       int64
}

// ProjectStat aggregates usage for one normalized repository/project name.
type ProjectStat struct {
	ProjectName      string
	TotalTokens      int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	CostUSD          float64
	Share            float64
	CostShare        float64
	ByProvider       map[Provider]int64
}

// ScanMeta records metadata about the latest incremental or full scan.
type ScanMeta struct {
	LastScanMS     int64
	LastFullScanAt time.Time
	FilesScanned   int
	FilesUpdated   int
	FilesSkipped   int
	EventsUpserted int
	TotalEvents    int64
}

// HeatmapDay aggregates token usage for a single local calendar date (YYYY-MM-DD).
type HeatmapDay struct {
	Day              string    // "YYYY-MM-DD" in local timezone
	Date             time.Time // midnight local time
	TotalTokens      int64
	InputTokens      int64
	OutputTokens     int64
	CacheReadTokens  int64
	CacheWriteTokens int64
	ReasoningTokens  int64
	CostUSD          float64
	Requests         int64
	Sessions         int64
	Level            int // 0..4 intensity tier
}

// HeatmapData holds a GitHub-style daily token heatmap grid and summary metadata.
type HeatmapData struct {
	Weeks         int          // number of Monday-Sunday columns (e.g. 26 or 52)
	StartDay      string       // Monday of first column ("YYYY-MM-DD")
	EndDay        string       // today ("YYYY-MM-DD")
	Days          []HeatmapDay // chronologically ordered days from StartDay through EndDay
	ActiveDays    int          // days with TotalTokens > 0 in window
	CurrentStreak int          // consecutive active days up to today (or yesterday if today is still 0)
	LongestStreak int          // longest consecutive active streak within window
	PeakDay       string       // "YYYY-MM-DD" of highest-token day in window
	PeakTokens    int64        // TotalTokens of PeakDay
	Thresholds    [4]int64     // quantile thresholds separating L1..L4
}

// DashboardData is the complete payload rendered by the UI.
type DashboardData struct {
	Filter      QueryFilter
	WindowStart time.Time
	WindowEnd   time.Time // exclusive end timestamp for bounded ranges
	Summary     Summary
	Comparison  PeriodComparison
	Trend       []TrendBucket
	Models      []ModelStat
	Projects    []ProjectStat
	Meta        ScanMeta
}
