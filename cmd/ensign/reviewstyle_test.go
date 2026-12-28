// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// reviewBranch spawns the next review branch and stops it with the report; it returns the stop's refusal.
func (w *world) reviewBranch(lead, message string) (id, refusal string) {
	w.t.Helper()
	id, why := w.spawn(lead, "orchestrator", "reviewer")
	if id == "" {
		w.t.Fatalf("spawning a reviewer was refused: %s", why)
	}
	return id, w.stop(id, "reviewer", message, false)
}

func TestReviewJoinFindingsBeatStyleFindings(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	w.leaf(lead, "coder", "compiled")
	w.reviewBranch(lead, report("findings"))
	w.reviewBranch(lead, report("style-findings"))
	w.reviewBranch(lead, report("clean"))
	st := w.state()
	if st.Scopes["run"].Stage != "code" || st.Spent["coder-loop"] != 2 {
		t.Fatalf("findings with style-findings: stage %s coder-loop %d", st.Scopes["run"].Stage, st.Spent["coder-loop"])
	}
}

func TestReviewStyleFindingsOnlyGoToStyleApplyWithoutSpend(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	w.leaf(lead, "coder", "compiled")
	w.reviewBranch(lead, report("clean"))
	w.reviewBranch(lead, report("style-findings"))
	w.reviewBranch(lead, report("clean"))
	st := w.state()
	if st.Scopes["run"].Stage != "style-apply" || st.Spent["coder-loop"] != 1 {
		t.Fatalf("style-findings only: stage %s coder-loop %d", st.Scopes["run"].Stage, st.Spent["coder-loop"])
	}
	w.leaf(lead, "style-reviewer", "done")
	if st := w.state(); st.Scopes["run"].Stage != "test" {
		t.Fatalf("after style-apply: stage %s", st.Scopes["run"].Stage)
	}
}

func TestReviewCleanSkipsStyleApply(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	w.leaf(lead, "coder", "compiled")
	for range 3 {
		w.reviewBranch(lead, report("clean"))
	}
	if st := w.state(); st.Scopes["run"].Stage != "test" {
		t.Fatalf("clean review: stage %s", st.Scopes["run"].Stage)
	}
}

func TestDimensionOutcomesRefuseAnOutcomeOutsideTheBranchsList(t *testing.T) {
	w := newWorld(t)
	lead := w.startLead()
	w.leaf(lead, "coder", "compiled")
	id, refusal := w.reviewBranch(lead, report("style-findings"))
	if !strings.Contains(refusal, "not one of this stage's outcomes") || strings.Contains(refusal, "style-findings,") {
		t.Fatalf("correctness reporting style-findings should be refused with its own outcomes: %q", refusal)
	}
	if !strings.Contains(refusal, "findings, clean") {
		t.Errorf("the instructions should list only findings and clean: %q", refusal)
	}
	if r := w.stop(id, "reviewer", report("clean"), false); r != "" {
		t.Fatalf("clean should be accepted: %s", r)
	}
	id, refusal = w.reviewBranch(lead, report("findings"))
	if !strings.Contains(refusal, "not one of this stage's outcomes") || !strings.Contains(refusal, "style-findings, clean") {
		t.Fatalf("style reporting findings should be refused: %q", refusal)
	}
}

func TestDimensionOutcomesValidation(t *testing.T) {
	ok := Outcomes{{Name: "findings", Then: Transition{Next: true}}, {Name: "clean", Then: Transition{Next: true}}}
	for name, c := range map[string]struct {
		s    Stage
		want string
	}{
		"fine":        {Stage{Dimensions: []string{"a"}, DimensionOutcomes: map[string][]string{"a": {"clean"}, "*": {"findings", "clean"}}}, ""},
		"unknown dim": {Stage{Dimensions: []string{"a"}, DimensionOutcomes: map[string][]string{"b": {"clean"}}}, ""},
		"unknown out": {Stage{Dimensions: []string{"a"}, DimensionOutcomes: map[string][]string{"a": {"nope"}}}, ""},
		"empty list":  {Stage{Dimensions: []string{"a"}, DimensionOutcomes: map[string][]string{"a": {}}}, ""},
		"assignments": {Stage{Dimensions: nil, DimensionOutcomes: map[string][]string{"a": {"clean"}}, Parallel: &Parallel{Over: "assignments", Join: "all", Max: 2}}, "dimension-outcomes can only be used"},
	} {
		t.Run(name, func(t *testing.T) {
			s := c.s
			s.ID, s.Role, s.Outcomes = "review", "reviewer", ok
			if s.Parallel == nil {
				s.Parallel = &Parallel{Over: "dimensions", Join: "all"}
			}
			got := strings.Join(validate(&Config{ControlPlane: repoRoot(t), Pipeline: &Pipeline{Stages: []*Stage{&s}}}), "\n")
			if c.want == "" && strings.Contains(got, "dimension-outcomes") || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("want %q in:\n%s", c.want, got)
			}
		})
	}
}

func TestForDimIgnoresNamesTheStageNoLongerHas(t *testing.T) {
	s := &Stage{
		Outcomes:          Outcomes{{Name: "findings"}, {Name: "clean"}},
		DimensionOutcomes: map[string][]string{"style": {"style-findings"}, "*": {"findings", "clean"}},
	}
	if got := strings.Join(s.forDim("style").Outcomes.names(), ","); got != "findings,clean" {
		t.Errorf("an entry with none of the stage's outcomes should allow them all: %s", got)
	}
	if got := strings.Join(s.forDim("correctness").Outcomes.names(), ","); got != "findings,clean" {
		t.Errorf("correctness: %s", got)
	}
}

func layerRunsValid(t *testing.T, op string) *Config {
	t.Helper()
	w := newWorld(t)
	p := filepath.Join(w.bridge, "projects/supernova/project.yaml")
	data, _ := os.ReadFile(p)
	write(t, p, strings.Replace(string(data), "      - set:    { budgets.test: 2 }", "      - "+op+"\n      - set:    { budgets.test: 2 }", 1))
	c, err := loadConfig(w.bridge, "supernova/auth-refactor")
	if err != nil {
		t.Fatal(err)
	}
	if errs := validate(c); len(errs) > 0 {
		t.Fatalf("%s: %v", op, errs)
	}
	return c
}

func TestLayerSettingReviewDimensionsStaysValid(t *testing.T) {
	c := layerRunsValid(t, "set: { stage: review, dimensions: [correctness, public] }")
	review, _, _ := c.Pipeline.find("review")
	if got := strings.Join(review.forDim("public").Outcomes.names(), ","); got != "findings,clean" {
		t.Errorf("public branch outcomes: %s", got)
	}
}

func TestLayerSettingReviewOutcomesStaysValid(t *testing.T) {
	c := layerRunsValid(t, "set: { stage: review, outcomes: { findings: { goto: code }, clean: next } }")
	review, _, _ := c.Pipeline.find("review")
	if got := strings.Join(review.forDim("correctness").Outcomes.names(), ","); got != "findings,clean" {
		t.Errorf("correctness branch outcomes: %s", got)
	}
}

func TestUnlessReportedValidation(t *testing.T) {
	ok := Outcomes{{Name: "a", Then: Transition{Finish: "success"}}}
	for name, c := range map[string]struct {
		skip *StageSkip
		want string
	}{
		"fine":  {&StageSkip{UnlessReported: "rule", Outcome: "a"}, ""},
		"both":  {&StageSkip{UnlessReported: "rule", UnlessBinding: "docs", Outcome: "a"}, "exactly one of"},
		"none":  {&StageSkip{Outcome: "a"}, "exactly one of"},
		"wrong": {&StageSkip{UnlessReported: "rule", Outcome: "nope"}, `skip outcome "nope"`},
	} {
		t.Run(name, func(t *testing.T) {
			s := Stage{ID: "s", Role: "coder", Outcomes: ok, Skip: c.skip}
			got := strings.Join(validate(&Config{ControlPlane: repoRoot(t), Pipeline: &Pipeline{Stages: []*Stage{&s}}}), "\n")
			if c.want == "" && strings.Contains(got, "skip") || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("want %q in:\n%s", c.want, got)
			}
		})
	}
}

func TestDimensionTargetedAugmentReachesOnlyItsBranch(t *testing.T) {
	w := newWorld(t)
	write(t, filepath.Join(w.bridge, "projects/supernova/styleonly.md"), "STYLE-ONLY-NOTE\n")
	write(t, filepath.Join(w.bridge, "projects/supernova/allbranches.md"), "ALL-BRANCHES-NOTE\n")
	w.project("events:\n  stage.before:review/style: [{ augment: styleonly.md }]\n  stage.before:review: [{ augment: allbranches.md }]\n")
	lead := w.startLead()
	w.leaf(lead, "coder", "compiled")
	var prompts []string
	for range 3 {
		id, why := w.spawn(lead, "orchestrator", "reviewer")
		if id == "" {
			t.Fatal(why)
		}
		prompts = append(prompts, w.promptOf(id))
	}
	for i, p := range prompts {
		if !strings.Contains(p, "ALL-BRANCHES-NOTE") {
			t.Errorf("branch %d is missing the stage-wide augment", i)
		}
		if got := strings.Contains(p, "STYLE-ONLY-NOTE"); got != (i == 1) {
			t.Errorf("branch %d: style-only augment present %v", i, got)
		}
	}
}

func TestValidEventDimensionKey(t *testing.T) {
	for ev, want := range map[string]bool{"stage.after:review/style": true, "stage.after:review/": false, "stage.before:review/style": true, "stage.before:review": true, "stage.before:review/": false, "stage.before:/style": false} {
		if got := validEvent(ev, &Pipeline{}); got != want {
			t.Errorf("validEvent(%q) = %v, want %v", ev, got, want)
		}
	}
}

func TestUnlessOutcomeValidation(t *testing.T) {
	ok := Outcomes{{Name: "a", Then: Transition{Finish: "success"}}}
	review := Outcomes{{Name: "x", Then: Transition{Next: true}}, {Name: "y", Then: Transition{Next: true}}}
	for name, c := range map[string]struct {
		skip *StageSkip
		want string
	}{
		"fine":    {&StageSkip{UnlessOutcome: &OutcomeRef{Stage: "first", Outcome: "x"}, Outcome: "a"}, ""},
		"both":    {&StageSkip{UnlessOutcome: &OutcomeRef{Stage: "first", Outcome: "x"}, UnlessReported: "rule", Outcome: "a"}, "exactly one of"},
		"unknown": {&StageSkip{UnlessOutcome: &OutcomeRef{Stage: "nope", Outcome: "x"}, Outcome: "a"}, `unless-outcome stage "nope" is not an earlier stage`},
		"later":   {&StageSkip{UnlessOutcome: &OutcomeRef{Stage: "last", Outcome: "x"}, Outcome: "a"}, `unless-outcome stage "last" is not an earlier stage`},
		"gone":    {&StageSkip{UnlessOutcome: &OutcomeRef{Stage: "first", Outcome: "z"}, Outcome: "a"}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			stages := []*Stage{
				{ID: "first", Role: "coder", Outcomes: review},
				{ID: "s", Role: "coder", Outcomes: ok, Skip: c.skip},
				{ID: "last", Role: "coder", Outcomes: ok},
			}
			got := strings.Join(validate(&Config{ControlPlane: repoRoot(t), Pipeline: &Pipeline{Stages: stages}}), "\n")
			if c.want == "" && strings.Contains(got, "unless-outcome") || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("want %q in:\n%s", c.want, got)
			}
		})
	}
}

func TestCleanReviewSkipsStyleApplyWhenTestStageIsRemoved(t *testing.T) {
	w := newWorld(t)
	w.noTestStage()
	lead := w.startLead()
	w.leaf(lead, "coder", "compiled")
	for range 3 {
		w.reviewBranch(lead, report("clean"))
	}
	st := w.state()
	if st.Scopes["run"].Stage == "style-apply" || st.Scopes["run"].Stage == "test" || st.Spent["coder-loop"] != 1 {
		t.Fatalf("clean review without a test stage: stage %s coder-loop %d", st.Scopes["run"].Stage, st.Spent["coder-loop"])
	}
}

func TestStartAtStyleApplyIsRefused(t *testing.T) {
	newWorld(t)
	var out strings.Builder
	err := cmdRun([]string{"supernova/auth-refactor", "--start", "style-apply"}, &out)
	if err == nil || !strings.Contains(err.Error(), `runs only after stage "review" ended with "style-findings"`) {
		t.Fatalf("want a refusal naming review and style-findings, got %v", err)
	}
}
