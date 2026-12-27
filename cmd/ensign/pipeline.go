// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// machine applies pipeline transitions to a run's state.
type machine struct {
	snap *Snapshot
	st   *State
}

func (m *machine) stage(id string) *Stage {
	s, _, _ := m.snap.Pipeline.find(id)
	return s
}

// enter makes a stage the current one in its scope, spending its budget.
func (m *machine) enter(scope, id string) {
	sc := m.st.Scopes[scope]
	if sc == nil {
		sc = &ScopeState{}
		m.st.Scopes[scope] = sc
	}
	sc.Stage, sc.Branches, sc.Built = id, nil, nil
	delete(sc.Rounds, id)
	s := m.stage(id)
	if s.Spend != "" && !m.spend(s.Spend, scope, id, false) {
		return
	}
	m.st.log("enter", id, "", m.budgetLine())
	if why := skipReason(s, m.snap.Bindings, m.snap.Documentation); why != "" {
		m.st.note("stage " + id + " skipped: " + why)
		m.apply(scope, s, s.Skip.Outcome)
	} else if s.Skip != nil && s.Skip.UnlessSwarm != "" && sc.Rounds[s.Skip.UnlessSwarm] == 1 {
		m.apply(scope, s, s.Skip.Outcome)
	} else if s.Skip != nil && s.Skip.UnlessReported != "" && len(m.st.reportedSince(id, s.Skip.UnlessReported)) == 0 {
		m.apply(scope, s, s.Skip.Outcome)
	} else if s.Skip != nil && s.Skip.UnlessOutcome != nil && m.st.lastOutcome(s.Skip.UnlessOutcome.Stage) != s.Skip.UnlessOutcome.Outcome {
		m.apply(scope, s, s.Skip.Outcome)
	} else if s.Parallel != nil && s.Parallel.Empty != "" && len(s.Dimensions) == 0 {
		m.st.log("empty", id, "", "no items; takes "+s.Parallel.Empty)
		m.apply(scope, s, s.Parallel.Empty)
	}
}

// lastOutcome is the outcome the run's latest visit of stage ended with, or "" if it has none.
func (st *State) lastOutcome(stage string) string {
	for i := len(st.History) - 1; i >= 0; i-- {
		if h := st.History[i]; h.Kind == "outcome" && h.Stage == stage {
			out, _, _ := strings.Cut(h.Detail, " → ")
			return out
		}
	}
	return ""
}

// reportedSince lists the lines of a report field from dispatches that finished after the run's last finished dispatch of stage, with the dispatch each came from.
func (st *State) reportedSince(stage, field string) []reportedLine {
	last := 0
	for _, d := range st.Dispatches {
		if d.Stage == stage {
			last = max(last, d.FinishedSeq)
		}
	}
	var out []reportedLine
	for _, d := range st.Dispatches {
		if d.FinishedSeq > last {
			for _, line := range d.Fields[field] {
				out = append(out, reportedLine{d, line})
			}
		}
	}
	return out
}

type reportedLine struct {
	From *Dispatch
	Line string
}

// skipReason says why a stage with an unless-binding skip rule is not run, or "" if it runs. An unless-swarm rule depends on the run's rounds and is applied by enter.
func skipReason(s *Stage, bindings map[string]Binding, documentation string) string {
	if s.Skip == nil || s.Skip.UnlessBinding == "" {
		return ""
	}
	if s.Skip.UnlessBinding == "docs" && documentation == "off" {
		return "documentation is turned off"
	}
	if len(bindings[s.Skip.UnlessBinding].Paths) == 0 {
		return "no @" + s.Skip.UnlessBinding + " paths declared"
	}
	return ""
}

// limit is a budget's size, including anything added when an ask-user run resumed.
func (m *machine) limit(budget string) int {
	return m.snap.Pipeline.Budgets[budget] + m.st.Extra[budget]
}

// spend charges one unit of a budget on the way into a stage — by entering it, or (edge)
// by the transition leading there. If that exceeds the budget, its on-exhausted
// transition ends the run and spend reports false. An ask-user there records where to
// resume, with the spend undone so the resume can make it against the larger budget.
func (m *machine) spend(budget, scope, into string, edge bool) bool {
	m.st.Spent[budget]++
	if m.st.Spent[budget] <= m.limit(budget) {
		return true
	}
	t := m.snap.Pipeline.OnExhausted[budget]
	if !t.terminal() {
		t = Transition{Error: "budget:" + budget}
	}
	if t.AskUser != "" {
		m.st.Spent[budget]--
		m.st.Resume = &ResumePoint{Scope: scope, Stage: into, Budget: budget, EdgeSpend: edge}
	}
	why := fmt.Sprintf("%s budget exhausted (%d)", strings.ReplaceAll(budget, "-", " "), m.limit(budget))
	if t.Finish != "" && m.hasLead() {
		m.toGate("", why)
		return false
	}
	m.finish(t, why)
	return false
}

// canonicalBudget maps the old budget name loop to coder-loop; any other name is unchanged.
func canonicalBudget(name string) string {
	if name == "loop" {
		return "coder-loop"
	}
	return name
}

// canonicalizeBudgets rewrites the old budget name loop to coder-loop throughout a pipeline:
// budgets, on-exhausted, sources, and every stage and transition spend or reset.
func (p *Pipeline) canonicalizeBudgets() error {
	if _, old := p.Budgets["loop"]; old {
		if _, cur := p.Budgets["coder-loop"]; cur {
			return fmt.Errorf("budgets declare both loop and coder-loop: loop is the old name of coder-loop")
		}
	}
	if _, old := p.OnExhausted["loop"]; old {
		if _, cur := p.OnExhausted["coder-loop"]; cur {
			return fmt.Errorf("on-exhausted declares both loop and coder-loop: loop is the old name of coder-loop")
		}
	}
	if v, ok := p.Budgets["loop"]; ok {
		delete(p.Budgets, "loop")
		p.Budgets["coder-loop"] = v
	}
	if t, ok := p.OnExhausted["loop"]; ok {
		delete(p.OnExhausted, "loop")
		p.OnExhausted["coder-loop"] = t
	}
	for _, prefix := range []string{"budgets.", "on-exhausted."} {
		if v, ok := p.Sources[prefix+"loop"]; ok {
			delete(p.Sources, prefix+"loop")
			p.Sources[prefix+"coder-loop"] = v
		}
	}
	for k, t := range p.OnExhausted {
		p.OnExhausted[k] = t.canonicalBudgets()
	}
	var walk func(list []*Stage)
	walk = func(list []*Stage) {
		for _, s := range list {
			s.Spend = canonicalBudget(s.Spend)
			for i := range s.Outcomes {
				s.Outcomes[i].Then = s.Outcomes[i].Then.canonicalBudgets()
			}
			walk(s.Stages)
		}
	}
	walk(p.Stages)
	return nil
}

func (t Transition) canonicalBudgets() Transition {
	t.Spend, t.Reset = canonicalBudget(t.Spend), canonicalBudget(t.Reset)
	if t.Error == "budget:loop" {
		t.Error = "budget:coder-loop"
	}
	return t
}

func (m *machine) budgetLine() string {
	var parts []string
	for _, k := range sortedKeys(m.snap.Pipeline.Budgets) {
		parts = append(parts, fmt.Sprintf("%s %d/%d", k, m.st.Spent[k], m.limit(k)))
	}
	return strings.Join(parts, ", ")
}

// resetPosition drops where the run was: each scope's stage and branches, and the resume point.
func (st *State) resetPosition() {
	for _, sc := range st.Scopes {
		sc.Stage, sc.Branches = "", nil
	}
	st.Resume = nil
}

// hasLead reports a pipeline run by a lead, whose judgment closes the run at the gate. A lead is always the first stage: validate refuses one anywhere else.
func (m *machine) hasLead() bool { return m.snap.Pipeline.Stages[0].isLead() }

// toGate parks a passed run at the closing gate for its lead to judge.
func (m *machine) toGate(stage, why string) {
	m.st.Gate = why
	m.st.resetPosition()
	m.st.log("gate", stage, "", why)
}

// finish ends the run with a terminal transition.
func (m *machine) finish(t Transition, why string) {
	switch {
	case t.Finish != "":
		m.st.Status, m.st.Reason = "success", why
	case t.Error != "":
		m.st.Status, m.st.Reason = "error", t.Error+": "+why
	case t.AskUser != "":
		m.st.Status, m.st.Reason = "ask-user", t.AskUser
	}
	m.st.Gate = ""
	m.st.FinishedAt = time.Now().UnixNano()
	if m.st.Status != "ask-user" {
		m.st.resetPosition()
	}
	m.st.log("finish", "", "", m.st.Status+" — "+m.st.Reason)
}

// fail ends the run as an error with a reason code, e.g. "ensign" or "bad-report".
func (m *machine) fail(code, why string) { m.finish(Transition{Error: code}, why) }

// apply takes the transition for a stage's outcome.
func (m *machine) apply(scope string, s *Stage, outcome string) {
	t, _ := s.Outcomes.find(outcome)
	m.st.log("outcome", s.ID, "", outcome+" → "+t.String())
	into := t.Goto
	if t.Next {
		into = m.after(scope, s.ID)
	}
	if t.Spend != "" && !m.spend(t.Spend, scope, into, true) {
		if m.st.Resume != nil {
			m.st.Resume.Reset = t.Reset // the edge's reset still applies when it resumes
		}
		return
	}
	if t.Reset != "" {
		m.st.Spent[t.Reset] = 0
	}
	switch {
	case t.AskUser != "":
		m.st.Resume = &ResumePoint{Scope: scope, Stage: s.ID}
		m.finish(t, "")
	case t.Finish != "" && m.hasLead():
		// A pass does not end the run: its lead records whether the goal is met at the closing gate.
		m.toGate(s.ID, fmt.Sprintf("%s reported %s", s.ID, outcome))
	case t.terminal():
		m.finish(t, fmt.Sprintf("%s reported %s", s.ID, outcome))
	case t.Goto != "":
		m.enter(scope, t.Goto)
	case t.Next:
		if into == "" {
			m.fail("ensign", "next after the last stage "+s.ID)
			return
		}
		m.enter(scope, into)
	}
}

// after is the stage following id in its scope, or "".
func (m *machine) after(scope, id string) string {
	list := m.snap.Pipeline.scopeList(scope)
	for i, x := range list {
		if x.ID == id && i+1 < len(list) {
			return list[i+1].ID
		}
	}
	return ""
}

// resume continues an ask-user run where it stopped, with the user's answer.
func (m *machine) resume(answer string, extra map[string]int) error {
	st := m.st
	if st.Status != "ask-user" || st.Resume == nil {
		return fmt.Errorf("run %s is %s; only a run waiting on a question can resume", st.Run, st.Status)
	}
	if st.Extra == nil {
		st.Extra = map[string]int{}
	}
	if len(extra) == 0 && st.Resume.Budget != "" {
		extra = map[string]int{st.Resume.Budget: 1}
	}
	for b, n := range extra {
		st.Extra[b] += n
	}
	question := st.Reason
	st.Status, st.Reason, st.Approved, st.Finished = "running", "", true, false
	st.Helpers = nil
	st.Answers = append(st.Answers, fmt.Sprintf("Q: %s\nA: %s", question, answer))
	st.log("resumed", "", "", answer)
	p := st.Resume
	st.Resume = nil
	if p.EdgeSpend {
		st.Spent[p.Budget]++ // the transition's spend, now within the larger budget
	}
	if p.Reset != "" {
		st.Spent[p.Reset] = 0
	}
	m.enter(p.Scope, p.Stage)
	return nil
}

// branchKeys are the keys of a parallel stage's branches: its dimensions or items, or for a stage over assignments the numbers 1 to the round's size, which is empty until the first dispatch fixes it.
func branchKeys(s *Stage, sc *ScopeState) []string {
	if s.Parallel == nil || s.Parallel.Over != "assignments" {
		return s.Dimensions
	}
	var keys []string
	for i := 1; sc != nil && i <= sc.Rounds[s.ID]; i++ {
		keys = append(keys, strconv.Itoa(i))
	}
	return keys
}

// join combines the branches of a parallel stage: the outcome listed first wins.
func join(s *Stage, outcomes []string) string {
	for _, o := range s.Outcomes {
		for _, got := range outcomes {
			if got == o.Name {
				return o.Name
			}
		}
	}
	return ""
}

// expect describes what a scope should dispatch next, in words an agent can act on.
func (m *machine) expect(scope string) string {
	if m.st.terminal() {
		msg := fmt.Sprintf("The run is finished: %s (%s).", m.st.Status, m.st.Reason)
		if len(m.st.Notes) > 0 {
			msg += " " + strings.Join(m.st.Notes, " ") + "."
		}
		return msg + " Stop and report this."
	}
	if m.st.Gate != "" {
		bridge, run := shellQuote(m.snap.Bridge), m.st.Run
		return fmt.Sprintf("The pipeline has passed (%s). The run is not finished until you record whether the work item's goal is met: run `ensign run finish --bridge %s --run %s --goal met` if it is, or `ensign run finish --bridge %s --run %s --goal not-met \"<why>\"` if it is not.",
			m.st.Gate, bridge, run, bridge, run)
	}
	sc := m.st.Scopes[scope]
	if sc == nil || sc.Stage == "" {
		return "Nothing to dispatch from here."
	}
	s := m.stage(sc.Stage)
	running := m.running(scope, s.ID)
	if prebuildStage(m.snap, s) && sc.Built == nil {
		if running > 0 {
			return fmt.Sprintf("Wait: ensign is still running the build of stage %q.", s.ID)
		}
		return fmt.Sprintf("Stage %q has its build run by ensign itself, and a tester agent follows; start no agent yet. Run `ensign run-stage --bridge %s --run %s` as a background shell command (Bash with run_in_background), then end your turn to wait for it. When it completes, run `ensign next`: if the build passed it says to dispatch the tester, and a failed build is the stage's result.",
			s.ID, shellQuote(m.snap.Bridge), m.st.Run)
	}
	if s.Parallel != nil && s.Parallel.Over == "assignments" {
		k := sc.Rounds[s.ID]
		if k == 0 {
			return fmt.Sprintf("Dispatch 1 to %d %s agents for stage %q, one per assignment, in one message if more than one: the files of different assignments must not overlap. Start each brief with the line `assignment: <i> of <k>` (k is how many you dispatch; a single coder needs no line), then the files that agent owns and what to do.%s",
				s.Parallel.Max, s.Role, s.ID, m.waitAdvice(scope, true))
		}
		if left := k - len(sc.Branches); left > 0 {
			return fmt.Sprintf("Dispatch the remaining %d of %d %s agents for stage %q, each brief starting with its own `assignment: <i> of %d` line for an assignment not yet dispatched.%s", left, k, s.Role, s.ID, k, m.waitAdvice(scope, true))
		}
		return fmt.Sprintf("Wait: stage %q has %d of %d %s agents still running.%s", s.ID, running, k, s.Role, m.waitAdvice(scope, false))
	}
	if s.Parallel != nil {
		left := len(s.Dimensions) - len(sc.Branches)
		if left > 0 {
			return fmt.Sprintf("Dispatch %d %s agent(s) for stage %q — one per focus (%s); each is assigned its focus automatically.%s",
				left, s.Role, s.ID, strings.Join(s.Dimensions, ", "), m.waitAdvice(scope, true))
		}
		return fmt.Sprintf("Wait: stage %q has %d of %d %s agents still running.%s", s.ID, running, len(s.Dimensions), s.Role, m.waitAdvice(scope, false))
	}
	if running > 0 {
		if plainStage(m.snap, s) {
			return fmt.Sprintf("Wait: stage %q (%s) is still running.", s.ID, s.Role)
		}
		return fmt.Sprintf("Wait: stage %q (%s) is still running.%s", s.ID, s.Role, m.waitAdvice(scope, false))
	}
	if plainStage(m.snap, s) {
		return fmt.Sprintf("Stage %q is run by ensign itself; start no agent for it. Run `ensign run-stage --bridge %s --run %s` as a background shell command (Bash with run_in_background), then end your turn to wait for it. When it completes, rule on its output as you would a tester's report and run `ensign next`.",
			s.ID, shellQuote(m.snap.Bridge), m.st.Run)
	}
	return fmt.Sprintf("Dispatch stage %q: one %s agent.%s", s.ID, s.Role, m.waitAdvice(scope, true))
}

// waitAdvice is what next tells a lead about waiting for its agents: its own background `ensign wait`, without which a paused agent can cost it its wake-up. It is given only for the scope `ensign wait` watches.
func (m *machine) waitAdvice(scope string, dispatching bool) string {
	if scope != leadScopeOf(m.snap) {
		return ""
	}
	cmd := fmt.Sprintf("`ensign wait --bridge %s --run %s`", shellQuote(m.snap.Bridge), m.st.Run)
	if dispatching {
		return " After dispatching, run " + cmd + " as a background shell command (Bash with run_in_background), then end your turn to wait; it ends once no agent of yours is running, and you then run `ensign next`. If a stage agent has failed and will not report, stop your `ensign wait` with TaskStop and end your turn; the run then ends as an error."
	}
	return " If " + cmd + " is not running as a background shell command (Bash with run_in_background), start it, then end your turn to wait; when it ends, run `ensign next`. If a stage agent has failed and will not report, stop your `ensign wait` with TaskStop and end your turn; the run then ends as an error."
}

func (m *machine) running(scope, stage string) int {
	n := 0
	for _, d := range m.st.Dispatches {
		if d.Scope == scope && d.Stage == stage && !d.Done {
			n++
		}
	}
	return n
}

// runningIn names a stage in scope with a dispatched agent still working, or "".
func (m *machine) runningIn(scope string) string {
	for _, d := range m.st.Dispatches {
		if d.Scope == scope && !d.Done {
			return d.Stage
		}
	}
	return ""
}
