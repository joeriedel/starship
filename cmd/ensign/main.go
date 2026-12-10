// Copyright (c) 2026 Joseph Riedel
// Licensed under the MIT License. See LICENSE.

// Command ensign is starship's resolver, hook driver and CLI.
package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

// version and releaseRepo are set at release build time with -ldflags
// "-X main.version=… -X main.releaseRepo=…": the release tag, and the repo it came from.
var (
	version     = "dev"
	releaseRepo = ""
)

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "run":
		err = cmdRun(os.Args[2:], os.Stdout)
	case "help":
		err = cmdHelp(os.Args[2:], os.Stdout)
	case "status":
		err = cmdStatus(os.Args[2:], os.Stdout)
	case "sequence":
		err = cmdSequence(os.Args[2:], os.Stdout)
	case "writes":
		err = cmdWrites(os.Args[2:], os.Stdin, os.Stdout)
	case "direct":
		err = cmdDirect(os.Args[2:], os.Stdout)
	case "next":
		err = cmdNext(os.Args[2:], os.Stdout)
	case "wait":
		err = cmdWait(os.Args[2:], os.Stdout)
	case "dependency":
		err = cmdDependency(os.Args[2:], os.Stdout)
	case "p4":
		err = cmdP4(os.Args[2:], os.Stdout)
	case "run-stage":
		err = cmdRunStage(os.Args[2:], os.Stdout)
	case "init":
		err = cmdInit(os.Args[2:], os.Stdout)
	case "link":
		err = cmdLink(os.Args[2:], os.Stdout)
	case "project":
		err = cmdProject(os.Args[2:], os.Stdout)
	case "task":
		err = cmdTask(os.Args[2:], os.Stdout)
	case "brief":
		err = cmdBrief(os.Args[2:], os.Stdout)
	case "journal":
		err = cmdJournal(os.Args[2:], os.Stdout)
	case "workspace":
		err = cmdWorkspace(os.Args[2:], os.Stdout)
	case "env":
		err = cmdEnv(os.Args[2:], os.Stdout)
	case "github-pr":
		err = cmdGithubPR(os.Args[2:], os.Stdout)
	case "git-catalog":
		err = cmdCatalog(os.Args[2:], os.Stdout)
	case "resume":
		err = cmdResume(os.Args[2:], os.Stdout)
	case "selftest":
		err = cmdSelftest(os.Stdout)
	case "selftest-hook":
		if len(os.Args) == 3 {
			os.Exit(cmdSelftestHook(os.Args[2], os.Stdin, os.Stdout))
		}
	case "selftest-mock":
		if len(os.Args) <= 3 {
			logPath := ""
			if len(os.Args) == 3 {
				logPath = os.Args[2]
			}
			os.Exit(cmdSelftestMock(logPath, os.Stdout))
		}
	case "selftest-mcp":
		if len(os.Args) == 3 {
			os.Exit(cmdSelftestMCP(os.Args[2], os.Stdin, os.Stdout))
		}
	case "style":
		err = cmdStyle(os.Args[2:], os.Stdout)
	case "skill":
		err = cmdSkill(os.Args[2:], os.Stdout)
	case "document":
		err = cmdDocument(os.Args[2:], os.Stdout)
	case "setup":
		err = cmdSetup(os.Args[2:], os.Stdout)
	case "gc":
		err = cmdGC(os.Args[2:], os.Stdout)
	case "update":
		err = cmdUpdate(os.Args[2:], os.Stdout)
	case "version", "--version":
		fmt.Println("ensign", version)
	case "hook":
		if len(os.Args) != 3 {
			usage()
			os.Exit(2)
		}
		os.Exit(cmdHook(os.Args[2], os.Stdin, os.Stdout, os.Stderr))
	default:
		usage()
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "ensign:", err)
		os.Exit(1)
	}
}

// cmdStatus implements `ensign status`: what the "status" prompt word shows, read-only, for the session named in STARSHIP_SESSION.
func cmdStatus(args []string, out io.Writer) error {
	if len(args) > 0 {
		return fmt.Errorf("usage: ensign status")
	}
	bridge, err := cwdBridge()
	if err != nil {
		return err
	}
	_, err = io.WriteString(out, statusText(bridge, os.Getenv("STARSHIP_SESSION")))
	return err
}

// cmdLink implements `ensign link`. --migrate also moves the workspaces to the current layout first; update and setup pass it to the ensign they just fetched.
func cmdLink(args []string, out io.Writer) error {
	force, migrate := false, false
	for _, a := range args {
		switch a {
		case "--force":
			force = true
		case "--migrate":
			migrate = true
		default:
			return fmt.Errorf("usage: ensign link [--force] [--migrate]")
		}
	}
	bridge, err := cwdBridge()
	if err != nil {
		return err
	}
	if migrate {
		if note := migrateWorkspaces(bridge); note != "" {
			fmt.Fprintln(out, note)
		}
		note, err := migrateRecords(bridge)
		if err != nil {
			note = "starship: " + err.Error()
		}
		if note != "" {
			fmt.Fprintln(out, note)
		}
	}
	return link(bridge, force, out)
}

func usage() {
	fmt.Fprintln(os.Stderr, `usage:
  ensign init <dir> (--control-plane <path> | --remote <url> --tag <tag>)
  ensign setup
  ensign workspace <project>[/<task>] [<path>]
  ensign env <project> [NAME=<value> | --path <folder> | --drop-path <folder>]
  ensign update [<tag>]
  ensign gc [<keep>]
  ensign link [--force] [--migrate]
  ensign selftest
  ensign help [topic|requests]
  ensign status
  ensign project new <name> --workspace <path> | --locations <a,b> [--platforms <list>]
  ensign project reviewed <project>[/<task>]
  ensign task new <project>/<task> --workspace <path> [--branch <branch>]
  ensign task open <project>/<task>
  ensign task close <project>/<task>
  ensign task subtask <done|drop> <project>/<task> <name>
  ensign run <project>/<task> [--subtask <name>] [--start <stage>] [--sync] [--dependency <location>=<branch>] [--dry-run]
  ensign run --pipeline <name> [--project <p>] [--rebuild] [--document <name>] [--dry-run]
  ensign run retire <run>
  ensign run stop <run>
  ensign run clear <run>
  ensign run finish [--bridge <dir>] [--run <id>] --goal met|not-met [<why>]
  ensign sequence [run <project>/<task> [run flags, e.g. --location <name> --sides <a,b>] | publish <project>/<task> | release <project> <version> [--location <name>] | do <instruction> | mode stop|keep-going | halt [--reason <text>] | clear [<session>] | discard [--reason <text>] | drop <n>... [--reason <text>] | retry <n> --diagnosis <why> --state <what is left> | accept <n> | skip <n> | done <n> [--note <text>] | fail <n> --reason <text>]
  ensign writes [add --tool <name> --summary <one line, at most 600 characters> [--short] [--title <text>] [--read <file> [--read-revision <id>]] (tool input as one JSON object on stdin) | drop <n>... | drop --all]
  ensign direct ask <folder> "<what the user asked for>" | ensign direct close
  ensign style ingest <project> <path-or-url> --trust authoritative|exemplar [--note <text>] [--location <name>]
  ensign style report <project>
  ensign skill new <name> --description <text> | ensign skill discard <name>
  ensign document propose <name> <text> [--evidence <text>]
  ensign resume --answer <text> [--budget <name>=<n>] [--run <id>]
  ensign journal commit -m <message> [files…] | ensign journal push
  ensign brief [--also <source>=<item>]...
  ensign git-catalog squash <project>/<task> [--location <name>] -m <message>
  ensign github-pr pull-request|merge|update <project>/<task> [--location <name>]
  ensign next [--bridge <dir>] [--run <id>]
  ensign wait [--bridge <dir>] [--run <id>]
  ensign run-stage [--bridge <dir>] [--run <id>]
  ensign dependency apply --side <location> | restore [--side <location>] [--bridge <dir>] [--run <id>]
  ensign p4 open <path>... [--bridge <dir>] [--run <id>]
  ensign hook <SessionStart|UserPromptSubmit|PreToolUse|PostToolUse|SubagentStop|Stop>`)
}

// cmdHook runs one hook event and returns the exit code for Claude Code.
// Internal errors exit 2, which Claude Code treats as blocking: ensign fails closed.
func cmdHook(event string, stdin io.Reader, stdout, stderr io.Writer) int {
	var in HookInput
	data, err := io.ReadAll(stdin)
	if err == nil {
		err = json.NewDecoder(bytes.NewReader(data)).Decode(&in)
	}
	if err != nil {
		fmt.Fprintln(stderr, "starship: ensign could not read the hook input:", err)
		return 2
	}
	dir := os.Getenv("CLAUDE_PROJECT_DIR")
	if dir == "" {
		dir = in.Cwd
	}
	bridge, bridgeErr := findBridge(dir)
	if event == "PreToolUse" && in.AgentID != "" && in.ToolName != "SubagentHandback" && bridgeErr == nil {
		if why := finishedRunRefusal(bridge, &in); why != "" {
			json.NewEncoder(stdout).Encode(denial(why))
			return 0
		}
	}
	var roleCaps *Capabilities
	if event == "PreToolUse" && in.AgentID != "" && bridgeErr == nil {
		var why string
		var cerr error
		if roleCaps, cerr = hookRoleCapabilities(bridge, &in); cerr != nil {
			why = roleDefinitionRefusal(in.AgentType, cerr)
		} else if roleCaps != nil {
			why = roleCaps.toolRefusal(in.AgentType, &in)
		}
		if why != "" {
			json.NewEncoder(stdout).Encode(denial(why))
			return 0
		}
	}
	if event == "PreToolUse" && in.ToolName == "Bash" {
		cmd, _ := in.ToolInput["command"].(string)
		if line := attributionChange(cmd, in.Cwd); line != "" {
			json.NewEncoder(stdout).Encode(denial(attributionRefusal(line)))
			return 0
		}
		if roleCaps != nil && !roleCaps.Remote {
			if what := remoteChange(cmd); what != "" {
				json.NewEncoder(stdout).Encode(denial("this role can't change a remote, so `" + what + "` was refused. Probe git behaviour in a scratch repository under the system temp folder, pushing to a local path; otherwise report the need to your caller."))
				return 0
			}
		}
		if in.AgentID == "" && bridgeErr == nil {
			why, err := directBash(bridge, in.SessionID, cmd)
			if err != nil {
				return failHook(&in, nil, err, stderr)
			} else if why != "" {
				json.NewEncoder(stdout).Encode(denial(why))
				return 0
			}
		}
		if in.AgentID != "" && bridgeErr == nil {
			if what := p4Change(cmd, roleCaps.p4Perms()); what != "" {
				if p4GuardApplies(bridge, &in) {
					json.NewEncoder(stdout).Encode(denial("this role can't change the depot or server, so `" + what + "` was refused. Open files you open by hand with `-c` and the task's changelist; to open files that shell commands changed, added or deleted, run `ensign p4 open <path>...`; report any need to submit, shelve or otherwise change the depot to your caller."))
				}
			}
		}
		return 0
	}
	if event == "PreToolUse" && isConnectorTool(in.ToolName) {
		var raw struct {
			ToolInput json.RawMessage `json:"tool_input"`
		}
		json.NewDecoder(bytes.NewReader(data)).Decode(&raw)
		in.rawToolInput = raw.ToolInput
	}
	if bridgeErr != nil {
		return 0 // outside a bridge, hook events are no-ops
	}
	var voided string
	switch event {
	case "SessionStart":
		return hookSessionStart(&in, bridge, stdout, stderr)
	case "UserPromptSubmit":
		var writesText string
		var handled bool
		isGo := strings.TrimSpace(in.Prompt) == "go"
		lockBound = promptLockWait
		defer func() { lockBound = 0 }()
		var be *lockBusyError
		if voided, writesText, handled, err = promptWrites(bridge, &in); errors.As(err, &be) {
			if isGo {
				return busyPrompt(stdout, "", err)
			}
			err = nil // the writes stay as they are for a later prompt
		} else if err != nil {
			return failHook(&in, nil, err, stderr)
		}
		if handled {
			directNote, derr := closeOpenDirect(bridge, in.SessionID)
			if derr != nil {
				return failHook(&in, nil, derr, stderr)
			}
			voided = strings.TrimSpace(directNote + "\n\n" + voided)
			if reports := takeSequenceReports(bridge, in.SessionID); reports != "" {
				writesText += "\n\n" + reports
			}
			json.NewEncoder(stdout).Encode(promptReply(voided, writesText))
			return 0
		}
		directNote, directText, directHandled, derr := promptDirect(bridge, &in)
		if errors.As(derr, &be) {
			return busyPrompt(stdout, voided, derr)
		}
		if derr != nil {
			return failHook(&in, nil, derr, stderr)
		}
		voided = strings.TrimSpace(directNote + "\n\n" + voided)
		if directHandled {
			if reports := takeSequenceReports(bridge, in.SessionID); reports != "" {
				directText += "\n\n" + reports
			}
			json.NewEncoder(stdout).Encode(promptReply(voided, directText))
			return 0
		}
		if isGo {
			text, ok, err := approveSequence(bridge, in.SessionID)
			if errors.As(err, &be) {
				return busyPrompt(stdout, voided, err)
			}
			if err != nil {
				return failHook(&in, nil, err, stderr)
			}
			if ok {
				json.NewEncoder(stdout).Encode(promptReply(voided, text))
				return 0
			}
		}
		if text := sessionWord(bridge, in.SessionID, in.Prompt); text != "" {
			// continue:false, not decision:block: the prompt is kept as sent and the input
			// box clears, where a block leaves the word in the box under an "operation
			// blocked" warning. The text starts on its own line, under the harness's label.
			json.NewEncoder(stdout).Encode(map[string]any{"continue": false, "stopReason": "\n" + text})
			return 0
		}
		if !isGo {
			// Nothing in a run is needed by a prompt that is not go, so it takes no run lock.
			if reports := takeSequenceReports(bridge, in.SessionID); reports != "" {
				voided = strings.TrimSpace(voided + "\n\nstarship: " + reports)
			}
			if voided != "" {
				json.NewEncoder(stdout).Encode(contextNote(nil, voided))
			}
			return 0
		}
	case "PreToolUse":
		if isConnectorTool(in.ToolName) {
			if d := connectorDecision(bridge, &in); d != nil {
				json.NewEncoder(stdout).Encode(d)
			}
			return 0
		}
		if in.ToolName == "Read" || in.ToolName == "Grep" {
			if in.ToolName == "Read" {
				clearNotesGateOnRead(bridge, &in)
				clearRulesGateOnRead(bridge, &in)
			}
			if d := readGuard(bridge, &in, runtime.GOOS); d != nil {
				json.NewEncoder(stdout).Encode(d)
			}
			return 0
		}
		if in.ToolName == "Agent" || in.ToolName == "Task" {
			if why := mcpServersRefusal(bridge, &in); why != "" {
				json.NewEncoder(stdout).Encode(denial(why))
				return 0
			}
			if why := readerFactsRefusal(bridge, &in); why != "" {
				json.NewEncoder(stdout).Encode(denial(why))
				return 0
			}
			if why := readerMailRefusal(bridge, &in); why != "" {
				json.NewEncoder(stdout).Encode(denial(why))
				return 0
			}
			if in.AgentID == "" {
				if err := gateRefusal(bridge, in.SessionID); err != nil {
					json.NewEncoder(stdout).Encode(denial(err.Error()))
					return 0
				}
			}
		}
		if in.ToolName == "TaskStop" && in.AgentID != "" {
			noteHelperStop(bridge, &in)
		}
		if in.ToolName != "Agent" && in.ToolName != "Task" && in.ToolName != "SubagentHandback" {
			if why := controlPlaneEdit(bridge, &in, runtime.GOOS); why != "" {
				json.NewEncoder(stdout).Encode(map[string]any{"hookSpecificOutput": map[string]any{
					"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "starship: " + why}})
				return 0
			}
			if why := writesStateEdit(bridge, &in, runtime.GOOS); why != "" {
				json.NewEncoder(stdout).Encode(map[string]any{"hookSpecificOutput": map[string]any{
					"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "starship: " + why}})
				return 0
			}
			why, warning, err := editGuard(bridge, &in, runtime.GOOS)
			if err != nil {
				return failHook(&in, nil, err, stderr)
			}
			if why == "" {
				why = p4BeforeEdit(bridge, &in)
			}
			out := map[string]any{}
			if why != "" {
				out["hookSpecificOutput"] = map[string]any{
					"hookEventName": "PreToolUse", "permissionDecision": "deny", "permissionDecisionReason": "starship: " + why}
			}
			if warning != "" {
				out["systemMessage"] = "starship: " + warning
			}
			if len(out) > 0 {
				json.NewEncoder(stdout).Encode(out)
			}
			return 0
		}
	case "PostToolUse":
		// Only a background launch and a TaskStop are recorded; taking the run lock for any other call
		// would make every agent's Bash wait on whichever hook holds it. An edit is
		// checked without the lock too.
		if isEditTool(in.ToolName) {
			if note := p4AfterEdit(bridge, &in); note != "" {
				json.NewEncoder(stdout).Encode(map[string]any{"hookSpecificOutput": map[string]any{
					"hookEventName": "PostToolUse", "additionalContext": note}})
			}
			return 0
		}
		if backgroundLaunch(&in) == "" && in.ToolName != "TaskStop" {
			return 0
		}
	case "Stop":
		if out := hookStop(bridge, &in); out != nil {
			json.NewEncoder(stdout).Encode(out)
		}
		return 0
	}
	r, err := openHookRun(bridge, &in)
	var busy *lockBusyError
	if errors.As(err, &busy) && event == "UserPromptSubmit" {
		return busyPrompt(stdout, voided, err)
	}
	if err != nil {
		return failHook(&in, nil, err, stderr)
	}
	if r == nil && event == "UserPromptSubmit" {
		if r, err = claimRun(bridge, in.SessionID); errors.As(err, &busy) {
			return busyPrompt(stdout, voided, err)
		} else if err != nil {
			return failHook(&in, nil, err, stderr)
		}
	} else if r == nil && (event == "PostToolUse" || event == "PreToolUse" && in.ToolName == "SubagentHandback") && isRunlessFreeAgent(bridge, &in) {
		if out := hookRunlessAgent(bridge, event, &in); out != nil {
			json.NewEncoder(stdout).Encode(out)
		}
		return 0
	} else if r == nil {
		role, _ := in.ToolInput["subagent_type"].(string)
		if event == "PreToolUse" && roleCaps != nil && (in.ToolName == "Agent" || in.ToolName == "Task") {
			found, _, _ := stageRoleAnywhere(bridge, role)
			if why := roleCaps.agentRefusal(in.AgentType, role, nil, found); why != "" {
				json.NewEncoder(stdout).Encode(denial(why))
				return 0
			}
		}
		var rewrite any
		if event == "PreToolUse" && (in.ToolName == "Agent" || in.ToolName == "Task") {
			bridgeRules, projectRules := liveRules(bridge, in.SessionID)
			rewrite = rulesUpdate(&in, rulesSection(bridgeRules, projectRules, nil))
		}
		if event == "PreToolUse" && in.AgentID != "" {
			found, unread, listFailed := stageRoleAnywhere(bridge, role)
			reason := "starship: this agent's run can't be found: the session restarted and the agent could not be tied to any live run, so it can't dispatch stages"
			if !found && len(unread) > 0 {
				reason = "starship: this agent's run can't be found, and " + role + " can't be ruled out as a stage role because these could not be read: " + strings.Join(unread, "; ")
			}
			if !found && len(unread) > 0 && !listFailed && readOnlyRole(bridge, role) {
				msg := "starship: this agent's run can't be found, and " + role + " is read-only, so it is let through although these could not be read: " + strings.Join(unread, "; ")
				if m, ok := rewrite.(map[string]any); ok {
					m["systemMessage"] = msg
				} else {
					rewrite = map[string]any{"systemMessage": msg}
				}
			} else if found || len(unread) > 0 {
				rewrite = map[string]any{"hookSpecificOutput": map[string]any{
					"hookEventName": "PreToolUse", "permissionDecision": "deny",
					"permissionDecisionReason": reason}}
			}
		}
		if rewrite != nil {
			json.NewEncoder(stdout).Encode(rewrite)
		}
		return 0
	}
	if r != nil {
		defer r.close()
		if r.State.Transcript == "" && in.TranscriptPath != "" {
			r.State.Transcript = in.TranscriptPath
		}
	}

	wasTerminal := r != nil && r.State.terminal()
	var agentsWhy string
	if roleCaps != nil && event == "PreToolUse" && (in.ToolName == "Agent" || in.ToolName == "Task") {
		var p *Pipeline
		if r != nil && r.Snap != nil {
			p = r.Snap.Pipeline
		}
		sub, _ := in.ToolInput["subagent_type"].(string)
		agentsWhy = roleCaps.agentRefusal(in.AgentType, sub, p, p != nil && p.hasStageRole(sub))
	}
	var out any
	switch event {
	case "PreToolUse":
		if agentsWhy != "" {
			out = deny(r, "", agentsWhy)
		} else if in.ToolName == "SubagentHandback" && isFreeAgent(r, &in) {
			out = hookRunlessAgent(bridge, event, &in)
		} else {
			out, err = hookPreToolUse(&in, r)
		}
		if in.ToolName == "SubagentHandback" && out == nil && err == nil && in.AgentID != "" && r.State.byAgent(in.AgentID) == nil {
			r.State.agentEnded(in.AgentID)
		}
	case "PostToolUse":
		if isFreeAgent(r, &in) {
			out = hookRunlessAgent(bridge, event, &in)
			if r.State.Helpers[in.AgentID] {
				_, err = hookPostToolUse(&in, r)
			}
		} else {
			out, err = hookPostToolUse(&in, r)
		}
	case "SubagentStop":
		out, err = hookSubagentStop(&in, r)
	case "UserPromptSubmit":
		if strings.TrimSpace(in.Prompt) == "go" {
			out, err = hookUserPromptSubmit(&in, r)
		}
	default:
		err = fmt.Errorf("unknown hook event %q", event)
	}
	if err != nil {
		return failHook(&in, r, err, stderr)
	}
	if r != nil && in.AgentID != "" {
		if d := r.State.byAgent(in.AgentID); d != nil {
			d.LastSeen = time.Now().Format(time.RFC3339)
		}
	}
	if r != nil {
		if err := finishIfTerminal(r, wasTerminal, stderr); err != nil {
			return failHook(&in, nil, err, stderr)
		}
	}
	if r != nil {
		err := r.save()
		if errors.Is(err, fs.ErrNotExist) {
			return 0 // the run was replaced and deleted while this hook held it
		}
		if err != nil {
			return failHook(&in, nil, err, stderr)
		}
	}
	if r != nil && r.warn != nil && event != "UserPromptSubmit" {
		// systemMessage is common to every hook event's reply.
		m, isMap := out.(map[string]any)
		if out == nil {
			m, isMap = map[string]any{}, true
		}
		if isMap {
			m["systemMessage"] = "starship: " + r.warn.Error()
			out = m
		}
	}
	if event == "UserPromptSubmit" {
		if reports := takeSequenceReports(bridge, in.SessionID); reports != "" {
			voided = strings.TrimSpace(voided + "\n\nstarship: " + reports)
		}
		if voided != "" {
			out = contextNote(out, voided)
		}
	}
	if out != nil {
		if err := json.NewEncoder(stdout).Encode(out); err != nil {
			return failHook(&in, nil, err, stderr)
		}
	}
	return 0
}

// busyPrompt answers a go that needed a lock still held when the wait for it ran out: nothing was approved, and the session tells the user to type go again.
func busyPrompt(stdout io.Writer, voided string, err error, extra ...string) int {
	text := "this go approved nothing: " + err.Error() + ", and everything stays pending. Tell the user to type go again in a moment. " + strings.Join(extra, " ")
	json.NewEncoder(stdout).Encode(promptReply(voided, strings.TrimSpace(text)))
	return 0
}

// failHook ends the run as error: ensign, and blocks the action. A stop that is already
// being forced to continue is let through, so a persistent fault can't trap an agent.
func failHook(in *HookInput, r *RunFiles, err error, stderr io.Writer) int {
	if r != nil && r.lock.Locked() && !r.State.terminal() { // unlocked: the state is stale
		m := &machine{snap: r.Snap, st: r.State}
		m.fail("ensign", err.Error())
		r.save()
	}
	fmt.Fprintln(stderr, "starship: ensign error, the run has stopped:", err)
	if in.StopHookActive {
		return 0
	}
	return 2
}

// hookSessionStart gives the session's commands its id, so `ensign run` can bind the run
// to this session, and prints the heartbeat the bridge's CLAUDE.md checks for.
func hookSessionStart(in *HookInput, bridge string, stdout, stderr io.Writer) int {
	var prev string
	if pid := claudePID(); pid != "" && in.SessionID != "" {
		data, _ := os.ReadFile(pidRecord(bridge, pid))
		prev = strings.TrimSpace(string(data))
		writeFile(pidRecord(bridge, pid), in.SessionID+"\n")
	}
	// A running claude keeps the role definitions it started with, so they are read before the sync can change them, and ahead of every not-ready return.
	agentsFrom := agentsSignature(bridge)
	if pid := claudePID(); pid != "" {
		agentsFrom = processBaseline(bridge, pid, in.Source, agentsFrom)
	}
	clearErr := clearMoved(bridge, in.SessionID)
	carryErr := errors.Join(clearErr, carryOverSession(bridge, in, prev))
	holds, unchecked := leftBehindHolds(bridge, in.SessionID)
	holdLines := leftBehindHoldLines(holds, unchecked)
	holdShow := leftBehindHoldShow(holds, unchecked)
	// Every line for the model goes through lines, which keeps the total inside the session start budget; see fitSessionLines.
	var lines sessionLines
	if carryErr != nil {
		lines.add(linePriorityCarryErr, fmt.Sprintf("starship: could not carry the earlier session's runs over: %v", carryErr))
	}
	for _, l := range holdLines {
		lines.add(linePriorityLeftBehindHold, l)
	}
	// The reply is JSON: what Claude reads goes in additionalContext, and one line for
	// the user goes in systemMessage, shown at startup without calling the model.
	reply := func(show, context string) int {
		json.NewEncoder(stdout).Encode(map[string]any{
			"systemMessage":      show,
			"hookSpecificOutput": map[string]any{"hookEventName": "SessionStart", "additionalContext": context},
		})
		return 0
	}
	// held is the session whose status can show the lines render holds: none once the session id could not be recorded.
	held := in.SessionID
	// finish replies with head, the text that goes first, and then the collected lines.
	finish := func(show, head string, extra int) int {
		return reply(show, head+lines.render(bridge, held, head, extra))
	}
	var envNote string
	if f := os.Getenv("CLAUDE_ENV_FILE"); in.SessionID != "" {
		var env *os.File
		var err error
		if f == "" {
			err = errors.New("CLAUDE_ENV_FILE is not set")
		} else {
			env, err = os.OpenFile(f, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		}
		if err == nil {
			// The session's own commands run the bridge's ensign, found on PATH. Bash sources the setup file a run writes later; PowerShell, which takes only assignments, gets the environment now.
			var content string
			if plainEnvFile() {
				content, envNote = plainSessionEnv(bridge, in.SessionID)
			} else {
				content = fmt.Sprintf("export STARSHIP_SESSION=%s\nexport PATH=%s:\"$PATH\"\n",
					in.SessionID, shellQuote(posixPath(filepath.Join(bridge, ".starship", "bin"), hostOS == "windows"))) +
					sourceSetupLine(bridge, in.SessionID)
			}
			_, err = io.WriteString(env, content)
			env.Close()
		}
		lines.add(linePriorityEnv, envNote)
		if err != nil {
			held = ""
			// On SessionStart exit 2 blocks nothing, and JSON at exit 0 is the documented way to reach both the model and the user.
			lines.add(linePriorityNotReady, fmt.Sprintf("starship: could not record the session id: %v", err))
			return finish(fmt.Sprintf("Starship could not record this session's id, so it isn't working in this session: %v.", err)+leftBehindShow(carryErr)+holdShow, "", 0)
		}
	}
	notReady := func(err error) int {
		lines.add(linePriorityNotReady, fmt.Sprintf("starship: this bridge is not ready: %v", err))
		return finish("Starship is not ready in this bridge. Ask Claude to set it up."+leftBehindShow(carryErr)+holdShow, "", 0)
	}
	bf, err := loadBridgeFile(bridge)
	if err == nil {
		_, err = controlPlaneDir(bridge, bf)
	}
	if err != nil {
		return notReady(err)
	}
	if in.SessionID != "" {
		writeFile(sessionFile(bridge, in.SessionID)+".pin", pinnedCommit(bridge)+"\n")
		if in.Source == "compact" || in.Source == "clear" {
			clearTopicMarkers(bridge, in.SessionID)
		}
	}
	// Hand edits to notes/ are committed first: a dirty tracked file would stop the sync. A compaction happens mid-session, when the session's own filing may be half done.
	synced := false
	// A pull whose output is discarded (the notes commit's push) is not told to the session at start, so the mark stays before it and the Stop hook reports it.
	incomingMark := incomingEnd(bridge)
	loggedAtStart := incomingMark
	if in.Source != "compact" {
		var note string
		if note, synced = commitNotes(bridge); note != "" {
			lines.add(linePrioritySync, note)
		}
	}
	if !synced {
		if note := syncBridge(bridge, in.SessionID); note != "" {
			lines.add(linePrioritySync, note)
		}
		incomingMark = incomingEnd(bridge)
	}
	// A session that keeps its id (compact, resume) keeps its mark unless it had been told everything logged before this start.
	if in.SessionID != "" {
		if mark, has := readIncomingMark(bridge, in.SessionID); !has || mark >= loggedAtStart {
			setIncomingMark(bridge, in.SessionID, incomingMark)
		}
	}
	if note := migrateWorkspaces(bridge); note != "" {
		lines.add(linePriorityMigrate, note)
	}
	if note, err := migrateRecords(bridge); err != nil {
		lines.add(linePriorityMigrate, "starship: "+err.Error())
	} else if note != "" {
		lines.add(linePriorityMigrate, note)
	}
	if linkStale(bridge) {
		live, err := liveRuns(bridge)
		if err != nil {
			return notReady(err)
		}
		if len(live) == 0 {
			if err := link(bridge, false, nil); err != nil {
				return notReady(err)
			}
		}
	}
	addGitattributes(bridge)
	dropSessionImport(bridge)
	updateHeartbeat(bridge)
	if note := splitHistory(bridge); note != "" {
		lines.add(linePrioritySplitHistory, note)
	}
	// The sync may have pulled a changed bridge.yaml, which the settings must follow.
	if bf, err = loadBridgeFile(bridge); err != nil {
		return notReady(err)
	}
	if err := upgradeHookSettings(bridge, bf); err != nil {
		var note *settingsNote
		if !errors.As(err, &note) {
			return notReady(err)
		}
		lines.add(linePriorityBashGuard, note.msg)
	}
	var guardMissing bool
	if note := bashGuardNote(bridge); note != "" {
		lines.add(linePriorityBashGuard, note)
		guardMissing = true
	}
	// Removing the last declaration changes the role tool lines too, so the gate is the signature alone.
	restart := agentsFrom != agentsSignature(bridge)
	removeOldExe(bridge)
	ready := readyHeading(version, bridge)
	if restart {
		lines.add(linePriorityConnectorRestart, "starship: the role definitions in .claude/agents changed; claude must be restarted for them to apply")
	}
	lines.add(linePriorityStrandedRetire, retryStrandedRetires(bridge, in.SessionID))
	// The manual goes to the session through this hook, not CLAUDE.md, because Claude
	// Code gives CLAUDE.md to every subagent too. SessionStart also fires after a
	// compaction, so the manual comes back when the context is summarised.
	manual, err := os.ReadFile(filepath.Join(bridge, ".starship", "session.md"))
	if err != nil {
		lines.add(linePriorityNotReady, "starship: the session manual is missing; run ensign link")
		return finish("Starship is not ready in this bridge. Ask Claude to set it up."+leftBehindShow(carryErr)+holdShow, ready, 0)
	}
	head := ready + "\n" + string(manual)
	if cp, err := controlPlaneDir(bridge, bf); err == nil {
		for _, l := range brokenRoleLines(bridge, cp) {
			lines.add(linePriorityBrokenExtension, l)
		}
	}
	if pending, _ := readerFactsPending(bridge); pending {
		lines.add(linePriorityReaderFacts, readerFactsLine())
	}
	for _, l := range impactWarnings(bridge) {
		lines.add(linePriorityImpactUse, "starship: "+l)
	}
	if requestCommands(bridge) != "" {
		lines.add(linePriorityRequest, "To carry out a request like squashing commits or curating skills: read `ensign help requests` for the requests this bridge answers and the command for each.")
	}
	lines.add(linePriorityNotesInbox, notesInboxLine(bridge))
	lines.add(linePriorityNotesIndex, notesIndex(bridge))
	if projects, err := os.ReadDir(filepath.Join(bridge, "projects")); err == nil {
		for _, e := range projects {
			if w := projectNotesWarning(bridge, e.Name()); w != "" {
				lines.add(linePriorityNotesBudget, "starship: "+w)
			}
		}
	}
	// A compaction or clear replaces the context, so the task's project notes, which task open printed into it, must be read again: the line names them and the gate holds work until they are. The line is fixed text, so the lines leave room for it.
	var notes string
	if in.Source == "compact" || in.Source == "clear" {
		notes = notesReadLine(bridge, in.SessionID, sessionTask(bridge, in.SessionID))
	}
	// The rules files are read again at every start, whatever its source, because a session that resumes does not have them in its context. The line is fixed text too.
	notes += rulesReadLine(bridge, in.SessionID, sessionTask(bridge, in.SessionID))
	ctx := head + lines.render(bridge, in.SessionID, head, contextChars(notes)) + notes
	show := readyLine(version, bridge)
	if restart {
		show += " · role definitions changed: restart claude for them to apply"
	}
	if guardMissing {
		show += " · Bash guards missing: see .claude/settings.json"
	}
	if keep, err := bf.keepRuns(); err != nil {
		fmt.Fprintln(stderr, "starship:", err)
	} else {
		res := gcRuns(bridge, keep, sessionStartGCCap)
		if res.Removed > 0 {
			show += fmt.Sprintf(" · cleaned up %d old runs", res.Removed)
			if res.More {
				show += " (more will be cleaned at the next session start)"
			}
		}
		if res.Failed > 0 {
			show += fmt.Sprintf(" · could not delete %d old runs", res.Failed)
		}
		if res.OpenFailed > 0 {
			show += fmt.Sprintf(" · could not open %d old runs", res.OpenFailed)
		}
		if res.ScratchFailed > 0 {
			show += fmt.Sprintf(" · could not empty %d scratch folders", res.ScratchFailed)
		}
		if res.ListFailed {
			show += " · could not list the runs"
		}
		if res.HeldFailed {
			show += " · could not list the held sessions"
		}
		if res.SessionsListFailed {
			show += " · could not list the session files"
		}
		if res.SessionFilesFailed > 0 {
			show += fmt.Sprintf(" · could not sweep %d session files", res.SessionFilesFailed)
		}
		if res.Records > 0 {
			show += fmt.Sprintf(" · removed %d publish records of closed or vanished tasks", res.Records)
		}
		if res.RecordsFailed > 0 {
			show += fmt.Sprintf(" · could not sweep %d publish records of closed or vanished tasks", res.RecordsFailed)
		}
	}
	return reply(show+leftBehindShow(carryErr)+holdShow, ctx)
}

// projectNotesBudget is the size of project.md, in bytes, past which it is flagged: a project's standing instructions are read whole after a compaction, so they stay short.
const projectNotesBudget = 8000

// beforeHandback is settings as ensign wrote them before it registered PostToolUse and
// matched SubagentHandback.
func beforeHandback(settings string) string {
	settings = narrowMatcher(settings)
	i := strings.Index(settings, `    "PostToolUse"`)
	j := strings.Index(settings[i:], "\n")
	settings = settings[:i] + settings[i+j+1:]
	return strings.Replace(settings, "|SubagentHandback", "", 1)
}

// beforeTaskStopPost is settings as ensign wrote them before PostToolUse matched TaskStop.
func beforeTaskStopPost(settings string) string {
	return strings.Replace(settings, `"matcher": "Agent|Task|Bash|Edit|Write|NotebookEdit|TaskStop"`, `"matcher": "Agent|Task|Bash|Edit|Write|NotebookEdit"`, 1)
}

// beforeEditPost is settings as ensign wrote them before PostToolUse matched Edit, Write and NotebookEdit.
func beforeEditPost(settings string) string {
	return strings.Replace(beforeTaskStopPost(settings), `"matcher": "Agent|Task|Bash|Edit|Write|NotebookEdit"`, `"matcher": "Agent|Task|Bash"`, 1)
}

// narrowMatcher is settings as ensign wrote them before PreToolUse matched every tool.
func narrowMatcher(settings string) string {
	return strings.Replace(settings, `"matcher": "`+preMatcher, `"matcher": "Agent|Task|Edit|Write|NotebookEdit|SubagentHandback|Bash`, 1)
}

// withoutBash is settings as ensign wrote them before it matched Bash on PreToolUse.
func withoutBash(settings string) string {
	return strings.Replace(narrowMatcher(settings), `|Bash", "hooks"`, `", "hooks"`, 1)
}

// addGitattributes gives an existing bridge the .gitattributes that init writes, so its text files are LF on every machine, and commits just that file; committed blobs are not rewritten. Tracked files with uncommitted changes defer it to the next session. A non-blocking lock on .starship/gitattributes.lock keeps concurrent sessions from racing; a session that cannot take it skips. A .gitattributes that an interrupted attempt left untracked or staged, not in HEAD and holding exactly the expected content, is committed in place; any other .gitattributes is left alone. On a failure it removes and unstages the file unless HEAD has it, so the next session retries.
func addGitattributes(bridge string) {
	f := filepath.Join(bridge, ".gitattributes")
	if os.MkdirAll(filepath.Join(bridge, ".starship"), 0o755) != nil {
		return
	}
	lock := flock.New(filepath.Join(bridge, ".starship", "gitattributes.lock"))
	if ok, err := lock.TryLock(); err != nil || !ok {
		return
	}
	defer lock.Unlock()
	if !isGit(bridge) {
		return
	}
	data, rerr := os.ReadFile(f)
	leftover := rerr == nil
	if rerr != nil && !errors.Is(rerr, fs.ErrNotExist) {
		return
	}
	if leftover && (string(data) != bridgeGitattributes || git(bridge, "cat-file", "-e", "HEAD:.gitattributes") == nil) {
		return
	}
	dirty, err := gitOut(bridge, "status", "--porcelain", "-z", "--untracked-files=no")
	if err != nil {
		return
	}
	if dirty != "" && !(leftover && (dirty == "A  .gitattributes\x00" || dirty == "AM .gitattributes\x00")) {
		return
	}
	if !leftover {
		// Exclusive create: only the session that makes the file may commit or undo it.
		file, err := os.OpenFile(f, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err != nil {
			return
		}
		_, werr := file.WriteString(bridgeGitattributes)
		if cerr := file.Close(); werr != nil || cerr != nil {
			os.Remove(f)
			return
		}
	}
	if git(bridge, "add", "--", ".gitattributes") != nil ||
		git(bridge, "commit", "-q", "-m", "Keep the bridge's text files at LF line endings", "--", ".gitattributes") != nil {
		// A concurrent session may have committed it already; then it is theirs to keep.
		if git(bridge, "cat-file", "-e", "HEAD:.gitattributes") != nil {
			os.Remove(f)
			git(bridge, "reset", "-q", "--", ".gitattributes")
		}
		return
	}
	// checkout-index skips files git thinks are unchanged, even with -f, so write the index's LF content over each CRLF working copy. Writing in place never leaves a file missing.
	eol, _ := gitOut(bridge, "ls-files", "-z", "--eol")
	var rewritten []string
	for _, rec := range strings.Split(eol, "\x00") {
		info, path, ok := strings.Cut(rec, "\t")
		if !ok || !strings.Contains(info, "w/crlf") || strings.Contains(info, "i/crlf") || strings.Contains(info, "i/mixed") {
			continue
		}
		if data, err := exec.Command("git", "-C", bridge, "cat-file", "--filters", ":"+path).Output(); err == nil {
			if os.WriteFile(filepath.Join(bridge, filepath.FromSlash(path)), data, 0o644) == nil {
				rewritten = append(rewritten, path)
			}
		}
	}
	// The index still records the CRLF size, which status reads as a change; re-hashing the same content as the index blob refreshes that without staging anything.
	if len(rewritten) > 0 {
		cmd := exec.Command("git", "-C", bridge, "update-index", "-z", "--stdin")
		cmd.Stdin = strings.NewReader(strings.Join(rewritten, "\x00") + "\x00")
		cmd.Run()
	}
}

// updateHeartbeat replaces the old heartbeat paragraph in a bridge's CLAUDE.md with one
// scoped to the session agent, and commits that. A CLAUDE.md with someone's uncommitted
// edits, or without the old paragraph, is left alone.
func updateHeartbeat(bridge string) {
	f := filepath.Join(bridge, "CLAUDE.md")
	data, err := os.ReadFile(f)
	if err != nil {
		return
	}
	// A checkout with CRLF endings (Windows, core.autocrlf) keeps them.
	from, to := oldHeartbeat, heartbeat
	if !strings.Contains(string(data), from) {
		from, to = strings.ReplaceAll(from, "\n", "\r\n"), strings.ReplaceAll(to, "\n", "\r\n")
	}
	if !strings.Contains(string(data), from) {
		return
	}
	tracked := isGit(bridge)
	if tracked {
		if dirty, err := gitOut(bridge, "status", "--porcelain", "--", "CLAUDE.md"); err != nil || dirty != "" {
			return
		}
	}
	updated := strings.Replace(string(data), from, to, 1)
	if os.WriteFile(f, []byte(updated), 0o644) == nil && tracked {
		git(bridge, "commit", "-q", "-m", "Scope the heartbeat rule to the session agent", "--", "CLAUDE.md")
	}
}

// splitHistory moves each task's "## Progress log" section out of task.md into a new
// history.md beside it, and commits that. In a git bridge, a task with uncommitted changes
// to either file is left alone, as is one that already has a history.md. It returns what
// the session needs to be told.
func splitHistory(bridge string) string {
	tracked := isGit(bridge)
	files, lerr := taskFiles(bridge)
	var moved, notes []string
	if lerr != nil {
		notes = append(notes, fmt.Sprintf("starship: could not list every task to split its progress log: %v", lerr))
	}
	for _, tf := range files {
		func() {
			dir := filepath.Dir(tf)
			task := filepath.Base(filepath.Dir(filepath.Dir(dir))) + "/" + filepath.Base(dir)
			lock := taskStateFile(bridge, task, "", ".journal.lock")
			if err := os.MkdirAll(filepath.Dir(lock), 0o755); err != nil {
				notes = append(notes, fmt.Sprintf("starship: could not lock %s to split its progress log: %v", relTo(bridge, dir), err))
				return
			}
			l := flock.New(lock)
			if err := l.Lock(); err != nil {
				notes = append(notes, fmt.Sprintf("starship: could not lock %s to split its progress log: %v", relTo(bridge, dir), err))
				return
			}
			defer l.Unlock()
			hf := filepath.Join(dir, "history.md")
			data, err := os.ReadFile(tf)
			if err != nil {
				return
			}
			lines := strings.SplitAfter(string(data), "\n")
			start := -1
			for i, l := range lines {
				if strings.TrimSpace(l) == "## Progress log" {
					start = i
					break
				}
			}
			if start < 0 {
				return
			}
			rel := relTo(bridge, dir)
			if _, err := os.Stat(hf); err == nil {
				notes = append(notes, fmt.Sprintf("starship: %s has a progress log in task.md and a history.md; merge them by hand", rel))
				return
			}
			if tracked {
				dirty, err := gitOut(bridge, "status", "--porcelain", "--", ":(literal)"+tf, ":(literal)"+hf)
				if err != nil {
					notes = append(notes, fmt.Sprintf("starship: could not read the git status of %s (%v), so its progress log was not split", rel, err))
					return
				}
				if dirty != "" {
					return
				}
			}
			end := len(lines)
			for i := start + 1; i < len(lines); i++ {
				if strings.HasPrefix(lines[i], "## ") {
					end = i
					break
				}
			}
			entries := strings.ReplaceAll(strings.TrimSpace(strings.Join(lines[start+1:end], "")), "\r\n", "\n")
			rest := lines[:start]
			if end < len(lines) {
				rest = append(rest, lines[end:]...)
			} else {
				for len(rest) > 1 && strings.TrimSpace(rest[len(rest)-1]) == "" {
					rest = rest[:len(rest)-1]
				}
			}
			history := historyHeading(filepath.Base(dir)) + entries + "\n"
			if strings.Contains(string(data), "\r\n") {
				history = strings.ReplaceAll(history, "\n", "\r\n")
			}
			if err := os.WriteFile(hf, []byte(history), 0o644); err != nil {
				notes = append(notes, fmt.Sprintf("starship: could not write %s: %v", hf, err))
				return
			}
			if err := os.WriteFile(tf, []byte(strings.Join(rest, "")), 0o644); err != nil {
				os.Remove(hf)
				notes = append(notes, fmt.Sprintf("starship: could not write %s: %v", tf, err))
				return
			}
			moved = append(moved, tf, hf)
		}()
	}
	if len(moved) > 0 && tracked {
		if err := git(bridge, append([]string{"add", "--"}, literalPathspecs(moved)...)...); err != nil {
			notes = append(notes, fmt.Sprintf("starship: split the progress logs but could not stage them: %v", err))
		} else if err := git(bridge, append([]string{"commit", "-q", "-m", "Move each task's progress log into history.md", "--"}, literalPathspecs(moved)...)...); err != nil {
			notes = append(notes, fmt.Sprintf("starship: split the progress logs but could not commit them: %v", err))
		}
	}
	return strings.Join(notes, "\n")
}

// dropSessionImport removes the manual's import from a bridge's CLAUDE.md, left there by
// older versions of ensign init, and commits that. A CLAUDE.md with someone's uncommitted
// edits is left alone.
func dropSessionImport(bridge string) {
	f := filepath.Join(bridge, "CLAUDE.md")
	data, err := os.ReadFile(f)
	if err != nil || !strings.Contains(string(data), sessionImport) {
		return
	}
	tracked := isGit(bridge)
	if tracked {
		if dirty, err := gitOut(bridge, "status", "--porcelain", "--", "CLAUDE.md"); err != nil || dirty != "" {
			return
		}
	}
	var keep []string
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) != sessionImport {
			keep = append(keep, line)
		}
	}
	if os.WriteFile(f, []byte(strings.Join(keep, "\n")), 0o644) == nil && tracked {
		git(bridge, "commit", "-q", "-m", "Load the session manual from the SessionStart hook", "--", "CLAUDE.md")
	}
}

// finishIfTerminal closes out a run that this call made terminal: it finishes the run, and for a sequence saves and advances to the next step. A failed advance is only reported.
func finishIfTerminal(r *RunFiles, wasTerminal bool, stderr io.Writer) error {
	// Finished is set only by finishRun, and the advance follows it in the same call: a run already finished was advanced by whoever finished it, and a second advance would queue its failures again.
	if wasTerminal || r.State.Finished || !r.State.terminal() {
		return nil
	}
	stopBuiltServices(r, time.Now().Add(recoveryDownLimit))
	finishRun(r)
	if r.State.Sequence {
		// Saved first: the next step reads this run's final state from disk.
		if err := r.save(); err != nil {
			return err
		}
		if _, err := advanceSequence(r.Snap.Bridge, r.State.Session); err != nil {
			fmt.Fprintln(stderr, "ensign: could not advance the sequence:", err)
			// A hook's stderr never reaches the session, so the failure is also queued in the sequence's report.
			if qerr := queueSequenceFailure(r.Snap.Bridge, r.State.Session, r.State.Run, "could not advance the sequence: "+oneLine(err)); qerr != nil && r.warn == nil {
				r.warn = fmt.Errorf("could not advance the sequence: %v (and could not queue that for the session: %v)", oneLine(err), oneLine(qerr))
			}
		}
	}
	return nil
}

func readyHeading(version, bridge string) string {
	return fmt.Sprintf("STARSHIP-READY ensign %s bridge %s\n", version, bridge)
}

// readyLine is the head of the line shown to the user at session start: the version, when there is one, right after "bridge", then the bridge's name.
func readyLine(version, bridge string) string {
	head := "Starship ready · bridge"
	if version != "" && version != "dev" {
		head += " v" + strings.TrimPrefix(version, "v")
	}
	return head + " (" + filepath.Base(bridge) + ")"
}
