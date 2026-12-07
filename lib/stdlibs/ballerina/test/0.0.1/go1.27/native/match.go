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
	"regexp"
	"strings"
	"sync"

	"github.com/ballerina-nutcracker/ballerina/decimal"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const (
	// matcherInitKey is the lookup key of test:Matcher's init, which tells a
	// Matcher apart from other objects.
	matcherInitKey     = orgName + "/" + moduleName + ":Matcher.init"
	matcherIDField     = "id"
	matcherDescription = "description"
	// rootPath is the path of the compared value itself in mismatch lines.
	rootPath = "$"
	// fieldMissing is the actual side of a mismatch for an absent field.
	fieldMissing = "field missing"
)

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

type matcherKind int

const (
	matchAnyString matcherKind = iota
	matchAnyInt
	matchAnyUUID
	matchContains
	matchOfType
)

// matcher is the condition of one test:Matcher.
type matcher struct {
	kind matcherKind
	// pattern is the member pattern of a contains matcher.
	pattern values.BalValue
	// typ is the type of an ofType matcher.
	typ semtypes.SemType
}

// matcherTable holds the condition of every test:Matcher of one runtime,
// indexed by the Matcher's id. It is safe for concurrent use.
//
// Entries are never removed. The module-level matchers (anyString, anyInt,
// anyUuid) are added once when the module starts, and each call of contains
// or ofType adds one entry of a few words, so the table grows only with the
// number of such calls in a run and is freed with the runtime.
//
// TODO: replace the id and this table with a `handle` field on Matcher once
// the Go port supports `handle`.
type matcherTable struct {
	mu      sync.RWMutex
	entries []matcher
}

func (t *matcherTable) add(m matcher) int64 {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.entries = append(t.entries, m)
	return int64(len(t.entries) - 1)
}

func (t *matcherTable) get(id int64) matcher {
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.entries[id]
}

func registerMatching(rt *runtime.Runtime, table *matcherTable) {
	register := func(name string, impl extern.NativeFunc) {
		runtime.RegisterExternFunction(rt, orgName, moduleName, name, impl)
	}
	register("anyStringMatcher", table.adder(matcher{kind: matchAnyString}))
	register("anyIntMatcher", table.adder(matcher{kind: matchAnyInt}))
	register("anyUuidMatcher", table.adder(matcher{kind: matchAnyUUID}))
	register("containsMatcher", func(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
		return table.add(matcher{kind: matchContains, pattern: args[0]}), nil
	})
	register("ofTypeMatcher", func(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
		return table.add(matcher{kind: matchOfType, typ: args[0].(*values.TypeDesc).Constraint()}), nil
	})
	register("typeName", func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
		return semtypes.ToString(ctx.TypeCtx(), args[0].(*values.TypeDesc).Constraint()), nil
	})
	register("matchFailure", table.matchFailure)
	register("errorFailure", errorFailure)
}

func (t *matcherTable) adder(m matcher) extern.NativeFunc {
	return func(_ *extern.Context, _ []values.BalValue) (values.BalValue, error) {
		return t.add(m), nil
	}
}

// matchFailure returns the failure message of assertMatches(actual,
// expected, msg), or nil when actual matches.
func (t *matcherTable) matchFailure(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	c := &comparison{renderer: newRenderer(ctx), matchers: t}
	c.compare(args[0], args[1], rootPath)
	if len(c.mismatches) == 0 {
		return nil, nil
	}
	return formatMismatches(args[2].(string), c.mismatches, c.indented(args[0])), nil
}

// mismatch is one path at which the actual value does not match.
type mismatch struct {
	path     string
	expected string
	actual   string
}

// comparison collects the mismatches of one partial, structural match. Its
// renderer is shared by the comparisons of one assertion, so each
// http:Response is read once.
type comparison struct {
	*renderer
	matchers   *matcherTable
	mismatches []mismatch
}

func (c *comparison) add(path, expected, actual string) {
	c.mismatches = append(c.mismatches, mismatch{path: path, expected: expected, actual: actual})
}

func (c *comparison) compare(actual, expected values.BalValue, path string) {
	if obj, ok := expected.(*values.Object); ok {
		c.compareObject(actual, obj, path)
		return
	}
	if view, ok := c.view(actual); ok {
		actual = view
	}
	switch exp := expected.(type) {
	case *values.Map:
		act, ok := actual.(*values.Map)
		if !ok {
			c.add(path, "a mapping", c.compact(actual))
			return
		}
		for _, key := range exp.Keys() {
			child := path + "." + key
			expectedValue, _ := exp.Get(key)
			actualValue, ok := act.Get(key)
			if !ok {
				c.add(child, c.compact(expectedValue), fieldMissing)
				continue
			}
			c.compare(actualValue, expectedValue, child)
		}
	case *values.List:
		act, ok := actual.(*values.List)
		if !ok || act.Len() != exp.Len() {
			c.add(path, fmt.Sprintf("a list of %d", exp.Len()), c.compact(actual))
			return
		}
		for i := range exp.Len() {
			c.compare(act.Get(i), exp.Get(i), fmt.Sprintf("%s[%d]", path, i))
		}
	case *values.Error:
		act, ok := actual.(*values.Error)
		if !ok || act.Message != exp.Message || !semtypes.IsSubtype(c.ctx.TypeCtx(), act.Type, exp.Type) {
			c.add(path, c.compact(expected), c.compact(actual))
		}
	default:
		equal, numeric := numericEqual(actual, expected)
		if !numeric {
			equal = values.DeepEquals(actual, expected)
		}
		if !equal {
			c.add(path, c.compact(expected), c.compact(actual))
		}
	}
}

// compareObject matches actual against a matcher, or against any other
// object by identity.
func (c *comparison) compareObject(actual values.BalValue, expected *values.Object, path string) {
	id, ok := matcherID(expected)
	if !ok {
		if actual != values.BalValue(expected) {
			c.add(path, c.compact(expected), c.compact(actual))
		}
		return
	}
	if view, ok := c.view(actual); ok {
		actual = view
	}
	if !c.satisfies(c.matchers.get(id), actual) {
		c.add(path, c.compact(expected), c.compact(actual))
	}
}

func (c *comparison) satisfies(m matcher, actual values.BalValue) bool {
	switch m.kind {
	case matchAnyString:
		_, ok := actual.(string)
		return ok
	case matchAnyInt:
		_, ok := actual.(int64)
		return ok
	case matchAnyUUID:
		s, ok := actual.(string)
		return ok && uuidPattern.MatchString(s)
	case matchContains:
		list, ok := actual.(*values.List)
		if !ok {
			return false
		}
		for i := range list.Len() {
			member := &comparison{renderer: c.renderer, matchers: c.matchers}
			member.compare(list.Get(i), m.pattern, rootPath)
			if len(member.mismatches) == 0 {
				return true
			}
		}
		return false
	case matchOfType:
		return belongsTo(c.ctx.TypeCtx(), actual, m.typ)
	default:
		panic("unexpected matcher kind")
	}
}

// matcherID returns the table id of obj when obj is a test:Matcher.
func matcherID(obj *values.Object) (int64, bool) {
	if key, ok := obj.MethodLookupKey("init"); !ok || key != matcherInitKey {
		return 0, false
	}
	id, ok := obj.Get(matcherIDField)
	if !ok {
		return 0, false
	}
	return id.(int64), true
}

// belongsTo reports whether v belongs to ty: its type is a subtype of ty.
// A value is not converted, so an int field does not belong to a decimal
// field's record type.
func belongsTo(tc semtypes.Context, v values.BalValue, ty semtypes.SemType) bool {
	return semtypes.IsSubtype(tc, values.SemTypeForValue(v), ty)
}

// numericEqual compares two numbers numerically across int, float and
// decimal, so 2, 2.0 and 2d are equal. The second return is false when
// either value is not a number.
func numericEqual(a, b values.BalValue) (bool, bool) {
	if !isNumber(a) || !isNumber(b) {
		return false, false
	}
	fa, aFloat := a.(float64)
	fb, bFloat := b.(float64)
	if aFloat && bFloat {
		return fa == fb, true
	}
	da, okA := toDecimal(a)
	db, okB := toDecimal(b)
	return okA && okB && da.Cmp(db) == 0, true
}

func isNumber(v values.BalValue) bool {
	switch v.(type) {
	case int64, float64, *decimal.Decimal:
		return true
	default:
		return false
	}
}

// toDecimal converts a number to a decimal; a float that is not finite has
// none.
func toDecimal(v values.BalValue) (*decimal.Decimal, bool) {
	switch n := v.(type) {
	case int64:
		return decimal.FromInt64(n), true
	case float64:
		d, err := decimal.FromFloat64(n)
		return d, err == nil
	case *decimal.Decimal:
		return n, true
	default:
		return nil, false
	}
}

// errorFailure returns the failure message of assertError(actual,
// errorType, message, messageContains), or nil when actual passes.
func errorFailure(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	r := newRenderer(ctx)
	actual, ok := args[0].(*values.Error)
	if !ok {
		return "expected an error, actual " + r.compact(args[0]), nil
	}
	errorType := args[1].(*values.TypeDesc).Constraint()
	if !semtypes.IsSubtype(ctx.TypeCtx(), actual.Type, errorType) {
		return fmt.Sprintf("expected an error of type '%s', actual '%s'",
			semtypes.ToString(ctx.TypeCtx(), errorType), errorTypeName(ctx, actual)), nil
	}
	if message, ok := args[2].(string); ok && actual.Message != message {
		return fmt.Sprintf("expected error message %s, actual %s",
			r.compact(message), r.compact(actual.Message)), nil
	}
	if part, ok := args[3].(string); ok && !strings.Contains(actual.Message, part) {
		return fmt.Sprintf("expected error message containing %s, actual %s",
			r.compact(part), r.compact(actual.Message)), nil
	}
	return nil, nil
}

func errorTypeName(ctx *extern.Context, err *values.Error) string {
	if err.TypeName != "" {
		return err.TypeName
	}
	return semtypes.ToString(ctx.TypeCtx(), err.Type)
}
