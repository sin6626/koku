package model

import (
	"os"
	"path/filepath"
	"testing"
)

func TestNormalizeProjectName(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		{"", OtherProjectName},
		{"/", OtherProjectName},
		{"/Users/sin", OtherProjectName},
		{"/private/tmp", OtherProjectName},
		{"/Users/sin/.t3/scratch/2026-11-27-foo", OtherProjectName},
		{"/Users/demo/.orca/bots/assistant", "Orca · assistant"},
		{"/Users/sin/Library/Application Support/Claude/scratch-workspaces/abc", OtherProjectName},

		// Orca worktrees collapse to repo name
		{"/Users/sin/orca/workspaces/Suzuri/suzuri-css-fix", "Suzuri"},
		{"/Users/sin/orca/workspaces/KuonShin/gardeneel", "KuonShin"},
		{"/Users/sin/orca/workspaces/SinPersonalSpace/plate-converter", "SinPersonalSpace"},

		// Claude worktrees collapse to repo name
		{"/Users/sin/Documents/Project/PlateCompany/plate/.claude/worktrees/fix-native-rest-ef8211", "plate"},
		{"/Users/sin/Documents/Project/SinProject/Ottie/.claude/worktrees/dreamy-antonelli", "Ottie"},

		// Nested subdirs under Documents/Project/<Org>/<repo>
		{"/Users/sin/Documents/Project/SinProject/Ottie/design/art/tip", "Ottie"},
		{"/Users/sin/Documents/Project/SinProject/SinPersonalSpace/.local/intro-video/cartoon/page1", "SinPersonalSpace"},
		{"/Users/sin/Documents/Project/PlateCompany/plate", "plate"},
		{"/Users/sin/Documents/Project/SinProject/koku", "koku"},

		// file:// URIs from Antigravity
		{"file:///Users/sin/Documents/Project/SinProject/CarbonTest", "CarbonTest"},
		{"file:///Users/sin/orca/workspaces/Suzuri/feature-a", "Suzuri"},
		{"file:///Users/demo/.orca/bots/assistant", "Orca · assistant"},

		// Encoded Claude project directories fallback
		{"-Users-sin", OtherProjectName},
		{"-Users-sin--t3-scratch-2026-11-27-1-0f6b4119", OtherProjectName},
		{"-Users-sin--orca-bots-helper", "Orca · helper"},
		{"-Users-sin-Documents-Project-PlateCompany-plate", "plate"},
		{"-Users-sin-Documents-Project-PlateCompany-plate--claude-worktrees-beta-workflow-fc2a31", "plate"},
		{"-Users-sin-Documents-Project-SinProject-Ottie--claude-worktrees-dreamy-563050", "Ottie"},
		{"-Users-sin-Documents-Project-SinProject-GPT4th-Opus5-5", "GPT4th-Opus5-5"},
	}

	for _, tc := range cases {
		if got := NormalizeProjectName(tc.raw); got != tc.want {
			t.Errorf("NormalizeProjectName(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}

func TestNormalizeProjectNameOrcaBotJSON(t *testing.T) {
	root := t.TempDir()
	botDir := filepath.Join(root, ".orca", "bots", "x")
	if err := os.MkdirAll(filepath.Join(botDir, "scratch"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(botDir, "bot.json"), []byte(`{"id":"1","name":"久遠真"}`), 0o644); err != nil {
		t.Fatal(err)
	}

	// Both bot root and nested scratch subdir must resolve to "Orca · 久遠真".
	if got := NormalizeProjectName("file://" + botDir); got != "Orca · 久遠真" {
		t.Fatalf("NormalizeProjectName(botDir) = %q, want %q", got, "Orca · 久遠真")
	}
	if got := NormalizeProjectName(filepath.Join(botDir, "scratch")); got != "Orca · 久遠真" {
		t.Fatalf("NormalizeProjectName(botDir/scratch) = %q, want %q", got, "Orca · 久遠真")
	}
}

func TestNormalizeProjectNameRealGitWorktree(t *testing.T) {
	root := t.TempDir()
	mainRepo := filepath.Join(root, "MyMainRepo")
	wtDir := filepath.Join(root, "custom-wt", "sub")
	if err := os.MkdirAll(filepath.Join(mainRepo, ".git", "worktrees", "feat"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(wtDir, 0o755); err != nil {
		t.Fatal(err)
	}
	gitFile := filepath.Join(root, "custom-wt", ".git")
	content := "gitdir: " + filepath.Join(mainRepo, ".git", "worktrees", "feat") + "\n"
	if err := os.WriteFile(gitFile, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}

	got, ok := resolveGitRepoName(wtDir)
	if !ok || got != "MyMainRepo" {
		t.Fatalf("resolveGitRepoName(%q) = (%q, %v), want (MyMainRepo, true)", wtDir, got, ok)
	}
}

func TestNormalizeProjectNameWindows(t *testing.T) {
	cases := []struct {
		raw  string
		want string
	}{
		// Basic Windows drive and home/temp paths
		{`C:\`, OtherProjectName},
		{`C:`, OtherProjectName},
		{`C:\Users\sin`, OtherProjectName},
		{`C:\Users\sin\AppData\Local\Temp\koku-scratch`, OtherProjectName},
		{`C:\Windows\Temp\abc`, OtherProjectName},
		{`C:\Users\sin\.t3\scratch\2026-12-01-foo`, OtherProjectName},
		{`C:\Users\sin\AppData\Roaming\Claude\scratch-workspaces\abc`, OtherProjectName},

		// Standard Windows project paths
		{`C:\Users\sin\Projects\koku`, "koku"},
		{`D:\work\my-service`, "my-service"},
		{`C:\Users\sin\Documents\Project\PlateCompany\plate`, "plate"},
		{`C:\Users\sin\Documents\Project\SinProject\koku\internal\ui`, "koku"},

		// Windows Orca worktrees, Claude worktrees, and Orca bots
		{`C:\Users\sin\orca\workspaces\Suzuri\feat-a`, "Suzuri"},
		{`C:\Users\sin\Documents\Project\PlateCompany\plate\.claude\worktrees\fix-win-1`, "plate"},
		{`C:\Users\sin\.orca\bots\x`, "Orca · x"},
		{`C:\Users\sin\.orca\bots\assistant\scratch`, "Orca · assistant"},

		// Windows file:// URIs (standard and percent-encoded drive colon)
		{`file:///C:/Users/sin/Projects/koku`, "koku"},
		{`file:///c%3A/Users/sin/orca/workspaces/Suzuri/feat-a`, "Suzuri"},
		{`file:///C:/Users/demo/.orca/bots/assistant`, "Orca · assistant"},
		{`file:///C:/Users/sin`, OtherProjectName},

		// Claude Code Windows encoded project directory names
		{`C--Users-sin-Projects-koku`, "koku"},
		{`C--Users-sin-Projects-my-cool-app`, "my-cool-app"},
		{`C--Users-sin`, OtherProjectName},
		{`C--Users-sin--orca-bots-helper`, "Orca · helper"},
		{`C--Users-sin--t3-scratch-2026-12-01-1`, OtherProjectName},
		{`C--Users-sin-Documents-Project-SinProject-koku`, "koku"},
		{`C--Users-sin-Documents-Project-PlateCompany-plate--claude-worktrees-beta-fc2a`, "plate"},
	}

	for _, tc := range cases {
		if got := NormalizeProjectName(tc.raw); got != tc.want {
			t.Errorf("NormalizeProjectName(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
}
