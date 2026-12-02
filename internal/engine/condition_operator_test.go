package engine

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestUnsupportedConditionOperatorFails pins the fix for `if $path contains "x"`:
// the condition used to fall through to non-empty-string truthiness and always
// take the true branch. It must now fail with an error that names the operator.
func TestUnsupportedConditionOperatorFails(t *testing.T) {
	input := `version: 2.0

task "check":
  given $path defaults to "src/main.go"
  if $path contains "src":
    info "CONTAINS_TRUE"
  else:
    info "CONTAINS_FALSE"`

	program, err := ParseString(input)
	if err != nil {
		t.Fatalf("parse failed: %v", err)
	}

	var output bytes.Buffer
	err = NewEngine(&output).Execute(program, "check")
	if err == nil {
		t.Fatal("execution succeeded, want an unsupported operator error")
	}
	if !strings.Contains(err.Error(), "contains") {
		t.Errorf("error %q does not name the operator", err)
	}
	if strings.Contains(output.String(), "CONTAINS_TRUE") || strings.Contains(output.String(), "CONTAINS_FALSE") {
		t.Errorf("output %q ran a branch, want the condition rejected before execution", output.String())
	}
}

func TestUnsupportedConditionOperatorsAreRejected(t *testing.T) {
	tests := []struct {
		condition string
		operator  string
	}{
		{condition: `$path contains "src"`, operator: "contains"},
		{condition: `$path does not contain "src"`, operator: "does not contain"},
		{condition: `$path starts with "src"`, operator: "starts with"},
		{condition: `$path ends with ".go"`, operator: "ends with"},
		{condition: `$path matches "^src"`, operator: "matches"},
		{condition: `$env equals "production"`, operator: "equals"},
		{condition: `$env not equals "production"`, operator: "not equals"},
		{condition: `$env == "production"`, operator: "=="},
		{condition: `$env != "production"`, operator: "!="},
		{condition: `$count > 0`, operator: ">"},
		{condition: `$count >= 1`, operator: ">="},
		{condition: `$count < 10`, operator: "<"},
		{condition: `$count <= 10`, operator: "<="},
		{condition: `$var exists`, operator: "exists"},
		{condition: `not $path contains "src"`, operator: "contains"},
	}

	for _, tt := range tests {
		t.Run(tt.condition, func(t *testing.T) {
			err := validateConditionSyntax(tt.condition)
			if err == nil {
				t.Fatalf("validateConditionSyntax(%q) = nil, want an error", tt.condition)
			}
			if !strings.Contains(err.Error(), tt.operator) {
				t.Errorf("error %q does not name operator %q", err, tt.operator)
			}
		})
	}
}

// TestSupportedConditionFormsStillEvaluate is the regression table for every
// condition family that runs through evaluateCondition.
func TestSupportedConditionFormsStillEvaluate(t *testing.T) {
	dir := t.TempDir()
	filePath := filepath.Join(dir, "present.txt")
	if err := os.WriteFile(filePath, []byte("drun\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	emptyDir := filepath.Join(dir, "empty")
	if err := os.Mkdir(emptyDir, 0o750); err != nil {
		t.Fatal(err)
	}
	fullDir := filepath.Join(dir, "full")
	if err := os.Mkdir(fullDir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(fullDir, "file.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}

	t.Setenv("DRUN_CONDITION_OPERATOR_TEST", "value")
	t.Setenv("DRUN_CONDITION_OPERATOR_MISSING", "")
	if err := os.Unsetenv("DRUN_CONDITION_OPERATOR_MISSING"); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name      string
		condition string
		want      bool
	}{
		{name: "string equality true", condition: `$name is "drun"`, want: true},
		{name: "string equality false", condition: `$name is "bash"`, want: false},
		{name: "string inequality true", condition: `$name is not "bash"`, want: true},
		{name: "string inequality false", condition: `$name is not "drun"`, want: false},
		{name: "is empty false", condition: `$name is empty`, want: false},
		{name: "is empty true", condition: `$empty is empty`, want: true},
		{name: "is not empty true", condition: `$name is not empty`, want: true},
		{name: "is not empty false", condition: `$empty is not empty`, want: false},
		{name: "boolean literal true", condition: `true`, want: true},
		{name: "boolean literal false", condition: `false`, want: false},
		{name: "negated literal", condition: `not true`, want: false},
		{name: "env exists", condition: `env DRUN_CONDITION_OPERATOR_TEST exists`, want: true},
		{name: "env missing", condition: `env DRUN_CONDITION_OPERATOR_MISSING exists`, want: false},
		{name: "env is value", condition: `env DRUN_CONDITION_OPERATOR_TEST is "value"`, want: true},
		{name: "env is not value", condition: `env DRUN_CONDITION_OPERATOR_TEST is not "other"`, want: true},
		{name: "env is not empty", condition: `env DRUN_CONDITION_OPERATOR_TEST is not empty`, want: true},
		{name: "env missing is empty", condition: `env DRUN_CONDITION_OPERATOR_MISSING is empty`, want: true},
		{name: "file exists", condition: `file "` + filePath + `" exists`, want: true},
		{name: "file missing", condition: `file "` + filePath + `.missing" not exists`, want: true},
		{name: "file does not exist", condition: `file "` + filePath + `.missing" does not exist`, want: true},
		{name: "folder exists", condition: `folder "` + emptyDir + `" exists`, want: true},
		{name: "folder is empty", condition: `folder "` + emptyDir + `" is empty`, want: true},
		{name: "folder is not empty", condition: `folder "` + fullDir + `" is not empty`, want: true},
		{name: "quoted operator word is a value", condition: `$name is "contains"`, want: false},
	}

	engine := NewEngine(io.Discard)
	ctx := &ExecutionContext{
		Variables: map[string]string{"name": "drun", "empty": ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := validateConditionSyntax(tt.condition); err != nil {
				t.Fatalf("validateConditionSyntax(%q) = %v, want nil", tt.condition, err)
			}
			got := engine.evaluateCondition(tt.condition, ctx)
			if got != tt.want {
				t.Errorf("evaluateCondition(%q) = %v, want %v", tt.condition, got, tt.want)
			}
		})
	}
}

// TestSupportedConditionFamiliesPassValidation covers the families that run
// through their own evaluators rather than evaluateCondition. Validation must
// leave them alone.
func TestSupportedConditionFamiliesPassValidation(t *testing.T) {
	conditions := []string{
		`file "generated.json" matches file "vendored.json"`,
		`file "generated.json" not matches file "vendored.json"`,
		`$left is older than version "1.2.3"`,
		`$left is newer than version "1.2.3"`,
		`port 5432 is open on "localhost"`,
		`port 5432 is not open on "localhost" with timeout "2s"`,
		`docker network "proxy" exists`,
		`docker network "proxy" not exists`,
		`docker network "contains x" exists`,
		`path "bin/app.jar" is a symlink`,
		`path "bin/app.jar" is not a symlink`,
	}

	for _, condition := range conditions {
		t.Run(condition, func(t *testing.T) {
			if err := validateConditionSyntax(condition); err != nil {
				t.Errorf("validateConditionSyntax(%q) = %v, want nil", condition, err)
			}
		})
	}
}
