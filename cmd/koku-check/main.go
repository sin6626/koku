package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"log"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/sin6626/koku/internal/model"
	"github.com/sin6626/koku/internal/store"
)

// koku-check runs real-data verification against the user's local Claude Code,
// Codex, and Antigravity logs:
//  1. Cold full scan into a temporary SQLite cache
//  2. Second incremental scan (0 changes) latency check
//  3. Split-append incremental simulation on copied real files vs full scan
//     to prove 0 token / cost / event discrepancy.
func main() {
	verifySplit := flag.Bool("verify-split", true, "run split-append incremental consistency check on real local log samples")
	flag.Parse()

	ctx := context.Background()
	tmpDir, err := os.MkdirTemp("", "koku-check-*")
	if err != nil {
		log.Fatal(err)
	}
	defer os.RemoveAll(tmpDir)

	dbPath := filepath.Join(tmpDir, "koku.sqlite")
	st, err := store.Open(store.Options{DBPath: dbPath})
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	defer st.Close()

	// 1. Cold full scan
	t0 := time.Now()
	fullMeta, err := st.ForceFullRescan(ctx)
	if err != nil {
		log.Fatalf("full scan: %v", err)
	}
	fullElapsed := time.Since(t0)

	// 2. Second incremental scan (no changes)
	t1 := time.Now()
	noopMeta, err := st.ScanIncremental(ctx)
	if err != nil {
		log.Fatalf("noop incremental scan: %v", err)
	}
	noopElapsed := time.Since(t1)

	fmt.Printf("=== Koku 本机真实日志实测 ===\n")
	fmt.Printf("首次全量扫描: %v (%s)\n", fullElapsed.Round(time.Millisecond), store.FormatSummaryLine(fullMeta))
	fmt.Printf("二次增量扫描(0变更): %v (%s)\n\n", noopElapsed.Round(time.Millisecond), store.FormatSummaryLine(noopMeta))

	for _, rng := range []model.TimeRange{model.RangeToday, model.RangeWeek, model.RangeMonth, model.RangeAll} {
		data, err := st.Query(ctx, model.QueryFilter{Range: rng})
		if err != nil {
			log.Fatalf("query %s: %v", rng, err)
		}
		fmt.Printf("--- 范围: %s ---\n", rng)
		fmt.Printf("总 Token: %s (输入 %s / 输出 %s / 缓存读 %s / 缓存写 %s / 推理 %s)\n",
			fmtTok(data.Summary.TotalTokens),
			fmtTok(data.Summary.InputTokens),
			fmtTok(data.Summary.OutputTokens),
			fmtTok(data.Summary.CacheReadTokens),
			fmtTok(data.Summary.CacheWriteTokens),
			fmtTok(data.Summary.ReasoningTokens),
		)
		fmt.Printf("等价账单: $%.2f | 缓存命中率: %.1f%% (估算省 $%.2f) | 事件: %d | 会话: %d\n",
			data.Summary.CostUSD,
			data.Summary.CacheHitRate*100,
			data.Summary.CacheSavedUSD,
			data.Summary.EventCount,
			data.Summary.SessionCount,
		)
		for _, p := range model.AllProviders() {
			ps := data.Summary.ByProvider[p]
			fmt.Printf("  %-12s: %8s tokens | $%7.2f | events=%d | sessions=%d\n",
				p.DisplayName(), fmtTok(ps.TotalTokens), ps.CostUSD, ps.EventCount, ps.SessionCount)
		}
		if rng == model.RangeAll {
			fmt.Println("  Top 8 模型:")
			for i, m := range data.Models {
				if i >= 8 {
					break
				}
				fmt.Printf("    [%s] %-30s %8s (%.1f%%) $%.2f\n", m.Provider, m.Model, fmtTok(m.TotalTokens), m.Share*100, m.CostUSD)
			}
			fmt.Println("  Top 8 项目:")
			for i, p := range data.Projects {
				if i >= 8 {
					break
				}
				fmt.Printf("    %-24s %8s (%.1f%%) $%.2f\n", p.ProjectName, fmtTok(p.TotalTokens), p.Share*100, p.CostUSD)
			}
		}
		fmt.Println()
	}

	if *verifySplit {
		if err := verifySplitAppendConsistency(ctx, tmpDir); err != nil {
			log.Fatalf("split-append consistency check FAILED: %v", err)
		}
	}
}

// verifySplitAppendConsistency copies real files from all three providers into a
// sandbox, writes them in 3 progressive chunks (including mid-line cuts), runs
// ScanIncremental after each chunk, and asserts 100% identity with a fresh
// ForceFullRescan on the complete files.
func verifySplitAppendConsistency(ctx context.Context, tmpRoot string) error {
	defaults := store.DefaultSourcePaths()

	claudeFiles, _ := filepath.Glob(filepath.Join(defaults.ClaudeProjectsDir, "*", "*.jsonl"))
	codexFiles := pickLargestFiles(defaults.CodexSessionsDir, 5)
	agFiles, _ := filepath.Glob(filepath.Join(defaults.AntigravityBrainDir, "*", ".system_generated", "logs", "transcript.jsonl"))
	orcaAGFiles, _ := filepath.Glob(filepath.Join(defaults.AntigravityOrcaSessionsDir, "*", "brain", "*", ".system_generated", "logs", "transcript.jsonl"))

	claudeSample := pickTopNBySize(claudeFiles, 5)
	agSample := pickTopNBySize(agFiles, 3)
	orcaAGSample := pickTopNBySize(orcaAGFiles, 3)

	sandbox := filepath.Join(tmpRoot, "sandbox")
	src := store.SourcePaths{
		ClaudeProjectsDir:          filepath.Join(sandbox, "claude"),
		CodexSessionsDir:           filepath.Join(sandbox, "codex"),
		CodexArchivedDir:           filepath.Join(sandbox, "codex-archived"),
		AntigravityBrainDir:        filepath.Join(sandbox, "ag-brain"),
		AntigravityCLISummariesDB:  defaults.AntigravityCLISummariesDB,
		AntigravityIDESummariesDB:  defaults.AntigravityIDESummariesDB,
		AntigravityOrcaSessionsDir: filepath.Join(sandbox, "orca-agy-sessions"),
	}

	type stagedFile struct {
		dst  string
		data []byte
	}
	var staged []stagedFile

	stage := func(srcPath, dstPath string) error {
		b, err := os.ReadFile(srcPath)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		staged = append(staged, stagedFile{dst: dstPath, data: b})
		return nil
	}

	for _, f := range claudeSample {
		projDir := filepath.Base(filepath.Dir(f))
		if err := stage(f, filepath.Join(src.ClaudeProjectsDir, projDir, filepath.Base(f))); err != nil {
			return err
		}
	}
	for _, f := range codexFiles {
		if err := stage(f, filepath.Join(src.CodexSessionsDir, filepath.Base(f))); err != nil {
			return err
		}
	}
	for _, f := range agSample {
		convID := filepath.Base(filepath.Dir(filepath.Dir(filepath.Dir(f))))
		if err := stage(f, filepath.Join(src.AntigravityBrainDir, convID, ".system_generated", "logs", "transcript.jsonl")); err != nil {
			return err
		}
	}
	for _, f := range orcaAGSample {
		convDir := filepath.Dir(filepath.Dir(filepath.Dir(f)))
		convID := filepath.Base(convDir)
		sessHash := filepath.Base(filepath.Dir(filepath.Dir(convDir)))
		dst := filepath.Join(src.AntigravityOrcaSessionsDir, sessHash, "brain", convID, ".system_generated", "logs", "transcript.jsonl")
		if err := stage(f, dst); err != nil {
			return err
		}
	}

	incStore, err := store.Open(store.Options{
		DBPath:  filepath.Join(tmpRoot, "inc.sqlite"),
		Sources: &src,
	})
	if err != nil {
		return err
	}
	defer incStore.Close()

	// Write in 3 chunks with deliberate mid-line cuts (31%, 67%, 100%).
	cuts := []float64{0.31, 0.67, 1.0}
	for step, pct := range cuts {
		for _, sf := range staged {
			n := int(float64(len(sf.data)) * pct)
			if pct >= 1.0 {
				n = len(sf.data)
			}
			if step == 0 {
				if err := os.WriteFile(sf.dst, sf.data[:n], 0o644); err != nil {
					return err
				}
			} else {
				prevN := int(float64(len(sf.data)) * cuts[step-1])
				f, err := os.OpenFile(sf.dst, os.O_WRONLY|os.O_APPEND, 0o644)
				if err != nil {
					return err
				}
				_, werr := f.Write(sf.data[prevN:n])
				f.Close()
				if werr != nil {
					return werr
				}
			}
		}
		if _, err := incStore.ScanIncremental(ctx); err != nil {
			return fmt.Errorf("incremental step %d: %w", step, err)
		}
	}

	incData, err := incStore.Query(ctx, model.QueryFilter{Range: model.RangeAll})
	if err != nil {
		return err
	}

	// Compare against a clean full scan into a brand-new DB.
	fullStore, err := store.Open(store.Options{
		DBPath:  filepath.Join(tmpRoot, "full.sqlite"),
		Sources: &src,
	})
	if err != nil {
		return err
	}
	defer fullStore.Close()

	if _, err := fullStore.ForceFullRescan(ctx); err != nil {
		return err
	}
	fullData, err := fullStore.Query(ctx, model.QueryFilter{Range: model.RangeAll})
	if err != nil {
		return err
	}

	fmt.Printf("=== 分段追加(含半行截断)增量 vs 全量对账 (真实样本 %d 个文件) ===\n", len(staged))
	fmt.Printf("增量总 Token: %d | 全量总 Token: %d | 差异: %d\n",
		incData.Summary.TotalTokens, fullData.Summary.TotalTokens, incData.Summary.TotalTokens-fullData.Summary.TotalTokens)
	fmt.Printf("增量总账单:   $%.6f | 全量总账单: $%.6f\n", incData.Summary.CostUSD, fullData.Summary.CostUSD)

	if incData.Summary.TotalTokens != fullData.Summary.TotalTokens ||
		incData.Summary.InputTokens != fullData.Summary.InputTokens ||
		incData.Summary.OutputTokens != fullData.Summary.OutputTokens ||
		incData.Summary.CacheReadTokens != fullData.Summary.CacheReadTokens ||
		incData.Summary.CacheWriteTokens != fullData.Summary.CacheWriteTokens ||
		incData.Summary.EventCount != fullData.Summary.EventCount ||
		math.Abs(incData.Summary.CostUSD-fullData.Summary.CostUSD) > 1e-6 {
		return fmt.Errorf("summary mismatch: inc=%+v full=%+v", incData.Summary, fullData.Summary)
	}

	for _, p := range model.AllProviders() {
		ip := incData.Summary.ByProvider[p]
		fp := fullData.Summary.ByProvider[p]
		fmt.Printf("  %-12s: inc=%d full=%d diff=%d events=%d\n",
			p.DisplayName(), ip.TotalTokens, fp.TotalTokens, ip.TotalTokens-fp.TotalTokens, ip.EventCount)
		if ip.TotalTokens != fp.TotalTokens || ip.EventCount != fp.EventCount ||
			ip.InputTokens != fp.InputTokens || ip.OutputTokens != fp.OutputTokens ||
			ip.CacheReadTokens != fp.CacheReadTokens || ip.CacheWriteTokens != fp.CacheWriteTokens {
			return fmt.Errorf("provider %s mismatch: inc=%+v full=%+v", p, ip, fp)
		}
	}
	fmt.Println("对账结果: PASS (总 Token、各源头细分、事件数与账单 100% 一致，0 差异、0 漏账)")
	return nil
}

func pickLargestFiles(dir string, limit int) []string {
	var all []string
	_ = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err == nil && !info.IsDir() && filepath.Ext(path) == ".jsonl" {
			all = append(all, path)
		}
		return nil
	})
	return pickTopNBySize(all, limit)
}

func pickTopNBySize(paths []string, n int) []string {
	type item struct {
		path string
		size int64
	}
	var items []item
	for _, p := range paths {
		if fi, err := os.Stat(p); err == nil && fi.Size() > 0 {
			items = append(items, item{path: p, size: fi.Size()})
		}
	}
	// Pick medium-sized non-trivial files (up to ~2MB) for fast deterministic verification.
	var out []string
	for _, it := range items {
		if it.size >= 4096 && it.size <= 4*1024*1024 {
			out = append(out, it.path)
			if len(out) >= n {
				break
			}
		}
	}
	if len(out) == 0 && len(items) > 0 {
		for i := 0; i < len(items) && i < n; i++ {
			out = append(out, items[i].path)
		}
	}
	_ = io.EOF
	return out
}

func fmtTok(n int64) string {
	switch {
	case n >= 1_000_000_000:
		return fmt.Sprintf("%.2fB", float64(n)/1e9)
	case n >= 1_000_000:
		return fmt.Sprintf("%.2fM", float64(n)/1e6)
	case n >= 1_000:
		return fmt.Sprintf("%.1fK", float64(n)/1e3)
	default:
		return fmt.Sprintf("%d", n)
	}
}
