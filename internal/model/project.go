package model

import (
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// OtherProjectName is the fallback bucket for non-project directories
// (home directory, scratch spaces, temporary folders, or empty paths).
const OtherProjectName = "其他 / 个人空间"

// NormalizeProjectName maps a raw working directory path, file:// URI, or
// encoded Claude project directory name to a canonical repository/project name.
// Git worktrees (such as ~/orca/workspaces/<repo>/<branch> or
// <repo>/.claude/worktrees/<name>) collapse to <repo>.
func NormalizeProjectName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return OtherProjectName
	}

	if strings.HasPrefix(s, "file://") {
		if u, err := url.Parse(s); err == nil && u.Path != "" {
			if decoded, err := url.PathUnescape(u.Path); err == nil {
				s = decoded
			} else {
				s = u.Path
			}
		}
	}

	// Clean path if it looks like a filesystem path.
	if strings.HasPrefix(s, "/") {
		return normalizeFSPath(filepath.Clean(s))
	}

	// Handle Claude Code's encoded project directory fallback (e.g.
	// "-Users-sin-Documents-Project-PlateCompany-plate--claude-worktrees-foo").
	if strings.HasPrefix(s, "-") {
		return normalizeEncodedClaudeDir(s)
	}

	return s
}

func normalizeFSPath(clean string) string {
	// Reject root, temp, and scratch directories immediately.
	if clean == "/" || clean == "." {
		return OtherProjectName
	}
	if isScratchOrSystemPath(clean) {
		return OtherProjectName
	}

	parts := splitPathParts(clean)
	if len(parts) == 0 {
		return OtherProjectName
	}

	// Home directory itself (/Users/<user> or /home/<user>).
	if len(parts) == 2 && (parts[0] == "Users" || parts[0] == "home") {
		return OtherProjectName
	}

	// 1. Orca worktrees: .../orca/workspaces/<repo>/<branch>...
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "orca" && parts[i+1] == "workspaces" {
			return parts[i+2]
		}
	}

	// 2. Claude / git worktrees inside a repo: .../<repo>/.claude/worktrees/<wt>...
	//    or .../<repo>/.worktrees/<wt>...
	for i := 1; i < len(parts); i++ {
		if parts[i] == ".claude" && i+1 < len(parts) && parts[i+1] == "worktrees" {
			return parts[i-1]
		}
		if parts[i] == ".worktrees" || parts[i] == "worktrees" {
			if i >= 1 && !isGenericContainer(parts[i-1]) {
				return parts[i-1]
			}
		}
	}

	// 3. Standard workspace layout: .../Documents/Project/<Org>/<repo>(/sub...)
	for i := 0; i+3 < len(parts); i++ {
		if parts[i] == "Documents" && parts[i+1] == "Project" {
			return parts[i+3]
		}
	}
	if len(parts) >= 3 {
		for i := 0; i+2 < len(parts); i++ {
			if parts[i] == "Documents" && parts[i+1] == "Project" {
				return parts[i+2]
			}
		}
	}

	// 4. Codex dated scratch sessions: .../Documents/Codex/<YYYY-MM-DD>/<name>
	for i := 0; i+3 < len(parts); i++ {
		if parts[i] == "Documents" && parts[i+1] == "Codex" {
			return parts[i+3]
		}
	}

	// 5. Try walking up to a real .git directory or worktree pointer on disk.
	if repo, ok := resolveGitRepoName(clean); ok {
		return repo
	}

	// 6. Fallback to final non-hidden directory segment.
	for i := len(parts) - 1; i >= 0; i-- {
		p := parts[i]
		if !strings.HasPrefix(p, ".") && !isGenericContainer(p) {
			return p
		}
	}
	return OtherProjectName
}

func isScratchOrSystemPath(clean string) bool {
	lower := strings.ToLower(clean)
	// Never treat repo-nested .claude/worktrees as a system/scratch path.
	if strings.Contains(lower, "/.claude/worktrees/") {
		return false
	}
	prefixes := []string{
		"/tmp",
		"/private/tmp",
		"/var/tmp",
		"/private/var",
	}
	for _, p := range prefixes {
		if lower == p || strings.HasPrefix(lower, p+"/") {
			return true
		}
	}
	markers := []string{
		"/.t3/scratch/",
		"/.orca/bots/",
		"/library/application support/claude/scratch-workspaces/",
		"/.gemini/",
		"/.codex/",
		"/.claude/",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	return false
}

func isGenericContainer(seg string) bool {
	switch strings.ToLower(seg) {
	case "users", "home", "documents", "desktop", "downloads", "project", "projects", "workspaces", "workspace", "library", "tmp":
		return true
	default:
		return false
	}
}

func splitPathParts(clean string) []string {
	trimmed := strings.Trim(clean, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// resolveGitRepoName walks up from dir looking for a .git directory or
// worktree .git file. It returns the main repository folder name if found.
func resolveGitRepoName(dir string) (string, bool) {
	cur := dir
	for depth := 0; depth < 12; depth++ {
		if cur == "/" || cur == "." || cur == "" {
			break
		}
		// Never walk above /Users/<user>
		parts := splitPathParts(cur)
		if len(parts) <= 2 && len(parts) > 0 && (parts[0] == "Users" || parts[0] == "home") {
			break
		}
		gitPath := filepath.Join(cur, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			if info.IsDir() {
				return filepath.Base(cur), true
			}
			// Worktree .git file: "gitdir: /path/to/main/.git/worktrees/<name>"
			if data, err := os.ReadFile(gitPath); err == nil {
				line := strings.TrimSpace(string(data))
				if strings.HasPrefix(line, "gitdir:") {
					gd := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
					if !filepath.IsAbs(gd) {
						gd = filepath.Clean(filepath.Join(cur, gd))
					}
					if idx := strings.Index(gd, "/.git/"); idx > 0 {
						return filepath.Base(gd[:idx]), true
					}
				}
			}
			return filepath.Base(cur), true
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	return "", false
}

func normalizeEncodedClaudeDir(encoded string) string {
	lower := strings.ToLower(encoded)
	if strings.Contains(lower, "--t3-scratch-") ||
		strings.Contains(lower, "scratch-workspaces") ||
		strings.Contains(lower, "--orca-bots-") {
		return OtherProjectName
	}

	// Strip "--claude-worktrees-..." suffix first.
	if idx := strings.Index(encoded, "--claude-worktrees-"); idx > 0 {
		encoded = encoded[:idx]
	}

	// Match "-orca-workspaces-<repo>-<branch>" is ambiguous with dashes in repo names,
	// so handle known prefixes cleanly.
	if idx := strings.Index(encoded, "-Documents-Project-"); idx >= 0 {
		rest := encoded[idx+len("-Documents-Project-"):]
		// Format is <Org>-<Repo> (Org has no hyphen, e.g. PlateCompany, SinProject).
		if dash := strings.IndexByte(rest, '-'); dash > 0 && dash+1 < len(rest) {
			return rest[dash+1:]
		}
		if rest != "" {
			return rest
		}
	}

	// Home directory only: "-Users-<user>"
	trimmed := strings.TrimPrefix(encoded, "-")
	segs := strings.Split(trimmed, "-")
	if len(segs) <= 2 && len(segs) > 0 && (segs[0] == "Users" || segs[0] == "home") {
		return OtherProjectName
	}
	if len(segs) > 0 {
		return segs[len(segs)-1]
	}
	return OtherProjectName
}
