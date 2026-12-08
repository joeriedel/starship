// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"io"
	"path/filepath"
	"strings"
	"testing"
)

const rulesBridge = `control-plane:
  path: %s
use: [house]
rules:
  - Keep commits small.
  - Run the linter.
`

const rulesExtension = `name: house
summary: house rules
rules:
  - Name tests after behaviour.
  - Keep commits small.
`

func (w *world) declareRules(projectExtra string) {
	w.t.Helper()
	root, _ := filepath.Abs("../..")
	write(w.t, filepath.Join(w.bridge, "bridge.yaml"), strings.Replace(rulesBridge, "%s", root, 1))
	write(w.t, filepath.Join(w.bridge, "extensions", "house", "extension.yaml"), rulesExtension)
	write(w.t, filepath.Join(w.bridge, "projects", "supernova", "project.yaml"), `platforms: [linux]

bindings:
  build: { guidance: "run ./build.sh" }
  test:  { command: "./test.sh" }
  lint:  { not-applicable: "no linter in this toy project" }
`+projectExtra)
}

const projectRules = `rules:
  - "  Run the linter.  "
  - Never touch the vault.
`

func TestExtensionRulesReachTheRunAndListRulesInYAMLAreRetired(t *testing.T) {
	w := newWorld(t)
	w.declareRules(projectRules)
	w.addTask("t")
	snap, err := w.snapOf("t", runOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snap.WorkItem, "Project rules") {
		t.Errorf("rules no longer go into the work item:\n%s", snap.WorkItem)
	}
	if len(snap.Rules) != 2 || !strings.HasPrefix(snap.Rules[0].Source, "extension:house:") || !strings.HasPrefix(snap.Rules[1].Source, "extension:house:") {
		t.Errorf("only the extension's rules should remain: %+v", snap.Rules)
	}
}

func TestRulesComeFromLocationsAndNotFromTheTask(t *testing.T) {
	w := locationsWorld(t)
	project := strings.Replace(locationsProject, "  client:\n    depends-on: [models]\n", "  client:\n    depends-on: [models]\n    rules:\n      - Mock the network.\n", 1)
	write(t, filepath.Join(w.bridge, "projects", "supernova", "project.yaml"), "rules:\n  - Never touch the vault.\n"+project)
	name := locTask(t, w, "t", "client")
	write(t, filepath.Join(w.bridge, "projects", "supernova", "tasks", "t", "task.md"), "---\npipeline: coding\nlocations: [client]\nrules:\n  - Task rule.\n---\n\n## Goal\n\nDo it.\n")
	snap, err := createRun(w.bridge, runOpts{task: name}, true, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rules) != 1 || snap.Rules[0].Text != "Mock the network." || !strings.Contains(snap.Rules[0].Source, "#client:") {
		t.Errorf("rules %+v", snap.Rules)
	}
}

func TestRulesInSubtaskRunAndRetry(t *testing.T) {
	w := newWorld(t)
	w.declareRules(projectRules)
	w.subtaskTask("t", "01-a")
	snap, err := w.snapOf("t", runOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(snap.WorkItem, "## Subtask 01-a") || strings.Contains(snap.WorkItem, "Project rules") {
		t.Errorf("subtask work item:\n%s", snap.WorkItem)
	}

	w.mustSeq("run", "supernova/auth-refactor")
	w.approve()
	lead, _ := w.spawn("", "", "orchestrator")
	w.failRun(lead)
	write(w.t, filepath.Join(w.bridge, "extensions", "house", "extension.yaml"), "name: house\nsummary: house rules\nrules:\n  - Changed after the first run.\n")
	w.writeTaskFile("auth-refactor", "## Goal\n\nEdited goal.\n")
	w.retryStep("1")
	r, err := readRun(w.bridge, w.step(1).Run)
	if err != nil {
		t.Fatal(err)
	}
	wi := r.Snap.WorkItem
	if strings.Contains(wi, "Project rules") || !strings.Contains(wi, "Edited goal.") {
		t.Errorf("retry work item:\n%s", wi)
	}
	if len(r.Snap.Rules) != 2 || r.Snap.Rules[0].Text != "Name tests after behaviour." {
		t.Errorf("the retry should keep the frozen rules: %+v", r.Snap.Rules)
	}
	section := rulesSection(r.Snap.BridgeRules, r.Snap.ProjectRules, r.Snap.Rules)
	if !strings.Contains(section, "- Name tests after behaviour. (from extension:house:") || strings.Contains(section, "Changed after") {
		t.Errorf("section:\n%s", section)
	}
}

func TestEmptyProjectRulesKeyIsIgnored(t *testing.T) {
	w := newWorld(t)
	w.declareRules("rules:\n  # - Never touch the vault.\n")
	w.addTask("t")
	snap, err := w.snapOf("t", runOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(snap.Rules) != 2 {
		t.Errorf("rules %+v", snap.Rules)
	}
	if got := retiredRulesWarnings(w.bridge, "supernova"); len(got) != 1 || !strings.Contains(got[0], "bridge.yaml") {
		t.Errorf("an empty project list should not warn, the bridge's list should: %v", got)
	}
}

func TestNoRulesLeavesTheWorkItemAlone(t *testing.T) {
	w := newWorld(t)
	w.addTask("t")
	snap, err := w.snapOf("t", runOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(snap.WorkItem, "Project rules") || snap.Rules != nil {
		t.Errorf("work item:\n%s", snap.WorkItem)
	}
	out := w.run("supernova/t", "--dry-run")
	if strings.Contains(out, "\nrules\n") || strings.Contains(out, "warning") {
		t.Errorf("summary:\n%s", out)
	}
}

func TestRunSummaryShowsRuleSourcesAndRetiredListWarnings(t *testing.T) {
	w := newWorld(t)
	w.declareRules(projectRules)
	w.addTask("t")
	out := w.run("supernova/t", "--dry-run")
	for _, want := range []string{"\nrules\n", "Name tests after behaviour.   from extension:house:", "warning: bridge.yaml still has a rules: value", "RULES.md at the bridge root", "warning: projects/supernova/project.yaml still has a rules: value", "projects/supernova/RULES.md"} {
		if !strings.Contains(out, want) {
			t.Errorf("summary lacks %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "Run the linter.   from") {
		t.Errorf("a retired list's rules must not be listed:\n%s", out)
	}
}

func TestTaskOpenWarnsOfRetiredRulesLists(t *testing.T) {
	w := newWorld(t)
	w.declareRules(projectRules)
	w.addTask("t")
	var open strings.Builder
	if err := openTask(w.bridge, "supernova/t", filepath.Join(w.bridge, "projects/supernova/tasks/t"), &open); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"bridge.yaml still has a rules: value", "projects/supernova/project.yaml still has a rules: value"} {
		if !strings.Contains(open.String(), want) {
			t.Errorf("task open lacks %q:\n%s", want, open.String())
		}
	}
}

func TestRulesSectionListsRunRulesWithSources(t *testing.T) {
	got := rulesSection("Bridge text.", "", []Rule{{Text: "Keep it small.", Source: "extension:house:4"}, {Text: "Mock it.", Source: "location:x#client:9"}})
	want := "## Rules for every agent\n\nThese rules apply to every agent.\n\nBridge text.\n\n- Keep it small. (from extension:house:4)\n- Mock it. (from location:x#client:9)\n\n"
	if got != want {
		t.Errorf("section:\n%q", got)
	}
	if rulesSection("", "", nil) != "" {
		t.Errorf("no rules, no section")
	}
}
