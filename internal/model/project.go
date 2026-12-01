package model

import (
	"encoding/json"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
)

// OtherProjectName is the fallback bucket for non-project directories
// (home directory, scratch spaces, temporary folders, or empty paths).
const OtherProjectName = "其他 / 个人空间"

var orcaBotNameCache sync.Map // map[string]string (botDir -> displayName)

// NormalizeProjectName maps a raw working directory path, file:// URI, or
// encoded Claude project directory name (POSIX or Windows) to a canonical
// repository/project name.
// Git worktrees (such as ~/orca/workspaces/<repo>/<branch> or
// <repo>/.claude/worktrees/<name>) collapse to <repo>.
// Orca bot workspaces (~/.orca/bots/<slug>) resolve to "Orca · <bot.json name>".
func NormalizeProjectName(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return OtherProjectName
	}

	if strings.HasPrefix(strings.ToLower(s), "file://") {
		s = extractFileURIPath(s)
	}

	// Clean path if it looks like a POSIX or Windows filesystem path.
	if looksLikeFSPath(s) {
		return normalizeFSPath(s)
	}

	// Handle Claude Code's encoded project directory fallback:
	//   - POSIX:   "-Users-sin-Documents-Project-PlateCompany-plate--claude-worktrees-foo"
	//   - Windows: "C--Users-sin-Projects-koku"
	if strings.HasPrefix(s, "-") || IsWindowsEncodedClaudeDir(s) {
		return normalizeEncodedClaudeDir(s)
	}

	return s
}

// IsWindowsEncodedClaudeDir reports whether s matches Claude Code's Windows
// encoded project directory format (e.g. "C--Users-sin-Projects-koku").
func IsWindowsEncodedClaudeDir(s string) bool {
	return len(s) >= 4 && isASCIIAlpha(s[0]) && s[1] == '-' && s[2] == '-'
}

func extractFileURIPath(raw string) string {
	candidate := raw
	u, err := url.Parse(candidate)
	if err != nil {
		// Defensively handle non-standard Windows backslashes inside file:// URIs.
		u, err = url.Parse(strings.ReplaceAll(candidate, `\`, "/"))
		if err != nil {
			return raw
		}
	}

	decoded := u.Path
	if unescaped, err := url.PathUnescape(u.Path); err == nil {
		decoded = unescaped
	}
	decoded = strings.ReplaceAll(decoded, `\`, "/")

	// Handle malformed file://C:/Users/... where the drive ended up in Host.
	if hasWindowsDrivePrefix(u.Host) && len(u.Host) == 2 {
		return u.Host + decoded
	}
	// Handle standard Windows file:///C:/Users/... where Path starts with /C:/.
	if len(decoded) >= 3 && decoded[0] == '/' && hasWindowsDrivePrefix(decoded[1:]) {
		return decoded[1:]
	}
	if u.Host != "" && !strings.EqualFold(u.Host, "localhost") {
		return "//" + u.Host + decoded
	}
	if decoded != "" {
		return decoded
	}
	return raw
}

func looksLikeFSPath(s string) bool {
	if s == "" {
		return false
	}
	if strings.HasPrefix(s, "/") || strings.HasPrefix(s, `\`) {
		return true
	}
	if hasWindowsDrivePrefix(s) {
		return true
	}
	return strings.Contains(s, `\`)
}

func hasWindowsDrivePrefix(s string) bool {
	return len(s) >= 2 && isASCIIAlpha(s[0]) && s[1] == ':'
}

func isASCIIAlpha(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z')
}

func parseCanonicalFSPath(raw string) (drive string, slashClean string, parts []string) {
	s := strings.ReplaceAll(strings.TrimSpace(raw), `\`, "/")
	if hasWindowsDrivePrefix(s) {
		drive = strings.ToUpper(s[:1]) + ":"
		rest := s[2:]
		if rest == "" {
			rest = "/"
		} else if !strings.HasPrefix(rest, "/") {
			rest = "/" + rest
		}
		slashClean = path.Clean(rest)
	} else {
		slashClean = path.Clean(s)
	}
	parts = splitPathParts(slashClean)
	return drive, slashClean, parts
}

func toNativeFSPath(drive, slashPath string) string {
	if drive != "" {
		return filepath.FromSlash(drive + slashPath)
	}
	return filepath.FromSlash(slashPath)
}

func normalizeFSPath(raw string) string {
	drive, clean, parts := parseCanonicalFSPath(raw)
	if clean == "/" || clean == "." || len(parts) == 0 {
		return OtherProjectName
	}

	// 0. Orca bots: .../.orca/bots/<slug>(/...) -> "Orca · <bot name or slug>"
	if name, ok := resolveOrcaBotFromParts(drive, parts); ok {
		return name
	}

	// Reject temp and scratch directories.
	if isScratchOrSystemPath(clean) {
		return OtherProjectName
	}

	// Home directory itself (/Users/<user>, /home/<user>, C:\Users\<user>).
	if len(parts) == 2 && (strings.EqualFold(parts[0], "Users") || strings.EqualFold(parts[0], "home")) {
		return OtherProjectName
	}

	// 1. Orca worktrees: .../orca/workspaces/<repo>/<branch>...
	for i := 0; i+2 < len(parts); i++ {
		if strings.EqualFold(parts[i], "orca") && strings.EqualFold(parts[i+1], "workspaces") {
			return parts[i+2]
		}
	}

	// 2. Claude / git worktrees inside a repo: .../<repo>/.claude/worktrees/<wt>...
	//    or .../<repo>/.worktrees/<wt>...
	for i := 1; i < len(parts); i++ {
		if strings.EqualFold(parts[i], ".claude") && i+1 < len(parts) && strings.EqualFold(parts[i+1], "worktrees") {
			return parts[i-1]
		}
		if strings.EqualFold(parts[i], ".worktrees") || strings.EqualFold(parts[i], "worktrees") {
			if i >= 1 && !isGenericContainer(parts[i-1]) {
				return parts[i-1]
			}
		}
	}

	// 3. Standard workspace layout: .../Documents/Project/<Org>/<repo>(/sub...)
	for i := 0; i+3 < len(parts); i++ {
		if strings.EqualFold(parts[i], "Documents") && strings.EqualFold(parts[i+1], "Project") {
			return parts[i+3]
		}
	}
	if len(parts) >= 3 {
		for i := 0; i+2 < len(parts); i++ {
			if strings.EqualFold(parts[i], "Documents") && strings.EqualFold(parts[i+1], "Project") {
				return parts[i+2]
			}
		}
	}

	// 4. Codex dated scratch sessions: .../Documents/Codex/<YYYY-MM-DD>/<name>
	for i := 0; i+3 < len(parts); i++ {
		if strings.EqualFold(parts[i], "Documents") && strings.EqualFold(parts[i+1], "Codex") {
			return parts[i+3]
		}
	}

	// 5. Try walking up to a real .git directory or worktree pointer on disk.
	if repo, ok := resolveGitRepoName(toNativeFSPath(drive, clean)); ok {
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

// resolveOrcaBotFromParts extracts .../.orca/bots/<slug> and resolves its display
// name from <botDir>/bot.json when present, falling back to "Orca · <slug>".
func resolveOrcaBotFromParts(drive string, parts []string) (string, bool) {
	for i := 0; i+2 < len(parts); i++ {
		if strings.EqualFold(parts[i], ".orca") && strings.EqualFold(parts[i+1], "bots") {
			slug := strings.TrimSpace(parts[i+2])
			if slug == "" {
				return "", false
			}
			botDir := toNativeFSPath(drive, "/"+strings.Join(parts[:i+3], "/"))
			return formatOrcaBotName(botDir, slug), true
		}
	}
	return "", false
}

func formatOrcaBotName(botDir, slug string) string {
	if cached, ok := orcaBotNameCache.Load(botDir); ok {
		if name, ok := cached.(string); ok && name != "" {
			return name
		}
	}
	name := readOrcaBotDisplayName(botDir)
	if name == "" {
		name = slug
	}
	label := "Orca · " + name
	orcaBotNameCache.Store(botDir, label)
	return label
}

func readOrcaBotDisplayName(botDir string) string {
	data, err := os.ReadFile(filepath.Join(botDir, "bot.json"))
	if err != nil {
		return ""
	}
	var cfg struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &cfg); err != nil {
		return ""
	}
	return strings.TrimSpace(cfg.Name)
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
		"/windows/temp",
	}
	for _, p := range prefixes {
		if lower == p || strings.HasPrefix(lower, p+"/") {
			return true
		}
	}
	markers := []string{
		"/.t3/scratch/",
		"/library/application support/claude/scratch-workspaces/",
		"/appdata/local/temp/",
		"/appdata/roaming/claude/scratch-workspaces/",
		"/.gemini/",
		"/.codex/",
		"/.claude/",
	}
	for _, m := range markers {
		if strings.Contains(lower, m) {
			return true
		}
	}
	if strings.HasSuffix(lower, "/appdata/local/temp") {
		return true
	}
	return false
}

func isGenericContainer(seg string) bool {
	switch strings.ToLower(seg) {
	case "users", "home", "documents", "desktop", "downloads", "project", "projects", "workspaces", "workspace", "library", "tmp", "temp", "appdata", "local", "roaming":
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
		// Never walk above /Users/<user>, /home/<user>, or C:\Users\<user>
		_, _, parts := parseCanonicalFSPath(cur)
		if len(parts) == 0 {
			break
		}
		if len(parts) <= 2 && (strings.EqualFold(parts[0], "Users") || strings.EqualFold(parts[0], "home")) {
			break
		}
		gitPath := filepath.Join(cur, ".git")
		info, err := os.Stat(gitPath)
		if err == nil {
			if info.IsDir() {
				return filepath.Base(cur), true
			}
			// Worktree .git file: "gitdir: /path/to/main/.git/worktrees/<name>"
			// or Windows "gitdir: C:/path/to/main/.git/worktrees/<name>"
			if data, err := os.ReadFile(gitPath); err == nil {
				line := strings.TrimSpace(string(data))
				if strings.HasPrefix(line, "gitdir:") {
					gd := strings.TrimSpace(strings.TrimPrefix(line, "gitdir:"))
					if !filepath.IsAbs(gd) && !hasWindowsDrivePrefix(gd) {
						gd = filepath.Clean(filepath.Join(cur, gd))
					}
					gdSlash := strings.ReplaceAll(gd, `\`, "/")
					if idx := strings.Index(strings.ToLower(gdSlash), "/.git/"); idx > 0 {
						return path.Base(gdSlash[:idx]), true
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
	// Normalize Windows drive-encoded prefix ("C--Users-sin-...") to POSIX form ("-Users-sin-...").
	if IsWindowsEncodedClaudeDir(encoded) {
		encoded = "-" + encoded[3:]
	}

	lower := strings.ToLower(encoded)
	if idx := strings.Index(lower, "--orca-bots-"); idx >= 0 {
		slug := encoded[idx+len("--orca-bots-"):]
		if dash := strings.IndexByte(slug, '-'); dash > 0 {
			slug = slug[:dash]
		}
		slug = strings.TrimSpace(slug)
		if slug != "" {
			home, _ := os.UserHomeDir()
			if home != "" {
				return formatOrcaBotName(filepath.Join(home, ".orca", "bots", slug), slug)
			}
			return "Orca · " + slug
		}
		return OtherProjectName
	}
	if strings.Contains(lower, "--t3-scratch-") ||
		strings.Contains(lower, "scratch-workspaces") ||
		strings.Contains(lower, "-appdata-local-temp") {
		return OtherProjectName
	}

	// Strip "--claude-worktrees-..." suffix first.
	if idx := strings.Index(lower, "--claude-worktrees-"); idx > 0 {
		encoded = encoded[:idx]
		lower = lower[:idx]
	}

	// Match "-Documents-Project-<Org>-<Repo>" (preserving hyphens in <Repo>).
	if idx := strings.Index(lower, "-documents-project-"); idx >= 0 {
		rest := encoded[idx+len("-documents-project-"):]
		if dash := strings.IndexByte(rest, '-'); dash > 0 && dash+1 < len(rest) {
			return rest[dash+1:]
		}
		if rest != "" {
			return rest
		}
	}

	// Match common Windows/Unix "-Projects-<Repo>" folder layout (e.g. "C--Users-sin-Projects-koku").
	if idx := strings.Index(lower, "-projects-"); idx >= 0 {
		rest := encoded[idx+len("-projects-"):]
		if rest != "" {
			return rest
		}
	}

	// Home directory only: "-Users-<user>" or "C--Users-<user>"
	trimmed := strings.TrimPrefix(encoded, "-")
	segs := strings.Split(trimmed, "-")
	if len(segs) <= 2 && len(segs) > 0 && (strings.EqualFold(segs[0], "Users") || strings.EqualFold(segs[0], "home")) {
		return OtherProjectName
	}
	for i := len(segs) - 1; i >= 0; i-- {
		if segs[i] != "" && !isGenericContainer(segs[i]) {
			return segs[i]
		}
	}
	return OtherProjectName
}
