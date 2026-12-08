// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

func repoRoot(t *testing.T) string {
	_, file, _, _ := runtime.Caller(0)
	return filepath.Join(filepath.Dir(file), "..", "..")
}

// newBridge runs ensign init against this repo as the control plane.
func newBridge(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "home")
	var out bytes.Buffer
	if err := cmdInit([]string{dir, "--control-plane", repoRoot(t)}, &out); err != nil {
		t.Fatalf("init: %v\n%s", err, out.String())
	}
	t.Setenv("CLAUDE_PROJECT_DIR", dir)
	return dir
}

func TestInitAndLink(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	for _, k := range []string{"GIT_AUTHOR_NAME", "GIT_COMMITTER_NAME"} {
		t.Setenv(k, "t")
	}
	for _, k := range []string{"GIT_AUTHOR_EMAIL", "GIT_COMMITTER_EMAIL"} {
		t.Setenv(k, "t@example.com")
	}
	b := newBridge(t)
	if status, _ := gitOut(b, "status", "--porcelain"); status != "" {
		t.Errorf("init should commit the new bridge; uncommitted: %q", status)
	}
	if changed, err := journalChanges(b); err != nil || len(changed) != 0 {
		t.Errorf("a new bridge should have no journal changes: %v", changed)
	}
	for _, f := range []string{"bridge.yaml", "CLAUDE.md", ".gitignore", ".claude/settings.json",
		".claude/agents/coder.md", ".claude/agents/orchestrator.md", ".starship/session.md", ".starship/link.yaml"} {
		if _, err := os.Stat(filepath.Join(b, f)); err != nil {
			t.Errorf("init did not create %s", f)
		}
	}
	var settings map[string]any
	data, _ := os.ReadFile(filepath.Join(b, ".claude/settings.json"))
	if err := json.Unmarshal(data, &settings); err != nil {
		t.Fatalf("settings.json is not valid JSON: %v", err)
	}
	if claude, _ := os.ReadFile(filepath.Join(b, "CLAUDE.md")); strings.Contains(string(claude), sessionImport) ||
		!strings.Contains(string(claude), "STARSHIP-READY") {
		t.Errorf("CLAUDE.md should carry the heartbeat rule and not import the manual (subagents would get it)")
	}
	if linkStale(b) {
		t.Errorf("link is stale right after init")
	}

	// A hand edit to a generated file is protected.
	coder := filepath.Join(b, ".claude/agents/coder.md")
	write(t, coder, "edited by hand\n")
	if err := link(b, false, nil); err == nil || !strings.Contains(err.Error(), "edited by hand") {
		t.Fatalf("link overwrote a hand edit: %v", err)
	}
	if err := link(b, true, nil); err != nil {
		t.Fatal(err)
	}

	// A bridge can change a role's model.
	bf, _ := os.ReadFile(filepath.Join(b, "bridge.yaml"))
	write(t, filepath.Join(b, "bridge.yaml"), string(bf)+"roles:\n  coder: { model: haiku }\n")
	if !linkStale(b) {
		t.Errorf("a role override should make link stale")
	}
	if err := link(b, false, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(coder); !strings.Contains(string(data), "model: haiku") {
		t.Errorf("model override not applied")
	}

	// A bridge role clashing with a control-plane role needs replaces.
	write(t, filepath.Join(b, "roles/coder.md"), "---\nname: coder\nmodel: sonnet\n---\nmine\n")
	if err := link(b, false, nil); err == nil || !strings.Contains(err.Error(), "replaces: coder") {
		t.Fatalf("clash not refused: %v", err)
	}
	write(t, filepath.Join(b, "roles/coder.md"), "---\nname: coder\nreplaces: coder\nmodel: sonnet\n---\nmine\n")
	if err := link(b, false, nil); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(coder); !strings.Contains(string(data), "mine") {
		t.Errorf("bridge role did not replace the control plane's")
	}
}

func TestProjectAndTask(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	ws := filepath.Join(t.TempDir(), "ws")
	os.MkdirAll(ws, 0o755)
	exec.Command("git", "-C", ws, "init", "-q", "-b", "main").Run()
	t.Setenv("STARSHIP_SESSION", "sess")
	var out bytes.Buffer
	if err := cmdTask([]string{"new", "nova/first", "--workspace", ws}, &out); err == nil {
		t.Fatalf("a task in a missing project should be refused")
	}
	if err := cmdProject([]string{"new", "nova"}, &out); err == nil {
		t.Fatalf("a project without its code's location should be refused")
	}
	if err := cmdProject([]string{"new", "nova", "--workspace", filepath.Join(ws, "missing"), "--platforms", "linux"}, &out); err == nil || !strings.Contains(err.Error(), "never guess") {
		t.Fatalf("a project whose folder doesn't exist should be refused: %v", err)
	}
	if err := cmdProject([]string{"new", "nova", "--workspace", ws, "--platforms", "linux"}, &out); err != nil {
		t.Fatal(err)
	}
	if err := cmdTask([]string{"new", "nova/first", "--branch", "feature"}, &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := workspaceFor(b, "nova", "first"); got != ws {
		t.Errorf("a new task should use the project's workspace, got %q", got)
	}
	for _, f := range []string{"projects/nova/project.yaml", "projects/nova/tasks/first/task.md"} {
		if data, _ := os.ReadFile(filepath.Join(b, f)); strings.Contains(string(data), "workspace:") {
			t.Errorf("a path on this machine doesn't belong in the committed %s:\n%s", f, data)
		}
	}
	if data, _ := os.ReadFile(filepath.Join(b, "projects/nova/tasks/first/task.md")); strings.Contains(string(data), "Progress log") {
		t.Errorf("task.md should not have a progress log:\n%s", data)
	}
	if data, err := os.ReadFile(filepath.Join(b, "projects/nova/tasks/first/history.md")); err != nil || !strings.HasPrefix(string(data), "# first: history\n\n- ") || !strings.HasSuffix(string(data), ": created.\n") {
		t.Errorf("history.md missing or wrong: %v\n%s", err, data)
	}
	other := t.TempDir()
	if err := cmdTask([]string{"new", "nova/second", "--workspace", other}, &out); err != nil {
		t.Fatal(err)
	}
	if got, _ := workspaceFor(b, "nova", "second"); got != other {
		t.Errorf("--workspace should override the project's, got %q", got)
	}
	task := filepath.Join(b, "projects/nova/tasks/first/task.md")
	data, _ := os.ReadFile(task)
	write(t, task, strings.Replace(string(data), "## Goal\n", "## Goal\n\nMake it faster.\n", 1))

	out.Reset()
	if err := cmdTask([]string{"open", "nova/first"}, &out); err != nil {
		t.Fatal(err)
	}
	o := out.String()
	if !strings.Contains(o, "the task expects branch feature") || !strings.Contains(o, "Make it faster.") {
		t.Errorf("task open output:\n%s", o)
	}
	for _, sec := range []string{"## Decisions", "## Notes"} {
		if !strings.Contains(o, sec) {
			t.Errorf("task open should print all of task.md, missing %s:\n%s", sec, o)
		}
	}
	if sessionTask(b, "sess") != "nova/first" {
		t.Errorf("task open did not record the session's task")
	}

	help := sessionWord(b, "sess", "help")
	for _, want := range []string{"Bridge: home · Project: nova · Task: first", "Getting around", "nova (2 tasks)"} {
		if !strings.Contains(help, want) {
			t.Errorf("help is missing %q:\n%s", want, help)
		}
	}
	if strings.Contains(help, "ensign") {
		t.Errorf("session help must not mention ensign:\n%s", help)
	}
	if st := sessionWord(b, "sess", "status"); !strings.Contains(st, "Make it faster.") || !strings.Contains(st, "No run") {
		t.Errorf("status:\n%s", st)
	}
	if h := sessionWord(b, "sess", "help nova"); !strings.Contains(h, "first") || !strings.Contains(h, "New.") {
		t.Errorf("help nova:\n%s", h)
	}
	if sessionWord(b, "sess", "help me with this") == "" {
		t.Logf("free-form help goes to the model")
	}
	if sessionWord(b, "sess", "please go") != "" {
		t.Errorf("only exact words are intercepted")
	}
}

func TestWorkItemIsGoalAndScope(t *testing.T) {
	body := "# t\n\n## Goal\n\nDo X.\n\n## Scope\n\nIn: a\n\n## Notes\n\n- long history\n"
	w := workItem(body)
	if !strings.Contains(w, "Do X.") || !strings.Contains(w, "In: a") || strings.Contains(w, "long history") {
		t.Fatalf("work item:\n%s", w)
	}
}

func TestControlPlaneEditsAreRefused(t *testing.T) {
	b := newBridge(t)
	tryIn := func(path, cwd string) map[string]any {
		in, _ := json.Marshal(map[string]any{"hook_event_name": "PreToolUse", "session_id": "s", "cwd": cwd,
			"tool_name": "Edit", "tool_input": map[string]any{"file_path": path}})
		var out, errb bytes.Buffer
		if code := cmdHook("PreToolUse", bytes.NewReader(in), &out, &errb); code != 0 {
			t.Fatalf("exit %d: %s", code, errb.String())
		}
		var res map[string]any
		json.Unmarshal(out.Bytes(), &res)
		return res
	}
	try := func(path string) map[string]any { return tryIn(path, "") }
	if res := try(filepath.Join(repoRoot(t), "roles/coder.md")); dig(res, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("an edit to the control plane was not refused: %v", res)
	}
	if res := try(filepath.Join(b, "projects/x/project.yaml")); res != nil {
		t.Errorf("an edit inside the bridge was refused: %v", res)
	}
	root := repoRoot(t)
	if res := try(filepath.Join(root, "..foo")); dig(res, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("an edit to a ..-named file in the control plane was not refused: %v", res)
	}
	if res := tryIn("roles/coder.md", root); dig(res, "hookSpecificOutput", "permissionDecision") != "deny" {
		t.Errorf("a relative edit from the control plane was not refused: %v", res)
	}
	if res := tryIn("projects/supernova/project.yaml", b); res != nil {
		t.Errorf("a relative edit from the bridge was refused: %v", res)
	}
}

// Starship ships its own project settings, so a bridge can work on it with nothing to
// fill in: adding it as a project gives a configuration that validates.
func TestShippedProjectSettings(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	var out bytes.Buffer
	if err := cmdProject([]string{"new", "starship", "--workspace", repoRoot(t)}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "from the code's own .starship/project.yaml") {
		t.Errorf("project new should say where the settings came from: %s", out.String())
	}
	if err := cmdTask([]string{"new", "starship/tidy"}, &out); err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig(b, "starship/tidy")
	if err != nil {
		t.Fatal(err)
	}
	if errs := validate(c); len(errs) > 0 {
		t.Fatalf("the shipped settings should validate:\n%s", strings.Join(errs, "\n"))
	}
	if !c.Bindings["test"].Plain {
		t.Errorf("starship's tests run through CI as a plain @test")
	}

	if got := c.Bindings["docs"].Paths; strings.Join(got, ",") != "README.md,SETUP.md,docs" {
		t.Errorf("starship's docs paths: %v", got)
	}
	if len(c.Rules) != 0 {
		t.Errorf("a project's top-level rules are retired: %+v", c.Rules)
	}
	if got := readRules(projectRulesFile(b, "starship")); got != "- A README.md change needs no test pass." {
		t.Errorf("starship's README rule belongs in RULES.md: %q", got)
	}
	if data, _ := os.ReadFile(filepath.Join(b, "projects", "starship", "project.yaml")); hasKey(data, "rules") {
		t.Errorf("project.yaml should not keep the shipped rules:\n%s", data)
	}
	if !strings.Contains(out.String(), "RULES.md") {
		t.Errorf("project new should say it wrote RULES.md: %s", out.String())
	}

	// A shipped file may not choose the workspace.
	ws := t.TempDir()
	write(t, filepath.Join(ws, ".starship", "project.yaml"), "workspace: /elsewhere\n")
	if err := cmdProject([]string{"new", "other", "--workspace", ws, "--platforms", "linux"}, &out); err == nil {
		t.Fatal("a shipped workspace should be refused")
	}
}

func TestProjectNewWritesShippedRulesToRulesMdAndNeverOverwrites(t *testing.T) {
	b := newBridge(t)
	shipped := "# supernova settings\nplatforms: [linux]\nrules:\n  - Keep the hull sealed.\n  # a note\n  - Log every burn.\n\n# the bindings\nbindings:\n  test: { command: ./test.sh }\nlocations: {}\n"
	ws := t.TempDir()
	write(t, filepath.Join(ws, ".starship", "project.yaml"), shipped)
	var out bytes.Buffer
	if err := cmdProject([]string{"new", "supernova", "--workspace", ws}, &out); err != nil {
		t.Fatal(err)
	}
	if got := readRules(projectRulesFile(b, "supernova")); got != "- Keep the hull sealed.\n- Log every burn." {
		t.Errorf("RULES.md = %q", got)
	}
	data, _ := os.ReadFile(filepath.Join(b, "projects", "supernova", "project.yaml"))
	if hasKey(data, "rules") || strings.Contains(string(data), "hull") || !strings.Contains(string(data), "# supernova settings") || !strings.Contains(string(data), "# the bindings\nbindings:") {
		t.Errorf("project.yaml should lose only the rules key:\n%s", data)
	}

	if lines, _, err := shippedDrift(b, "supernova", ws, ""); err != nil || len(lines) != 0 {
		t.Errorf("a fresh project should report no drift: %v %v", lines, err)
	}

	write(t, projectRulesFile(b, "other"), "Mine.\n")
	write(t, filepath.Join(ws, ".starship", "project.yaml"), shipped)
	out.Reset()
	if err := cmdProject([]string{"new", "other", "--workspace", ws}, &out); err != nil {
		t.Fatal(err)
	}
	if got := readRules(projectRulesFile(b, "other")); got != "Mine." {
		t.Errorf("an existing RULES.md must be left alone: %q", got)
	}
	if !strings.Contains(out.String(), "- Keep the hull sealed.\n- Log every burn.\n") {
		t.Errorf("the unwritten rules should be printed:\n%s", out.String())
	}
	if _, err := os.Stat(reviewedFile(b, "other")); err == nil {
		t.Errorf("rules that were only printed are not reviewed")
	}
}

func TestProjectNewNeedsPlatforms(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	ws := t.TempDir()
	var out bytes.Buffer
	err := cmdProject([]string{"new", "nova", "--workspace", ws}, &out)
	if err == nil || !strings.Contains(err.Error(), "--platforms") {
		t.Fatalf("a project without platforms should be refused, saying what to pass: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(b, "projects/nova/project.yaml")); serr == nil {
		t.Fatalf("a refused project should not be written")
	}
	if err := cmdProject([]string{"new", "nova", "--workspace", ws, "--platforms", "linux, windows"}, &out); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(b, "projects/nova/project.yaml"))
	if !strings.Contains(string(data), "platforms: [linux, windows]\n") {
		t.Errorf("the platforms should be written to project.yaml:\n%s", data)
	}

	// A code folder that ships platforms needs no flag, and a different flag is refused.
	shipped := t.TempDir()
	write(t, filepath.Join(shipped, ".starship", "project.yaml"), "platforms: [linux]\n")
	if err := cmdProject([]string{"new", "other", "--workspace", shipped, "--platforms", "macos"}, &out); err == nil {
		t.Fatal("platforms that differ from the shipped ones should be refused")
	}
	if err := cmdProject([]string{"new", "other", "--workspace", shipped}, &out); err != nil {
		t.Fatal(err)
	}

	// The same set in another order agrees with the shipped file.
	two := t.TempDir()
	write(t, filepath.Join(two, ".starship", "project.yaml"), "platforms: [linux, macos]\n")
	if err := cmdProject([]string{"new", "ordered", "--workspace", two, "--platforms", "macos,linux"}, &out); err != nil {
		t.Fatalf("the same platforms in another order should be accepted: %v", err)
	}

	// Platform names compare ignoring case and padding.
	mixed := t.TempDir()
	write(t, filepath.Join(mixed, ".starship", "project.yaml"), "platforms: [\" linux\"]\n")
	if err := cmdProject([]string{"new", "mixed", "--workspace", mixed, "--platforms", "LINUX"}, &out); err != nil {
		t.Fatalf("a padded shipped name should match whatever the case: %v", err)
	}
	lower := t.TempDir()
	write(t, filepath.Join(lower, ".starship", "project.yaml"), "platforms: [linux]\n")
	if err := cmdProject([]string{"new", "cased", "--workspace", lower, "--platforms", "Linux"}, &out); err != nil {
		t.Fatalf("a differently cased flag should match the shipped platforms: %v", err)
	}
	data, _ = os.ReadFile(filepath.Join(b, "projects/cased/project.yaml"))
	if !strings.Contains(string(data), "platforms: [linux]") {
		t.Errorf("the shipped text should be kept:\n%s", data)
	}
	if err := cmdProject([]string{"new", "twice", "--workspace", lower, "--platforms", "linux,Linux"}, &out); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("a case-only duplicate should be refused as declared twice: %v", err)
	}
	if err := cmdProject([]string{"new", "diff", "--workspace", lower, "--platforms", "macos"}, &out); err == nil || !strings.Contains(err.Error(), "differs") {
		t.Fatalf("a different platform should still differ: %v", err)
	}

	// A duplicate in the flag is refused.
	if err := cmdProject([]string{"new", "dup", "--workspace", ws, "--platforms", "linux,linux"}, &out); err == nil || !strings.Contains(err.Error(), "twice") {
		t.Fatalf("a duplicate platform should be refused: %v", err)
	}

	// A shipped file with an empty platforms: is refused, whatever the flag says.
	empty := t.TempDir()
	write(t, filepath.Join(empty, ".starship", "project.yaml"), "platforms: []\n")
	if err := cmdProject([]string{"new", "void", "--workspace", empty, "--platforms", "linux"}, &out); err == nil || !strings.Contains(err.Error(), "empty platforms") {
		t.Fatalf("an empty shipped platforms: should be refused: %v", err)
	}
	if _, serr := os.Stat(filepath.Join(b, "projects/void/project.yaml")); serr == nil {
		t.Fatalf("a refused project should not be written")
	}

	// A null platforms: is as empty as a list with nothing in it.
	for i, body := range []string{"platforms:\n", "platforms: ~\n"} {
		null := t.TempDir()
		write(t, filepath.Join(null, ".starship", "project.yaml"), body)
		name := fmt.Sprintf("null%d", i)
		if err := cmdProject([]string{"new", name, "--workspace", null, "--platforms", "linux"}, &out); err == nil || !strings.Contains(err.Error(), "empty platforms") {
			t.Fatalf("a shipped %q should be refused: %v", strings.TrimSpace(body), err)
		}
		if _, serr := os.Stat(filepath.Join(b, "projects", name, "project.yaml")); serr == nil {
			t.Fatalf("a refused project should not be written")
		}
	}

	// A shipped file without platforms keeps its content and gains the flag's platforms.
	bare := t.TempDir()
	write(t, filepath.Join(bare, ".starship", "project.yaml"), "bindings:\n  build: make\n")
	if err := cmdProject([]string{"new", "supernova", "--workspace", bare, "--platforms", "linux,macos"}, &out); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(filepath.Join(b, "projects/supernova/project.yaml"))
	if !strings.Contains(string(data), "bindings:\n  build: make\n") || !strings.Contains(string(data), "platforms: [linux, macos]\n") {
		t.Errorf("shipped content and the flag's platforms should both be written:\n%s", data)
	}
	var l Layer
	if err := yaml.Unmarshal(data, &l); err != nil || len(l.Platforms) != 2 {
		t.Errorf("the generated project.yaml should load with its platforms: %v %v", err, l.Platforms)
	}
}

func TestShippedProjectDeclaresPlatforms(t *testing.T) {
	data, err := os.ReadFile(filepath.Join(repoRoot(t), ".starship", "project.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var l Layer
	if err := yaml.Unmarshal(data, &l); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(l.Platforms, ","); got != "linux,macos,windows" {
		t.Errorf("the shipped project should declare linux, macos and windows, got %q", got)
	}
}

func TestProjectNewRefusesPlatformsInShippedLocation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	var out bytes.Buffer
	refused := func(name, shipped string) error {
		t.Helper()
		ws := t.TempDir()
		write(t, filepath.Join(ws, ".starship", "project.yaml"), shipped)
		err := cmdProject([]string{"new", name, "--workspace", ws, "--platforms", "linux"}, &out)
		if _, serr := os.Stat(filepath.Join(b, "projects", name, "project.yaml")); serr == nil && err != nil {
			t.Errorf("%s: a refused project should not be written", name)
		}
		return err
	}
	for i, value := range []string{"[linux]", "[]", "", "~"} {
		err := refused(fmt.Sprintf("loc%d", i), "platforms: [linux]\nlocations:\n  api:\n    platforms: "+value+"\n")
		if err == nil || !strings.Contains(err.Error(), `location "api": platforms: are declared once`) || !strings.Contains(err.Error(), shippedProjectFile) {
			t.Errorf("platforms: %s in a shipped location should be refused: %v", value, err)
		}
	}

	err := refused("sorted", "platforms: [linux]\nlocations:\n  web:\n    platforms: [linux]\n  api:\n    platforms: [linux]\n")
	if err == nil || !strings.Contains(err.Error(), `location "api"`) {
		t.Errorf("the first offending location in sorted order should be named: %v", err)
	}

	// A bad sibling field in one location must not hide platforms: in another.
	err = refused("sibling", "platforms: [linux]\nlocations:\n  api:\n    depends-on: nope\n  web:\n    platforms: [linux]\n")
	if err == nil || !strings.Contains(err.Error(), `location "web"`) {
		t.Errorf("a bad sibling should not hide platforms: in another location: %v", err)
	}

	// Anything else wrong in locations is left to the load, as before.
	for i, shipped := range []string{
		"platforms: [linux]\nlocations:\n  api:\n    depends-on: nope\n",
		"platforms: [linux]\nlocations: nope\n",
		"platforms: [linux]\nlocations:\n  api: {}\n",
	} {
		if err := refused(fmt.Sprintf("ok%d", i), shipped); err != nil {
			t.Errorf("%q should get through project new: %v", shipped, err)
		}
	}
}

func TestProjectNewRefusesShippedLocationDocumentation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	newBridge(t)
	var out bytes.Buffer
	for i, value := range []string{"[docs]", "[]", "", "~"} {
		ws := t.TempDir()
		write(t, filepath.Join(ws, ".starship", "project.yaml"), "platforms: [linux]\nlocations:\n  web:\n    documentation: "+value+"\n  api:\n    documentation: "+value+"\n")
		err := cmdProject([]string{"new", fmt.Sprintf("doc%d", i), "--workspace", ws, "--platforms", "linux"}, &out)
		if err == nil || !strings.Contains(err.Error(), `location "api": documentation:`) || !strings.Contains(err.Error(), shippedProjectFile) {
			t.Errorf("documentation: %s in a shipped location should be refused: %v", value, err)
		}
	}
}

func TestProjectNewRefusesShippedPlatformProblems(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	var out bytes.Buffer
	for i, tc := range []struct {
		shipped string
		flag    []string
		want    string
	}{
		{"platforms: [linux, Linux]\n", []string{"--platforms", "linux"}, "twice"},
		{"platforms: [linux, Linux]\n", nil, "twice"},
		{"platforms: [linux, \"\"]\n", nil, "empty"},
	} {
		name := fmt.Sprintf("dupe%d", i)
		ws := t.TempDir()
		write(t, filepath.Join(ws, ".starship", "project.yaml"), tc.shipped)
		err := cmdProject(append([]string{"new", name, "--workspace", ws}, tc.flag...), &out)
		if err == nil || !strings.Contains(err.Error(), tc.want) || strings.Contains(err.Error(), "differs") {
			t.Errorf("shipped %q with %v: want %q, not differs: %v", tc.shipped, tc.flag, tc.want, err)
		}
		if _, serr := os.Stat(filepath.Join(b, "projects", name, "project.yaml")); serr == nil {
			t.Errorf("%s: a refused project should not be written", name)
		}
	}
}

func TestProjectNewRefusesWindowsReservedName(t *testing.T) {
	b := newBridge(t)
	var out bytes.Buffer
	for _, name := range []string{"con", "com1"} {
		err := cmdProject([]string{"new", name, "--locations", "web", "--platforms", "linux"}, &out)
		if err == nil || !strings.Contains(err.Error(), "Windows reserves") {
			t.Errorf("project new %s: %v", name, err)
		}
		if dirHasEntry(filepath.Join(b, "projects"), name) {
			t.Errorf("project new %s created a folder", name)
		}
	}
	if err := cmdProject([]string{"new", "console", "--locations", "web", "--platforms", "linux"}, &out); err != nil {
		t.Errorf("a near miss should be accepted: %v", err)
	}
}

func TestProjectNewRefusesWindowsReservedShippedLocation(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	var out bytes.Buffer
	ws := t.TempDir()
	write(t, filepath.Join(ws, ".starship", "project.yaml"), "platforms: [linux]\nlocations:\n  web: {}\n  aux: {}\n")
	err := cmdProject([]string{"new", "supernova", "--workspace", ws, "--platforms", "linux"}, &out)
	if err == nil || !strings.Contains(err.Error(), `location "aux": a name Windows reserves`) {
		t.Errorf("a reserved shipped location should be refused: %v", err)
	}
	if dirHasEntry(filepath.Join(b, "projects"), "supernova") {
		t.Error("a refused project should not be written")
	}
}

func TestTaskNewRefusesWindowsReservedTaskName(t *testing.T) {
	w := newWorld(t)
	w.enter()
	var out bytes.Buffer
	ws := t.TempDir()
	for _, args := range [][]string{
		{"new", "supernova/con"},
		{"new", "supernova/con", "--workspace", ws},
	} {
		err := cmdTask(args, &out)
		if err == nil || !strings.Contains(err.Error(), "Windows reserves") {
			t.Errorf("%v: %v", args, err)
		}
		if dirHasEntry(filepath.Join(w.bridge, "projects/supernova/tasks"), "con") {
			t.Errorf("%v created a task folder", args)
		}
	}
	if got, ok := loadMachine(w.bridge).Workspaces["supernova/con"]; ok {
		t.Errorf("machine.yaml should have no entry for the refused task: %q", got)
	}
}

func TestTaskLookupsAcceptWindowsReservedNames(t *testing.T) {
	w := newWorld(t)
	w.enter()
	var out bytes.Buffer
	for _, verb := range []string{"close", "open"} {
		err := cmdTask([]string{verb, "supernova/con"}, &out)
		if err != nil && (strings.Contains(err.Error(), "Windows reserves") || strings.Contains(err.Error(), "task must be")) {
			t.Errorf("task %s should pass the name check: %v", verb, err)
		}
	}
}

func TestTaskNewInReservedProjectName(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("a folder named con cannot be created on Windows")
	}
	w := noCodeWorld(t, "")
	w.enter()
	write(t, filepath.Join(w.bridge, "projects", "con", "project.yaml"), "pipeline: none\n")
	var out bytes.Buffer
	if err := cmdTask([]string{"new", "con/first", "--pipeline", "none"}, &out); err != nil {
		t.Errorf("an existing project with a reserved name should still take tasks: %v", err)
	}
}

func TestProjectNewRefusesInvalidShippedLocationName(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	b := newBridge(t)
	var out bytes.Buffer
	ws := t.TempDir()
	write(t, filepath.Join(ws, ".starship", "project.yaml"), "platforms: [linux]\nlocations:\n  web: {}\n  Client: {}\n")
	err := cmdProject([]string{"new", "supernova", "--workspace", ws, "--platforms", "linux"}, &out)
	if err == nil || !strings.Contains(err.Error(), `location "Client": name it with lower-case letters, digits and dashes`) {
		t.Errorf("an invalid shipped location name should be refused: %v", err)
	}
	if dirHasEntry(filepath.Join(b, "projects"), "supernova") {
		t.Error("a refused project should not be written")
	}
}

func TestProjectNewRefusesADoubleDashName(t *testing.T) {
	b := newBridge(t)
	var out bytes.Buffer
	err := cmdProject([]string{"new", "super--nova", "--locations", "web", "--platforms", "linux"}, &out)
	if err == nil || !strings.Contains(err.Error(), "double dash") {
		t.Errorf("a double dash should be refused: %v", err)
	}
	if dirHasEntry(filepath.Join(b, "projects"), "super--nova") {
		t.Error("a refused project should not be written")
	}
	if err := cmdProject([]string{"new", "super-nova", "--locations", "web", "--platforms", "linux"}, &out); err != nil {
		t.Errorf("a single dash should be accepted: %v", err)
	}
}
