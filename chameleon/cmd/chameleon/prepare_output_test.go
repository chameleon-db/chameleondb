package main

import (
	"errors"
	"os"
	"testing"

	"github.com/chameleon-db/chameleondb/chameleon/internal/cliout"
	"github.com/fatih/color"
	"github.com/spf13/cobra"
)

// saveOutputState restores the package state that prepareOutput changes.
func saveOutputState(t *testing.T) {
	t.Helper()
	oldJSON, oldMode, oldStdout := jsonOutput, jsonMode, jsonStdout
	oldOS, oldColor, oldNoColor, oldCmd := os.Stdout, color.Output, color.NoColor, jsonCommand
	t.Cleanup(func() {
		jsonOutput, jsonMode, jsonStdout = oldJSON, oldMode, oldStdout
		os.Stdout, color.Output, color.NoColor, jsonCommand = oldOS, oldColor, oldNoColor, oldCmd
	})
}

func TestPrepareOutputWithoutJSONDoesNothing(t *testing.T) {
	saveOutputState(t)
	jsonOutput, jsonMode = false, false
	before := os.Stdout

	if err := prepareOutput(&cobra.Command{Use: "anything"}, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if jsonMode || os.Stdout != before {
		t.Fatal("stdout must not be redirected without --json")
	}
}

func TestPrepareOutputRejectsJSONOnUnsupportedCommand(t *testing.T) {
	saveOutputState(t)
	jsonOutput, jsonMode = true, false

	err := prepareOutput(&cobra.Command{Use: "journal"}, nil)
	if err == nil {
		t.Fatal("want usage_error for a command without --json support")
	}
	if got := cliout.ExitCodeOf(err); got != 2 {
		t.Fatalf("want exit 2 (usage_error), got %d", got)
	}
	if jsonMode {
		t.Fatal("stdout must not be redirected for a rejected command")
	}
}

func TestPrepareOutputEnablesJSONMode(t *testing.T) {
	saveOutputState(t)
	jsonOutput, jsonMode = true, false
	cmd := &cobra.Command{Use: "validate"}
	supportJSON(cmd)
	realStdout := os.Stdout

	if err := prepareOutput(cmd, nil); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !jsonMode || jsonStdout != realStdout || os.Stdout != os.Stderr {
		t.Fatal("stdout must go to stderr and the real stdout must be kept for the envelope")
	}
}

// check has its own --json (the editor format). Execute() sets the global
// flag when it sees --json in the arguments; prepareOutput must undo that for
// check, without rejecting it and without redirecting stdout.
func TestPrepareOutputLetsCheckKeepItsOwnJSON(t *testing.T) {
	saveOutputState(t)
	jsonOutput, jsonMode = true, false
	before := os.Stdout

	if err := prepareOutput(checkCmd, nil); err != nil {
		t.Fatalf("check --json must not be rejected: %v", err)
	}
	if jsonOutput {
		t.Fatal("the global flag must be off for check, or finish() prints the envelope")
	}
	if jsonMode || os.Stdout != before {
		t.Fatal("stdout must not be redirected for check")
	}
	if jsonCommand != checkCmd.CommandPath() {
		t.Fatalf("jsonCommand = %q", jsonCommand)
	}
}

func TestPrepareOutputErrorIsCliout(t *testing.T) {
	saveOutputState(t)
	jsonOutput = true
	err := prepareOutput(&cobra.Command{Use: "x"}, nil)
	var ce *cliout.Error
	if !errors.As(err, &ce) || ce.Code != cliout.CodeUsage {
		t.Fatalf("want *cliout.Error with CodeUsage, got %v", err)
	}
}
