// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// swarmBrief is a coder brief in a round of k.
func swarmBrief(i, k int) string {
	return "assignment: " + strconv.Itoa(i) + " of " + strconv.Itoa(k) + "\nEdit only file" + strconv.Itoa(i) + ".go."
}

// swarm dispatches k coders from the lead and returns their agents.
func (w *world) swarm(lead string, k int) []string {
	w.t.Helper()
	var ids []string
	for i := 1; i <= k; i++ {
		id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(i, k))
		if id == "" {
			w.t.Fatalf("assignment %d of %d refused: %s", i, k, why)
		}
		ids = append(ids, id)
	}
	return ids
}

func (w *world) finish(agent, role, outcome string) {
	w.t.Helper()
	if r := w.stop(agent, role, report(outcome), false); r != "" {
		w.t.Fatalf("%s stop was blocked: %s", role, r)
	}
}

func TestSwarmThenGatherThenReview(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	ids := w.swarm(lead, 3)
	st := w.state()
	if st.Scopes["run"].Rounds["code"] != 3 {
		t.Fatalf("round size %v", st.Scopes["run"].Rounds)
	}
	var prompts []string
	for _, id := range ids {
		data, _ := os.ReadFile(agentTranscript(w.session, id))
		prompts = append(prompts, string(data))
	}
	if !strings.Contains(prompts[1], "assignment 2 of 3 in a swarm") || !strings.Contains(prompts[1], "Do not run the compile binding") {
		t.Errorf("swarm note missing from the prompt: %s", prompts[1])
	}
	w.finish(ids[0], "coder", "compiled")
	w.finish(ids[1], "coder", "compiled")
	if st := w.state(); st.Scopes["run"].Stage != "code" {
		t.Fatalf("stage left before the last coder reported: %s", st.Scopes["run"].Stage)
	}
	w.finish(ids[2], "coder", "compiled")
	st = w.state()
	if st.Scopes["run"].Stage != "gather" || st.Spent["coder-loop"] != 1 {
		t.Fatalf("after the swarm: stage %s coder-loop %d", st.Scopes["run"].Stage, st.Spent["coder-loop"])
	}
	w.leaf(lead, "coder", "compiled")
	if st := w.state(); st.Scopes["run"].Stage != "review" || st.Spent["coder-loop"] != 1 {
		t.Fatalf("after gather: stage %s coder-loop %d", st.Scopes["run"].Stage, st.Spent["coder-loop"])
	}
}

func TestSingleCoderSkipsGather(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	id, _ := w.spawn(lead, "orchestrator", "coder")
	if data, _ := os.ReadFile(agentTranscript(w.session, id)); strings.Contains(string(data), "in a swarm") {
		t.Errorf("a single coder was given the swarm note")
	}
	w.finish(id, "coder", "compiled")
	st := w.state()
	if st.Scopes["run"].Stage != "review" || strings.Contains(strings.Join(st.Notes, "\n"), "stage gather skipped") {
		t.Fatalf("stage %s notes %v", st.Scopes["run"].Stage, st.Notes)
	}
}

func TestSwarmDispatchChecks(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	if id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(1, 6)); id != "" || !strings.Contains(why, "1 to 5") {
		t.Fatalf("k over max: %q %q", id, why)
	}
	if id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(4, 3)); id != "" || !strings.Contains(why, "out of range") {
		t.Fatalf("i over k: %q %q", id, why)
	}
	w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(1, 3))
	if id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(2, 4)); id != "" || !strings.Contains(why, "this round has 3") {
		t.Fatalf("mismatched k: %q %q", id, why)
	}
	if id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(1, 3)); id != "" || !strings.Contains(why, "already dispatched") {
		t.Fatalf("duplicate i: %q %q", id, why)
	}
	if id, why := w.spawn(lead, "orchestrator", "coder"); id != "" || !strings.Contains(why, "this round has 3") {
		t.Fatalf("no line in a round of 3: %q %q", id, why)
	}
	w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(2, 3))
	w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(3, 3))
	if id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(3, 3)); id != "" || why == "" {
		t.Fatalf("a fourth dispatch in a round of 3: %q %q", id, why)
	}
}

func TestSwarmBlockedBeatsBroken(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	ids := w.swarm(lead, 3)
	w.finish(ids[0], "coder", "compiled")
	w.finish(ids[1], "coder", "broken")
	w.finish(ids[2], "coder", "blocked")
	if st := w.state(); st.Status != "error" || !strings.Contains(st.Reason, "blocked") {
		t.Fatalf("status %s reason %s", st.Status, st.Reason)
	}
}

func TestGatherBrokenSpendsCoderLoop(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	for _, id := range w.swarm(lead, 2) {
		w.finish(id, "coder", "compiled")
	}
	w.leaf(lead, "coder", "broken")
	st := w.state()
	if st.Scopes["run"].Stage != "gather" || st.Spent["coder-loop"] != 2 {
		t.Fatalf("after a broken gather: stage %s coder-loop %d", st.Scopes["run"].Stage, st.Spent["coder-loop"])
	}
	w.leaf(lead, "coder", "broken")
	if st := w.state(); st.Status != "running" || st.Spent["coder-loop"] != 3 {
		t.Fatalf("at the limit: status %s coder-loop %d", st.Status, st.Spent["coder-loop"])
	}
	w.leaf(lead, "coder", "broken")
	if st := w.state(); st.Status != "error" || !strings.HasPrefix(st.Reason, "budget:coder-loop") {
		t.Fatalf("status %s reason %s", st.Status, st.Reason)
	}
}

func TestFindingsStartNewSwarmRound(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	for _, id := range w.swarm(lead, 3) {
		w.finish(id, "coder", "compiled")
	}
	w.leaf(lead, "coder", "compiled")
	w.leaf(lead, "reviewer", "findings")
	w.leaf(lead, "reviewer", "clean")
	w.leaf(lead, "reviewer", "clean")
	st := w.state()
	if st.Scopes["run"].Stage != "code" || st.Spent["coder-loop"] != 2 || st.Scopes["run"].Rounds["code"] != 0 {
		t.Fatalf("after findings: stage %s coder-loop %d rounds %v", st.Scopes["run"].Stage, st.Spent["coder-loop"], st.Scopes["run"].Rounds)
	}
	for _, id := range w.swarm(lead, 2) {
		w.finish(id, "coder", "compiled")
	}
	st = w.state()
	if st.Scopes["run"].Stage != "gather" || st.Scopes["run"].Rounds["code"] != 2 {
		t.Fatalf("after the second swarm: stage %s rounds %v", st.Scopes["run"].Stage, st.Scopes["run"].Rounds)
	}
}

func TestProjectOverridesSwarmMax(t *testing.T) {
	w := newWorld(t)
	pf := filepath.Join(w.bridge, "projects", "supernova", "project.yaml")
	data, _ := os.ReadFile(pf)
	write(t, pf, strings.Replace(string(data), "      - set:    { budgets.test: 2 }", "      - set:    { budgets.test: 2 }\n      - set:    { stage: code, parallel: { over: assignments, join: all, max: 2 } }", 1))
	lead := w.startLead()
	if id, why := w.spawnPrompt(lead, "orchestrator", "coder", swarmBrief(1, 3)); id != "" || !strings.Contains(why, "1 to 2") {
		t.Fatalf("k over the overridden max: %q %q", id, why)
	}
	w.swarm(lead, 2)
}

func TestValidateAssignments(t *testing.T) {
	ok := Outcomes{{Name: "a", Then: Transition{Finish: "success"}}, {Name: "e", Then: Transition{Error: "x"}}}
	for name, c := range map[string]struct {
		s    Stage
		want string
	}{
		"fine":            {Stage{Parallel: &Parallel{Over: "assignments", Join: "all", Max: 3}}, ""},
		"no max":          {Stage{Parallel: &Parallel{Over: "assignments", Join: "all"}}, "needs max"},
		"max elsewhere":   {Stage{Dimensions: []string{"x"}, Parallel: &Parallel{Over: "dimensions", Join: "all", Max: 2}}, "max can only be used"},
		"dimensions":      {Stage{Dimensions: []string{"x"}, Parallel: &Parallel{Over: "assignments", Join: "all", Max: 2}}, "dimensions cannot be used"},
		"empty":           {Stage{Parallel: &Parallel{Over: "assignments", Join: "all", Max: 2, Empty: "a"}}, "empty cannot be used"},
		"both skips":      {Stage{Skip: &StageSkip{UnlessBinding: "docs", UnlessSwarm: "s", Outcome: "a"}}, "exactly one of"},
		"swarm not found": {Stage{Skip: &StageSkip{UnlessSwarm: "nope", Outcome: "a"}}, "unless-swarm"},
	} {
		t.Run(name, func(t *testing.T) {
			s := c.s
			s.ID, s.Role, s.Outcomes = "s", "coder", ok
			got := strings.Join(validate(&Config{ControlPlane: repoRoot(t), Pipeline: &Pipeline{Stages: []*Stage{&s}}}), "\n")
			bad := strings.Contains(got, "max") || strings.Contains(got, "assignments") || strings.Contains(got, "exactly one of")
			if c.want == "" && bad || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("want %q in:\n%s", c.want, got)
			}
		})
	}
}

func TestStartGatherRunsGather(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead("--start", "gather")
	if st := w.state(); st.Scopes["run"].Stage != "gather" || strings.Contains(strings.Join(st.Notes, "\n"), "stage gather skipped") {
		t.Fatalf("--start gather should enter gather: stage %s notes %v", st.Scopes["run"].Stage, st.Notes)
	}
	if id, why := w.spawn(lead, "orchestrator", "coder"); id == "" {
		t.Fatalf("gather should dispatch a coder: %s", why)
	}
}
