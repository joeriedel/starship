// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// newGuardWorld is newWorld with the guard's system temp folders replaced by one empty folder outside the world, so only the folder it returns is allowed as temp.
func newGuardWorld(t *testing.T) (*world, string) {
	t.Helper()
	w := newWorld(t)
	tmp := t.TempDir()
	old := editTempFolders
	editTempFolders = func() []string { return []string{tmp} }
	t.Cleanup(func() { editTempFolders = old })
	return w, tmp
}

// tryEdit sends an Edit for path and reports whether the guard refused it.
func (w *world) tryEdit(agent, agentType, path string) (bool, string) {
	w.t.Helper()
	in := map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": path}}
	if agent != "" {
		in["agent_id"], in["agent_type"] = agent, agentType
	}
	res, code := w.hook("PreToolUse", in)
	if code != 0 {
		w.t.Fatalf("PreToolUse exited %d: %v", code, res)
	}
	return dig(res, "hookSpecificOutput", "permissionDecision") == "deny", dig(res, "hookSpecificOutput", "permissionDecisionReason")
}

func (w *world) workspace() string { return filepath.Join(filepath.Dir(w.bridge), "workspace") }

func (w *world) scratch() string {
	return filepath.Join(runsDir(w.bridge), w.state().Run, "scratch")
}

func (w *world) expectEdit(agent, agentType, path string, refused bool) {
	w.t.Helper()
	got, why := w.tryEdit(agent, agentType, path)
	if got != refused {
		w.t.Errorf("%s edit of %s: refused=%v (%s), want %v", agentType, path, got, why, refused)
	}
}

func TestSessionEditFolders(t *testing.T) {
	w, tmp := newGuardWorld(t)
	extra := filepath.Join(t.TempDir(), "extra")
	os.MkdirAll(extra, 0o755)
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: "+repoRoot(t)+"\nsession-edit:\n  - "+extra+"\n  - notes\n")
	w.expectEdit("", "", filepath.Join(w.bridge, "projects/supernova/project.yaml"), false)
	w.expectEdit("", "", filepath.Join(w.bridge, "notes/new/a.md"), false)
	w.expectEdit("", "", filepath.Join(tmp, "x.txt"), false)
	w.expectEdit("", "", filepath.Join(extra, "a.txt"), false)
	why := func() string { _, why := w.tryEdit("", "", filepath.Join(w.workspace(), "main.go")); return why }()
	w.expectEdit("", "", filepath.Join(w.workspace(), "main.go"), true)
	for _, want := range []string{"starship: ", w.bridge, "Only the Edit, Write and NotebookEdit tools are checked", "failure"} {
		if !strings.Contains(why, want) {
			t.Errorf("refusal lacks %q: %s", want, why)
		}
	}
}

func TestEditGuardPathTricks(t *testing.T) {
	w, _ := newGuardWorld(t)
	base := t.TempDir()
	a, ac := filepath.Join(base, "a", "b"), filepath.Join(base, "a", "bc")
	os.MkdirAll(a, 0o755)
	os.MkdirAll(ac, 0o755)
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: "+repoRoot(t)+"\nsession-edit:\n  - "+a+"\n")
	w.expectEdit("", "", filepath.Join(a, "f"), false)
	w.expectEdit("", "", filepath.Join(ac, "f"), true)
	w.expectEdit("", "", filepath.Join(a, "..", "bc", "f"), true)
	w.expectEdit("", "", filepath.Join(a, "new", "deeper", "f"), false)

	// A link inside the bridge that points out of it does not carry the permission along.
	link := filepath.Join(w.bridge, "out")
	if err := os.Symlink(w.workspace(), link); err != nil {
		t.Skip("symlinks unavailable")
	}
	w.expectEdit("", "", filepath.Join(link, "f"), true)
	// A symlinked allowed folder matches the real path.
	alias := filepath.Join(base, "alias")
	os.Symlink(a, alias)
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: "+repoRoot(t)+"\nsession-edit:\n  - "+alias+"\n")
	w.expectEdit("", "", filepath.Join(a, "f"), false)
	w.expectEdit("", "", filepath.Join(alias, "f"), false)
}

func TestEditGuardRunAgents(t *testing.T) {
	w, tmp := newGuardWorld(t)
	lead := w.startLead()
	scratch, ws := w.scratch(), w.workspace()
	tmpFile := filepath.Join(tmp, "x")

	coder, why := w.spawn(lead, "orchestrator", "coder")
	if coder == "" {
		t.Fatal(why)
	}
	w.expectEdit(coder, "coder", filepath.Join(ws, "new", "main.go"), false)
	w.expectEdit(coder, "coder", filepath.Join(scratch, "log"), false)
	w.expectEdit(coder, "coder", tmpFile, false)
	w.expectEdit(coder, "coder", filepath.Join(w.bridge, "projects/supernova/project.yaml"), true)
	w.expectEdit(lead, "orchestrator", filepath.Join(ws, "main.go"), true)
	w.expectEdit(lead, "orchestrator", filepath.Join(scratch, "log"), false)

	if r := w.stop(coder, "coder", report("compiled"), false); r != "" {
		t.Fatal(r)
	}
	w.expectEdit(coder, "coder", filepath.Join(ws, "main.go"), true)
	reviewer, why := w.spawn(lead, "orchestrator", "reviewer")
	if reviewer == "" {
		t.Fatal(why)
	}
	w.expectEdit(reviewer, "reviewer", filepath.Join(ws, "main.go"), true)
	w.expectEdit(reviewer, "reviewer", filepath.Join(w.bridge, "bridge.yaml"), true)
	w.expectEdit(reviewer, "reviewer", filepath.Join(scratch, "notes"), false)
	w.expectEdit(reviewer, "reviewer", tmpFile, false)
}

func TestEditGuardBridgeYAML(t *testing.T) {
	w, _ := newGuardWorld(t)
	bridgeYAML := filepath.Join(w.bridge, "bridge.yaml")
	w.expectEdit("", "", bridgeYAML, false)
	lead := w.startLead()
	w.expectEdit(lead, "orchestrator", bridgeYAML, true)
	coder, why := w.spawn(lead, "orchestrator", "coder")
	if coder == "" {
		t.Fatal(why)
	}
	w.expectEdit(coder, "coder", bridgeYAML, true)

	write(t, bridgeYAML, "control-plane:\n  path: "+repoRoot(t)+"\nconnectors:\n  reader:\n    - mcp__supernova__read\n")
	installShippedRoles(t, w.bridge)
	w.expectEdit("", "", bridgeYAML, false)
	w.expectEdit("rd", "reader", bridgeYAML, true)
	w.expectEdit("sec", "secretary", bridgeYAML, true)
}

func TestEditGuardBridgeYAMLStyleReviewer(t *testing.T) {
	w, _ := newGuardWorld(t)
	w.project("use: [style-learning]\n")
	lead := w.startLead()
	coder, why := w.spawn(lead, "orchestrator", "coder")
	if coder == "" {
		t.Fatal(why)
	}
	w.stop(coder, "coder", report("compiled"), false)
	w.leaf(lead, "reviewer", "clean")
	w.leaf(lead, "reviewer", "style-findings")
	w.leaf(lead, "reviewer", "clean")
	style, why := w.spawn(lead, "orchestrator", "style-reviewer")
	if style == "" {
		t.Fatal(why)
	}
	w.expectEdit(style, "style-reviewer", filepath.Join(w.bridge, "bridge.yaml"), true)
}

func TestEditGuardBridgeYAMLDocumentation(t *testing.T) {
	w, _ := newGuardWorld(t)
	w.docsBinding(`{ paths: [docs, README.md] }`)
	lead := w.startLead()
	w.toDocs(lead)
	doc, why := w.spawn(lead, "orchestrator", "documentation")
	if doc == "" {
		t.Fatal(why)
	}
	w.expectEdit(doc, "documentation", filepath.Join(w.bridge, "bridge.yaml"), true)
}

func TestEditGuardAgentWithoutRun(t *testing.T) {
	w, tmp := newGuardWorld(t)
	w.expectEdit("ghost", "explorer", filepath.Join(w.workspace(), "main.go"), true)
	w.expectEdit("ghost", "explorer", filepath.Join(w.bridge, "bridge.yaml"), true)
	w.expectEdit("ghost", "explorer", filepath.Join(tmp, "x"), false)
}

func TestEditGuardPlatformPaths(t *testing.T) {
	cases := []struct {
		goos, p, dir string
		want         bool
	}{
		{"windows", `C:\Work\Bridge\a.md`, `c:\work\bridge`, true},
		{"windows", `\\?\C:\Work\Bridge\a.md`, `C:\work\bridge`, true},
		{"windows", `C:/Work/Bridge/a.md`, `C:\Work\Bridge`, true},
		{"windows", `D:\Work\Bridge\a.md`, `C:\Work\Bridge`, false},
		{"windows", `C:\Work\BridgeX\a.md`, `C:\Work\Bridge`, false},
		{"windows", `C:\Work\Bridge\..\Other\a`, `C:\Work\Bridge`, false},
		{"windows", `\\server\share\x\a`, `\\server\share\x`, true},
		{"darwin", `/Users/Me/Bridge/a`, `/users/me/bridge`, true},
		{"darwin", `/Users/Me/BridgeX/a`, `/users/me/bridge`, false},
		{"linux", `/Users/Me/Bridge/a`, `/users/me/bridge`, false},
		{"linux", `/a/bc`, `/a/b`, false},
		{"linux", `/a/b`, `/a/b`, true},
		{"linux", `/a/b/..foo`, `/a/b`, true},
	}
	for _, c := range cases {
		p, dir := stripExtendedPrefix(c.p, c.goos), stripExtendedPrefix(c.dir, c.goos)
		if got := pathWithin(p, dir, c.goos); got != c.want {
			t.Errorf("%s: %s within %s = %v, want %v", c.goos, c.p, c.dir, got, c.want)
		}
	}
	if got := stripExtendedPrefix(`\\?\UNC\srv\share`, "windows"); got != `\\srv\share` {
		t.Errorf("UNC prefix: %s", got)
	}
	if got := stripExtendedPrefix(`\\?\C:\a`, "linux"); got != `\\?\C:\a` {
		t.Errorf("prefix stripped off Windows: %s", got)
	}
	if tmp := systemTempFolders("windows"); len(tmp) != 1 {
		t.Errorf("windows temp folders: %v", tmp)
	}
	if tmp := systemTempFolders("darwin"); len(tmp) != 2 || tmp[1] != "/tmp" {
		t.Errorf("darwin temp folders: %v", tmp)
	}
}

func TestEditGuardEmptyWorkspaceAllowsNothing(t *testing.T) {
	if got := runCodeFolders(&RunFiles{Snap: &Snapshot{}}); len(got) != 0 {
		t.Errorf("empty workspace gave code folders %v", got)
	}
}

func TestEditGuardFolderNotYetCreatedBehindSymlink(t *testing.T) {
	w, _ := newGuardWorld(t)
	base := t.TempDir()
	real := filepath.Join(base, "real")
	os.MkdirAll(filepath.Join(real, "projects"), 0o755)
	if err := os.Symlink(real, filepath.Join(base, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	folder := filepath.Join(base, "link", "projects", "notes")
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: "+repoRoot(t)+"\nsession-edit:\n  - "+folder+"\n")
	w.expectEdit("", "", filepath.Join(folder, "a.md"), false)
	w.expectEdit("", "", filepath.Join(real, "projects", "notes", "a.md"), false)
	w.expectEdit("", "", filepath.Join(real, "projects", "other", "a.md"), true)
}

func TestEditGuardSeveralLiveRuns(t *testing.T) {
	w, _ := newGuardWorld(t)
	client, server := filepath.Join(t.TempDir(), "client"), filepath.Join(t.TempDir(), "server")
	os.MkdirAll(client, 0o755)
	os.MkdirAll(server, 0o755)
	w.liveStepRun(client, "agentA")
	w.liveStepRun(server, "agentB")
	w.expectEdit("agentA", "coder", filepath.Join(client, "main.go"), false)
	w.expectEdit("agentA", "coder", filepath.Join(server, "main.go"), true)
	w.expectEdit("agentB", "coder", filepath.Join(server, "main.go"), false)
	w.expectEdit("agentB", "coder", filepath.Join(client, "main.go"), true)
	w.expectEdit("ghost", "coder", filepath.Join(client, "main.go"), true)
	w.expectEdit("ghost", "coder", filepath.Join(server, "main.go"), true)
}

func TestStripExtendedPrefixUNCCase(t *testing.T) {
	for _, p := range []string{`\\?\unc\srv\share`, `\\?\Unc\srv\share`, `\\?\UNC\srv\share`} {
		if got := stripExtendedPrefix(p, "windows"); got != `\\srv\share` {
			t.Errorf("%s stripped to %s", p, got)
		}
		if got := stripExtendedPrefix(p, "linux"); got != p {
			t.Errorf("%s changed off Windows: %s", p, got)
		}
	}
	if got := stripExtendedPrefix(`//?/C:/x`, "windows"); got != `//?/C:/x` {
		t.Errorf("forward-slash prefix stripped: %s", got)
	}
}

var deviceSpellings = []string{`\\?\Volume{1234}\x`, `\\.\C:\x`, `//?/C:/x`, `\\?\unc\localhost\c$\x`, `\\?\GLOBALROOT\x`, `C:rel\x`, `\rooted\x`}

var writeTools = []struct{ name, key string }{{"Write", "file_path"}, {"Edit", "file_path"}, {"NotebookEdit", "notebook_path"}}

func guardInput(tool, key, p string) *HookInput {
	return &HookInput{ToolName: tool, ToolInput: map[string]any{key: p}}
}

func TestWindowsSpellingsControlPlaneAndEditGuard(t *testing.T) {
	w, _ := newGuardWorld(t)
	for _, p := range deviceSpellings {
		in := guardInput("Edit", "file_path", p)
		if why := controlPlaneEdit(w.bridge, in, "windows"); !strings.Contains(why, "full") {
			t.Errorf("controlPlaneEdit windows %s: %q", p, why)
		}
		if why, _, err := editGuard(w.bridge, in, "windows"); err != nil || !strings.Contains(why, "full") || !strings.Contains(why, "Working around the guard is a failure, not a fix.") {
			t.Errorf("editGuard windows %s: %q %v", p, why, err)
		}
		if why := controlPlaneEdit(w.bridge, in, "linux"); strings.Contains(why, "full") {
			t.Errorf("controlPlaneEdit linux %s: %q", p, why)
		}
		if why, _, _ := editGuard(w.bridge, in, "linux"); strings.Contains(why, "full `C:") {
			t.Errorf("editGuard linux %s: %q", p, why)
		}
	}
}

func TestControlPlaneEditUNCByName(t *testing.T) {
	w, _ := newGuardWorld(t)
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: /opt/supernova/ship\n")
	for _, p := range []string{
		`\\localhost\C$\work\bridge\.starship\control-plane\x`,
		`\\?\UNC\localhost\C$\work\bridge\.starship\control-plane\x`,
		`//localhost/C$/work/bridge/.starship/control-plane/x`,
		`\\LOCALHOST\C$\Work\Bridge\.STARSHIP\Control-Plane\X`,
		`\\localhost\C$\work\bridge\other\..\.starship\control-plane\x`,
		`\\localhost\C$\work\bridge\.starship.\control-plane \x`,
		`\\srv\share\supernova\ship\x`,
	} {
		if why := controlPlaneEdit(w.bridge, guardInput("Write", "file_path", p), "windows"); !strings.Contains(why, "which isn't edited") {
			t.Errorf("windows %s allowed: %q", p, why)
		}
	}
	for _, p := range []string{`\\nas\share\notes.md`, `\\?\C:\supernova\notes.md`, `C:\supernova\notes.md`} {
		if why := controlPlaneEdit(w.bridge, guardInput("Write", "file_path", p), "windows"); why != "" {
			t.Errorf("windows %s refused: %q", p, why)
		}
	}
}

func TestWindowsLeadingSpaceSpellings(t *testing.T) {
	w, _ := newGuardWorld(t)
	for _, p := range []string{` \\?\Volume{1234}\x`, ` \\.\C:\x`} {
		in := guardInput("Write", "file_path", p)
		if why := controlPlaneEdit(w.bridge, in, "windows"); !strings.Contains(why, "full") {
			t.Errorf("controlPlaneEdit windows %q: %q", p, why)
		}
		if why, _, err := editGuard(w.bridge, in, "windows"); err != nil || !strings.Contains(why, "full") {
			t.Errorf("editGuard windows %q: %q %v", p, why, err)
		}
		if why := controlPlaneEdit(w.bridge, in, "linux"); strings.Contains(why, "full") {
			t.Errorf("controlPlaneEdit linux %q: %q", p, why)
		}
		if why, _, _ := editGuard(w.bridge, in, "linux"); strings.Contains(why, "full `C:") {
			t.Errorf("editGuard linux %q: %q", p, why)
		}
	}
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: /opt/supernova/ship\n")
	unc := ` \\localhost\C$\work\bridge\.starship\control-plane\x`
	if why := controlPlaneEdit(w.bridge, guardInput("Write", "file_path", unc), "windows"); !strings.Contains(why, "which isn't edited") {
		t.Errorf("controlPlaneEdit windows %q: %q", unc, why)
	}
	if why := controlPlaneEdit(w.bridge, guardInput("Write", "file_path", unc), "linux"); why != "" {
		t.Errorf("controlPlaneEdit linux %q: %q", unc, why)
	}
}

func TestGuardsJudgeExpandedPaths(t *testing.T) {
	w, tmp := newGuardWorld(t)
	home := filepath.Dir(w.bridge)
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	goos := runtime.GOOS
	elsewhere := filepath.Join(home, "workspace")
	sessions := filepath.Join(w.bridge, ".starship", "sessions")
	withCwd := func(p, cwd string) *HookInput {
		in := guardInput("Write", "file_path", p)
		in.Cwd = cwd
		return in
	}
	cp := func(p, cwd string) bool { return controlPlaneEdit(w.bridge, withCwd(p, cwd), goos) != "" }
	ws := func(p, cwd string) bool { return writesStateEdit(w.bridge, withCwd(p, cwd), goos) != "" }
	eg := func(p, cwd string) bool {
		why, _, err := editGuard(w.bridge, withCwd(p, cwd), goos)
		if err != nil {
			t.Fatal(err)
		}
		return why != ""
	}
	for _, c := range []struct {
		name         string
		guard        func(p, cwd string) bool
		raw, spelled string
		cwd          string
		refused      bool
	}{
		{"controlPlaneEdit", cp, filepath.Join(w.bridge, ".starship", "control-plane", "x.go"), "~/bridge/.starship/control-plane/x.go", tmp, true},
		{"controlPlaneEdit leading space", cp, filepath.Join(w.bridge, ".starship", "control-plane", "x.go"), " ~/bridge/.starship/control-plane/x.go", tmp, true},
		{"writesStateEdit .writes", ws, filepath.Join(sessions, "s1.writes"), "~/bridge/.starship/sessions/s1.writes", tmp, true},
		{"writesStateEdit .writes.lock", ws, filepath.Join(sessions, "s1.writes.lock"), "~/bridge/.starship/sessions/s1.writes.lock", tmp, true},
		{"writesStateEdit .writes.tmp", ws, filepath.Join(sessions, "s1.writes.tmp"), "~/bridge/.starship/sessions/s1.writes.tmp", tmp, true},
		{"writesStateEdit unrelated", ws, filepath.Join(w.bridge, "notes.md"), "~/bridge/notes.md", tmp, false},
		{"editGuard outside, cwd inside", eg, filepath.Join(elsewhere, "x.txt"), "~/workspace/x.txt", w.bridge, true},
		{"editGuard allowed, cwd outside", eg, filepath.Join(w.bridge, "notes.md"), "~/bridge/notes.md", elsewhere, false},
	} {
		if got := c.guard(c.spelled, c.cwd); got != c.refused {
			t.Errorf("%s: %q refused = %v, want %v", c.name, c.spelled, got, c.refused)
		}
		if got := c.guard(c.raw, c.cwd); got != c.refused {
			t.Errorf("%s: expanded %q refused = %v, want %v", c.name, c.raw, got, c.refused)
		}
	}
	if runtime.GOOS == "windows" {
		vol := filepath.VolumeName(w.bridge)
		slash := "/" + strings.ToLower(vol[:1]) + filepath.ToSlash(w.bridge[len(vol):])
		for _, tool := range writeTools {
			at := func(p, cwd string) *HookInput {
				in := guardInput(tool.name, tool.key, p)
				in.Cwd = cwd
				return in
			}
			if why := controlPlaneEdit(w.bridge, at(slash+"/.starship/control-plane/x.go", tmp), goos); !strings.Contains(why, "which isn't edited") {
				t.Errorf("%s controlPlaneEdit: a /c/ path is the control plane: %q", tool.name, why)
			}
			if why := writesStateEdit(w.bridge, at(slash+"/.starship/sessions/s1.writes", tmp), goos); !strings.Contains(why, "connector writes state, which is changed only") {
				t.Errorf("%s writesStateEdit: a /c/ path is the writes file: %q", tool.name, why)
			}
			if why, _, _ := editGuard(w.bridge, at(slash+"/../workspace/x.txt", w.bridge), goos); !strings.Contains(why, "is outside the folders") {
				t.Errorf("%s editGuard: a /c/ path outside the allowed folders is refused as outside: %q", tool.name, why)
			}
			if why, _, _ := editGuard(w.bridge, at(slash+"/notes.md", elsewhere), goos); why != "" {
				t.Errorf("%s editGuard: a /c/ path inside the bridge is allowed: %q", tool.name, why)
			}
		}
	}
}

func TestWindowsGuardsJudgeExpandedForm(t *testing.T) {
	w, _ := newGuardWorld(t)
	for _, tool := range writeTools {
		rooted := guardInput(tool.name, tool.key, `/supernova/x`)
		if why := controlPlaneEdit(w.bridge, rooted, "windows"); !strings.Contains(why, "full `C:") {
			t.Errorf("%s controlPlaneEdit windows rooted path without a drive: %q", tool.name, why)
		}
		if why := writesStateEdit(w.bridge, rooted, "windows"); !strings.Contains(why, "full `C:") {
			t.Errorf("%s writesStateEdit windows rooted path without a drive: %q", tool.name, why)
		}
		if why, _, _ := editGuard(w.bridge, rooted, "windows"); !strings.Contains(why, "full `C:") {
			t.Errorf("%s editGuard windows rooted path without a drive: %q", tool.name, why)
		}
		for _, p := range []string{`/c/supernova/x`, ` C:\supernova\x`} {
			in := guardInput(tool.name, tool.key, p)
			if why := controlPlaneEdit(w.bridge, in, "windows"); strings.Contains(why, "full `C:") {
				t.Errorf("%s controlPlaneEdit windows %q: %q", tool.name, p, why)
			}
			if why := writesStateEdit(w.bridge, in, "windows"); strings.Contains(why, "full `C:") {
				t.Errorf("%s writesStateEdit windows %q: %q", tool.name, p, why)
			}
			if why, _, err := editGuard(w.bridge, in, "windows"); err != nil || strings.Contains(why, "full `C:") {
				t.Errorf("%s editGuard windows %q: %q %v", tool.name, p, why, err)
			}
		}
	}
}

func TestReaderDownloadsFolder(t *testing.T) {
	w, tmp := declaredGuardWorld(t)
	own := filepath.Join(w.bridge, ".starship", "downloads", w.sid)
	allowed := []string{filepath.Join(own, "report.pdf"), filepath.Join(own, "a", "b.txt")}
	for _, p := range allowed {
		w.expectEdit("rd", "reader", p, false)
	}
	sep := string(filepath.Separator)
	refused := []string{
		filepath.Join(w.bridge, ".starship", "downloads", "other", "report.pdf"),
		filepath.Join(w.bridge, ".starship", "x"),
		filepath.Join(w.bridge, ".starship", "downloads", "x"),
		filepath.Join(w.bridge, ".starship", "sessions", "x"),
		filepath.Join(w.bridge, ".starship", "runs", "x"),
		own + sep + ".." + sep + "other" + sep + "x",
		own + sep + ".." + sep + ".." + sep + "x",
		own + sep + ".." + sep + ".." + sep + ".." + sep + "bridge.yaml",
		filepath.Join(w.bridge, "notes", "x"),
		filepath.Join(tmp, "x"),
	}
	for _, p := range refused {
		w.expectEdit("rd", "reader", p, true)
	}
	refusal := func() string {
		t.Helper()
		refused, why := w.tryEdit("rd", "reader", filepath.Join(w.bridge, "notes", "x"))
		if !refused {
			t.Fatal("a reader's edit of notes/x must be refused")
		}
		return why
	}
	if why := refusal(); !strings.Contains(why, own) || !strings.Contains(why, filepath.Join(w.bridge, "reader")) || !strings.Contains(why, "the only folders") {
		t.Errorf("the refusal must name both folders: %s", why)
	}

	// Every other agent type keeps what it had.
	roles, _ := filepath.Glob(filepath.Join(repoRoot(t), "roles", "*.md"))
	for _, f := range roles {
		role := strings.TrimSuffix(filepath.Base(f), ".md")
		if role == "reader" {
			continue
		}
		w.expectEdit("a1", role, filepath.Join(own, "report.pdf"), true)
	}
	w.expectEdit("a1", "general-purpose", filepath.Join(own, "report.pdf"), true)
	w.expectEdit("a1", "", filepath.Join(own, "report.pdf"), true)

	// A missing or non-plain session id grants nothing, and neither does a bridge that does not declare the reader.
	for _, sid := range []string{"", ".", "..", "a/b", `a\b`, "a:b", "a:stream", "a.", "a ", " a", "CON", "nul.txt", "a*b"} {
		old := w.sid
		w.sid = sid
		w.expectEdit("rd", "reader", filepath.Join(w.bridge, ".starship", "downloads", sid, "x"), true)
		w.expectEdit("rd", "reader", filepath.Join(w.bridge, ".starship", "downloads", "x"), true)
		w.expectEdit("rd", "reader", filepath.Join(w.bridge, "reader", "x"), false)
		w.sid = old
	}
	yaml := filepath.Join(w.bridge, "bridge.yaml")
	write(t, yaml, "control-plane:\n  path: "+repoRoot(t)+"\n")
	w.expectEdit("rd", "reader", filepath.Join(own, "report.pdf"), true)
}

func TestReaderDownloadsFolderLinks(t *testing.T) {
	w, _ := declaredGuardWorld(t)
	outside := t.TempDir()
	downloads := filepath.Join(w.bridge, ".starship", "downloads")
	own := filepath.Join(downloads, w.sid)
	if err := os.MkdirAll(downloads, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, own); err != nil {
		t.Skip("symlinks unavailable")
	}
	w.expectEdit("rd", "reader", filepath.Join(own, "x"), true)
	w.expectEdit("rd", "reader", filepath.Join(outside, "x"), true)
	os.Remove(own)

	if err := os.MkdirAll(own, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(own, "link")); err != nil {
		t.Skip("symlinks unavailable")
	}
	w.expectEdit("rd", "reader", filepath.Join(own, "link", "x"), true)
	w.expectEdit("rd", "reader", filepath.Join(own, "ok"), false)

	// A downloads folder that is a link moves the session's folder.
	os.RemoveAll(downloads)
	if err := os.Symlink(outside, downloads); err != nil {
		t.Skip("symlinks unavailable")
	}
	w.expectEdit("rd", "reader", filepath.Join(own, "x"), true)
	w.expectEdit("rd", "reader", filepath.Join(outside, w.sid, "x"), true)
}
