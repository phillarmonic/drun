package parser

import (
	"testing"
	"time"

	"github.com/phillarmonic/drun/v2/internal/ast"
	"github.com/phillarmonic/drun/v2/internal/lexer"
)

// TestParser_ShellSudoModifier covers the `with sudo` clause on its own and in
// combination with the other modifiers, which may appear in any order.
func TestParser_ShellSudoModifier(t *testing.T) {
	tests := []struct {
		name        string
		body        string
		wantSudo    bool
		wantAttach  bool
		wantTimeout time.Duration
	}{
		{name: "single line", body: "  run \"make install\" with sudo", wantSudo: true},
		{name: "before attached", body: "  run \"npm run dev\" with sudo attached", wantSudo: true, wantAttach: true},
		{name: "after attached", body: "  run \"npm run dev\" attached with sudo", wantSudo: true, wantAttach: true},
		{name: "with timeout", body: "  run \"apt-get install -y jq\" with sudo timeout \"5m\"", wantSudo: true, wantTimeout: 5 * time.Minute},
		{name: "all modifiers", body: "  run \"make install\" attached with sudo timeout \"2s\"", wantSudo: true, wantAttach: true, wantTimeout: 2 * time.Second},
		{name: "no sudo", body: "  run \"make install\"", wantSudo: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stmt, ok := parseSingleStatement(t, tt.body).(*ast.ShellStatement)
			if !ok {
				t.Fatalf("Expected *ast.ShellStatement")
			}
			if stmt.Sudo != tt.wantSudo {
				t.Errorf("Expected sudo %v, got %v", tt.wantSudo, stmt.Sudo)
			}
			if stmt.Attached != tt.wantAttach {
				t.Errorf("Expected attached %v, got %v", tt.wantAttach, stmt.Attached)
			}
			if stmt.Timeout != tt.wantTimeout {
				t.Errorf("Expected timeout %v, got %v", tt.wantTimeout, stmt.Timeout)
			}
		})
	}
}

// TestParser_ShellSudoMultilineHeader covers the header form, where the clause
// sits before the colon that opens the script block.
func TestParser_ShellSudoMultilineHeader(t *testing.T) {
	stmt, ok := parseSingleStatement(t, "  run with sudo timeout \"3s\":\n    apt-get install jq").(*ast.ShellStatement)
	if !ok {
		t.Fatalf("Expected *ast.ShellStatement")
	}
	if !stmt.Sudo {
		t.Errorf("Expected the header form to escalate the whole script")
	}
	if stmt.Timeout != 3*time.Second {
		t.Errorf("Expected timeout 3s, got %v", stmt.Timeout)
	}
	if len(stmt.Commands) != 1 || stmt.Commands[0] != "apt-get install jq" {
		t.Errorf("Expected the script body to survive, got %v", stmt.Commands)
	}
}

// TestParser_ShellSudoRejected proves the clause stays on run, and that a bare
// `with` never silently becomes a sudo escalation.
func TestParser_ShellSudoRejected(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{name: "exec", body: "  exec \"date\" with sudo"},
		{name: "shell", body: "  shell \"pwd\" with sudo"},
		{name: "missing sudo", body: "  run \"make install\" with"},
		{name: "wrong noun", body: "  run \"make install\" with root"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := "version: 2.0\n\ntask \"test\":\n" + tt.body
			l := lexer.NewLexer(input)
			p := NewParser(l)
			p.ParseProgram()

			if len(p.Errors()) == 0 {
				t.Fatalf("Expected a parser error for %q", tt.body)
			}
		})
	}
}
