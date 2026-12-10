// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func (w *world) direct(args ...string) (string, error) {
	w.t.Helper()
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(w.bridge)
	var out bytes.Buffer
	err := cmdDirect(args, &out)
	return out.String(), err
}

// codeFolder is a code folder outside the bridge that no run holds.
func (w *world) codeFolder(name string) string {
	w.t.Helper()
	dir := filepath.Join(filepath.Dir(w.bridge), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		w.t.Fatal(err)
	}
	return dir
}

// openDirect asks for a direct edit, shows it at a Stop and answers go.
func (w *world) openDirect(folder string) {
	w.t.Helper()
	if _, err := w.direct("ask", folder, "fix the typo"); err != nil {
		w.t.Fatal(err)
	}
	w.replyStop("I want to edit "+folder, false)
	if ctx := w.say("go"); !strings.Contains(ctx, "guard is open") {
		w.t.Fatalf("go did not open the guard: %q", ctx)
	}
}

func TestDirectEditLifecycle(t *testing.T) {
	w, _ := newGuardWorld(t)
	code := w.codeFolder("code")
	file := filepath.Join(code, "main.go")
	w.expectEdit("", "", file, true)
	if _, err := w.direct("ask", code, "fix the typo"); err != nil {
		t.Fatal(err)
	}
	w.expectEdit("", "", file, true)
	w.replyStop("shown", false)
	w.expectEdit("", "", file, true)
	if ctx := w.say("go"); !strings.Contains(ctx, "guard is open") || !strings.Contains(ctx, "ensign direct close") {
		t.Fatalf("go: %q", ctx)
	}
	w.expectEdit("", "", file, false)
	w.expectEdit("", "", filepath.Join(code, "sub", "new.go"), false)
	w.expectEdit("", "", filepath.Join(filepath.Dir(code), "elsewhere.go"), true)
	w.expectEdit("a1", "coder", file, true)
	if _, why := w.tryEdit("", "", filepath.Join(filepath.Dir(code), "elsewhere.go")); !strings.Contains(why, "ensign help direct") {
		t.Errorf("the refusal points at the topic: %s", why)
	}
	w2 := *w
	w2.sid = "s2"
	w2.expectEdit("", "", file, true)

	w.replyStop("done", false)
	w.expectEdit("", "", file, true)

	w.openDirect(code)
	w.say("something else")
	w.expectEdit("", "", file, true)

	w.openDirect(code)
	out, err := w.direct("close")
	if err != nil || !strings.Contains(out, "closed the direct edit") {
		t.Fatalf("close: %q %v", out, err)
	}
	w.expectEdit("", "", file, true)
	if out, _ := w.direct("close"); !strings.Contains(out, "no direct edit") {
		t.Errorf("close with none: %q", out)
	}
	if _, err := w.direct("ask", code, "again"); err != nil {
		t.Fatal(err)
	}
	if out, _ := w.direct("close"); !strings.Contains(out, "dropped the pending request") {
		t.Errorf("close of a pending request: %q", out)
	}
}

func TestDirectGoNeedsAShownRequest(t *testing.T) {
	w, _ := newGuardWorld(t)
	code := w.codeFolder("code")
	file := filepath.Join(code, "main.go")
	w.direct("ask", code, "fix the typo")
	if ctx := w.say("go"); !strings.Contains(ctx, "not shown") {
		t.Errorf("go before the Stop: %q", ctx)
	}
	w.expectEdit("", "", file, true)
	w.replyStop("shown", false)
	w.expectEdit("", "", file, true)
	if _, err := os.Stat(directPath(w.bridge, w.sid)); err == nil {
		t.Error("the unshown request must be voided")
	}

	w.direct("ask", code, "fix the typo")
	w.replyStop("shown", false)
	if ctx := w.say("yes"); !strings.Contains(ctx, "not approved") {
		t.Errorf("a reply other than go: %q", ctx)
	}
	w.replyStop("again", false)
	if ctx := w.say("go"); strings.Contains(ctx, "guard is open") {
		t.Errorf("go after a voided request opened the guard: %q", ctx)
	}
	w.expectEdit("", "", file, true)

	if _, err := w.direct("ask", filepath.Join(code, "missing"), "x"); err == nil {
		t.Error("the folder must exist")
	}
	if _, err := w.direct("ask", filepath.Join(code, "main.go"), "x"); err == nil {
		t.Error("the folder must be a directory")
	}
	t.Setenv("STARSHIP_SESSION", "")
	if _, err := w.direct("ask", code, "x"); err == nil || !strings.Contains(err.Error(), "STARSHIP_SESSION") {
		t.Errorf("no session: %v", err)
	}
}

func TestDirectRefusedWhereARunHolds(t *testing.T) {
	w, _ := newGuardWorld(t)
	ws := w.workspace()
	sub := filepath.Join(ws, "sub")
	os.MkdirAll(sub, 0o755)
	w.run("supernova/auth-refactor")
	if _, err := w.direct("ask", ws, "x"); err == nil || !strings.Contains(err.Error(), "waiting for go") {
		t.Errorf("ask while a run waits for go: %v", err)
	}
	w.approve()
	for _, folder := range []string{ws, sub} {
		if _, err := w.direct("ask", folder, "x"); err == nil || !strings.Contains(err.Error(), "a live run holds") {
			t.Errorf("ask in %s while a run holds it: %v", folder, err)
		}
	}

	// A folder around the held one is refused too: a shell command in it has no single target.
	parent := filepath.Dir(ws)
	if _, err := w.direct("ask", parent, "x"); err == nil || !strings.Contains(err.Error(), "a live run holds") {
		t.Errorf("ask in a folder around a held one: %v", err)
	}
	other := filepath.Join(parent, "other")
	os.MkdirAll(other, 0o755)
	w.openDirect(other)
	w.expectEdit("", "", filepath.Join(other, "a.go"), false)
	w.expectEdit("", "", filepath.Join(ws, "main.go"), true)
	w.expectEdit("", "", filepath.Join(sub, "main.go"), true)

	// A run that starts holding a folder below the open one after go is refused there only.
	held := filepath.Join(other, "held")
	os.MkdirAll(held, 0o755)
	holdingRun(t, w, "20260101-000004-held", "s2", &Snapshot{Workspace: held})
	w.expectEdit("", "", filepath.Join(other, "a.go"), false)
	if _, why := w.tryEdit("", "", filepath.Join(held, "main.go")); !strings.Contains(why, "a live run holds") {
		t.Errorf("held refusal: %s", why)
	}
}

func TestDirectRefusedWhereARunReadsOrStartsLater(t *testing.T) {
	w, _ := newGuardWorld(t)
	f := supernovaFolders{w.codeFolder("client"), w.codeFolder("server"), w.codeFolder("models")}
	holdingRun(t, w, "20260101-000001-client", "s2", f.clientSnap())
	if _, err := w.direct("ask", f.models, "x"); err == nil || !strings.Contains(err.Error(), "reads") {
		t.Errorf("ask in a folder a run only reads: %v", err)
	}
	w.openDirect(f.server)
	w.expectEdit("", "", filepath.Join(f.server, "a.go"), false)
	holdingRun(t, w, "20260101-000002-server", "s2", f.serverSnap())
	w.expectEdit("", "", filepath.Join(f.server, "a.go"), true)

	// A go sees a run that started after the ask.
	w.replyStop("done", false)
	if _, err := w.direct("ask", f.client, "x"); err == nil {
		t.Error("client is held")
	}
	other := w.codeFolder("other")
	w.direct("ask", other, "x")
	w.replyStop("shown", false)
	holdingRun(t, w, "20260101-000003-other", "s2", &Snapshot{Workspace: other})
	if ctx := w.say("go"); !strings.Contains(ctx, "not opened") {
		t.Errorf("go while a run holds the folder: %q", ctx)
	}
	w.expectEdit("", "", filepath.Join(other, "a.go"), true)
}

func TestDirectAndRunNeverWaitTogether(t *testing.T) {
	w, _ := newGuardWorld(t)
	code := w.codeFolder("code")
	w.run("supernova/auth-refactor")
	if _, err := w.direct("ask", code, "x"); err == nil || !strings.Contains(err.Error(), "waiting for go") {
		t.Errorf("ask while a run waits: %v", err)
	}

	w, _ = newGuardWorld(t)
	code = w.codeFolder("code")
	w.direct("ask", code, "x")
	w.replyStop("shown", false)
	w.run("supernova/auth-refactor")
	ctx := w.say("go")
	if !strings.Contains(ctx, "both wait for go") {
		t.Errorf("go with both waiting: %q", ctx)
	}
	for _, ri := range w.listRuns() {
		if ri.state.Status != "pending" {
			t.Errorf("the run must not be approved: %s", ri.state.Status)
		}
	}
	w.expectEdit("", "", filepath.Join(code, "a.go"), true)
	w.approve() // the voided request leaves the run waiting for its own go
}

func TestGoForARunUnchangedWithoutDirect(t *testing.T) {
	w, _ := newGuardWorld(t)
	w.run("supernova/auth-refactor")
	w.approve()
}

func TestDirectBlocksWritesAdd(t *testing.T) {
	w := writesWorld(t)
	code := w.codeFolder("code")
	w.direct("ask", code, "x")
	if _, err := w.runWrites(`{"n":1}`, "add", "--tool", wikiPost, "--summary", "Supernova test write."); err == nil || !strings.Contains(err.Error(), "direct edit") {
		t.Errorf("add while a direct request waits: %v", err)
	}
}

func TestDirectStateIsNotEditable(t *testing.T) {
	w, _ := newGuardWorld(t)
	sessions := filepath.Join(w.bridge, ".starship", "sessions")
	for _, n := range []string{w.sid + ".direct", w.sid + ".direct.lock", w.sid + ".direct.tmp", "other.direct"} {
		w.expectEdit("", "", filepath.Join(sessions, n), true)
	}
}

func TestDirectEditWindowsSpelling(t *testing.T) {
	w, _ := newGuardWorld(t)
	code := w.codeFolder("code")
	w.openDirect(code)
	// A rooted path with no drive can't be placed on Windows, open folder or not.
	in := &HookInput{SessionID: w.sid, ToolName: "Edit", ToolInput: map[string]any{"file_path": `\code\main.go`}}
	if why, _, _ := editGuard(w.bridge, in, "windows"); !strings.Contains(why, "full `C:") {
		t.Errorf("a rooted path with no drive: %q", why)
	}
}

func TestDirectEditClosedByWritesGo(t *testing.T) {
	w := writesWorld(t)
	tmp := t.TempDir()
	old := editTempFolders
	editTempFolders = func() []string { return []string{tmp} }
	t.Cleanup(func() { editTempFolders = old })
	code := w.codeFolder("code")
	file := filepath.Join(code, "main.go")
	w.openDirect(code)
	w.expectEdit("", "", file, false)
	w.addWrite(wikiPost, postA)
	if ctx := w.say("go"); !strings.Contains(ctx, "direct edit") || !strings.Contains(ctx, "is closed") {
		t.Errorf("the writes go did not report the closed edit: %q", ctx)
	}
	w.expectEdit("", "", file, true)
}

// dirtyWorkspace makes the world's workspace a git repository with one committed file.
func dirtyWorkspace(t *testing.T, w *world) string {
	t.Helper()
	ws := w.workspace()
	runGit(t, ws, "init", "-q", "-b", "main")
	write(t, filepath.Join(ws, "a.go"), "package a\n")
	runGit(t, ws, "add", "-A")
	runGit(t, ws, "commit", "-q", "-m", "base")
	return ws
}

func TestDirtyFolderCheck(t *testing.T) {
	w := newWorld(t)
	ws := w.workspace()
	if err := dirtyFolder(&Snapshot{Workspace: ws}, "", ""); err != nil {
		t.Errorf("a workspace that is not a git repository is not dirty: %v", err)
	}
	dirtyWorkspace(t, w)
	if err := dirtyFolder(&Snapshot{Workspace: ws}, "", ""); err != nil {
		t.Errorf("a clean workspace is not dirty: %v", err)
	}
	for _, n := range []string{"b.go", "c.go", "d.go", "e.go", "f.go", "g.go"} {
		write(t, filepath.Join(ws, n), "package b\n")
	}
	err := dirtyFolder(&Snapshot{Workspace: ws}, "", "")
	var d *dirtyFolderError
	if !errors.As(err, &d) || len(d.paths) != 6 {
		t.Fatalf("dirty: %v", err)
	}
	if got := err.Error(); !strings.Contains(got, ws) || !strings.Contains(got, "6 uncommitted path(s)") || !strings.Contains(got, "b.go") || strings.Contains(got, "g.go") || !strings.Contains(got, "..., ") && !strings.Contains(got, ", ...") || !strings.Contains(got, "commit, stash or discard") {
		t.Errorf("message: %q", got)
	}
}

func TestRunIsRefusedWhileTheWorkFolderIsDirty(t *testing.T) {
	w := newWorld(t)
	ws := dirtyWorkspace(t, w)
	write(t, filepath.Join(ws, "b.go"), "package b\n")
	err := w.runErr("supernova/auth-refactor")
	if err == nil || !strings.Contains(err.Error(), "b.go") || !strings.Contains(err.Error(), "commit, stash or discard") {
		t.Fatalf("ensign run should be refused naming the path: %v", err)
	}
	if runs, _ := listRuns(w.bridge); len(runs) != 0 {
		t.Errorf("a refused run creates nothing: %d runs", len(runs))
	}
	os.Remove(filepath.Join(ws, "b.go"))
	w.run("supernova/auth-refactor")
	write(t, filepath.Join(ws, "c.go"), "package c\n")
	res, _ := w.hook("UserPromptSubmit", map[string]any{"prompt": "go"})
	ctx := dig(res, "hookSpecificOutput", "additionalContext")
	if !strings.Contains(ctx, "was not started") || !strings.Contains(ctx, "c.go") || !strings.Contains(ctx, "commit, stash or discard") {
		t.Fatalf("go should be refused naming the path: %q", ctx)
	}
	if st := w.state(); st.Status != "pending" || st.Approved {
		t.Fatalf("the refused run stays pending: %+v", st)
	}
	os.Remove(filepath.Join(ws, "c.go"))
	w.approve()
}

func TestRetryIsExemptFromTheDirtyFolderRefusal(t *testing.T) {
	w := newWorld(t)
	ws := dirtyWorkspace(t, w)
	w.run("supernova/auth-refactor")
	r, err := openSessionRun(w.bridge, w.sid)
	if err != nil || r == nil {
		t.Fatalf("no run: %v", err)
	}
	r.State.RetryOf = "20260101-000000-earlier"
	if err := r.save(); err != nil {
		t.Fatal(err)
	}
	r.close()
	write(t, filepath.Join(ws, "left.go"), "package left\n")
	w.approve()
}

func TestSequenceStepWaitsWhileTheWorkFolderIsDirty(t *testing.T) {
	w := newWorld(t)
	ws := dirtyWorkspace(t, w)
	write(t, filepath.Join(ws, "b.go"), "package b\n")
	if out, err := w.seq("run", "supernova/auth-refactor"); err != nil || strings.Contains(out, "uncommitted") {
		t.Fatalf("adding the step prints no notice: %v\n%s", err, out)
	}
	res, _ := w.hook("UserPromptSubmit", map[string]any{"prompt": "go"})
	ctx := dig(res, "hookSpecificOutput", "additionalContext")
	st := w.step(1)
	if st.Status == "active" || len(st.Runs) != 1 || !strings.HasPrefix(st.Runs[0].Reason, "waiting:") || !strings.Contains(st.Runs[0].Reason, "b.go") {
		t.Fatalf("the step should wait on the dirty folder: %+v (go said %q)", st.Runs, ctx)
	}
	if got := waitingText(st, nil); !strings.Contains(got, "b.go") {
		t.Errorf("the waiting text should show it: %q", got)
	}
	os.Remove(filepath.Join(ws, "b.go"))
	if _, err := advanceSequence(w.bridge, w.sid); err != nil {
		t.Fatal(err)
	}
	if st := w.step(1); st.Status != "active" {
		t.Errorf("the step should start once the folder is clean: %+v", st)
	}
}

func TestP4TaskInsideADirtyGitRepoIsNotRefused(t *testing.T) {
	w := p4World(t, "{ kind: p4, client: supernova-ws }")
	ws := dirtyWorkspace(t, w)
	write(t, filepath.Join(ws, "b.go"), "package b\n")
	w.run("supernova/auth-refactor")
	w.approve()
}

func TestP4SequenceStepDoesNotWaitForADirtyGitRepo(t *testing.T) {
	w := p4World(t, "{ kind: p4, client: supernova-ws }")
	ws := dirtyWorkspace(t, w)
	write(t, filepath.Join(ws, "b.go"), "package b\n")
	if _, err := w.seq("run", "supernova/auth-refactor"); err != nil {
		t.Fatal(err)
	}
	w.hook("UserPromptSubmit", map[string]any{"prompt": "go"})
	if st := w.step(1); st.Status != "active" {
		t.Fatalf("the step should start: %+v", st.Runs)
	}
}

func TestSweepRemovesOldDirectFiles(t *testing.T) {
	w := writesWorld(t)
	dir := filepath.Join(w.bridge, ".starship", "sessions")
	old := filepath.Join(dir, "old.id.direct")
	oldFile(t, old, oldAge)
	young := filepath.Join(dir, "young.direct")
	write(t, young, "{}")
	dropDeadLinks(w.bridge)
	if exists(old) {
		t.Error("an old session's .direct must be swept")
	}
	if !exists(young) {
		t.Error("a young session's .direct must stay")
	}
}

func TestDirectEditWindowsCaseAndSlashes(t *testing.T) {
	w, _ := newGuardWorld(t)
	os.MkdirAll(filepath.Dir(directPath(w.bridge, w.sid)), 0o755)
	df := &directFile{Folder: `C:\Work\Code`, Work: "x", Phase: directOpen}
	if err := writeJSON(directPath(w.bridge, w.sid), df); err != nil {
		t.Fatal(err)
	}
	for target, want := range map[string]bool{`c:/work/code/Sub/main.go`: true, `c:/WORK/CODE`: true, `c:/work/codex/main.go`: false} {
		allowed, held, err := directEdit(w.bridge, w.sid, resolveEditTarget(target, "", "windows"), "windows")
		if err != nil || held != "" || allowed != want {
			t.Errorf("%s: allowed=%v held=%q err=%v, want %v", target, allowed, held, err, want)
		}
	}
}

func TestDirectVoidsApprovedWritesOnTheGoThatOpensIt(t *testing.T) {
	w := writesWorld(t)
	code := w.codeFolder("code")
	w.addWrite(wikiPost, `{"n":1}`)
	w.addWrite(wikiPost, `{"n":2}`)
	w.approveWrites()
	if denied, reason := w.callTool("", "", wikiPost, `{"n":1}`); denied {
		t.Fatalf("the first approved write must pass: %s", reason)
	}
	if _, err := w.direct("ask", code, "x"); err != nil {
		t.Fatal(err)
	}
	w.replyStop("I want to edit "+code, false)
	ctx := w.say("go")
	if !strings.Contains(ctx, "guard is open") || !strings.Contains(ctx, "voided") {
		t.Fatalf("the go that opens the guard must report the voided write: %q", ctx)
	}
	if denied, _ := w.callTool("", "", wikiPost, `{"n":2}`); !denied {
		t.Error("the approval left over from an earlier turn must be void")
	}
}

func TestDirectRefusedWhereAQueuedRunWillStart(t *testing.T) {
	w, _ := newGuardWorld(t)
	f := supernovaFolders{w.codeFolder("client"), w.codeFolder("server"), w.codeFolder("models")}
	holdingRun(t, w, "20260101-000001-client", "s2", f.clientSnap())
	st := &State{Run: "20260101-000001-client", Session: "s2", Status: "pending", Sequence: true, Dispatches: []*Dispatch{}, History: []HistoryEntry{}}
	if err := writeJSON(filepath.Join(runsDir(w.bridge), st.Run, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{f.client, f.models} {
		if _, err := w.direct("ask", folder, "x"); err == nil || !strings.Contains(err.Error(), "queued") {
			t.Errorf("ask in %s with a queued run: %v", folder, err)
		}
	}
	other := w.codeFolder("other")
	w.direct("ask", other, "x")
	w.replyStop("shown", false)
	queued := &Snapshot{Workspace: other}
	holdingRun(t, w, "20260101-000002-other", "s2", queued)
	st = &State{Run: "20260101-000002-other", Session: "s2", Status: "pending", Sequence: true, Dispatches: []*Dispatch{}, History: []HistoryEntry{}}
	if err := writeJSON(filepath.Join(runsDir(w.bridge), st.Run, "state.json"), st); err != nil {
		t.Fatal(err)
	}
	if ctx := w.say("go"); !strings.Contains(ctx, "not opened") || !strings.Contains(ctx, "queued") {
		t.Errorf("go with a queued run in the folder: %q", ctx)
	}
	w.expectEdit("", "", filepath.Join(other, "a.go"), true)
}

func TestDirectRefusedWhereALandingIs(t *testing.T) {
	w, _ := newGuardWorld(t)
	ws := w.workspace()
	src := filepath.Join(ws, "src")
	os.MkdirAll(src, 0o755)
	release := holdLanding(t, w, ws)
	if _, err := w.direct("ask", src, "x"); err == nil || !strings.Contains(err.Error(), "landing") {
		t.Errorf("ask below a landing: %v", err)
	}
	release()

	// A landing that starts after go refuses the edit, and a sibling of it stays open.
	parent := filepath.Dir(ws)
	child := filepath.Join(parent, "child")
	sibling := filepath.Join(parent, "sibling")
	os.MkdirAll(child, 0o755)
	os.MkdirAll(sibling, 0o755)
	w.openDirect(parent)
	w.expectEdit("", "", filepath.Join(child, "a.go"), false)
	holdLanding(t, w, child)
	w.expectEdit("", "", filepath.Join(child, "a.go"), true)
	w.expectEdit("", "", filepath.Join(child, "new", "deeper", "a.go"), true)
	w.expectEdit("", "", filepath.Join(sibling, "a.go"), false)

	w.openDirect(src)
	holdLanding(t, w, ws)
	w.expectEdit("", "", filepath.Join(src, "a.go"), true)
	if _, why := w.tryEdit("", "", filepath.Join(src, "new", "a.go")); !strings.Contains(why, "landing") {
		t.Errorf("landing refusal: %s", why)
	}
}

func TestDirectRefusalNamesTheFolderAsEditorSpelledIt(t *testing.T) {
	w, _ := newGuardWorld(t)
	real := w.codeFolder("code")
	link := filepath.Join(t.TempDir(), "supernova")
	if err := os.Symlink(real, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	sub := filepath.Join(link, "api")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	release := holdLanding(t, w, real)
	_, err := w.direct("ask", sub, "x")
	if err == nil || !strings.Contains(err.Error(), "the code folder "+link) {
		t.Errorf("ask below a landing should name the symlink spelling %s: %v", link, err)
	}
	release()
	if out, err := w.direct("ask", sub, "x"); err != nil || !strings.Contains(out, sub) {
		t.Fatalf("ask names the folder as given: %q %v", out, err)
	}
	w.replyStop("shown", false)
	holdLanding(t, w, real)
	ctx := w.say("go")
	if !strings.Contains(ctx, "not opened") || !strings.Contains(ctx, "the code folder "+link) || !strings.Contains(ctx, "direct edit in "+sub) {
		t.Errorf("go should name the symlink spelling: %q", ctx)
	}
}

func TestDirectWaitsThroughStatusAndHelp(t *testing.T) {
	w, _ := newGuardWorld(t)
	code := w.codeFolder("code")
	w.direct("ask", code, "x")
	w.replyStop("shown", false)
	w.hook("UserPromptSubmit", map[string]any{"prompt": "status"})
	w.hook("UserPromptSubmit", map[string]any{"prompt": "help direct"})
	if ctx := w.say("go"); !strings.Contains(ctx, "guard is open") {
		t.Errorf("go after status: %q", ctx)
	}
}

func TestDirectRefusedWhereAnUpdateIs(t *testing.T) {
	w, _ := newGuardWorld(t)
	ws := w.workspace()
	src := filepath.Join(ws, "src")
	os.MkdirAll(src, 0o755)
	release := holdUpdate(t, w, ws)
	if _, err := w.direct("ask", src, "x"); err == nil || !strings.Contains(err.Error(), "an update is under way") {
		t.Errorf("ask below an update: %v", err)
	}
	release()

	w.openDirect(src)
	holdUpdate(t, w, ws)
	w.expectEdit("", "", filepath.Join(src, "a.go"), true)
	if _, why := w.tryEdit("", "", filepath.Join(src, "new", "a.go")); !strings.Contains(why, "an update is under way") {
		t.Errorf("update refusal: %s", why)
	}
}

func TestDirectBashRecheckedWhileOpen(t *testing.T) {
	w, _ := newGuardWorld(t)
	bash := func(agent, cmd string) (bool, string) {
		t.Helper()
		in := map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
		if agent != "" {
			in["agent_id"], in["agent_type"] = agent, "coder"
		}
		res, code := w.hook("PreToolUse", in)
		if code != 0 {
			t.Fatalf("PreToolUse exited %d: %v", code, res)
		}
		return dig(res, "hookSpecificOutput", "permissionDecision") == "deny", dig(res, "hookSpecificOutput", "permissionDecisionReason")
	}
	cmds := []string{"git stash", "p4 unshelve -s 42", "cd /tmp && git checkout main"}
	ensignCmds := []string{"ensign status", "ensign direct close", `"C:\tools\ensign.exe" direct close`, ".starship/bin/ensign status"}

	// No direct request open: allowed.
	for _, c := range cmds {
		if got, why := bash("", c); got {
			t.Errorf("%s with no request open was refused: %s", c, why)
		}
	}

	code := w.codeFolder("code")
	w.openDirect(code)
	for _, c := range append(cmds, ensignCmds...) {
		if got, why := bash("", c); got {
			t.Errorf("%s in a free folder was refused: %s", c, why)
		}
	}

	holdingRun(t, w, "20260101-000001-code", "s2", &Snapshot{Workspace: code})
	for _, c := range cmds {
		if got, why := bash("", c); !got || !strings.Contains(why, "a live run holds") || !strings.Contains(why, "ensign direct close") {
			t.Errorf("%s while a run holds the folder: refused=%v %s", c, got, why)
		}
	}
	for _, c := range ensignCmds {
		if got, why := bash("", c); got {
			t.Errorf("%s while a run holds the folder was refused: %s", c, why)
		}
	}
	if got, why := bash("agent-1", "git stash"); got && strings.Contains(why, "direct edit") {
		t.Errorf("a subagent's command is not covered by the direct check: %s", why)
	}

	// A landing that starts after go refuses commands too.
	other := w.codeFolder("other")
	w.openDirect(other)
	if got, why := bash("", "git stash"); got {
		t.Errorf("free folder: %s", why)
	}
	holdLanding(t, w, other)
	if got, why := bash("", "git stash"); !got || !strings.Contains(why, "landing") {
		t.Errorf("a landing is under way: refused=%v %s", got, why)
	}
	if got, why := bash("", "ensign status"); got {
		t.Errorf("ensign status during a landing was refused: %s", why)
	}
}

func TestDirectRefusedAroundWhereARunWorksOrReads(t *testing.T) {
	w, _ := newGuardWorld(t)
	top := w.codeFolder("supernova")
	f := supernovaFolders{filepath.Join(top, "client"), filepath.Join(top, "server"), filepath.Join(top, "models")}
	for _, d := range []string{f.client, f.server, f.models} {
		os.MkdirAll(d, 0o755)
	}
	holdingRun(t, w, "20260101-000001-client", "s2", f.clientSnap())
	for _, folder := range []string{top, f.models} {
		if _, err := w.direct("ask", folder, "stash my experiment"); err == nil || !strings.Contains(err.Error(), "a live run holds") {
			t.Errorf("ask in %s around or in what a run works in or reads: %v", folder, err)
		}
	}

	// A go sees a run that started after the ask.
	solo := w.codeFolder("supernova-solo")
	sub := filepath.Join(solo, "server")
	os.MkdirAll(sub, 0o755)
	if _, err := w.direct("ask", solo, "stash my experiment"); err != nil {
		t.Fatal(err)
	}
	w.replyStop("shown", false)
	holdingRun(t, w, "20260101-000002-solo", "s2", &Snapshot{Workspace: sub})
	if ctx := w.say("go"); !strings.Contains(ctx, "not opened") {
		t.Errorf("go around a folder a run works in: %q", ctx)
	}
	other := w.codeFolder("supernova-reader")
	os.MkdirAll(filepath.Join(other, "lib"), 0o755)
	if _, err := w.direct("ask", other, "x"); err != nil {
		t.Fatal(err)
	}
	w.replyStop("shown", false)
	holdingRun(t, w, "20260101-000003-reader", "s2", &Snapshot{Workspace: top, Dependencies: []Dependency{{Location: "lib", Branch: "b", Path: filepath.Join(other, "lib"), Sides: []string{}}}})
	if ctx := w.say("go"); !strings.Contains(ctx, "not opened") {
		t.Errorf("go around a folder a run reads: %q", ctx)
	}
}

func TestDirectBashRefusedWhenARunOrLandingStartsBelow(t *testing.T) {
	w, _ := newGuardWorld(t)
	bash := func(cmd string) (bool, string) {
		t.Helper()
		res, code := w.hook("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
		if code != 0 {
			t.Fatalf("PreToolUse exited %d: %v", code, res)
		}
		return dig(res, "hookSpecificOutput", "permissionDecision") == "deny", dig(res, "hookSpecificOutput", "permissionDecisionReason")
	}
	top := w.codeFolder("supernova")
	server := filepath.Join(top, "server")
	os.MkdirAll(server, 0o755)
	w.openDirect(top)
	if got, why := bash("git stash -u"); got {
		t.Errorf("free folder: %s", why)
	}
	holdingRun(t, w, "20260101-000001-server", "s2", &Snapshot{Workspace: server})
	if got, why := bash("git stash -u"); !got || !strings.Contains(why, "a live run holds") {
		t.Errorf("a run started in a subfolder: refused=%v %s", got, why)
	}
	if got, why := bash("ensign status"); got {
		t.Errorf("ensign status was refused: %s", why)
	}
	w.expectEdit("", "", filepath.Join(top, "a.go"), false)

	other := w.codeFolder("supernova-other")
	client := filepath.Join(other, "client")
	os.MkdirAll(client, 0o755)
	w.openDirect(other)
	holdLanding(t, w, client)
	if got, why := bash("git stash -u"); !got || !strings.Contains(why, "landing") {
		t.Errorf("a landing in a subfolder: refused=%v %s", got, why)
	}
}

func TestDirectBashFailsClosedButEnsignPasses(t *testing.T) {
	w, _ := newGuardWorld(t)
	os.MkdirAll(filepath.Dir(directPath(w.bridge, w.sid)), 0o755)
	write(t, directPath(w.bridge, w.sid), "{not json")
	for cmd, want := range map[string]int{"git stash": 2, "ensign direct close": 0, "ensign status": 0} {
		_, code := w.hook("PreToolUse", map[string]any{"tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
		if code != want {
			t.Errorf("%s with unreadable state: exit %d, want %d", cmd, code, want)
		}
	}
}
