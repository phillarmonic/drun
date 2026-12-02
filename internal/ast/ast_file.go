package ast

import (
	"fmt"

	"github.com/phillarmonic/drun/v2/internal/lexer"
)

// FileStatement represents file system operations
type FileStatement struct {
	Replacements map[string]string
	Action       string
	Target       string
	Source       string
	Content      string
	Mode         string // octal permission for write/append, empty means the default
	CaptureVar   string
	Token        lexer.Token
	IsDir        bool
}

func (fs *FileStatement) statementNode() {}
func (fs *FileStatement) String() string {
	switch fs.Action {
	case "create":
		if fs.IsDir {
			return fmt.Sprintf("create dir \"%s\"", fs.Target)
		}
		return fmt.Sprintf("create file \"%s\"", fs.Target)
	case "copy":
		return fmt.Sprintf("copy \"%s\" to \"%s\"", fs.Source, fs.Target)
	case "move":
		return fmt.Sprintf("move \"%s\" to \"%s\"", fs.Source, fs.Target)
	case "delete":
		if fs.IsDir {
			return fmt.Sprintf("delete dir \"%s\"", fs.Target)
		}
		return fmt.Sprintf("delete file \"%s\"", fs.Target)
	case "read":
		if fs.CaptureVar != "" {
			return fmt.Sprintf("read file \"%s\" as %s", fs.Target, fs.CaptureVar)
		}
		return fmt.Sprintf("read file \"%s\"", fs.Target)
	case "readlink":
		return fmt.Sprintf("readlink \"%s\" as %s", fs.Target, fs.CaptureVar)
	case "write":
		if fs.Mode != "" {
			return fmt.Sprintf("write \"%s\" to file \"%s\" with mode \"%s\"", fs.Content, fs.Target, fs.Mode)
		}
		return fmt.Sprintf("write \"%s\" to file \"%s\"", fs.Content, fs.Target)
	case "append":
		if fs.Mode != "" {
			return fmt.Sprintf("append \"%s\" to file \"%s\" with mode \"%s\"", fs.Content, fs.Target, fs.Mode)
		}
		return fmt.Sprintf("append \"%s\" to file \"%s\"", fs.Content, fs.Target)
	case "replace":
		return fmt.Sprintf("replace values in \"%s\"", fs.Target)
	case "symlink":
		return fmt.Sprintf("create symlink \"%s\" at \"%s\"", fs.Source, fs.Target)
	case "temp_dir":
		return "create temp dir as " + fs.CaptureVar
	default:
		return fmt.Sprintf("%s \"%s\"", fs.Action, fs.Target)
	}
}
