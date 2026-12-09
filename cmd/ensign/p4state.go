// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

package main

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

// p4Program is the Perforce command line client; tests point it at the test binary's fake.
var p4Program = "p4"

var p4ChangeRe = regexp.MustCompile(`(?m)^\.\.\. change (\S+)\s*$`)

// lookP4 finds p4 on the PATH of env, not the process's: the project's environment may supply it. A p4Program with a folder in it is used as it is.
func lookP4(env []string) (string, error) {
	if strings.ContainsAny(p4Program, `/\`) {
		return exec.LookPath(p4Program)
	}
	for _, e := range env {
		k, v, _ := strings.Cut(e, "=")
		if k == "PATH" || (hostOS == "windows" && strings.EqualFold(k, "PATH")) {
			for _, dir := range filepath.SplitList(v) {
				if p, err := exec.LookPath(filepath.Join(dir, p4Program)); err == nil {
					return p, nil
				}
			}
		}
	}
	return "", exec.ErrNotFound
}

// p4Run runs one p4 command for the client in the workspace and returns its output; a failure is an error of one line.
func p4Run(ws string, env []string, client string, args ...string) (string, error) {
	return p4RunIn(ws, env, client, "", args...)
}

// p4RunIn is p4Run with text on the command's standard input.
func p4RunIn(ws string, env []string, client, stdin string, args ...string) (string, error) {
	prog, err := lookP4(env)
	if err != nil {
		return "", errors.New("p4: not found on PATH")
	}
	full := args
	if client != "" {
		full = append([]string{"-c", client}, args...)
	}
	c := exec.Command(prog, full...)
	c.Dir = ws
	c.Env = append(env, "PWD="+ws)
	if stdin != "" {
		c.Stdin = strings.NewReader(stdin)
	}
	out, err := c.Output()
	if err == nil {
		return string(out), nil
	}
	msg := err.Error()
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		msg = strings.TrimSpace(string(ee.Stderr))
		if msg == "" {
			msg = ee.Error()
		}
	}
	first, _, _ := strings.Cut(msg, "\n")
	return "", fmt.Errorf("p4 %s: %s", strings.Join(args, " "), strings.TrimSpace(first))
}

// p4WithClient returns v with the client the task names, or else the one the workspace's own Perforce settings (P4CLIENT, P4CONFIG, p4 set) select, which p4 info reports. It is never written back to the task. A client the workspace does not select, one the server does not know or one whose root does not hold the workspace is a one-line error.
func p4WithClient(ws string, env []string, v TaskVcs) (TaskVcs, error) {
	if v.Client != "" {
		return v, nil
	}
	if _, err := lookP4(env); err != nil {
		return v, errors.New("p4: not found on PATH")
	}
	fix := "set P4CLIENT or P4CONFIG for the workspace folder, or name client: in the task's vcs:"
	out, err := p4Run(ws, env, "", "-ztag", "-d", ws, "info")
	if err != nil {
		return v, err
	}
	var name, root string
	if recs := p4Records(out); len(recs) > 0 {
		name, root = recs[0]["clientName"], recs[0]["clientRoot"]
	}
	if name == "" || name == "*unknown*" {
		return v, fmt.Errorf("p4: the workspace %s names no Perforce client; %s", ws, fix)
	}
	out, err = p4Run(ws, env, name, "-ztag", "clients", "-e", name)
	if err != nil {
		return v, err
	}
	if !strings.Contains(out, "... client ") {
		return v, fmt.Errorf("p4: client %s, found from the workspace %s, is unknown to the server; %s", name, ws, fix)
	}
	if !p4RootHolds(root, ws, runtime.GOOS) {
		return v, fmt.Errorf("p4: the workspace %s is outside the root %s of client %s, found from it; %s", ws, root, name, fix)
	}
	v.Client = name
	return v, nil
}

// runP4Client is p4WithClient for a run: the workspace and environment are the run's.
func runP4Client(r *RunFiles, v TaskVcs) (TaskVcs, error) {
	return p4WithClient(r.Snap.Workspace, handlerEnv(r, nil), v)
}

// p4RootHolds reports whether ws is the client root or inside it, comparing absolute paths with symlinks resolved, case-insensitively on Windows and macOS. A root of /foo does not hold /foobar.
func p4RootHolds(root, ws, goos string) bool {
	if root == "" {
		return false
	}
	return pathWithin(resolveEditFolder(ws, goos), resolveEditFolder(root, goos), goos)
}

// p4State reports a Perforce workspace for a task with vcs.kind p4: the state line, and a problem (one line) when the workspace cannot be inspected. Changelists beyond the task's are information, never a problem. A @state binding replaces the inspection and its output is shown as is.
func p4State(ws string, v TaskVcs, bindings map[string]Binding, env []string) (string, error) {
	if b, ok := bindings["state"]; ok && b.NotApplicable == "" && b.Command != "" {
		out, err := shell(ws, b.Command, env)
		if err != nil {
			return "", fmt.Errorf("@state failed: %v: %s", err, lastLines(out, 3))
		}
		return strings.TrimRight(out, "\r\n"), nil
	}
	if _, err := lookP4(env); err != nil {
		return "", errors.New("p4: not found on PATH")
	}
	v, err := p4WithClient(ws, env, v)
	if err != nil {
		return "", err
	}
	client := v.Client
	if _, err := p4Run(ws, env, client, "login", "-s"); err != nil {
		return "", fmt.Errorf("p4: not logged in, run p4 login (%v)", err)
	}
	out, err := p4Run(ws, env, client, "-ztag", "clients", "-e", client)
	if err != nil {
		return "", err
	}
	if !strings.Contains(out, "... client ") {
		return "", fmt.Errorf("p4: client %s is unknown to the server", client)
	}
	out, err = p4Run(ws, env, client, "-ztag", "changes", "-s", "pending", "-c", client)
	if err != nil {
		return "", err
	}
	pending := map[string]bool{}
	for _, m := range p4ChangeRe.FindAllStringSubmatch(out, -1) {
		pending[m[1]] = true
	}
	out, err = p4Run(ws, env, client, "-ztag", "opened", "-C", client)
	if err != nil {
		return "", err
	}
	opened := map[string]int{}
	for _, m := range p4ChangeRe.FindAllStringSubmatch(out, -1) {
		opened[m[1]]++
	}
	s := "p4, client " + client
	if v.Changelist != "" {
		if pending[v.Changelist] {
			s += fmt.Sprintf(", task changelist %s (%d opened files)", v.Changelist, opened[v.Changelist])
		} else {
			s += fmt.Sprintf(", task changelist %s is not among the client's pending changelists", v.Changelist)
		}
	}
	var others []string
	for c := range pending {
		if c != v.Changelist {
			others = append(others, c)
		}
	}
	if opened["default"] > 0 && v.Changelist != "default" {
		others = append(others, "default")
	}
	sort.Strings(others)
	if len(others) == 0 {
		return s + ", no other pending changelists", nil
	}
	for i, c := range others {
		others[i] = fmt.Sprintf("%s (%d opened files)", c, opened[c])
	}
	return s + ", other changelists: " + strings.Join(others, ", "), nil
}

// taskVcsLine is the VCS line of task open: Perforce tasks are inspected here, everything else by vcsState. A problem is shown as the line.
func taskVcsLine(bridge, task, location, ws string, v TaskVcs) string {
	v = withProjectKind(bridge, task, v)
	if v.Kind != "p4" {
		return vcsState(ws, v)
	}
	project, _, _ := strings.Cut(task, "/")
	c, err := loadTaskLayers(bridge, task, location)
	if err != nil {
		return fmt.Sprintf("p4: could not load the project's bindings: %v", err)
	}
	s, err := p4State(ws, v, c.Bindings, projectEnv(bridge, project, os.Environ()))
	if err != nil {
		return err.Error()
	}
	return s
}

// runP4State inspects the Perforce workspace of a run whose task has vcs.kind p4 and makes sure the task has a pending changelist, creating and recording one when the recorded one is missing or no longer pending; for any other task it returns an empty state.
func runP4State(r *RunFiles) (string, error) {
	if r.Snap.Task == "" {
		return "", nil
	}
	v, err := taskVcsOf(r.Snap.Bridge, r.Snap.Task)
	if err != nil {
		return "", err
	}
	if v.Kind != "p4" {
		return "", nil
	}
	env := handlerEnv(r, nil)
	if v, err = p4WithClient(r.Snap.Workspace, env, v); err != nil {
		return "", err
	}
	state, err := p4State(r.Snap.Workspace, v, r.Snap.Bindings, env)
	if err != nil {
		return "", err
	}
	changelist, replaced, err := p4TaskChangelist(r, v, env)
	if err != nil {
		return "", err
	}
	if changelist == v.Changelist {
		return state, nil
	}
	v.Changelist = changelist
	if state, err = p4State(r.Snap.Workspace, v, r.Snap.Bindings, env); err != nil {
		return "", err
	}
	if replaced != "" {
		return fmt.Sprintf("%s; the recorded changelist %s is no longer pending (submitted or deleted), so changelist %s was created for the task and recorded in task.md", state, replaced, changelist), nil
	}
	return fmt.Sprintf("%s; changelist %s was created for the task and recorded in task.md", state, changelist), nil
}
