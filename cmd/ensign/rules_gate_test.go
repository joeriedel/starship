// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const (
	bridgeRulesText  = "Bridge rule: never name the vault."
	projectRulesText = "Project rule: supernova ships on Fridays."
)

func (w *world) writeRules(bridgeText, projectText string) {
	w.t.Helper()
	if bridgeText != "" {
		write(w.t, filepath.Join(w.bridge, "RULES.md"), bridgeText+"\n")
	}
	if projectText != "" {
		write(w.t, filepath.Join(w.bridge, "projects/supernova/RULES.md"), projectText+"\n")
	}
}

func (w *world) openSupernovaTask() {
	w.t.Helper()
	var open bytes.Buffer
	if err := openTask(w.bridge, "supernova/auth-refactor", filepath.Join(w.bridge, "projects/supernova/tasks/auth-refactor"), &open); err != nil {
		w.t.Fatal(err)
	}
}

// readRulesFiles reads the rules files as the main agent, lifting the session's gate.
func (w *world) readRulesFiles() {
	w.t.Helper()
	for _, f := range readRulesGate(w.bridge, w.sid) {
		w.readAs("", f)
	}
	if got := readRulesGate(w.bridge, w.sid); len(got) != 0 {
		w.t.Fatalf("the gate still holds %v", got)
	}
}

// dispatch is an Agent call; it returns the hook's reply, the prompt the agent gets, and whether the input was rewritten.
func (w *world) dispatch(caller, callerType, role string) (res map[string]any, prompt string, rewritten bool) {
	w.t.Helper()
	in := map[string]any{
		"tool_name":  "Agent",
		"tool_input": map[string]any{"subagent_type": role, "prompt": "do the thing", "description": "x", "run_in_background": true},
	}
	if caller != "" {
		in["agent_id"], in["agent_type"] = caller, callerType
	}
	res, code := w.hook("PreToolUse", in)
	if code != 0 {
		w.t.Fatalf("PreToolUse exited %d: %v", code, res)
	}
	spec, _ := res["hookSpecificOutput"].(map[string]any)
	updated, ok := spec["updatedInput"].(map[string]any)
	if !ok {
		return res, "", false
	}
	prompt, _ = updated["prompt"].(string)
	return res, prompt, true
}

func (w *world) spawnLead() (id, prompt string) {
	w.t.Helper()
	_, prompt, ok := w.dispatch("", "", "orchestrator")
	if !ok {
		w.t.Fatal("the lead was refused")
	}
	w.agents++
	id = fmt.Sprintf("agent%02d", w.agents)
	write(w.t, agentTranscript(w.session, id), `{"type":"user","message":{"role":"user","content":`+jsonString(prompt)+"}}\n")
	return id, prompt
}

func jsonString(s string) string {
	data, _ := json.Marshal(s)
	return string(data)
}

func wantRulesInOrder(t *testing.T, what, prompt string, wantProject bool) {
	t.Helper()
	h := strings.Index(prompt, "## Rules for every agent")
	b := strings.Index(prompt, bridgeRulesText)
	p := strings.Index(prompt, projectRulesText)
	if h < 0 || b < h {
		t.Fatalf("%s: want the heading, then the bridge's rules:\n%s", what, prompt)
	}
	if wantProject != (p >= 0) || (wantProject && p < b) {
		t.Errorf("%s: project rules present = %v, want %v, after the bridge's:\n%s", what, p >= 0, wantProject, prompt)
	}
}

func TestNoRulesFilesChangeNothing(t *testing.T) {
	w := linkedWorld(t)
	res, _, rewritten := w.dispatch("", "", "explorer")
	if rewritten || res != nil {
		t.Errorf("a dispatch with no rules files must be left as it is: %v", res)
	}
	w.openSupernovaTask()
	ctx := sessionContext(w, "startup")
	if strings.Contains(ctx, "rules      read") || len(readRulesGate(w.bridge, w.sid)) != 0 {
		t.Errorf("no rules files: no line and no gate:\n%s", ctx)
	}
	w.writeRules("  \n", "")
	write(t, filepath.Join(w.bridge, "projects/supernova/RULES.md"), "\n \n")
	if ctx := sessionContext(w, "startup"); strings.Contains(ctx, "rules      read") {
		t.Errorf("blank files count as absent:\n%s", ctx)
	}
}

func TestRunlessDispatchGetsBridgeThenProjectRules(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules(bridgeRulesText, projectRulesText)
	w.openSupernovaTask()
	w.readRulesFiles()
	res, prompt, ok := w.dispatch("", "", "explorer")
	if !ok {
		t.Fatalf("the dispatch should be rewritten: %v", res)
	}
	wantRulesInOrder(t, "session dispatch", prompt, true)
	if !strings.HasSuffix(prompt, "\n\ndo the thing") {
		t.Errorf("the original prompt should follow the rules:\n%s", prompt)
	}
	if res["hookSpecificOutput"].(map[string]any)["updatedInput"].(map[string]any)["run_in_background"] != true {
		t.Errorf("the rest of the input should be kept: %v", res)
	}
}

func TestRunlessDispatchWithNoTaskGetsOnlyTheBridgeRules(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules(bridgeRulesText, projectRulesText)
	_, prompt, ok := w.dispatch("", "", "explorer")
	if !ok {
		t.Fatal("the dispatch should be rewritten")
	}
	wantRulesInOrder(t, "no task", prompt, false)
}

func TestRunDispatchesGetTheSnapshotNotTheLiveFiles(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules(bridgeRulesText, projectRulesText)
	w.openSupernovaTask()
	w.readRulesFiles()
	w.run("supernova/auth-refactor")
	r, err := openSessionRun(w.bridge, w.sid)
	if err != nil || r == nil {
		t.Fatalf("no run: %v", err)
	}
	snapBridge, snapProject := r.Snap.BridgeRules, r.Snap.ProjectRules
	r.close()
	if snapBridge != bridgeRulesText || snapProject != projectRulesText {
		t.Fatalf("snapshot = %q, %q", snapBridge, snapProject)
	}
	w.approve()
	w.writeRules("Bridge rule: changed after the start.", "Project rule: changed after the start.")

	lead, prompt := w.spawnLead()
	wantRulesInOrder(t, "lead", prompt, true)
	if strings.Contains(prompt, "changed after the start") {
		t.Errorf("the lead got the live files:\n%s", prompt)
	}
	_, prompt, ok := w.dispatch(lead, "orchestrator", "coder")
	if !ok {
		t.Fatal("the coder was refused")
	}
	wantRulesInOrder(t, "stage", prompt, true)
	if strings.Contains(prompt, "changed after the start") || !strings.Contains(prompt, "do the thing") {
		t.Errorf("stage prompt:\n%s", prompt)
	}
	res, prompt, ok := w.dispatch(lead, "orchestrator", "explorer")
	if !ok {
		t.Fatalf("a free role should be rewritten: %v", res)
	}
	wantRulesInOrder(t, "free role", prompt, true)
	if strings.Contains(prompt, "changed after the start") {
		t.Errorf("the free role got the live files:\n%s", prompt)
	}
	if res["hookSpecificOutput"].(map[string]any)["updatedInput"].(map[string]any)["run_in_background"] != true {
		t.Errorf("a free role keeps its own run_in_background: %v", res)
	}
	_, prompt, _ = w.dispatch("", "", "explorer")
	wantRulesInOrder(t, "session free role in the run", prompt, true)
	if strings.Contains(prompt, "changed after the start") {
		t.Errorf("the session's free role got the live files:\n%s", prompt)
	}
}

func TestEveryRunDispatchGetsTheRunsListRulesWithSources(t *testing.T) {
	w := linkedWorld(t)
	root, _ := filepath.Abs("../..")
	write(t, filepath.Join(w.bridge, "bridge.yaml"), "control-plane:\n  path: "+root+"\nuse: [house]\n")
	write(t, filepath.Join(w.bridge, "extensions", "house", "extension.yaml"), "name: house\nsummary: house rules\nrules:\n  - Name tests after behaviour.\n")
	w.writeRules(bridgeRulesText, projectRulesText)
	w.openSupernovaTask()
	w.readRulesFiles()
	w.run("supernova/auth-refactor")
	w.approve()
	want := "- Name tests after behaviour. (from extension:house:"
	lead, prompt := w.spawnLead()
	if !strings.Contains(prompt, want) || strings.Contains(prompt, "## Project rules") {
		t.Errorf("lead:\n%s", prompt)
	}
	for _, role := range []string{"coder", "explorer"} {
		_, prompt, ok := w.dispatch(lead, "orchestrator", role)
		if !ok || !strings.Contains(prompt, want) || strings.Index(prompt, want) < strings.Index(prompt, projectRulesText) {
			t.Errorf("%s (rewritten %v) should get the list rules after the files:\n%s", role, ok, prompt)
		}
	}
	_, prompt, _ = w.dispatch("", "", "explorer")
	if !strings.Contains(prompt, want) {
		t.Errorf("the session's free role in the run:\n%s", prompt)
	}
}

func TestRetryKeepsTheOriginalRules(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules(bridgeRulesText, projectRulesText)
	w.run("supernova/auth-refactor")
	old, err := openRun(w.bridge, w.state().Run)
	if err != nil {
		t.Fatal(err)
	}
	defer old.close()
	w.writeRules("Bridge rule: changed after the start.", "Project rule: changed after the start.")
	wd, _ := os.Getwd()
	defer os.Chdir(wd)
	os.Chdir(w.bridge)
	var buf bytes.Buffer
	snap, err := retryRun(w.bridge, old, "it stopped", "everything", &buf)
	if err != nil {
		t.Fatal(err)
	}
	if snap.BridgeRules != bridgeRulesText || snap.ProjectRules != projectRulesText || !slices.Equal(snap.Rules, old.Snap.Rules) {
		t.Errorf("the retry's rules = %q, %q, want the original run's", snap.BridgeRules, snap.ProjectRules)
	}
}

func TestSessionStartGatesOnTheRulesFiles(t *testing.T) {
	for _, source := range []string{"startup", "resume", "compact", "clear"} {
		t.Run(source, func(t *testing.T) {
			w := linkedWorld(t)
			w.writeRules(bridgeRulesText, projectRulesText)
			ctx := w.startWithNotes(source, "")
			bridgeFile, _ := filepath.Abs(filepath.Join(w.bridge, "RULES.md"))
			projectFile, _ := filepath.Abs(filepath.Join(w.bridge, "projects/supernova/RULES.md"))
			if strings.Contains(ctx, "never name the vault") || !strings.Contains(ctx, "rules      read "+bridgeFile+" and "+projectFile+" first") {
				t.Errorf("the line should name both files and no contents:\n%s", ctx)
			}
			if got := readRulesGate(w.bridge, w.sid); len(got) != 2 {
				t.Errorf("gate = %v", got)
			}
		})
	}
}

func TestRulesGateRefusesAndReadsClearIt(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules(bridgeRulesText, projectRulesText)
	w.startWithNotes("startup", "")
	bridgeFile, _ := filepath.Abs(filepath.Join(w.bridge, "RULES.md"))
	projectFile, _ := filepath.Abs(filepath.Join(w.bridge, "projects/supernova/RULES.md"))

	res, _, _ := w.dispatch("", "", "explorer")
	reason := dig(res, "hookSpecificOutput", "permissionDecisionReason")
	if !strings.Contains(reason, bridgeFile) || !strings.Contains(reason, projectFile) {
		t.Errorf("the Agent refusal should name each file: %q", reason)
	}
	err := w.runErr("supernova/auth-refactor")
	if err == nil || !strings.Contains(err.Error(), projectFile) {
		t.Errorf("a run should be refused naming the files: %v", err)
	}

	w.readAs("agent01", bridgeFile)
	if got := readRulesGate(w.bridge, w.sid); len(got) != 2 {
		t.Errorf("a subagent's read must not clear the gate: %v", got)
	}
	w.readAs("", bridgeFile)
	if got := readRulesGate(w.bridge, w.sid); len(got) != 1 || got[0] != projectFile {
		t.Errorf("gate after the bridge file = %v", got)
	}
	if _, _, ok := w.dispatch("", "", "explorer"); ok {
		t.Error("one unread file still refuses")
	}
	w.readAs("", projectFile)
	if _, err := os.Stat(rulesGatePath(w.bridge, w.sid)); err == nil {
		t.Error("the gate file should be gone once both are read")
	}
	if _, _, ok := w.dispatch("", "", "explorer"); !ok {
		t.Error("the dispatch should go through once both are read")
	}
}

func TestTaskOpenAddsTheProjectRulesToTheGate(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules("", projectRulesText)
	var open bytes.Buffer
	if err := openTask(w.bridge, "supernova/auth-refactor", filepath.Join(w.bridge, "projects/supernova/tasks/auth-refactor"), &open); err != nil {
		t.Fatal(err)
	}
	file, _ := filepath.Abs(filepath.Join(w.bridge, "projects/supernova/RULES.md"))
	if !strings.Contains(open.String(), "rules      read "+file+" first") || strings.Contains(open.String(), "supernova ships on Fridays") {
		t.Errorf("task open should name the file:\n%s", open.String())
	}
	if got := readRulesGate(w.bridge, w.sid); len(got) != 1 || got[0] != file {
		t.Errorf("gate = %v", got)
	}
}

func TestConcurrentRulesGateClearsLeaveTheGateEmpty(t *testing.T) {
	w := linkedWorld(t)
	w.writeRules(bridgeRulesText, projectRulesText)
	bridgeFile, _ := filepath.Abs(filepath.Join(w.bridge, "RULES.md"))
	projectFile, _ := filepath.Abs(filepath.Join(w.bridge, "projects/supernova/RULES.md"))
	for i := 0; i < 50; i++ {
		writeRulesGate(w.bridge, w.sid, []string{bridgeFile, projectFile})
		var wg sync.WaitGroup
		for _, f := range []string{bridgeFile, projectFile} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				clearRulesGateOnRead(w.bridge, &HookInput{SessionID: w.sid, ToolInput: map[string]any{"file_path": f}})
			}()
		}
		wg.Wait()
		if got := readRulesGate(w.bridge, w.sid); len(got) != 0 {
			t.Fatalf("iteration %d: the gate still holds %v", i, got)
		}
	}
}
