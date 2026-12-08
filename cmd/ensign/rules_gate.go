// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gofrs/flock"
)

// bridgeRulesFile is the absolute path of the bridge's RULES.md.
func bridgeRulesFile(bridge string) string {
	p := filepath.Join(bridge, "RULES.md")
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// projectRulesFile is the absolute path of a project's RULES.md.
func projectRulesFile(bridge, project string) string {
	p := filepath.Join(bridge, "projects", project, "RULES.md")
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// readRules is the trimmed contents of a rules file, empty when it is missing, unreadable or blank.
func readRules(file string) string {
	data, err := os.ReadFile(file)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

// liveRules reads the bridge's rules and the project's, for a dispatch outside any run. The project is empty when no task is in scope.
func liveRules(bridge, session string) (bridgeRules, projectRules string) {
	bridgeRules = readRules(bridgeRulesFile(bridge))
	if project, _, _ := strings.Cut(sessionTask(bridge, session), "/"); project != "" {
		projectRules = readRules(projectRulesFile(bridge, project))
	}
	return bridgeRules, projectRules
}

// rulesSection is the section every agent's prompt starts its brief with: the bridge's rules, then the project's, then the run's list rules, each with its source. It is empty when all are blank.
func rulesSection(bridgeRules, projectRules string, list []Rule) string {
	var parts []string
	for _, r := range []string{bridgeRules, projectRules} {
		if r = strings.TrimSpace(r); r != "" {
			parts = append(parts, r)
		}
	}
	if len(list) > 0 {
		var b strings.Builder
		for i, r := range list {
			if i > 0 {
				b.WriteString("\n")
			}
			fmt.Fprintf(&b, "- %s (from %s)", r.Text, r.Source)
		}
		parts = append(parts, b.String())
	}
	if len(parts) == 0 {
		return ""
	}
	return "## Rules for every agent\n\nThese rules apply to every agent.\n\n" + strings.Join(parts, "\n\n") + "\n\n"
}

// rulesUpdate is the PreToolUse reply that puts section ahead of an Agent call's prompt and leaves the rest of its input as it is. It is nil when section is empty.
func rulesUpdate(in *HookInput, section string) any {
	if section == "" {
		return nil
	}
	updated := map[string]any{}
	for k, v := range in.ToolInput {
		updated[k] = v
	}
	original, _ := in.ToolInput["prompt"].(string)
	updated["prompt"] = section + original
	return map[string]any{"hookSpecificOutput": map[string]any{
		"hookEventName":      "PreToolUse",
		"permissionDecision": "allow",
		"updatedInput":       updated,
	}}
}

func rulesGatePath(bridge, session string) string {
	return sessionFile(bridge, session) + ".rules-gate"
}

// rulesGateError is a run or Agent dispatch that can't start because the session has not yet read its rules files.
type rulesGateError struct{ files []string }

func (e *rulesGateError) Error() string {
	return fmt.Sprintf("read %s first: they hold rules for every agent, and runs, sequence approval and Agent dispatches are refused until this session has read them", strings.Join(e.files, " and "))
}

// readRulesGate lists the unread files of the session's gate.
func readRulesGate(bridge, session string) []string {
	data, err := readFileRetry(rulesGatePath(bridge, session))
	if err != nil {
		return nil
	}
	var files []string
	for _, l := range strings.Split(string(data), "\n") {
		if l = strings.TrimSpace(l); l != "" {
			files = append(files, l)
		}
	}
	return files
}

// lockRulesGate takes the session's lock, which makes a read-modify-write of its gate safe against the hooks of parallel tool calls, each its own process. The returned func releases it. A lock that can't be taken is reported and the change goes ahead unlocked.
func lockRulesGate(bridge, session string) func() {
	f := sessionFile(bridge, session)
	if err := os.MkdirAll(filepath.Dir(f), 0o755); err != nil {
		fmt.Fprintln(os.Stderr, "starship:", err)
		return func() {}
	}
	l := flock.New(f + ".lock")
	if err := l.Lock(); err != nil {
		fmt.Fprintln(os.Stderr, "starship:", err)
		return func() {}
	}
	return func() { l.Unlock() }
}

// writeRulesGate records the unread files, and removes the gate when there are none.
func writeRulesGate(bridge, session string, files []string) {
	path := rulesGatePath(bridge, session)
	if len(files) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintln(os.Stderr, "starship:", err)
		}
		return
	}
	if err := writeFile(path, strings.Join(files, "\n")+"\n"); err != nil {
		fmt.Fprintln(os.Stderr, "starship:", err)
	}
}

// rulesGateRefusal is a *rulesGateError while the session's gate lists unread files, nil when it doesn't or can't be read.
func rulesGateRefusal(bridge, session string) error {
	if session == "" {
		return nil
	}
	if files := readRulesGate(bridge, session); len(files) > 0 {
		return &rulesGateError{files: files}
	}
	return nil
}

// gateRefusal is the refusal of the notes gate, else of the rules gate, nil when neither holds the session.
func gateRefusal(bridge, session string) error {
	if err := notesGateRefusal(bridge, session); err != nil {
		return err
	}
	return rulesGateRefusal(bridge, session)
}

// clearRulesGateOnRead takes a file off the session's gate when its main agent reads it.
func clearRulesGateOnRead(bridge string, in *HookInput) {
	if in.AgentID != "" || in.SessionID == "" {
		return
	}
	if _, err := os.Stat(rulesGatePath(bridge, in.SessionID)); err != nil {
		return
	}
	defer lockRulesGate(bridge, in.SessionID)()
	files := readRulesGate(bridge, in.SessionID)
	if len(files) == 0 {
		return
	}
	target, _ := in.ToolInput["file_path"].(string)
	var left []string
	for _, f := range files {
		if !sameNotesFile(f, target, in.Cwd, runtime.GOOS) {
			left = append(left, f)
		}
	}
	if len(left) != len(files) {
		writeRulesGate(bridge, in.SessionID, left)
	}
}

// addRulesGate adds a project's RULES.md to the session's gate when it has one, and returns its path, empty when it was not added.
func addRulesGate(bridge, session, project string) string {
	file := projectRulesFile(bridge, project)
	if session == "" || readRules(file) == "" {
		return ""
	}
	defer lockRulesGate(bridge, session)()
	files := readRulesGate(bridge, session)
	for _, f := range files {
		if f == file {
			return file
		}
	}
	writeRulesGate(bridge, session, append(files, file))
	return file
}

// rulesReadLine is the session-start line that names the rules files the session must read, and sets the gate that holds work until it has. It is empty, with the gate lifted, when there are none.
func rulesReadLine(bridge, session, task string) string {
	if session == "" {
		return ""
	}
	var files []string
	if f := bridgeRulesFile(bridge); readRules(f) != "" {
		files = append(files, f)
	}
	if project, _, _ := strings.Cut(task, "/"); project != "" {
		if f := projectRulesFile(bridge, project); readRules(f) != "" {
			files = append(files, f)
		}
	}
	unlock := lockRulesGate(bridge, session)
	writeRulesGate(bridge, session, files)
	unlock()
	if len(files) == 0 {
		return ""
	}
	return rulesReadText(files)
}

// rulesReadText is the line that names the rules files at files.
func rulesReadText(files []string) string {
	return fmt.Sprintf("\nrules      read %s first; runs, go and Agent are refused until you do\n", strings.Join(files, " and "))
}
