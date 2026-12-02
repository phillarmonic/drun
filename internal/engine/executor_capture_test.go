package engine

import (
	"bytes"
	"strconv"
	"strings"
	"testing"

	"github.com/phillarmonic/drun/v2/internal/domain/statement"
)

// Regression: executeCaptureStatement stored varStmt.Value verbatim without
// interpolating, so the documented timing idiom `capture start from now`
// stored the literal string "now". A bare `now` source must store the `now`
// builtin's epoch-seconds timestamp.
func TestCaptureFromNowStoresEpochSeconds(t *testing.T) {
	input := `version: 2.0

task "test":
	capture start_time from now
	capture end_time from now
	info "Start_time: {start_time}"
	info "End_time: {end_time}"
`

	output, err := executeRangeTask(t, input, "test", nil)
	if err != nil {
		t.Fatalf("Execution error: %v", err)
	}

	assertOutputNotContains(t, output, "Start_time: now")

	start := extractCaptureValue(t, output, "Start_time: ")
	end := extractCaptureValue(t, output, "End_time: ")

	startSec, err := strconv.ParseInt(start, 10, 64)
	if err != nil {
		t.Fatalf("Expected epoch-seconds start timestamp, got %q: %v\noutput:\n%s", start, err, output)
	}
	endSec, err := strconv.ParseInt(end, 10, 64)
	if err != nil {
		t.Fatalf("Expected epoch-seconds end timestamp, got %q: %v\noutput:\n%s", end, err, output)
	}
	if endSec < startSec {
		t.Errorf("Expected end timestamp >= start timestamp, got %d < %d", endSec, startSec)
	}
}

// Regression: capture-from-expression must interpolate its value the same way
// let/set do, storing the resolved text instead of the raw expression.
func TestCaptureInterpolatesExpressionLikeLetSet(t *testing.T) {
	input := `version: 2.0

task "test":
	set $who to "World"
	capture greeting from {$who}
	info "Greeting: {greeting}"
`

	// Verbose mode prints the captured value as stored, exposing whether the
	// raw expression or the interpolated text was persisted.
	output, err := executeRangeTask(t, input, "test", func(engine *Engine) {
		engine.SetVerbose(true)
	})
	if err != nil {
		t.Fatalf("Execution error: %v", err)
	}

	assertOutputContains(t, output, "Captured greeting: World", "Greeting: World")
	assertOutputNotContains(t, output, "Captured greeting: {$who}")
}

// TestCaptureListSplitsLinesAndKeepsSpaces proves that a list capture stores
// one list element per output line, spaces included, while a plain capture
// keeps the single trimmed string it has always stored.
func TestCaptureListSplitsLinesAndKeepsSpaces(t *testing.T) {
	const command = "printf 'a b\\nc d\\n'"

	tests := []struct {
		name        string
		captureList bool
	}{
		{name: "list capture stores one element per line", captureList: true},
		{name: "string capture keeps one string", captureList: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var output bytes.Buffer
			engine := NewEngine(&output)
			ctx := &ExecutionContext{Variables: map[string]string{}}

			stmt := &statement.Variable{
				Operation:   "capture_shell",
				Name:        "$lines",
				Value:       command,
				CaptureList: tt.captureList,
			}

			if err := engine.executeVariable(stmt, ctx); err != nil {
				t.Fatalf("executeVariable: %v", err)
			}

			if got := ctx.Variables["$lines"]; got != "a b\nc d" {
				t.Errorf("captured text = %q, want %q", got, "a b\nc d")
			}

			lines, hasList := ctx.Lists["$lines"]
			if !tt.captureList {
				if hasList {
					t.Errorf("plain capture stored a list: %#v", lines)
				}
				return
			}

			if !hasList {
				t.Fatal("list capture did not store a list")
			}
			want := []string{"a b", "c d"}
			if len(lines) != len(want) {
				t.Fatalf("list capture stored %d elements (%#v), want %d", len(lines), lines, len(want))
			}
			for i := range want {
				if lines[i] != want[i] {
					t.Errorf("element %d = %q, want %q", i, lines[i], want[i])
				}
			}
		})
	}
}

// TestSplitCapturedLinesTrimsOnlyLineTerminators pins the splitting rules: a
// trailing newline ends the last line, CRLF loses only the carriage return, and
// spaces inside a line survive untouched.
func TestSplitCapturedLinesTrimsOnlyLineTerminators(t *testing.T) {
	tests := []struct {
		name   string
		stdout string
		want   []string
	}{
		{name: "empty output", stdout: "", want: nil},
		{name: "single line", stdout: "only\n", want: []string{"only"}},
		{name: "padded spaces survive", stdout: "  a b  \n c d\n", want: []string{"  a b  ", " c d"}},
		{name: "crlf loses the carriage return", stdout: "a b\r\nc d\r\n", want: []string{"a b", "c d"}},
		{name: "blank line in the middle is an element", stdout: "a\n\nb\n", want: []string{"a", "", "b"}},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := splitCapturedLines(tt.stdout)
			if len(got) != len(tt.want) {
				t.Fatalf("splitCapturedLines(%q) = %#v, want %#v", tt.stdout, got, tt.want)
			}
			for i := range tt.want {
				if got[i] != tt.want[i] {
					t.Errorf("element %d = %q, want %q", i, got[i], tt.want[i])
				}
			}
		})
	}
}

// extractCaptureValue returns the text after prefix on the line that contains
// prefix (e.g. "Start_time: " -> the captured value, ignoring leading output
// decorations such as the info icon).
func extractCaptureValue(t *testing.T, output, prefix string) string {
	t.Helper()
	for line := range strings.SplitSeq(output, "\n") {
		if _, after, ok := strings.Cut(line, prefix); ok {
			return strings.TrimSpace(after)
		}
	}
	t.Fatalf("Expected output line containing %q, but got:\n%s", prefix, output)
	return ""
}
