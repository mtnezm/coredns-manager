// Package corefile is a lossless Corefile parser.
//
// It never re-serialises a tree: every node keeps byte offsets into the original text, and edits are
// splices of the original. Comments, blank lines, indentation and ordering outside the edited span are
// preserved byte for byte, so hand-written files stay recognisably hand-written.
package corefile

import (
	"fmt"
	"strings"
)

type TokKind int

const (
	TWord TokKind = iota
	TOpen
	TClose
	TComment
	TNewline
)

type Token struct {
	Kind  TokKind
	Text  string // raw text (quotes included for quoted words)
	Start int    // byte offset
	End   int
	Line  int // 1-based
}

// Value returns a word with surrounding quotes removed.
func (t Token) Value() string {
	if len(t.Text) >= 2 && t.Text[0] == '"' && t.Text[len(t.Text)-1] == '"' {
		return strings.ReplaceAll(t.Text[1:len(t.Text)-1], `\"`, `"`)
	}
	return t.Text
}

func lex(src string) []Token {
	var toks []Token
	line := 1
	i := 0
	for i < len(src) {
		c := src[i]
		switch {
		case c == '\n':
			toks = append(toks, Token{TNewline, "\n", i, i + 1, line})
			line++
			i++
		case c == ' ' || c == '\t' || c == '\r':
			i++
		case c == '#':
			j := i
			for j < len(src) && src[j] != '\n' {
				j++
			}
			toks = append(toks, Token{TComment, src[i:j], i, j, line})
			i = j
		case c == '"':
			j := i + 1
			startLine := line
			for j < len(src) && src[j] != '"' {
				if src[j] == '\\' && j+1 < len(src) {
					j++
				}
				if src[j] == '\n' {
					line++
				}
				j++
			}
			if j < len(src) {
				j++
			}
			toks = append(toks, Token{TWord, src[i:j], i, j, startLine})
			i = j
		default:
			j := i
			for j < len(src) && !strings.ContainsRune(" \t\r\n", rune(src[j])) {
				j++
			}
			text := src[i:j]
			kind := TWord
			if text == "{" {
				kind = TOpen
			} else if text == "}" {
				kind = TClose
			}
			toks = append(toks, Token{kind, text, i, j, line})
			i = j
		}
	}
	return toks
}

// Node is a server block / snippet (top level) or a directive (nested).
type Node struct {
	Words    []Token // top level: keys; directive: name + args
	Children []*Node
	Open     *Token // '{' if the node has a body
	Close    *Token // matching '}'
	// Span covers the node's full lines: from the start of its first line (indentation included) to just
	// past the newline ending its last line. Deleting Span removes the node cleanly.
	Span  [2]int
	Line  int
	Depth int
	// Comments directly preceding this node (contiguous comment-only lines above it, blank lines reset).
	Lead []Token
	// Comments on lines inside this node's body that are not attached to a child (kept for section lookup).
	BodyComments []Token
}

func (n *Node) Name() string {
	if len(n.Words) == 0 {
		return ""
	}
	return n.Words[0].Value()
}

func (n *Node) Args() []string {
	var out []string
	for _, w := range n.Words[1:] {
		out = append(out, w.Value())
	}
	return out
}

// Keys returns the server block keys (top-level nodes only).
func (n *Node) Keys() []string {
	var out []string
	for _, w := range n.Words {
		out = append(out, w.Value())
	}
	return out
}

// IsSnippet reports whether a top-level node is a snippet definition: "(name) { ... }".
func (n *Node) IsSnippet() bool {
	return len(n.Words) == 1 && strings.HasPrefix(n.Words[0].Text, "(") && strings.HasSuffix(n.Words[0].Text, ")")
}

func (n *Node) SnippetName() string {
	return strings.TrimSuffix(strings.TrimPrefix(n.Words[0].Text, "("), ")")
}

func (n *Node) Find(name string) []*Node {
	var out []*Node
	for _, c := range n.Children {
		if c.Name() == name {
			out = append(out, c)
		}
	}
	return out
}

type File struct {
	Src    string
	Blocks []*Node
	toks   []Token
}

type ParseError struct {
	Line int
	Msg  string
}

func (e *ParseError) Error() string { return fmt.Sprintf("line %d: %s", e.Line, e.Msg) }

func Parse(src string) (*File, error) {
	p := &parser{src: src, toks: lex(src)}
	f := &File{Src: src, toks: p.toks}
	var err error
	f.Blocks, err = p.parseBody(0, false)
	if err != nil {
		return nil, err
	}
	return f, nil
}

type parser struct {
	src  string
	toks []Token
	pos  int
}

func (p *parser) lineStart(off int) int {
	i := strings.LastIndexByte(p.src[:off], '\n')
	return i + 1
}

func (p *parser) lineEnd(off int) int {
	i := strings.IndexByte(p.src[off:], '\n')
	if i < 0 {
		return len(p.src)
	}
	return off + i + 1
}

// parseBody reads nodes until EOF (top level) or a matching '}' (nested, left unconsumed).
func (p *parser) parseBody(depth int, nested bool) ([]*Node, error) {
	var nodes []*Node
	var pending []Token // comments since the last blank line
	blank := 0
	for p.pos < len(p.toks) {
		t := p.toks[p.pos]
		switch t.Kind {
		case TNewline:
			blank++
			if blank > 1 {
				pending = nil
			}
			p.pos++
			continue
		case TComment:
			if blank == 0 && len(pending) == 0 && len(nodes) > 0 && nodes[len(nodes)-1].Line == t.Line {
				// trailing comment on the previous node's line
				p.pos++
				continue
			}
			pending = append(pending, t)
			blank = 0
			p.pos++
			continue
		case TClose:
			if !nested {
				return nil, &ParseError{t.Line, "unexpected '}'"}
			}
			return nodes, nil
		}
		n, err := p.parseNode(depth)
		if err != nil {
			return nil, err
		}
		n.Lead = pending
		pending = nil
		blank = 0
		nodes = append(nodes, n)
	}
	if nested {
		return nil, &ParseError{lastLine(p.toks), "missing '}'"}
	}
	return nodes, nil
}

func lastLine(t []Token) int {
	if len(t) == 0 {
		return 1
	}
	return t[len(t)-1].Line
}

func (p *parser) parseNode(depth int) (*Node, error) {
	first := p.toks[p.pos]
	n := &Node{Line: first.Line, Depth: depth}
	n.Span[0] = p.lineStart(first.Start)
	end := first.End
	// Words until newline or '{'. A top-level key list may span several lines when keys end with ','.
	for p.pos < len(p.toks) {
		t := p.toks[p.pos]
		if t.Kind == TWord {
			n.Words = append(n.Words, t)
			end = t.End
			p.pos++
			continue
		}
		if t.Kind == TComment {
			end = t.End
			p.pos++
			continue
		}
		if t.Kind == TNewline && depth == 0 && len(n.Words) > 0 && strings.HasSuffix(n.Words[len(n.Words)-1].Text, ",") {
			p.pos++
			continue
		}
		break
	}
	if p.pos < len(p.toks) && p.toks[p.pos].Kind == TOpen {
		open := p.toks[p.pos]
		n.Open = &open
		p.pos++
		bodyStart := p.pos
		children, err := p.parseBody(depth+1, true)
		if err != nil {
			return nil, err
		}
		n.Children = children
		for _, t := range p.toks[bodyStart:p.pos] {
			if t.Kind == TComment && !attached(children, t) {
				n.BodyComments = append(n.BodyComments, t)
			}
		}
		cl := p.toks[p.pos]
		n.Close = &cl
		p.pos++
		end = cl.End
		// trailing comment after '}'
		if p.pos < len(p.toks) && p.toks[p.pos].Kind == TComment {
			end = p.toks[p.pos].End
			p.pos++
		}
	} else if depth == 0 && len(n.Words) > 0 && n.Name() != "import" {
		// a server block without braces is legal only when it is the sole block; treat rest of file as body
		return nil, &ParseError{n.Line, fmt.Sprintf("expected '{' after %q", n.Words[len(n.Words)-1].Text)}
	}
	n.Span[1] = p.lineEnd(end)
	return n, nil
}

func attached(children []*Node, c Token) bool {
	for _, ch := range children {
		if c.Start >= ch.Span[0] && c.End <= ch.Span[1] {
			return true
		}
	}
	return false
}

// Indent returns the leading whitespace of the line containing off.
func (f *File) Indent(off int) string {
	ls := strings.LastIndexByte(f.Src[:off], '\n') + 1
	j := ls
	for j < len(f.Src) && (f.Src[j] == ' ' || f.Src[j] == '\t') {
		j++
	}
	return f.Src[ls:j]
}

// ChildIndent guesses the indentation used for the children of n.
func (f *File) ChildIndent(n *Node) string {
	if len(n.Children) > 0 {
		return f.Indent(n.Children[0].Words[0].Start)
	}
	base := f.Indent(n.Span[0])
	unit := "  "
	if strings.Contains(base, "\t") {
		unit = "\t"
	}
	// infer from any indented line in the file
	for _, b := range f.Blocks {
		if len(b.Children) > 0 {
			unit = f.Indent(b.Children[0].Words[0].Start)
			break
		}
	}
	return base + unit
}

// Server blocks (non-snippets) and snippets by name.
func (f *File) ServerBlocks() []*Node {
	var out []*Node
	for _, b := range f.Blocks {
		if !b.IsSnippet() && b.Name() != "import" {
			out = append(out, b)
		}
	}
	return out
}

func (f *File) Snippets() map[string]*Node {
	out := map[string]*Node{}
	for _, b := range f.Blocks {
		if b.IsSnippet() {
			out[b.SnippetName()] = b
		}
	}
	return out
}
