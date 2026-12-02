package ast

import (
	"strings"

	"github.com/phillarmonic/drun/v2/internal/lexer"
)

// VariableStatement represents variable operations (let, set, transform)
type VariableStatement struct {
	Value     Expression
	Operation string
	Variable  string
	Function  string
	Arguments []string
	Token     lexer.Token

	// CaptureList marks `capture from shell ... as list $var`, which stores
	// each output line as one list element instead of one string.
	CaptureList bool
}

func (vs *VariableStatement) statementNode() {}
func (vs *VariableStatement) String() string {
	var out strings.Builder

	switch vs.Operation {
	case "let":
		out.WriteString("let ")
		out.WriteString(vs.Variable)
		out.WriteString(" = ")
		if vs.Value != nil {
			out.WriteString(vs.Value.String())
		}
	case "set":
		out.WriteString("set ")
		out.WriteString(vs.Variable)
		out.WriteString(" to ")
		if vs.Value != nil {
			out.WriteString(vs.Value.String())
		}
	case "transform":
		out.WriteString("transform ")
		out.WriteString(vs.Variable)
		out.WriteString(" with ")
		out.WriteString(vs.Function)
		if len(vs.Arguments) > 0 {
			out.WriteString(" ")
			out.WriteString(strings.Join(vs.Arguments, " "))
		}
	case "capture_shell":
		out.WriteString("capture from shell")
		if vs.Value != nil {
			out.WriteString(" \"")
			out.WriteString(vs.Value.String())
			out.WriteString("\"")
		}
		out.WriteString(" as ")
		if vs.CaptureList {
			out.WriteString("list ")
		}
		out.WriteString(vs.Variable)
	default:
		out.WriteString(vs.Operation)
		out.WriteString(" ")
		out.WriteString(vs.Variable)
		if vs.Value != nil {
			out.WriteString(" ")
			out.WriteString(vs.Value.String())
		}
	}

	return out.String()
}
