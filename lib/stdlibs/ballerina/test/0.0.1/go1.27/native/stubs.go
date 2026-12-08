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
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// level is where in the run a stub is set. It decides how long the stub
// lasts, like the scope of a variable.
type level int

const (
	// levelStartUp is module initialisation. No stub can be set in it;
	// clients created in it count for test:created in every test.
	levelStartUp level = iota
	// levelSuite is the time outside groups and tests; its stubs (set in
	// @test:BeforeSuite) last the whole run.
	levelSuite
	// levelGroup is the BeforeGroups and AfterGroups hooks of one group; its
	// stubs last until the group's last test ends.
	levelGroup
	// levelTest is one test outside its executions (beforeAll and afterAll);
	// its stubs last for all executions of the test.
	levelTest
	// levelExecution is one execution of a test (BeforeEach, before, the test
	// function, after and AfterEach); its stubs last that execution only.
	levelExecution
)

// stubTarget is what a stub covers: one object, or every stand-in whose type
// is a subtype of a class type.
type stubTarget struct {
	obj   *values.Object
	class semtypes.SemType
}

func (t stubTarget) covers(tc semtypes.Context, obj *values.Object) bool {
	if t.obj != nil {
		return t.obj == obj
	}
	return semtypes.IsSubtype(tc, obj.Type, t.class)
}

// same reports whether t and other are the same object or the same class.
func (t stubTarget) same(tc semtypes.Context, other stubTarget) bool {
	if t.obj != nil || other.obj != nil {
		return t.obj == other.obj
	}
	return semtypes.IsSameType(tc, t.class, other.class)
}

// describe shows the target in failure messages: the stand-in's name, or
// "the class" for a class target, whose name a typedesc does not carry.
func (t stubTarget) describe() string {
	if t.obj != nil {
		return "'" + t.obj.StandIn().(*standIn).name + "'"
	}
	return "the class"
}

// stubKind is the category a stub answers in: the rule record it takes and
// the shape calls are matched and recorded in.
type stubKind int

const (
	// stubGeneric answers with test:StubRule rules (test:stub).
	stubGeneric stubKind = iota
	// stubHTTP answers http:Client calls with test:HttpRule rules
	// (test:httpStub).
	stubHTTP
)

// api is the name of the function that sets stubs of kind k.
func (k stubKind) api() string {
	if k == stubHTTP {
		return apiName(fnHTTPStub)
	}
	return apiName(fnStub)
}

// stubRule is one rule of a stub and the number of calls it answered.
type stubRule struct {
	kind  stubKind
	spec  *values.Map
	calls int
	// reported is true once an unexpected-call failure showed the rule as the
	// nearest one; it is then not also reported as unused.
	reported bool
}

// next returns the rule's answer to its next call: from results, one per
// call with the last repeating, or result; nil when it has neither.
func (r *stubRule) next() values.BalValue {
	defer func() { r.calls++ }()
	if results, ok := r.spec.Get(testplan.RuleResults); ok {
		list := results.(*values.List)
		if list.Len() == 0 {
			return nil
		}
		return list.Get(min(r.calls, list.Len()-1))
	}
	result, _ := r.spec.Get(testplan.RuleResult)
	return result
}

// stub is a stub of target: rules (test:stub, test:httpStub), or a store its
// sends are recorded in (test:messageStub). A stub with a replacement has no
// target: it replaces a function of the module under test.
type stub struct {
	target      stubTarget
	rules       []*stubRule
	store       *messageStore
	replacement *replacement
}

// recordedCall is a call a client stand-in received, in the shape of
// test:ClientCall.
type recordedCall struct {
	obj  *values.Object
	call *values.Map
}

// creation is the constructor arguments of an object, as new passed them,
// and the scope it was created in: like a recorded call, a creation counts
// only while that scope lasts.
type creation struct {
	obj  *values.Object
	args []values.BalValue
	// level and group are the scope; group is set at levelGroup.
	level level
	group string
}

// failure is a mocking failure the runner has not taken yet.
type failure struct {
	message string
	// returned is the error the failing call gave the code, or nil.
	returned *values.Error
}

// mocking holds the stubs, recorded calls and constructor arguments of one
// runtime. It is safe for concurrent use.
type mocking struct {
	matchers *matcherTable
	// bodyTypes are the types HTTP stubs read bodies as.
	bodyTypes bodyTypes

	mu    sync.Mutex
	plan  testplan.MockPlan
	level level
	// group is the group whose hooks run, at levelGroup.
	group string
	// activeGroups are the groups whose stubs answer: the running test's
	// groups, or the group whose hooks run.
	activeGroups []string
	suiteStubs   []*stub
	groupStubs   map[string][]*stub
	testStubs    []*stub
	execStubs    []*stub
	calls        []recordedCall
	// functionCalls are the calls of replaced functions, for test:calls.
	functionCalls []functionCall
	// checked are the replacements internalReplaced found, by strand, for
	// the internalCallReplacement that follows it.
	checked  map[uint64]*replacement
	created  []creation
	failures []failure
	// listeners are the listener stand-ins, in the order they were created.
	listeners []*values.Object
}

func registerMocking(rt *runtime.Runtime, matchers *matcherTable) {
	m := &mocking{
		matchers:   matchers,
		level:      levelStartUp,
		groupStubs: make(map[string][]*stub),
		checked:    make(map[uint64]*replacement),
	}
	register := func(name string, impl extern.NativeFunc) {
		runtime.RegisterExternFunction(rt, orgName, moduleName, name, impl)
	}
	register(fnStub, m.stub)
	register(fnHTTPStub, m.httpStub)
	register("addMessageStub", m.messageStub)
	register("storedMessages", m.storedMessages)
	register("recordedCalls", m.recordedCalls)
	register("constructorArgs", m.constructorArgs)
	register(fnMockEvent, m.mockEvent)
	register("replace", m.replace)
	register("replaceReturn", m.replaceReturn)
	register("functionCallArgs", m.functionCallArgs)
	register("functionCallResult", m.functionCallResult)
	register("internalReplaced", m.replaced)
	register("internalCallReplacement", m.callReplacement)
	register("internalActivateMocking", m.activate)
	register("internalEnterPhase", m.enterPhase)
	register("internalEnterGroup", m.enterGroup)
	register("internalEndGroup", m.endGroup)
	register("internalBeginTest", m.beginTest)
	register("internalEndTest", m.endTest)
	register("internalBeginExecution", m.beginExecution)
	register("internalEndExecution", m.endExecution)
	register("internalTakeFailures", m.takeFailures)
}

// onCreate makes the objects the plan names stand-ins, unless a test file
// creates them.
func (m *mocking) onCreate(_ *extern.Context, obj *values.Object, classKey string, pos extern.SourcePos) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if slices.Contains(m.plan.TestFiles, pos.File) {
		return
	}
	at := func(v testplan.VariableTarget) bool {
		return v.Pos.File == pos.File && v.Pos.Line == pos.Line && v.Pos.Column == pos.Column
	}
	if i := slices.IndexFunc(m.plan.Variables, at); i >= 0 {
		obj.SetStandIn(newStandIn(standInClient, m, classKey, m.plan.Variables[i].Name))
		return
	}
	if i := slices.IndexFunc(m.plan.EventListeners, at); i >= 0 {
		m.addListener(obj, newStandIn(standInListener, m, classKey, m.plan.EventListeners[i].Name))
		return
	}
	switch {
	case slices.Contains(m.plan.EventListenerClasses, classKey):
		m.addListener(obj, newStandIn(standInListener, m, classKey, ""))
	case slices.Contains(m.plan.Classes, classKey):
		obj.SetStandIn(newStandIn(standInClient, m, classKey, ""))
	case slices.Contains(m.plan.CreatedClasses, classKey):
		obj.SetStandIn(newStandIn(standInRecorder, m, classKey, ""))
	}
}

func (m *mocking) recordCreated(obj *values.Object, args []values.BalValue) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.created = append(m.created, creation{obj: obj, args: slices.Clone(args), level: m.level, group: m.group})
}

// dropCreated removes the creations of the levels given, which have ended.
// m.mu must be held.
func (m *mocking) dropCreated(levels ...level) {
	m.created = slices.DeleteFunc(m.created, func(c creation) bool { return slices.Contains(levels, c.level) })
}

// createdNow reports whether c counts now: a group's creations count only
// for the group's hooks and tests; the creations of the other scopes are
// dropped when their scope ends. m.mu must be held.
func (m *mocking) createdNow(c creation) bool {
	return c.level != levelGroup || slices.Contains(m.activeGroups, c.group)
}

// handle answers a call on a client or caller stand-in other than init. When
// some layer stubs the object, the first matching rule answers; failing that,
// a message stub answers the calls its sender map covers; any other call
// fails. Otherwise a caller stand-in answers nil, and a client runs its real
// init once and passes the call through.
func (m *mocking) handle(ctx *extern.Context, s *standIn, self *values.Object, call *extern.Call) (values.BalValue, bool) {
	tc := ctx.TypeCtx()
	kind := s.stubKind()
	view, err := newCallShape(ctx, kind, s, self, call)
	if err != nil {
		failed := values.NewErrorWithMessage(fmt.Sprintf("cannot match call '%s': %s", callText(s.name, call), err))
		m.fail(failed.Message, failed)
		return failCall(tc, call.ExpectedType, failed)
	}
	m.record(self, view.record(ctx))
	rules, store, stubbed := m.rulesFor(tc, self)
	if !stubbed {
		if s.kind == standInCaller {
			return m.answerCaller(ctx, s, self, call)
		}
		if failure := s.realInit(ctx, self); failure != nil {
			return failCall(tc, call.ExpectedType, failure)
		}
		return nil, false
	}
	// The compiler plugin checks the stub function against its target's
	// class, but a class target also covers the stand-ins of its subtypes,
	// which may be of the other kind.
	if slices.ContainsFunc(rules, func(rule *stubRule) bool { return rule.kind != kind }) {
		failed := values.NewErrorWithMessage(kindMismatch(kind, s.classKey))
		m.fail(failed.Message, failed)
		return failCall(tc, call.ExpectedType, failed)
	}
	sender, isSender := messageSenders[s.classKey]
	if store != nil && !isSender {
		failed := values.NewErrorWithMessage(senderMismatch(s.classKey))
		m.fail(failed.Message, failed)
		return failCall(tc, call.ExpectedType, failed)
	}
	r := newRenderer(ctx)
	var nearest *stubRule
	var nearestMismatches []mismatch
	for _, rule := range rules {
		c := &comparison{renderer: r, matchers: m.matchers}
		view.compareRule(c, rule.spec)
		if len(c.mismatches) == 0 {
			if kind == stubHTTP {
				return m.answerHTTP(ctx, view.(*httpCall), call, rule)
			}
			return m.answer(ctx, view, call, rule)
		}
		if nearest == nil || len(c.mismatches) < len(nearestMismatches) {
			nearest, nearestMismatches = rule, c.mismatches
		}
	}
	if store != nil {
		if result, handled, known := m.answerMessage(ctx, sender, s, store, view, call); known {
			return result, handled
		}
		if len(rules) == 0 {
			msg := apiName(fnMessageStub) + " cannot answer '" + view.describe(r) + "'; use " + apiName(fnStub) +
				" for '" + displayClass(s.classKey) + "->" + call.Name + "'"
			failed := values.NewErrorWithMessage(msg)
			m.fail(msg, failed)
			return failCall(tc, call.ExpectedType, failed)
		}
	}
	headline := "unexpected call: " + view.describe(r)
	var b strings.Builder
	b.WriteString(headline)
	if nearest != nil {
		b.WriteString("\nnearest rule: " + r.literal(nearest.spec))
		writeMismatchLines(&b, nearestMismatches)
		m.mu.Lock()
		nearest.reported = true
		m.mu.Unlock()
	}
	unanswered := values.NewErrorWithMessage(headline)
	m.fail(b.String(), unanswered)
	return failCall(tc, call.ExpectedType, unanswered)
}

// answer returns rule's next result, converted to the type the call site
// expects.
func (m *mocking) answer(ctx *extern.Context, view callShape, call *extern.Call, rule *stubRule) (values.BalValue, bool) {
	m.mu.Lock()
	result := rule.next()
	m.mu.Unlock()
	return m.give(ctx, view, call, result, apiName(fnStub)+" result")
}

// give returns result, which a stub named by what gives, converted to the
// type the call site expects; a result that does not fit fails the call.
func (m *mocking) give(ctx *extern.Context, view callShape, call *extern.Call, result values.BalValue, what string) (values.BalValue, bool) {
	tc := ctx.TypeCtx()
	expected := call.ExpectedType
	if semtypes.IsNever(expected) || belongsTo(tc, result, expected) {
		return result, true
	}
	if _, isError := result.(*values.Error); isError && admitsError(tc, expected) {
		return result, true
	}
	converted, err := values.CloneWithType(tc, result, expected)
	if err == nil {
		return converted, true
	}
	msg := fmt.Sprintf("%s for '%s' does not fit '%s': %s",
		what, view.describe(newRenderer(ctx)), semtypes.ToString(tc, expected), err.Message)
	failed := values.NewErrorWithMessage(msg)
	m.fail(msg, failed)
	return failCall(tc, expected, failed)
}

// failCall gives the call site err: as the result when the call's type
// admits an error or the call site has no result, otherwise as a panic.
func failCall(tc semtypes.Context, expected semtypes.SemType, err *values.Error) (values.BalValue, bool) {
	if semtypes.IsNever(expected) || admitsError(tc, expected) {
		return err, true
	}
	panic(err)
}

func admitsError(tc semtypes.Context, ty semtypes.SemType) bool {
	return !semtypes.IsEmpty(tc, semtypes.Intersect(ty, semtypes.Error))
}

// rulesFor returns the rules of the stubs that cover obj, nearest scope
// first: the execution's, the test's, the active groups', then the suite's;
// store is the nearest message stub's store, if any;
// stubbed is false when no stub covers obj.
func (m *mocking) rulesFor(tc semtypes.Context, obj *values.Object) (rules []*stubRule, store *messageStore, stubbed bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, layer := range m.layers() {
		for _, s := range layer {
			if s.replacement == nil && s.target.covers(tc, obj) {
				stubbed = true
				rules = append(rules, s.rules...)
				if store == nil {
					store = s.store
				}
			}
		}
	}
	return rules, store, stubbed
}

// layers returns the stubs of the scopes that answer now, nearest first: the
// execution's, the test's, the active groups', then the suite's. m.mu must be
// held.
func (m *mocking) layers() [][]*stub {
	layers := [][]*stub{m.execStubs, m.testStubs}
	for _, g := range m.activeGroups {
		layers = append(layers, m.groupStubs[g])
	}
	return append(layers, m.suiteStubs)
}

func (m *mocking) record(obj *values.Object, call *values.Map) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.calls = append(m.calls, recordedCall{obj: obj, call: call})
}

// fail records a failure for the runner to take: it fails the test
// execution or the hook that made the call. returned is the error the call
// gave the code.
func (m *mocking) fail(msg string, returned *values.Error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failures = append(m.failures, failure{message: msg, returned: returned})
}

// stub implements test:stub(target, rules...).
func (m *mocking) stub(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	target, err := stubbedTarget(args[0], fnStub)
	if err != nil {
		return nil, err
	}
	return nil, m.addStub(ctx.TypeCtx(), apiName(fnStub), ruleStub(target, stubGeneric, args[1:]))
}

// httpStub implements test:httpStub(target, rules...). The compiler plugin
// rejects a target that is not an http:Client.
func (m *mocking) httpStub(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	target, err := stubbedTarget(args[0], fnHTTPStub)
	if err != nil {
		return nil, err
	}
	return nil, m.addStub(ctx.TypeCtx(), apiName(fnHTTPStub), ruleStub(target, stubHTTP, args[1:]))
}

// kindMismatch is the failure of a stub of the other kind than calls of the
// class classKey need.
func kindMismatch(need stubKind, classKey string) string {
	if need == stubHTTP {
		return apiName(fnStub) + " cannot answer calls of '" + displayClass(classKey) + "'; use " + apiName(fnHTTPStub)
	}
	return apiName(fnHTTPStub) + " cannot answer calls of '" + displayClass(classKey) + "'; it answers http:Client calls only"
}

// ruleStub returns a stub of target with rules of kind.
func ruleStub(target stubTarget, kind stubKind, rules []values.BalValue) *stub {
	s := &stub{target: target}
	for _, rule := range rules {
		s.rules = append(s.rules, &stubRule{kind: kind, spec: rule.(*values.Map)})
	}
	return s
}

// addStub adds s, set by the API function api, to the scope being run. It
// fails during module initialisation, which has no scope for stubs: a
// test-file variable initialiser that sets one runs before any test or hook.
// A message stub fails when a message stub of the same target is already in
// that scope: the code has the store that one returned.
func (m *mocking) addStub(tc semtypes.Context, api string, s *stub) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.level == levelStartUp {
		return fmt.Errorf("%s cannot be called during module initialisation; stubs are set in test functions and hooks", api)
	}
	if s.store != nil && slices.ContainsFunc(m.scopeStubs(), func(other *stub) bool {
		return other.store != nil && other.target.same(tc, s.target)
	}) {
		return fmt.Errorf("%s was already called for %s in this scope; use the store it returned",
			api, s.target.describe())
	}
	switch m.level {
	case levelSuite:
		m.suiteStubs = append(m.suiteStubs, s)
	case levelGroup:
		m.groupStubs[m.group] = append(m.groupStubs[m.group], s)
	case levelTest:
		m.testStubs = append(m.testStubs, s)
	case levelExecution:
		m.execStubs = append(m.execStubs, s)
	}
	return nil
}

// scopeStubs returns the stubs of the scope being run. m.mu must be held.
func (m *mocking) scopeStubs() []*stub {
	switch m.level {
	case levelSuite:
		return m.suiteStubs
	case levelGroup:
		return m.groupStubs[m.group]
	case levelTest:
		return m.testStubs
	default:
		return m.execStubs
	}
}

// Names of the ballerina/test functions, for failure messages.
const (
	fnStub        = "stub"
	fnHTTPStub    = "httpStub"
	fnMessageStub = "messageStub"
	fnCallsTo     = "callsTo"
)

// stubbedTarget reads a test:ClientTarget. An object must be a client
// stand-in: a variable the plan names. The compiler plugin rejects any other
// target of test:stub and test:callsTo, so these errors mean the plan and the
// program disagree.
func stubbedTarget(v values.BalValue, fn string) (stubTarget, error) {
	switch t := v.(type) {
	case *values.TypeDesc:
		return stubTarget{class: t.Constraint()}, nil
	case *values.Object:
		if s, ok := t.StandIn().(*standIn); ok && s.kind == standInClient {
			return stubTarget{obj: t}, nil
		}
		return stubTarget{}, fmt.Errorf("%s target is not a stand-in", apiName(fn))
	default:
		return stubTarget{}, fmt.Errorf("%s target is not a client or a client class", apiName(fn))
	}
}

// apiName is how failure messages name the ballerina/test function fn, e.g.
// "test:stub".
func apiName(fn string) string {
	return moduleName + ":" + fn
}

// recordedCalls returns the calls the target received in the current test,
// oldest first, for test:callsTo.
func (m *mocking) recordedCalls(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	target, err := stubbedTarget(args[0], fnCallsTo)
	if err != nil {
		return nil, err
	}
	tc := ctx.TypeCtx()
	m.mu.Lock()
	defer m.mu.Unlock()
	var calls []values.BalValue
	for _, c := range m.calls {
		if target.covers(tc, c.obj) {
			calls = append(calls, c.call)
		}
	}
	return newAnyList(ctx, calls), nil
}

// constructorArgs returns the constructor arguments of the target, one list
// per instance created at start-up or in a scope that lasts now, for
// test:created.
func (m *mocking) constructorArgs(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	tc := ctx.TypeCtx()
	var target stubTarget
	switch t := args[0].(type) {
	case *values.TypeDesc:
		target = stubTarget{class: t.Constraint()}
	case *values.Object:
		target = stubTarget{obj: t}
	default:
		return nil, errors.New("test:created target is not a client or a client class")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	var lists []values.BalValue
	for _, c := range m.created {
		if m.createdNow(c) && target.covers(tc, c.obj) {
			lists = append(lists, anydataList(ctx, c.args))
		}
	}
	if target.obj != nil && len(lists) == 0 {
		return nil, errors.New("test:created target was not created by 'new' outside the test files")
	}
	return newAnyList(ctx, lists), nil
}

// activate implements internalActivateMocking(org, module): it reads the
// module's mocking plan, puts the @test:Replace replacements in place for the
// whole run and installs the creation hook that makes the objects the plan
// names stand-ins.
func (m *mocking) activate(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	key := testplan.ModuleKey{Org: args[0].(string), Module: args[1].(string)}
	plan, ok := testplan.Load(key)
	if !ok {
		return nil, fmt.Errorf("no test plan for module %s/%s", key.Org, key.Module)
	}
	m.mu.Lock()
	m.plan = plan.Mock
	for _, r := range plan.Mock.Replacements {
		if r.Fake != "" {
			m.suiteStubs = append(m.suiteStubs, &stub{replacement: suiteReplacement(key.Org, key.Module, r)})
		}
	}
	m.mu.Unlock()
	ctx.Env.SetObjectCreationHook(m.onCreate)
	return nil, nil
}

// enterPhase implements internalEnterPhase(phase) for the phases outside
// groups and tests.
func (m *mocking) enterPhase(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
	var l level
	switch name := args[0].(string); name {
	case testplan.MockPhaseStartUp:
		l = levelStartUp
	case testplan.MockPhaseSuite:
		l = levelSuite
	default:
		return nil, fmt.Errorf("unknown phase '%s'", name)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.level, m.group, m.activeGroups = l, "", nil
	return nil, nil
}

// enterGroup implements internalEnterGroup(group): the hooks of group run
// next, and their stubs belong to the group.
func (m *mocking) enterGroup(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
	group := args[0].(string)
	m.mu.Lock()
	defer m.mu.Unlock()
	m.level, m.group, m.activeGroups = levelGroup, group, []string{group}
	return nil, nil
}

// endGroup implements internalEndGroup(group): the group's last test has
// ended, so its stubs are cleared.
func (m *mocking) endGroup(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	group := args[0].(string)
	delete(m.groupStubs, group)
	m.created = slices.DeleteFunc(m.created, func(c creation) bool { return c.level == levelGroup && c.group == group })
	m.level, m.group, m.activeGroups = levelSuite, "", nil
	return nil, nil
}

// beginTest implements internalBeginTest(groups...): a test of these groups
// starts with no test stubs, recorded calls or creations of an earlier test.
func (m *mocking) beginTest(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
	groups := make([]string, len(args))
	for i, g := range args {
		groups[i] = g.(string)
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.testStubs, m.calls, m.functionCalls = nil, nil, nil
	m.dropCreated(levelTest, levelExecution)
	m.level, m.group, m.activeGroups = levelTest, "", groups
	return nil, nil
}

// endTest implements internalEndTest() returns string[]: the unused rules
// and replacements of the test's stubs. The test's stubs, recorded calls and
// creations are cleared.
func (m *mocking) endTest(ctx *extern.Context, _ []values.BalValue) (values.BalValue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	unused := unusedRules(newRenderer(ctx), m.testStubs)
	m.testStubs, m.calls, m.functionCalls = nil, nil, nil
	m.dropCreated(levelTest, levelExecution)
	m.level, m.activeGroups = levelSuite, nil
	return newAnyList(ctx, unused), nil
}

// beginExecution implements internalBeginExecution(): one execution of the
// running test starts with no execution stubs, recorded calls or creations
// of an earlier execution.
func (m *mocking) beginExecution(_ *extern.Context, _ []values.BalValue) (values.BalValue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.execStubs, m.calls, m.functionCalls = nil, nil, nil
	m.dropCreated(levelExecution)
	m.level = levelExecution
	return nil, nil
}

// endExecution implements internalEndExecution() returns string[]: the
// unused rules and replacements of the execution's stubs. They are cleared.
func (m *mocking) endExecution(ctx *extern.Context, _ []values.BalValue) (values.BalValue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	unused := unusedRules(newRenderer(ctx), m.execStubs)
	m.execStubs = nil
	m.level = levelTest
	return newAnyList(ctx, unused), nil
}

// takeFailures implements internalTakeFailures(error? failedWith) returns
// string[]: the failures since the last take (calls no rule answered, results
// that did not fit). When the code failed with the very error a failing call
// gave it, the failure's first line repeats that error's message, so only the
// lines after it are returned.
func (m *mocking) takeFailures(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	failedWith, _ := args[0].(*values.Error)
	m.mu.Lock()
	defer m.mu.Unlock()
	var lines []values.BalValue
	for _, f := range m.failures {
		msg := f.message
		if failedWith != nil && f.returned == failedWith {
			_, msg, _ = strings.Cut(msg, "\n")
		}
		if msg != "" {
			lines = append(lines, msg)
		}
	}
	m.failures = nil
	return newAnyList(ctx, lines), nil
}

// unusedRules describes the rules of stubs that answered no call and that no
// unexpected-call failure showed, the replacements that were never called and
// the test:replaceReturn values that were never returned.
func unusedRules(r *renderer, stubs []*stub) []values.BalValue {
	var unused []values.BalValue
	for _, s := range stubs {
		if s.replacement != nil {
			unused = append(unused, s.replacement.unreached()...)
		}
		for _, rule := range s.rules {
			if rule.calls == 0 && !rule.reported {
				unused = append(unused, "unused "+rule.kind.api()+" rule: "+r.literal(rule.spec))
			}
		}
	}
	return unused
}

func newAnyList(ctx *extern.Context, items []values.BalValue) *values.List {
	return values.NewList(semtypes.List, semtypes.ToListAtomicType(ctx.TypeEnv(), semtypes.List), false, nil, 0, items)
}

// toAnydata returns v when it is anydata, otherwise its string form.
func toAnydata(ctx *extern.Context, v values.BalValue) values.BalValue {
	tc := ctx.TypeCtx()
	if cloned, err := values.CloneWithType(tc, v, semtypes.CreateAnydata(tc)); err == nil {
		return cloned
	}
	return values.String(v, map[uintptr]bool{})
}

func anydataList(ctx *extern.Context, items []values.BalValue) *values.List {
	converted := make([]values.BalValue, len(items))
	for i, v := range items {
		converted[i] = toAnydata(ctx, v)
	}
	return newAnyList(ctx, converted)
}
