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

package compilerplugin

import (
	"fmt"
	"slices"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/ast"
	"github.com/ballerina-nutcracker/ballerina/model"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
)

// The range of HTTP status codes.
const (
	minHTTPStatus = 100
	maxHTTPStatus = 599
)

// ruleField is a field of a mapping constructor.
type ruleField struct {
	name  string
	key   ast.BLangExpression
	value ast.BLangExpression
}

// ruleLiteral is the fields of a mapping constructor, in source order.
type ruleLiteral []ruleField

// newRuleLiteral reads the fields of expr when it is a mapping constructor
// whose fields are all known: one with a spread field or a computed key is
// not.
func newRuleLiteral(expr ast.BLangExpression) (ruleLiteral, bool) {
	mapping, ok := expr.(*ast.BLangMappingConstructorExpr)
	if !ok {
		return nil, false
	}
	fields := make(ruleLiteral, 0, len(mapping.Fields))
	for _, field := range mapping.Fields {
		kv, ok := field.(*ast.BLangMappingKeyValueField)
		if !ok {
			return nil, false
		}
		name, ok := mappingKeyName(kv.Key)
		if !ok {
			return nil, false
		}
		fields = append(fields, ruleField{name: name, key: kv.Key.Expr, value: kv.ValueExpr})
	}
	return fields, true
}

func (r ruleLiteral) field(name string) (ast.BLangExpression, bool) {
	i := slices.IndexFunc(r, func(f ruleField) bool { return f.name == name })
	if i < 0 {
		return nil, false
	}
	return r[i].value, true
}

// ruleChecker checks the rules of one test:stub or test:httpStub call
// against the class of its target.
type ruleChecker struct {
	s  *mockScanner
	fn string
	// class is the target's class; className shows it in diagnostics.
	class     model.SymbolRef
	className string
}

// callable is the methods a rule can match: one remote or plain method, or
// the resource methods whose path fits the rule's. desc names it in
// diagnostics.
type callable struct {
	desc    string
	methods []methodSignature
}

// methodSignature is the parameters and return type of a method; names and
// flags include the rest parameter, typed.ParamTypes do not. typed is nil
// for a dependently typed method, whose types depend on the call.
type methodSignature struct {
	names   []string
	flags   []model.ParamFlag
	hasRest bool
	typed   *model.TypedFunctionSignature
}

// checkRules checks the rules of inv, a test:stub or test:httpStub call
// whose target is of the class ref, that are mapping constructors. A rule
// given another way, and a part of a rule that is not a constant, are
// checked when the rule is used.
func (s *mockScanner) checkRules(fn string, inv *ast.BLangInvocation, ref model.SymbolRef) {
	c := &ruleChecker{s: s, fn: fn, class: ref, className: displayClass(s.symbolKey(ref))}
	var earlier []numberedRule
	for i, arg := range inv.ArgExprs[1:] {
		rule, ok := newRuleLiteral(arg)
		if !ok {
			continue
		}
		switch fn {
		case fnStub:
			c.checkStubRule(rule)
		case fnHTTPStub:
			c.checkHTTPRule(rule)
		}
		if j := slices.IndexFunc(earlier, func(e numberedRule) bool { return c.covers(e.rule, rule) }); j >= 0 {
			c.report(arg, "is never used: rule %d before it matches every call it matches", earlier[j].number)
		}
		earlier = append(earlier, numberedRule{number: i + 1, rule: rule})
	}
}

// numberedRule is a rule of a stub call with its number among the call's
// rules, from 1.
type numberedRule struct {
	number int
	rule   ruleLiteral
}

// covers reports whether every call that rule later matches is matched by
// rule earlier, so later is never used: rules are tried in order and the
// first that matches answers. It is true only when that is certain from
// constants: earlier names no kind of call or the same one, its path template
// takes every path later's takes, and each other part earlier matches is
// matched the same way by later.
func (c *ruleChecker) covers(earlier, later ruleLiteral) bool {
	inputs := c.inputFields()
	earlierKind, ok := singleNamedCall(earlier, c.namedCalls())
	if !ok {
		return false
	}
	laterKind, ok := singleNamedCall(later, c.namedCalls())
	if !ok || (earlierKind != "" && earlierKind != laterKind) {
		return false
	}
	if earlierKind != "" && !c.kindCovers(earlierKind, earlier, later) {
		return false
	}
	for _, f := range earlier {
		if f.name == earlierKind || !slices.Contains(inputs, f.name) {
			continue
		}
		laterValue, ok := later.field(f.name)
		if !ok || !partCovers(f.name, f.value, laterValue) {
			return false
		}
		if f.name == testplan.RulePath && !sameConstant(earlier, later, earlierKind) {
			return false
		}
	}
	return true
}

// namedCalls are the fields that name the kind of call a rule matches.
func (c *ruleChecker) namedCalls() []string {
	if c.fn == fnHTTPStub {
		return testplan.RuleAccessors
	}
	return slices.Concat([]string{testplan.RuleCall}, testplan.RuleAccessors)
}

// inputFields are the fields of a rule that match a part of a call.
func (c *ruleChecker) inputFields() []string {
	if c.fn == fnHTTPStub {
		return slices.Concat(testplan.RuleAccessors,
			[]string{testplan.RulePath, testplan.RuleQuery, testplan.RuleHeaders, testplan.RulePayload})
	}
	return slices.Concat(c.namedCalls(), []string{testplan.RulePath, testplan.RuleQuery, testplan.RuleArgs})
}

// singleNamedCall returns the field of names that rule names its kind of
// call by, or "" when it names none; ok is false when it names several.
func singleNamedCall(rule ruleLiteral, names []string) (string, bool) {
	named := ""
	for _, f := range rule {
		if !slices.Contains(names, f.name) {
			continue
		}
		if named != "" {
			return "", false
		}
		named = f.name
	}
	return named, true
}

// kindCovers reports whether earlier's call or path template under kind
// matches every call later's matches: the same method name, or a template
// of as many segments in which each is a path parameter or later's literal
// segment.
func (c *ruleChecker) kindCovers(kind string, earlier, later ruleLiteral) bool {
	earlierValue, _ := earlier.field(kind)
	laterValue, _ := later.field(kind)
	earlierText, ok := constantString(earlierValue)
	if !ok {
		return false
	}
	laterText, ok := constantString(laterValue)
	if !ok {
		return false
	}
	if kind == testplan.RuleCall {
		return earlierText == laterText
	}
	earlierSegments, ok := wellFormedTemplate(earlierText)
	if !ok {
		return false
	}
	laterSegments, ok := wellFormedTemplate(laterText)
	if !ok || len(earlierSegments) != len(laterSegments) {
		return false
	}
	for i, seg := range earlierSegments {
		if _, isParam := templateParam(seg); isParam {
			continue
		}
		if _, isParam := templateParam(laterSegments[i]); isParam || laterSegments[i] != seg {
			return false
		}
	}
	return true
}

// wellFormedTemplate returns the segments of a path template with no query
// and only well-formed path parameters.
func wellFormedTemplate(template string) ([]string, bool) {
	if strings.Contains(template, "?") {
		return nil, false
	}
	segments := templateSegments(template)
	for _, seg := range segments {
		name, isParam := templateParam(seg)
		if isParam && (name == "" || strings.ContainsAny(name, "{}")) || !isParam && strings.ContainsAny(seg, "{}") {
			return nil, false
		}
	}
	return segments, true
}

// sameConstant reports whether earlier and later give the same constant
// under field, so names they bind mean the same segments.
func sameConstant(earlier, later ruleLiteral, field string) bool {
	earlierValue, ok := earlier.field(field)
	if !ok {
		return false
	}
	laterValue, ok := later.field(field)
	if !ok {
		return false
	}
	return equalConstants(earlierValue, laterValue)
}

// partCovers reports whether earlier, the value a rule gives for the input
// part name, matches every value later, another rule's value for it, matches:
// each field of a mapping, or each leading argument, is the same constant in
// later; any other part is the same constant.
func partCovers(name string, earlier, later ast.BLangExpression) bool {
	switch name {
	case testplan.RuleArgs:
		earlierList, ok := earlier.(*ast.BLangListConstructorExpr)
		if !ok || slices.Contains(earlierList.SpreadMembers, true) {
			return false
		}
		laterList, ok := later.(*ast.BLangListConstructorExpr)
		if !ok || slices.Contains(laterList.SpreadMembers, true) || len(laterList.Exprs) < len(earlierList.Exprs) {
			return false
		}
		for i, arg := range earlierList.Exprs {
			if !equalConstants(arg, laterList.Exprs[i]) {
				return false
			}
		}
		return true
	case testplan.RulePath, testplan.RuleQuery, testplan.RuleHeaders:
		earlierFields, ok := newRuleLiteral(earlier)
		if !ok {
			return false
		}
		laterFields, ok := newRuleLiteral(later)
		if !ok {
			return false
		}
		for _, f := range earlierFields {
			value, ok := laterFields.field(f.name)
			if !ok || !equalConstants(f.value, value) {
				return false
			}
		}
		return true
	default:
		return equalConstants(earlier, later)
	}
}

// equalConstants reports whether a and b are constants of the same simple
// value: a string, an int, a float, a boolean or ().
func equalConstants(a, b ast.BLangExpression) bool {
	shapeA, shapeB := semtypes.SingleShape(a.Type()), semtypes.SingleShape(b.Type())
	if shapeA.IsEmpty() || shapeB.IsEmpty() {
		return false
	}
	switch va := shapeA.Get().Value.(type) {
	case nil:
		return shapeB.Get().Value == nil
	case string, int64, float64, bool:
		return shapeB.Get().Value == any(va)
	default:
		return false
	}
}

// The parts of an HTTP rule a diagnostic names: the rule, or one of its
// replies.
const (
	partRule  = "rule"
	partReply = "reply"
)

// report reports a fault of a rule at the part of it at fault.
func (c *ruleChecker) report(at ast.BLangExpression, format string, args ...any) {
	c.reportIn(partRule, at, format, args...)
}

// reportIn reports a fault of part, a rule or one of its replies, at the
// part of it at fault.
func (c *ruleChecker) reportIn(part string, at ast.BLangExpression, format string, args ...any) {
	c.s.compilerCtx.SemanticError(fmt.Sprintf("test:%s %s ", c.fn, part)+fmt.Sprintf(format, args...), at.GetPosition())
}

// internalError reports err, a fault of the compiler's view of the class
// rather than of the rule, at the part of the rule being checked.
func (c *ruleChecker) internalError(at ast.BLangExpression, err error) {
	c.s.compilerCtx.InternalError(err.Error(), at.GetPosition())
}

// checkStubRule checks a test:stub rule: the method or resource it names
// exists in the class, the parts it matches fit that kind of call, its
// arguments fit the parameters and its constant results the return type.
func (c *ruleChecker) checkStubRule(rule ruleLiteral) {
	named := c.checkNamedCall(rule, slices.Concat([]string{testplan.RuleCall}, testplan.RuleAccessors))
	c.checkResultFields(rule)
	switch named {
	case "":
		c.checkPathParams(rule, nil, false)
	case testplan.RuleCall:
		for _, name := range []string{testplan.RulePath, testplan.RuleQuery} {
			if value, ok := rule.field(name); ok {
				c.report(value, "'%s' cannot match a method call; match the arguments of a method with 'args'", name)
			}
		}
		nameExpr, _ := rule.field(testplan.RuleCall)
		name, ok := constantString(nameExpr)
		if !ok {
			return
		}
		method, ok, err := c.method(name)
		if err != nil {
			c.internalError(nameExpr, err)
			return
		}
		if !ok {
			c.report(nameExpr, "'call': '%s' is not a remote or plain method of '%s'", name, c.className)
			return
		}
		c.checkArgs(rule, method)
		c.checkResults(rule, method)
	default:
		if value, ok := rule.field(testplan.RuleArgs); ok {
			c.report(value, "'args' cannot match a resource call; match its arguments by name with 'query'")
		}
		segments, ok := c.template(rule, named)
		if !ok {
			return
		}
		templateExpr, _ := rule.field(named)
		resources, ok, err := c.fittingResources(named, segments)
		if err != nil {
			c.internalError(templateExpr, err)
			return
		}
		if !ok {
			c.report(templateExpr, "'%s': '%s' has no '%s' resource whose path fits '%s'",
				named, c.className, named, templateText(segments))
			return
		}
		c.checkQuery(rule, resources)
		c.checkResults(rule, resources)
	}
}

// checkHTTPRule checks a test:httpStub rule: its path template and path
// parameters, its header names, and that its response is given one way.
func (c *ruleChecker) checkHTTPRule(rule ruleLiteral) {
	if verb := c.checkNamedCall(rule, testplan.RuleAccessors); verb == "" {
		c.checkPathParams(rule, nil, false)
	} else {
		c.template(rule, verb)
	}
	if headers, ok := rule.field(testplan.RuleHeaders); ok {
		c.checkHeaderNames(headers)
	}
	c.checkReply(rule, partRule, testplan.RuleResponseHeaders)
	replies, ok := rule.field(testplan.RuleReplies)
	if !ok {
		return
	}
	for _, name := range []string{testplan.RuleStatus, testplan.RuleBody, testplan.RuleResponseHeaders, testplan.RuleFailure} {
		if value, given := rule.field(name); given {
			c.report(value, "gives both 'replies' and '%s'; give each response in 'replies'", name)
		}
	}
	list, ok := replies.(*ast.BLangListConstructorExpr)
	if !ok || slices.Contains(list.SpreadMembers, true) {
		return
	}
	if len(list.Exprs) == 0 {
		c.report(replies, "'replies' needs at least one reply")
	}
	for _, reply := range list.Exprs {
		if fields, ok := newRuleLiteral(reply); ok {
			c.checkReply(fields, partReply, testplan.RuleHeaders)
		}
	}
}

// checkReply checks the response fields of an HTTP rule or of one of its
// replies (part names it in diagnostics; headersField is the name of its
// response headers): a failure has no response, and a status is an HTTP
// status code.
func (c *ruleChecker) checkReply(reply ruleLiteral, part, headersField string) {
	if failure, ok := reply.field(testplan.RuleFailure); ok && !isNilConstant(failure) {
		for _, name := range []string{testplan.RuleStatus, testplan.RuleBody, headersField} {
			if value, given := reply.field(name); given {
				c.reportIn(part, value, "gives both 'failure' and '%s'; a failure has no response", name)
			}
		}
	}
	status, ok := reply.field(testplan.RuleStatus)
	if !ok {
		return
	}
	shape := semtypes.SingleShape(status.Type())
	if shape.IsEmpty() {
		return
	}
	if code, isInt := shape.Get().Value.(int64); isInt && (code < minHTTPStatus || code > maxHTTPStatus) {
		c.reportIn(part, status, "'status' %d is not an HTTP status code; give one from %d to %d",
			code, minHTTPStatus, maxHTTPStatus)
	}
}

// checkHeaderNames reports each request header name in headers, a rule's
// headers, that is not in lower case: the stubs match headers by their
// lower-case names.
func (c *ruleChecker) checkHeaderNames(headers ast.BLangExpression) {
	fields, ok := newRuleLiteral(headers)
	if !ok {
		return
	}
	for _, f := range fields {
		if lower := strings.ToLower(f.name); lower != f.name {
			c.report(f.key, "'headers' names '%s'; request headers are matched by their lower-case names, '%s'", f.name, lower)
		}
	}
}

// checkNamedCall reports a rule that names more than one of names (call
// and accessors, or HTTP methods): it matches no call. It returns the first
// one the rule names, or "".
func (c *ruleChecker) checkNamedCall(rule ruleLiteral, names []string) string {
	first := ""
	for _, f := range rule {
		if !slices.Contains(names, f.name) {
			continue
		}
		if first == "" {
			first = f.name
			continue
		}
		c.report(f.value, "names both '%s' and '%s', so it matches no call", first, f.name)
	}
	return first
}

// checkResultFields reports a test:stub rule that gives both 'result' and
// 'results', or an empty 'results'.
func (c *ruleChecker) checkResultFields(rule ruleLiteral) {
	results, ok := rule.field(testplan.RuleResults)
	if !ok {
		return
	}
	if _, both := rule.field(testplan.RuleResult); both {
		c.report(results, "gives both 'result' and 'results'; give one")
	}
	if list, ok := results.(*ast.BLangListConstructorExpr); ok && len(list.Exprs) == 0 {
		c.report(results, "'results' needs at least one value")
	}
}

// template reads and checks the path template a rule gives under accessor,
// and the path parameters the rule's 'path' names. It returns the template's
// segments, or false when it is not a well-formed constant.
func (c *ruleChecker) template(rule ruleLiteral, accessor string) ([]string, bool) {
	expr, _ := rule.field(accessor)
	template, ok := constantString(expr)
	if !ok {
		return nil, false
	}
	if strings.Contains(template, "?") {
		c.report(expr, "'%s': path '%s' has a query; match it with 'query'", accessor, template)
		return nil, false
	}
	segments := templateSegments(template)
	var params []string
	for _, seg := range segments {
		name, isParam := templateParam(seg)
		if isParam && name != "" && !strings.ContainsAny(name, "{}") {
			params = append(params, name)
			continue
		}
		if strings.ContainsAny(seg, "{}") {
			c.report(expr, "'%s': segment '%s' of path '%s' is not a path parameter; write a path parameter as '{name}'",
				accessor, seg, template)
			return nil, false
		}
	}
	c.checkPathParams(rule, params, true)
	return segments, true
}

// checkPathParams reports each name in a rule's 'path' that is not one of
// params, the parameters of the rule's path template (hasTemplate false:
// the rule gives none).
func (c *ruleChecker) checkPathParams(rule ruleLiteral, params []string, hasTemplate bool) {
	path, ok := rule.field(testplan.RulePath)
	if !ok {
		return
	}
	if !hasTemplate {
		c.report(path, "'path' needs a path template in 'get', 'post', 'put', 'patch' or 'delete'")
		return
	}
	fields, ok := newRuleLiteral(path)
	if !ok {
		return
	}
	for _, f := range fields {
		if !slices.Contains(params, f.name) {
			c.report(f.key, "'path' names '%s', which is not a parameter of the path template", f.name)
		}
	}
}

// templateSegments splits a path template into its segments; the leading
// "/" may be left out.
func templateSegments(template string) []string {
	trimmed := strings.TrimPrefix(template, "/")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "/")
}

// templateParam returns the name of a path parameter segment, "{name}".
func templateParam(segment string) (string, bool) {
	name, ok := strings.CutPrefix(segment, "{")
	if !ok {
		return "", false
	}
	return strings.CutSuffix(name, "}")
}

// method returns the remote or plain method name of the class, and whether
// the class has it.
func (c *ruleChecker) method(name string) (callable, bool, error) {
	methods, err := c.s.methods(c.class)
	if err != nil {
		return callable{}, false, err
	}
	for key, ref := range methods {
		if model.StripRemotePrefix(key) != name {
			continue
		}
		sig, err := c.signature(ref)
		if err != nil {
			return callable{}, false, err
		}
		return callable{desc: fmt.Sprintf("'%s' of '%s'", name, c.className), methods: []methodSignature{sig}}, true, nil
	}
	return callable{}, false, nil
}

// fittingResources returns the resource methods of the class with accessor
// whose path fits a template of segments: a path parameter on either side
// fits any segment, a rest path any further segments. It reports whether
// there is one.
func (c *ruleChecker) fittingResources(accessor string, segments []string) (callable, bool, error) {
	resources, err := c.s.resources(c.class)
	if err != nil {
		return callable{}, false, err
	}
	found := callable{desc: fmt.Sprintf("'%s %s' of '%s'", accessor, templateText(segments), c.className)}
	for _, r := range resources {
		if r.Accessor != accessor || !templateFits(segments, r) {
			continue
		}
		sig, err := c.signature(r.ref)
		if err != nil {
			return callable{}, false, err
		}
		found.methods = append(found.methods, sig)
	}
	return found, len(found.methods) > 0, nil
}

// templateText shows a path template's segments with a leading "/".
func templateText(segments []string) string {
	return "/" + strings.Join(segments, "/")
}

func templateFits(segments []string, r classResource) bool {
	if len(segments) < len(r.Path) || (!r.RestPath && len(segments) > len(r.Path)) {
		return false
	}
	for i, literal := range r.Path {
		if _, isParam := templateParam(segments[i]); literal != "" && !isParam && segments[i] != literal {
			return false
		}
	}
	return true
}

// signature returns the parameters and return type of the method ref; a
// dependently typed method has no typed signature.
func (c *ruleChecker) signature(ref model.SymbolRef) (methodSignature, error) {
	untyped, ok := c.s.compilerCtx.GetFunctionSignature(ref)
	if !ok {
		return methodSignature{}, fmt.Errorf("%smethod '%s' of '%s' has no signature",
			internalErrorPrefix, c.s.compilerCtx.SymbolName(ref), c.className)
	}
	sig := methodSignature{names: untyped.ParamNames, flags: untyped.ParamFlags, hasRest: untyped.HasRest}
	if typed, ok := c.s.compilerCtx.FunctionTypedSignature(ref); ok {
		sig.typed = &typed
	}
	return sig, nil
}

// fixedParams is the number of parameters of sig other than its rest
// parameter.
func (sig methodSignature) fixedParams() int {
	if sig.hasRest {
		return len(sig.names) - 1
	}
	return len(sig.names)
}

// paramType is the type of the parameter an argument at index i is passed
// for; ok is false when sig is dependently typed.
func (sig methodSignature) paramType(i int) (semtypes.SemType, bool) {
	switch {
	case sig.typed == nil:
		return semtypes.SemType{}, false
	case i < len(sig.typed.ParamTypes):
		return sig.typed.ParamTypes[i], true
	default:
		return sig.typed.RestParamType, true
	}
}

// checkArgs checks a rule's 'args' against the parameters of method: no more
// arguments than it takes, and each constant one of a type that can match
// its parameter's.
func (c *ruleChecker) checkArgs(rule ruleLiteral, method callable) {
	argsExpr, ok := rule.field(testplan.RuleArgs)
	if !ok {
		return
	}
	list, ok := argsExpr.(*ast.BLangListConstructorExpr)
	if !ok || slices.Contains(list.SpreadMembers, true) {
		return
	}
	sig := method.methods[0]
	fixed := sig.fixedParams()
	if !sig.hasRest && len(list.Exprs) > fixed {
		c.report(argsExpr, "'args' gives %d arguments, but %s takes %d", len(list.Exprs), method.desc, fixed)
		return
	}
	for i, arg := range list.Exprs {
		paramType, known := sig.paramType(i)
		if known && !c.argFits(arg, paramType) {
			c.report(arg, "'args': argument %d does not fit parameter '%s' of %s", i+1, sig.names[min(i, fixed)], method.desc)
		}
	}
}

// checkQuery checks a resource rule's 'query' against the parameters of
// resources: each name is a parameter or a field of an included record
// parameter, and each constant value is of a type that can match it.
func (c *ruleChecker) checkQuery(rule ruleLiteral, resources callable) {
	query, ok := rule.field(testplan.RuleQuery)
	if !ok {
		return
	}
	fields, ok := newRuleLiteral(query)
	if !ok {
		return
	}
	for _, f := range fields {
		paramTypes := c.namedParamTypes(resources, f.name)
		if len(paramTypes) == 0 {
			c.report(f.key, "'query' names '%s', which is not a parameter of %s", f.name, resources.desc)
			continue
		}
		if !slices.ContainsFunc(paramTypes, func(ty semtypes.SemType) bool { return c.argFits(f.value, ty) }) {
			c.report(f.value, "'query': the value of '%s' does not fit its parameter of %s", f.name, resources.desc)
		}
	}
}

// namedParamTypes returns the types a named argument name has in the
// methods of resources: a parameter's, or a field's of an included record
// parameter. The types of a dependently typed method depend on the call, so
// for it a parameter of that name, or any included record parameter, takes
// any value.
func (c *ruleChecker) namedParamTypes(resources callable, name string) []semtypes.SemType {
	var types []semtypes.SemType
	for _, sig := range resources.methods {
		for i := range sig.fixedParams() {
			included := sig.flags[i]&model.ParamFlagIncludedRecordParam != 0
			paramType, known := sig.paramType(i)
			switch {
			case !included && sig.names[i] == name && known:
				types = append(types, paramType)
			case !included && sig.names[i] == name, included && !known:
				types = append(types, semtypes.Val)
			case included:
				field := semtypes.MappingMemberTypeInnerVal(c.s.typeCtx, paramType, semtypes.StringConst(name))
				if !semtypes.IsEmpty(c.s.typeCtx, field) {
					types = append(types, field)
				}
			}
		}
	}
	return types
}

// argFits reports whether a rule's argument can match one of paramType: a
// constant must belong to it, a number to one of its numeric types (numbers
// match across int, float and decimal). Other values are matched when the
// rule is used.
func (c *ruleChecker) argFits(arg ast.BLangExpression, paramType semtypes.SemType) bool {
	argType := arg.Type()
	if semtypes.SingleShape(argType).IsEmpty() || semtypes.IsSubtype(c.s.typeCtx, argType, paramType) {
		return true
	}
	return semtypes.IsSubtype(c.s.typeCtx, argType, semtypes.Number) &&
		!semtypes.IsEmpty(c.s.typeCtx, semtypes.Intersect(paramType, semtypes.Number))
}

// checkResults checks a test:stub rule's 'result' and each value of its
// 'results' against the return types of target's methods: a constant must
// fit one, and an error can only be returned by a method that returns
// errors. The result of a dependently typed method is converted to the type
// the call asks for when the rule is used.
func (c *ruleChecker) checkResults(rule ruleLiteral, target callable) {
	returnType := semtypes.Never
	for _, sig := range target.methods {
		if sig.typed == nil {
			return
		}
		returnType = semtypes.Union(returnType, sig.typed.ReturnType)
	}
	if result, ok := rule.field(testplan.RuleResult); ok && !c.resultFits(result, returnType) {
		c.report(result, "'result': value of type '%s' does not fit the return type '%s' of %s",
			c.typeText(result), semtypes.ToString(c.s.typeCtx, returnType), target.desc)
	}
	results, ok := rule.field(testplan.RuleResults)
	if !ok {
		return
	}
	list, ok := results.(*ast.BLangListConstructorExpr)
	if !ok || slices.Contains(list.SpreadMembers, true) {
		return
	}
	for i, result := range list.Exprs {
		if !c.resultFits(result, returnType) {
			c.report(result, "'results': value %d of type '%s' does not fit the return type '%s' of %s",
				i+1, c.typeText(result), semtypes.ToString(c.s.typeCtx, returnType), target.desc)
		}
	}
}

// resultFits reports whether a rule's result can be returned for
// returnType: a constant as test:replaceReturn's values, an error when
// returnType has errors. Other values are converted when the rule is used.
func (c *ruleChecker) resultFits(result ast.BLangExpression, returnType semtypes.SemType) bool {
	resultType := result.Type()
	switch {
	case semtypes.SingleShape(resultType).IsPresent():
		return c.s.fitsReturnType(resultType, returnType)
	case semtypes.IsSubtype(c.s.typeCtx, resultType, semtypes.Error):
		return !semtypes.IsEmpty(c.s.typeCtx, semtypes.Intersect(resultType, returnType))
	default:
		return true
	}
}

func (c *ruleChecker) typeText(expr ast.BLangExpression) string {
	return semtypes.ToString(c.s.typeCtx, semtypes.WidenToBasicTypes(expr.Type()))
}

// isNilConstant reports whether expr is the constant ().
func isNilConstant(expr ast.BLangExpression) bool {
	shape := semtypes.SingleShape(expr.Type())
	return shape.IsPresent() && shape.Get().Value == nil
}
