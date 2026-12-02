package lexer

import "strings"

// No imports needed for basic lexer

// Lexer tokenizes drun v2 source code
type Lexer struct {
	input string

	// Indentation tracking for Python-style blocks
	indentStack    []int // stack of indentation levels
	position       int   // current position in input (points to current char)
	readPosition   int   // current reading position in input (after current char)
	line           int   // current line number
	column         int   // current column number
	pendingDedents int   // number of DEDENT tokens to emit
	ch             byte  // current char under examination
	atLineStart    bool  // true if we're at the start of a line
}

// NewLexer creates a new lexer instance
func NewLexer(input string) *Lexer {
	l := &Lexer{
		input:       input,
		line:        1,
		column:      0,
		indentStack: []int{0}, // start with zero indentation
		atLineStart: true,
	}
	l.readChar()
	return l
}

// readChar reads the next character and advances position
func (l *Lexer) readChar() {
	if l.readPosition >= len(l.input) {
		l.ch = 0 // ASCII NUL represents EOF
	} else {
		l.ch = l.input[l.readPosition]
	}
	l.position = l.readPosition
	l.readPosition++

	if l.ch == '\n' {
		l.line++
		l.column = 0
		l.atLineStart = true
	} else {
		l.column++
	}
}

// peekChar returns the next character without advancing position
func (l *Lexer) peekChar() byte {
	if l.readPosition >= len(l.input) {
		return 0
	}
	return l.input[l.readPosition]
}

// NextToken scans and returns the next token
func (l *Lexer) NextToken() Token {
	var tok Token

	// Handle pending DEDENT tokens first
	if l.pendingDedents > 0 {
		l.pendingDedents--
		return Token{
			Type:     DEDENT,
			Literal:  "",
			Line:     l.line,
			Column:   l.column,
			Position: l.position,
		}
	}

	// Handle indentation at line start
	if l.atLineStart {
		return l.handleIndentation()
	}

	l.skipWhitespace()

	tok.Line = l.line
	tok.Column = l.column
	tok.Position = l.position

	switch l.ch {
	case '"':
		tok.Type = STRING
		tok.Literal = l.readString()
	case ':':
		tok.Type = COLON
		tok.Literal = string(l.ch)
	case ',':
		tok.Type = COMMA
		tok.Literal = string(l.ch)
	case '(':
		tok.Type = LPAREN
		tok.Literal = string(l.ch)
	case ')':
		tok.Type = RPAREN
		tok.Literal = string(l.ch)
	case '{':
		tok.Type = LBRACE
		tok.Literal = string(l.ch)
	case '}':
		tok.Type = RBRACE
		tok.Literal = string(l.ch)
	case '[':
		tok.Type = LBRACKET
		tok.Literal = string(l.ch)
	case ']':
		tok.Type = RBRACKET
		tok.Literal = string(l.ch)
	case '@':
		tok.Type = DECORATOR
		tok.Literal = string(l.ch)
	case '+':
		tok.Type = PLUS
		tok.Literal = string(l.ch)
	case '-':
		tok.Type = MINUS
		tok.Literal = string(l.ch)
	case '*':
		tok.Type = STAR
		tok.Literal = string(l.ch)
	case '/':
		if l.peekChar() == '*' {
			tok.Type = MULTILINE_COMMENT
			tok.Literal = l.readMultilineComment()
			return tok // Don't call readChar() again
		} else {
			tok.Type = SLASH
			tok.Literal = string(l.ch)
		}
	case '>':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = GTE
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = GT
			tok.Literal = string(l.ch)
		}
	case '<':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = LTE
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = LT
			tok.Literal = string(l.ch)
		}
	case '=':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = EQ
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = EQUALS
			tok.Literal = string(l.ch)
		}
	case '!':
		if l.peekChar() == '=' {
			ch := l.ch
			l.readChar()
			tok.Type = NE
			tok.Literal = string(ch) + string(l.ch)
		} else {
			tok.Type = ILLEGAL
			tok.Literal = string(l.ch)
		}
	case '#':
		tok.Type = COMMENT
		tok.Literal = l.readComment()
		return tok // Don't call readChar() again
	case '\n':
		tok.Type = NEWLINE
		tok.Literal = string(l.ch)
		l.atLineStart = true
	case '$':
		tok.Type = VARIABLE
		tok.Literal = l.readVariable()
		return tok // Don't call readChar() again
	case 0:
		tok.Literal = ""
		tok.Type = EOF
		// Emit any remaining DEDENT tokens for end of file
		if len(l.indentStack) > 1 {
			l.pendingDedents = len(l.indentStack) - 1
			l.indentStack = []int{0}
			if l.pendingDedents > 0 {
				l.pendingDedents--
				tok.Type = DEDENT
			}
		}
	default:
		switch {
		case isLetter(l.ch):
			tok.Literal = l.readIdentifier()
			tok.Type = LookupIdent(tok.Literal)
			return tok // Don't call readChar() again
		case isDigit(l.ch):
			tok.Type = NUMBER
			tok.Literal = l.readNumber()
			return tok // Don't call readChar() again
		default:
			tok.Type = ILLEGAL
			tok.Literal = string(l.ch)
		}
	}

	l.readChar()
	return tok
}

// handleIndentation processes indentation at the start of a line
func (l *Lexer) handleIndentation() Token {
	l.atLineStart = false

	// Inspect leading whitespace before deciding whether the line contains code.
	// Blank and comment-only lines must not establish or change indentation levels.
	indent := 0
	pos := l.position
	indentChars := 0 // count of actual characters to skip
	for pos < len(l.input) && (l.input[pos] == ' ' || l.input[pos] == '\t') {
		switch l.input[pos] {
		case ' ':
			indent++
		case '\t':
			// Treat each tab as 4 spaces for indentation level calculation
			indent += 4
		}
		indentChars++
		pos++
	}

	firstContent := byte(0)
	if pos < len(l.input) {
		firstContent = l.input[pos]
	}

	// Skip the indentation characters
	for i := 0; i < indentChars; i++ {
		l.readChar()
	}

	// Skip blank lines, including whitespace-only lines and CRLF input.
	isCRLF := firstContent == '\r' && pos+1 < len(l.input) && l.input[pos+1] == '\n'
	if firstContent == '\n' || isCRLF || firstContent == 0 {
		if l.ch == '\r' {
			l.readChar()
		}
		if l.ch == '\n' {
			l.readChar()
			l.atLineStart = true
		}
		return l.NextToken()
	}

	// Comments are tokens, but their leading whitespace is indentation-neutral.
	if firstContent == '#' || (firstContent == '/' && pos+1 < len(l.input) && l.input[pos+1] == '*') {
		return l.NextToken()
	}

	currentIndent := l.indentStack[len(l.indentStack)-1]

	if indent > currentIndent {
		// Increased indentation - INDENT token
		l.indentStack = append(l.indentStack, indent)
		return Token{
			Type:     INDENT,
			Literal:  "",
			Line:     l.line,
			Column:   l.column - indentChars,
			Position: l.position - indentChars,
		}
	} else if indent < currentIndent {
		// Decreased indentation - DEDENT token(s)
		dedentCount := 0
		for len(l.indentStack) > 1 && l.indentStack[len(l.indentStack)-1] > indent {
			l.indentStack = l.indentStack[:len(l.indentStack)-1]
			dedentCount++
		}

		// Check if indentation matches a previous level
		if l.indentStack[len(l.indentStack)-1] != indent {
			// Indentation error - doesn't match any previous level
			return Token{
				Type:     ILLEGAL,
				Literal:  "indentation error",
				Line:     l.line,
				Column:   l.column - indent,
				Position: l.position - indent,
			}
		}

		// Emit first DEDENT, queue the rest
		if dedentCount > 1 {
			l.pendingDedents = dedentCount - 1
		}

		return Token{
			Type:     DEDENT,
			Literal:  "",
			Line:     l.line,
			Column:   l.column - indentChars,
			Position: l.position - indentChars,
		}
	}

	// Same indentation level - continue with normal tokenization
	return l.NextToken()
}

// readString reads a string literal (supports multi-line strings)
func (l *Lexer) readString() string {
	var result strings.Builder

	for {
		l.readChar()
		if l.ch == '"' || l.ch == 0 {
			break
		}
		// Handle escape sequences
		if l.ch == '\\' {
			nextCh := l.peekChar()

			// Check for line continuation: backslash followed by newline
			if nextCh == '\n' {
				l.readChar() // consume the newline (skip both backslash and newline)
				// Skip the newline - don't add it to result (line continuation)
				continue
			}

			l.readChar() // consume the character after backslash
			// If we hit EOF after backslash, break
			if l.ch == 0 {
				break
			}
			// Process the escaped character
			switch l.ch {
			case '"':
				result.WriteByte('"')
			case '\\':
				result.WriteByte('\\')
			case 'n':
				result.WriteByte('\n')
			case 't':
				result.WriteByte('\t')
			case 'r':
				result.WriteByte('\r')
			default:
				// Unknown escape sequence, keep both characters
				result.WriteByte('\\')
				result.WriteByte(l.ch)
			}
		} else {
			// Allow newlines within strings (multi-line string support)
			result.WriteByte(l.ch)
		}
	}

	// A string literal ends at its closing quote, which is never at the start of
	// a line. Clear the flag that cursor movement set while scanning a newline
	// inside the literal so the token after it is not read as indentation.
	l.atLineStart = false

	// Return the unescaped string
	return result.String()
}

// readComment reads a comment until end of line (but doesn't consume the newline)
func (l *Lexer) readComment() string {
	position := l.position
	for l.ch != '\n' && l.ch != 0 {
		l.readChar()
	}
	return l.input[position:l.position]
}

// readMultilineComment reads a multiline comment /* ... */
func (l *Lexer) readMultilineComment() string {
	position := l.position
	l.readChar() // consume '/'
	l.readChar() // consume '*'

	for l.ch != 0 {
		if l.ch == '*' && l.peekChar() == '/' {
			l.readChar() // consume '*'
			l.readChar() // consume '/'
			break
		}
		l.readChar()
	}

	return l.input[position:l.position]
}

// readIdentifier reads an identifier or keyword
func (l *Lexer) readIdentifier() string {
	position := l.position
	for isLetter(l.ch) || isDigit(l.ch) || l.ch == '_' || l.ch == '-' {
		l.readChar()
	}

	// Get the identifier
	ident := l.input[position:l.position]

	// Trim trailing dashes to avoid conflicts with binary operations (e.g., task-name- could be confused)
	for len(ident) > 0 && ident[len(ident)-1] == '-' {
		ident = ident[:len(ident)-1]
		l.position-- // Move back one position to re-read the dash as a separate token
	}

	return ident
}

// readVariable reads a variable starting with $
func (l *Lexer) readVariable() string {
	position := l.position
	l.readChar() // consume the '$'

	// Variable name must start with letter or underscore (not digit or dash)
	if !isLetter(l.ch) && l.ch != '_' {
		// Invalid variable name - but still return the $ for error reporting
		return "$"
	}

	// Read the rest of the variable name (letters, digits, underscores, hyphens, dots for namespacing)
	for isLetter(l.ch) || isDigit(l.ch) || l.ch == '_' || l.ch == '-' || l.ch == '.' {
		l.readChar()
	}

	// Get the variable name
	varName := l.input[position:l.position]

	// Trim trailing dashes to avoid conflicts with binary operations (e.g., $var- could be confused with $var - something)
	for len(varName) > 1 && varName[len(varName)-1] == '-' {
		varName = varName[:len(varName)-1]
		l.position-- // Move back one position to re-read the dash as a separate token
	}

	return varName
}

// readNumber reads a number (integer or float)
func (l *Lexer) readNumber() string {
	position := l.position
	for isDigit(l.ch) {
		l.readChar()
	}

	// Handle decimal point
	if l.ch == '.' && isDigit(l.peekChar()) {
		l.readChar() // consume '.'
		for isDigit(l.ch) {
			l.readChar()
		}
	}

	return l.input[position:l.position]
}

// skipWhitespace skips whitespace characters (except newlines and indentation)
func (l *Lexer) skipWhitespace() {
	for l.ch == ' ' || l.ch == '\t' || l.ch == '\r' {
		l.readChar()
	}
}

// isLetter checks if character is a letter
func isLetter(ch byte) bool {
	return 'a' <= ch && ch <= 'z' || 'A' <= ch && ch <= 'Z' || ch == '_'
}

// isDigit checks if character is a digit
func isDigit(ch byte) bool {
	return '0' <= ch && ch <= '9'
}

// GetInput returns the input string being lexed
func (l *Lexer) GetInput() string {
	return l.input
}

// AllTokens returns all tokens from the input (useful for testing)
func (l *Lexer) AllTokens() []Token {
	var tokens []Token

	for {
		tok := l.NextToken()
		tokens = append(tokens, tok)
		if tok.Type == EOF {
			break
		}
	}

	return tokens
}
