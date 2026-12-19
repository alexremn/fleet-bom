// SPDX-License-Identifier: Apache-2.0

package hcl

import (
	"bytes"

	"github.com/hashicorp/hcl/v2/hclsyntax"
)

const (
	// maxNesting bounds the depth of the syntax tree. The HCL parser recurses
	// without a limit, and a stack overflow cannot be recovered from.
	maxNesting = 1000
	// maxLiterals bounds the lines of one heredoc. The time the HCL parser
	// needs grows with their square: 20 000 take about a second.
	maxLiterals = 20_000

	// maxModuleBytes bounds what is parsed for one module directory, with the
	// templates it inserts. A syntax tree takes a multiple of the memory of its
	// source. Measured peak for the densest source found, 4 MiB of "[1],": 1.8 GB
	// for one directory, about 2.2 GB for twelve. The largest real module seen has 132 KB.
	maxModuleBytes = 4 << 20
	// maxInserted bounds what file() and templatefile() insert in one
	// repository, over all calls; a call counts as minInserted at least.
	maxInserted = 32 << 20
	minInserted = 1 << 10
)

// level is one open bracket, quote or template sequence.
type level struct {
	steps    int  // an upper bound of the tree depth the current item adds
	literals int  // pieces of text, one per line of a heredoc
	lines    bool // a line break ends the item
}

// tooComplex returns the line on which a file exceeds a limit of the parser, and
// which one, or 0. It reads tokens only and counts too much rather than too little.
func tooComplex(tokens hclsyntax.Tokens) (line int, problem string) {
	levels := []level{{lines: true}}
	total := 0
	add := func(n int) {
		levels[len(levels)-1].steps += n
		total += n
	}
	endItem := func() { add(-levels[len(levels)-1].steps) }
	open := func(lines bool) {
		add(1)
		levels = append(levels, level{lines: lines})
	}
	for i, token := range tokens {
		switch token.Type {
		case hclsyntax.TokenOBrace:
			open(true)
		case hclsyntax.TokenOBrack, hclsyntax.TokenOParen:
			open(false)
		case hclsyntax.TokenOQuote, hclsyntax.TokenOHeredoc, hclsyntax.TokenTemplateInterp:
			open(false)
		case hclsyntax.TokenTemplateControl:
			add(directive(tokens, i+1))
			open(false)
		case hclsyntax.TokenCBrace, hclsyntax.TokenCBrack, hclsyntax.TokenCParen:
			levels, total = closeLevel(levels, total)
		case hclsyntax.TokenCQuote, hclsyntax.TokenCHeredoc, hclsyntax.TokenTemplateSeqEnd:
			levels, total = closeLevel(levels, total)
			add(-1) // quotes and sequences stand side by side, brackets can chain
		case hclsyntax.TokenComma:
			endItem()
		case hclsyntax.TokenNewline, hclsyntax.TokenComment:
			if levels[len(levels)-1].lines && bytes.HasSuffix(token.Bytes, []byte("\n")) {
				endItem()
			}
		case hclsyntax.TokenStringLit, hclsyntax.TokenQuotedLit:
			top := &levels[len(levels)-1]
			if top.literals++; top.literals > maxLiterals {
				return token.Range.Start.Line, "string has too many lines"
			}
		case hclsyntax.TokenIdent, hclsyntax.TokenNumberLit, hclsyntax.TokenEqual, hclsyntax.TokenEOF:
		default: // operators and traversal steps
			add(1)
		}
		if total > maxNesting {
			return token.Range.Start.Line, "expression or block is nested too deeply"
		}
	}
	return 0, ""
}

func closeLevel(levels []level, total int) ([]level, int) {
	last := len(levels) - 1
	if last == 0 {
		return levels, total
	}
	return levels[:last], total - levels[last].steps
}

// directive returns how a "%{" sequence changes the depth of its template.
func directive(tokens hclsyntax.Tokens, next int) int {
	if next < len(tokens) {
		switch string(tokens[next].Bytes) {
		case "if", "for":
			return 1
		case "endif", "endfor":
			return -1
		}
	}
	return 0
}
