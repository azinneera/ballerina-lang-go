// Copyright (c) 2026, WSO2 LLC. (http://www.wso2.com).
//
// WSO2 LLC. licenses this file to you under the Apache License,
// Version 2.0 (the "License"); you may not use this file except
// in compliance with the License.
// You may obtain a copy of the License at
//
// http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package native

import (
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const (
	// maxActualLines is the longest actual value a failure message shows.
	maxActualLines = 20
	// indentUnit indents each nesting level of an indented value.
	indentUnit = "  "
)

// formatMismatches builds a match failure message: msg and the number of
// mismatches, one aligned line per mismatched path, then the actual value
// when it has maxActualLines lines or fewer.
//
//	assertion failed: 2 mismatches
//	  $.status       expected 201        actual 400
//	  $.body.status  expected "PENDING"  actual field missing
//	actual:
//	  {
//	    "status": 400,
//	    ...
//	  }
func formatMismatches(msg string, mismatches []mismatch, actual string) string {
	var b strings.Builder
	noun := "mismatches"
	if len(mismatches) == 1 {
		noun = "mismatch"
	}
	fmt.Fprintf(&b, "%s: %d %s", msg, len(mismatches), noun)
	writeMismatchLines(&b, mismatches)
	lines := strings.Split(actual, "\n")
	if len(lines) <= maxActualLines {
		b.WriteString("\nactual:")
		for _, line := range lines {
			b.WriteString("\n  " + line)
		}
	}
	return b.String()
}

// writeMismatchLines writes one aligned line per mismatch, each on a new
// line.
func writeMismatchLines(b *strings.Builder, mismatches []mismatch) {
	pathWidth, expectedWidth := 0, 0
	for _, m := range mismatches {
		pathWidth = max(pathWidth, utf8.RuneCountInString(m.path))
		expectedWidth = max(expectedWidth, utf8.RuneCountInString(m.expected))
	}
	for _, m := range mismatches {
		fmt.Fprintf(b, "\n  %-*s  expected %-*s  actual %s", pathWidth, m.path, expectedWidth, m.expected, m.actual)
	}
}

// renderer shows values in failure messages in Ballerina's expression style,
// at any depth with an http:Response as its view and a matcher as its
// description. It reads each http:Response once.
type renderer struct {
	ctx   *extern.Context
	views map[*values.Object]*values.Map
}

func newRenderer(ctx *extern.Context) *renderer {
	return &renderer{ctx: ctx, views: make(map[*values.Object]*values.Map)}
}

// view returns the {status, headers, body} view of v when v is an
// http:Response.
func (r *renderer) view(v values.BalValue) (*values.Map, bool) {
	obj, ok := v.(*values.Object)
	if !ok || !isResponse(obj) {
		return nil, false
	}
	view, ok := r.views[obj]
	if !ok {
		view = responseView(r.ctx, obj)
		r.views[obj] = view
	}
	return view, true
}

// style is how a value is laid out in a failure message.
type style int

const (
	// styleCompact is one line with no spaces, as in a mismatch line.
	styleCompact style = iota
	// styleIndented puts each member of a mapping or list on its own line.
	styleIndented
	// styleLiteral is one line in Ballerina's literal syntax, as a stub rule
	// is written: {call: "getEntry", args: ["uid=ann"]}.
	styleLiteral
)

// compact renders v on one line, as in a mismatch line.
func (r *renderer) compact(v values.BalValue) string {
	return r.render(v, styleCompact)
}

// indented renders v with one member of a mapping or list per line.
func (r *renderer) indented(v values.BalValue) string {
	return r.render(v, styleIndented)
}

// literal renders v on one line as a Ballerina literal, with field names
// that are identifiers unquoted.
func (r *renderer) literal(v values.BalValue) string {
	return r.render(v, styleLiteral)
}

func (r *renderer) render(v values.BalValue, st style) string {
	var b strings.Builder
	r.write(&b, v, "", st, map[values.BalValue]bool{})
	return b.String()
}

// write renders v at the nesting given by indent. visiting holds the
// mappings and lists being rendered, so a cycle is shown as {...} or [...].
func (r *renderer) write(b *strings.Builder, v values.BalValue, indent string, st style, visiting map[values.BalValue]bool) {
	switch t := v.(type) {
	case *values.Object:
		if view, ok := r.view(t); ok {
			r.write(b, view, indent, st, visiting)
			return
		}
		b.WriteString(r.objectText(t))
	case *values.Map:
		if visiting[t] {
			b.WriteString("{...}")
			return
		}
		visiting[t] = true
		defer delete(visiting, t)
		keys := t.Keys()
		b.WriteByte('{')
		for i, key := range keys {
			startMember(b, i, indent, st)
			if st == styleLiteral && isIdentifier(key) {
				b.WriteString(key)
			} else {
				b.WriteString(values.BalString(key, nil))
			}
			b.WriteByte(':')
			if st != styleCompact {
				b.WriteByte(' ')
			}
			value, _ := t.Get(key)
			r.write(b, value, indent+indentUnit, st, visiting)
		}
		endMembers(b, len(keys), indent, st)
		b.WriteByte('}')
	case *values.List:
		if visiting[t] {
			b.WriteString("[...]")
			return
		}
		visiting[t] = true
		defer delete(visiting, t)
		b.WriteByte('[')
		for i := range t.Len() {
			startMember(b, i, indent, st)
			r.write(b, t.Get(i), indent+indentUnit, st, visiting)
		}
		endMembers(b, t.Len(), indent, st)
		b.WriteByte(']')
	default:
		b.WriteString(values.BalString(v, map[uintptr]bool{}))
	}
}

// isIdentifier reports whether a field name can be written without quotes.
func isIdentifier(name string) bool {
	for i, c := range name {
		if c != '_' && !unicode.IsLetter(c) && (i == 0 || !unicode.IsDigit(c)) {
			return false
		}
	}
	return name != ""
}

// startMember starts member i of a mapping or list.
func startMember(b *strings.Builder, i int, indent string, st style) {
	if i > 0 {
		b.WriteByte(',')
		if st == styleLiteral {
			b.WriteByte(' ')
		}
	}
	if st == styleIndented {
		b.WriteString("\n" + indent + indentUnit)
	}
}

// endMembers ends a mapping or list of n members before its closing
// bracket.
func endMembers(b *strings.Builder, n int, indent string, st style) {
	if st == styleIndented && n > 0 {
		b.WriteString("\n" + indent)
	}
}

// objectText shows an object other than an http:Response: a matcher as its
// description, anything else as a note that it is compared by identity.
func (r *renderer) objectText(obj *values.Object) string {
	if _, ok := matcherID(obj); ok {
		description, _ := obj.Get(matcherDescription)
		return description.(string)
	}
	return fmt.Sprintf("'%s' has no view; compared by identity", semtypes.ToString(r.ctx.TypeCtx(), obj.Type))
}
