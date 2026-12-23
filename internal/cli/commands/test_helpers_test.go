package commands

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"testing"

	"github.com/spf13/cobra"
)

// captureStdout redirects os.Stdout for the duration of fn() and returns
// whatever was written to it. It is safe to call from parallel tests as long
// as each test restores os.Stdout on return (which this helper guarantees).
func captureStdout(t *testing.T, fn func()) string {
	t.Helper()

	origStdout := os.Stdout
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe(): %v", err)
	}
	os.Stdout = w

	fn()

	_ = w.Close()
	os.Stdout = origStdout

	var buf bytes.Buffer
	if _, err := io.Copy(&buf, r); err != nil {
		t.Fatalf("io.Copy: %v", err)
	}
	_ = r.Close()
	return buf.String()
}

// parseEnvelope parses a JSON envelope from s and returns the data map.
func parseEnvelope(t *testing.T, s string) map[string]any {
	t.Helper()
	var envelope map[string]any
	if err := json.Unmarshal([]byte(s), &envelope); err != nil {
		t.Fatalf("output not valid JSON: %v\noutput: %s", err, s)
	}
	return envelope
}

// runCaptured runs one command tree, returning what it wrote to stdout and stderr.
func runCaptured(t *testing.T, register func(*cobra.Command), args ...string) (string, string, error) {
	t.Helper()
	root := &cobra.Command{Use: "notion-cli", SilenceErrors: true, SilenceUsage: true}
	register(root)
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	var err error
	stdout := captureStdout(t, func() { err = root.Execute() })
	return stdout + out.String(), errOut.String(), err
}

// envelopeData returns the data object of a success envelope.
func envelopeData(t *testing.T, s string) map[string]any {
	t.Helper()
	data, ok := parseEnvelope(t, s)["data"].(map[string]any)
	if !ok {
		t.Fatalf("envelope has no data object: %s", s)
	}
	return data
}
