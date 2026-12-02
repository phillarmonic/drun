package ast

import (
	"fmt"
	"strings"
	"time"

	"github.com/phillarmonic/drun/v2/internal/lexer"
)

// ShellStatement represents shell command execution
type ShellStatement struct {
	Action               string
	Command              string
	CaptureVar           string
	ServiceName          string
	Commands             []string
	Token                lexer.Token
	Timeout              time.Duration // Bounds the run time; zero means no limit.
	Attached             bool
	Sudo                 bool // Escalate this single command rather than the task.
	StreamOutput         bool
	IsMultiline          bool
	ServiceScoped        bool
	ServiceNameIsLiteral bool
}

func (ss *ShellStatement) statementNode() {}
func (ss *ShellStatement) String() string {
	if ss.IsMultiline {
		var out string
		prefix := ss.Action
		if ss.ServiceScoped {
			if ss.ServiceNameIsLiteral {
				prefix += fmt.Sprintf(" in service \"%s\"", ss.ServiceName)
			} else {
				prefix += " in service " + ss.ServiceName
			}
		}
		if ss.Sudo {
			prefix += " with sudo"
		}
		out = prefix + ":"
		if ss.CaptureVar != "" {
			out = fmt.Sprintf("%s as %s:", prefix, ss.CaptureVar)
		}
		var outSb40 strings.Builder
		for _, cmd := range ss.Commands {
			outSb40.WriteString("\n  " + cmd)
		}
		out += outSb40.String()
		return out
	}

	var prefix string
	if ss.ServiceScoped {
		if ss.ServiceNameIsLiteral {
			prefix = fmt.Sprintf("%s in service \"%s\"", ss.Action, ss.ServiceName)
		} else {
			prefix = fmt.Sprintf("%s in service %s", ss.Action, ss.ServiceName)
		}
	} else {
		prefix = ss.Action
	}

	if ss.CaptureVar != "" {
		return fmt.Sprintf("%s \"%s\" as %s", prefix, ss.Command, ss.CaptureVar)
	}
	modifiers := ""
	if ss.Attached {
		modifiers += " attached"
	}
	if ss.Sudo {
		modifiers += " with sudo"
	}
	return fmt.Sprintf("%s \"%s\"%s", prefix, ss.Command, modifiers)
}
