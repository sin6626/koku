package ui

import (
	"fmt"
	"strings"

	"github.com/sin6626/koku/internal/model"
)

// BuildSummaryText formats the active dashboard view into a clean Markdown summary
// suitable for copying to the system clipboard (Cmd+C or top-bar Copy button).
func BuildSummaryText(data model.DashboardData, periodLabel string) string {
	var b strings.Builder
	if periodLabel == "" {
		periodLabel = "当前视图"
	}
	fmt.Fprintf(&b, "# Koku AI 用量摘要 — %s\n", periodLabel)

	var scope []string
	if data.Filter.Provider != model.ProviderAll {
		scope = append(scope, "源头: "+data.Filter.Provider.DisplayName())
	} else {
		scope = append(scope, "源头: 全部")
	}
	if data.Filter.Model != "" {
		scope = append(scope, "模型: "+data.Filter.Model)
	}
	if data.Filter.ProjectName != "" {
		scope = append(scope, "项目: "+data.Filter.ProjectName)
	}
	fmt.Fprintf(&b, "筛选：%s\n", strings.Join(scope, " · "))

	sum := data.Summary
	tokenLine := fmt.Sprintf("- 总消耗：%s tokens（入 %s · 出 %s · 缓读 %s · 缓写 %s",
		FormatTokens(sum.TotalTokens),
		FormatTokens(sum.InputTokens),
		FormatTokens(sum.OutputTokens),
		FormatTokens(sum.CacheReadTokens),
		FormatTokens(sum.CacheWriteTokens),
	)
	if sum.ReasoningTokens > 0 {
		tokenLine += " · 推理 " + FormatTokens(sum.ReasoningTokens)
	}
	tokenLine += "）"
	if data.Comparison.HasPrev && data.Comparison.PrevTokens > 0 {
		tokenLine += fmt.Sprintf(" · %s %s", data.Comparison.Label, FormatDeltaPercent(data.Comparison.TokenDeltaPct))
	}
	b.WriteString(tokenLine + "\n")

	costLine := fmt.Sprintf("- 等价账单：%s", FormatUSD(sum.CostUSD))
	if data.Comparison.HasPrev && data.Comparison.PrevCostUSD > 0.005 {
		costLine += fmt.Sprintf("（%s %s）", data.Comparison.Label, FormatDeltaPercent(data.Comparison.CostDeltaPct))
	}
	b.WriteString(costLine + "\n")

	fmt.Fprintf(&b, "- 缓存命中率：%s（估算节省 %s）· %s 次请求 · %s 个会话\n",
		FormatPercent(sum.CacheHitRate),
		FormatUSD(sum.CacheSavedUSD),
		FormatCount(sum.EventCount),
		FormatCount(sum.SessionCount),
	)

	if len(data.Models) > 0 {
		limit := min(4, len(data.Models))
		parts := make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			m := data.Models[i]
			parts = append(parts, fmt.Sprintf("%s %s (%s)", m.Model, FormatTokens(m.TotalTokens), FormatUSD(m.CostUSD)))
		}
		fmt.Fprintf(&b, "- Top 模型：%s\n", strings.Join(parts, " · "))
	}

	if len(data.Projects) > 0 {
		limit := min(4, len(data.Projects))
		parts := make([]string, 0, limit)
		for i := 0; i < limit; i++ {
			p := data.Projects[i]
			parts = append(parts, fmt.Sprintf("%s %s (%s)", p.ProjectName, FormatTokens(p.TotalTokens), FormatUSD(p.CostUSD)))
		}
		fmt.Fprintf(&b, "- Top 项目：%s\n", strings.Join(parts, " · "))
	}

	return strings.TrimRight(b.String(), "\n")
}
