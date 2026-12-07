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
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// callShape is a call on a client stand-in in the terms of the stubs of its
// kind.
type callShape interface {
	// describe shows the call in a failure message.
	describe(r *renderer) string
	// record returns the call in the shape of test:ClientCall.
	record(ctx *extern.Context) *values.Map
	// compareRule adds to c every way the call differs from the input parts
	// of rule.
	compareRule(c *comparison, rule *values.Map)
}

// newCallShape builds the shape of call for stubs of kind.
func newCallShape(ctx *extern.Context, kind stubKind, s *standIn, self *values.Object, call *extern.Call) (callShape, error) {
	if kind == stubHTTP {
		return newHTTPCall(ctx, s, call)
	}
	return newCallView(ctx, s, self, call)
}

// callText shows call before its arguments are read, e.g. "ldap:Client
// directory->getEntry" or "http:Client api->get /v1/orders".
func callText(target string, call *extern.Call) string {
	if call.Accessor != "" {
		return target + "->" + call.Accessor + " " + pathText(call.Path)
	}
	if call.Kind == extern.CallMethod {
		return target + "." + call.Name
	}
	return target + "->" + call.Name
}

// callView is a call on a client stand-in as stub rules see it: a method
// call by name and arguments, or a resource call by accessor, path and
// named arguments.
type callView struct {
	target string
	// method and separator ("." or "->") describe a method call.
	method    string
	separator string
	// accessor and path describe a resource call.
	accessor string
	path     []values.BalValue
	// args are the arguments of a method call, without the typedesc a
	// dependently typed method infers from the call site.
	args []values.BalValue
	// query holds the named arguments of a resource call.
	query []values.MapEntry
}

// newCallView builds the view of call. It fails for a resource call whose
// method's parameter names cannot be read, since its arguments cannot be
// named.
func newCallView(ctx *extern.Context, s *standIn, self *values.Object, call *extern.Call) (*callView, error) {
	v := &callView{target: s.name}
	if call.Accessor != "" {
		v.accessor, v.path = call.Accessor, call.Path
		query, err := namedArgs(ctx, s, self, call)
		if err != nil {
			return nil, err
		}
		v.query = query
		return v, nil
	}
	v.method, v.separator = call.Name, "->"
	if call.Kind == extern.CallMethod {
		v.separator = "."
	}
	v.args = call.Args
	if n := len(v.args); n > 0 && isInferredTypedesc(ctx, self, call, v.args[n-1]) {
		v.args = v.args[:n-1]
	}
	return v, nil
}

// isInferredTypedesc reports whether last, the last argument of call, is the
// typedesc of a dependently typed method: an external method whose return
// type depends on it, which the runtime describes with no fixed signature.
func isInferredTypedesc(ctx *extern.Context, self *values.Object, call *extern.Call, last values.BalValue) bool {
	if _, ok := last.(*values.TypeDesc); !ok {
		return false
	}
	h, ok := lookupMethod(ctx, self, call.Name)
	if !ok {
		return false
	}
	_, hasSignature := ctx.MethodSignature(h)
	return !hasSignature
}

// namedArgs names the arguments of a resource call as the call site does: by
// the resource method's parameter names, with the fields of an included
// record as arguments of their own. The typedesc a dependently typed method
// infers from the call site is left out.
func namedArgs(ctx *extern.Context, s *standIn, self *values.Object, call *extern.Call) ([]values.MapEntry, error) {
	h, ok := ctx.LookupResourceMethod(self, call.Accessor, call.Path)
	if !ok {
		return nil, errors.New("no resource method matches it")
	}
	args, err := bindArgs(ctx, s, call)
	if err != nil {
		return nil, err
	}
	_, hasSignature := ctx.MethodSignature(h)
	var entries []values.MapEntry
	for _, arg := range args {
		if _, ok := arg.value.(*values.TypeDesc); ok && !hasSignature {
			continue
		}
		if fields, ok := arg.value.(*values.Map); ok && arg.param.IncludedRecord {
			for _, name := range fields.Keys() {
				value, _ := fields.Get(name)
				entries = append(entries, values.MapEntry{Key: name, Value: value})
			}
			continue
		}
		entries = append(entries, values.MapEntry{Key: arg.param.Name, Value: arg.value})
	}
	return entries, nil
}

// boundArg is an argument and the parameter it is passed for.
type boundArg struct {
	param testplan.Param
	value values.BalValue
}

// bindArgs pairs the arguments of call with the declared parameters of the
// method it calls on the stand-in s; a rest parameter gets the list of the
// remaining arguments. The parameters come from the plan: the runtime does
// not know the names of external methods whose return type depends on an
// argument.
func bindArgs(ctx *extern.Context, s *standIn, call *extern.Call) ([]boundArg, error) {
	params, err := s.mocking.methodParams(s.classKey, call)
	if err != nil {
		return nil, err
	}
	args := call.Args
	fixed := params
	hasRest := len(params) > 0 && params[len(params)-1].Rest
	if hasRest {
		fixed = params[:len(params)-1]
	}
	if len(args) < len(fixed) || (!hasRest && len(args) > len(fixed)) {
		return nil, fmt.Errorf("its %d arguments do not fit the %d parameters of its method", len(args), len(params))
	}
	bound := make([]boundArg, 0, len(params))
	for i, p := range fixed {
		bound = append(bound, boundArg{param: p, value: args[i]})
	}
	if hasRest {
		bound = append(bound, boundArg{param: params[len(params)-1], value: newAnyList(ctx, args[len(fixed):])})
	}
	return bound, nil
}

// methodParams returns the declared parameters of the method call calls on
// a stand-in of the class classKey, as the plan describes the class.
func (m *mocking) methodParams(classKey string, call *extern.Call) ([]testplan.Param, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	i := slices.IndexFunc(m.plan.ClientMethods, func(c testplan.ClientMethods) bool { return c.Class == classKey })
	if i < 0 {
		return nil, errors.New("the methods of its class are not described")
	}
	described := m.plan.ClientMethods[i]
	if call.Accessor == "" {
		j := slices.IndexFunc(described.Methods, func(method testplan.Method) bool { return method.Name == call.Name })
		if j < 0 {
			return nil, errors.New("its method is not described")
		}
		return described.Methods[j].Params, nil
	}
	// The most specific fitting resource method is called, as dispatch picks
	// it; two equally specific ones are ambiguous.
	var best []testplan.ResourceMethod
	for _, r := range described.Resources {
		if r.Accessor != call.Accessor || !pathFits(r, call.Path) {
			continue
		}
		c := -1
		if len(best) > 0 {
			c = compareSpecificity(r, best[0], len(call.Path))
		}
		switch {
		case c < 0:
			best = []testplan.ResourceMethod{r}
		case c == 0:
			best = append(best, r)
		}
	}
	switch len(best) {
	case 0:
		return nil, errors.New("no resource method matches it")
	case 1:
		return best[0].Params, nil
	default:
		return nil, errors.New("more than one resource method matches it")
	}
}

// segmentKind is how a resource method matches one segment of a path, from
// the most specific to the least.
type segmentKind int

const (
	segmentLiteral segmentKind = iota
	segmentParam
	segmentRest
)

// segmentKindAt is how the resource method r matches segment i of a path it
// fits.
func segmentKindAt(r testplan.ResourceMethod, i int) segmentKind {
	switch {
	case i >= len(r.Path):
		return segmentRest
	case r.Path[i] == "":
		return segmentParam
	default:
		return segmentLiteral
	}
}

// compareSpecificity compares how specifically the resource methods a and b,
// which both fit a path of n segments, match it: segment by segment, a
// literal before a path parameter before a rest path; then a method without
// a rest path before one with it. It is negative when a is more specific.
func compareSpecificity(a, b testplan.ResourceMethod, n int) int {
	for i := range n {
		if c := cmp.Compare(segmentKindAt(a, i), segmentKindAt(b, i)); c != 0 {
			return c
		}
	}
	switch {
	case a.RestPath == b.RestPath:
		return 0
	case b.RestPath:
		return -1
	default:
		return 1
	}
}

// pathFits reports whether path fits the path of the resource method r:
// literal segments by text, path parameters by position.
func pathFits(r testplan.ResourceMethod, path []values.BalValue) bool {
	if len(path) < len(r.Path) || (!r.RestPath && len(path) > len(r.Path)) {
		return false
	}
	for i, literal := range r.Path {
		if literal != "" && literal != values.String(path[i], map[uintptr]bool{}) {
			return false
		}
	}
	return true
}

func (v *callView) pathText() string {
	return pathText(v.path)
}

func pathText(path []values.BalValue) string {
	segments := make([]string, len(path))
	for i, seg := range path {
		segments[i] = values.String(seg, map[uintptr]bool{})
	}
	return "/" + strings.Join(segments, "/")
}

// describe shows the call in a failure message, e.g.
// `ldap:Client directory->getEntry("uid=bob")`.
func (v *callView) describe(r *renderer) string {
	var b strings.Builder
	b.WriteString(v.target)
	if v.accessor != "" {
		b.WriteString("->" + v.accessor + " " + v.pathText())
		if len(v.args) == 0 {
			return b.String()
		}
	} else {
		b.WriteString(v.separator + v.method)
	}
	b.WriteByte('(')
	for i, arg := range v.args {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString(r.compact(arg))
	}
	b.WriteByte(')')
	return b.String()
}

// record returns the call in the shape of test:ClientCall, with values that
// are not anydata in their string form.
func (v *callView) record(ctx *extern.Context) *values.Map {
	var entries []values.MapEntry
	if v.accessor == "" {
		entries = append(entries, values.MapEntry{Key: testplan.RuleCall, Value: v.method})
	} else {
		entries = append(entries, values.MapEntry{Key: v.accessor, Value: v.pathText()})
	}
	switch {
	case len(v.query) > 0:
		query := make([]values.MapEntry, len(v.query))
		for i, e := range v.query {
			query[i] = values.MapEntry{Key: e.Key, Value: toAnydata(ctx, e.Value)}
		}
		entries = append(entries, values.MapEntry{Key: testplan.RuleQuery, Value: newViewMap(query)})
	case len(v.args) > 0:
		entries = append(entries, values.MapEntry{Key: testplan.RuleArgs, Value: anydataList(ctx, v.args)})
	}
	return newViewMap(entries)
}

// compareRule adds to c every way the call differs from the input parts of
// rule; parts the rule leaves out are not compared.
func (v *callView) compareRule(c *comparison, rule *values.Map) {
	if name, ok := rule.Get(testplan.RuleCall); ok {
		if v.accessor != "" {
			c.add(rootPath+"."+testplan.RuleCall, c.compact(name), c.compact(v.accessor+" "+v.pathText()))
		} else {
			c.compare(v.method, name, rootPath+"."+testplan.RuleCall)
		}
	}
	var bound []values.MapEntry
	for _, accessor := range testplan.RuleAccessors {
		template, ok := rule.Get(accessor)
		if !ok {
			continue
		}
		path := rootPath + "." + accessor
		if accessor != v.accessor {
			c.add(path, c.compact(template), v.kindText(c.renderer))
			continue
		}
		var matched bool
		bound, matched = matchTemplate(template.(string), v.path)
		if !matched {
			c.add(path, c.compact(template), c.compact(v.pathText()))
		}
	}
	if want, ok := rule.Get(testplan.RulePath); ok {
		c.compare(newViewMap(bound), want, rootPath+"."+testplan.RulePath)
	}
	if want, ok := rule.Get(testplan.RuleQuery); ok {
		c.compare(newViewMap(v.query), want, rootPath+"."+testplan.RuleQuery)
	}
	if want, ok := rule.Get(testplan.RuleArgs); ok {
		// Trailing arguments may be left out of a rule.
		args := v.args[:min(len(v.args), want.(*values.List).Len())]
		c.compare(newAnyList(c.ctx, args), want, rootPath+"."+testplan.RuleArgs)
	}
}

// kindText shows what the call is, for a rule naming another accessor.
func (v *callView) kindText(r *renderer) string {
	if v.accessor == "" {
		return "a call of " + v.method
	}
	return r.compact(v.accessor + " " + v.pathText())
}

// matchTemplate matches path against a path template, in which {name}
// matches any segment and binds it to name. It returns the bound segments.
func matchTemplate(template string, path []values.BalValue) ([]values.MapEntry, bool) {
	trimmed := strings.TrimPrefix(template, "/")
	var segments []string
	if trimmed != "" {
		segments = strings.Split(trimmed, "/")
	}
	if len(segments) != len(path) {
		return nil, false
	}
	var bound []values.MapEntry
	for i, seg := range segments {
		if name, ok := strings.CutPrefix(seg, "{"); ok && strings.HasSuffix(name, "}") {
			bound = append(bound, values.MapEntry{Key: strings.TrimSuffix(name, "}"), Value: path[i]})
			continue
		}
		if seg != values.String(path[i], map[uintptr]bool{}) {
			return nil, false
		}
	}
	return bound, true
}
