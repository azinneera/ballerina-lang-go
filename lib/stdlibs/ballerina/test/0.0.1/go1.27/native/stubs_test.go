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

package native_test

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/bir"
	_ "github.com/ballerina-nutcracker/ballerina/lib/rt"
	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const (
	stubOrg    = "testorg"
	stubModule = "stubnative"
)

// stubSource has a client class whose init fails for the name "bad" and
// calls a method of its own, and a module-level client the plan names.
const stubSource = `
int realInits = 0;

public client class Svc {
    private string name = "";

    public function init(string name) returns error? {
        if name == "bad" {
            return error("cannot connect to bad");
        }
        self.name = name;
        self.setUp();
    }

    function setUp() {
        realInits += 1;
    }

    remote function greet(string who) returns string|error {
        return self.name + ":" + who;
    }

    remote function count() returns int {
        return 1;
    }

    resource function get users/[string id](string fields = "all") returns string {
        return id + ":" + fields;
    }
}

final Svc primary = check new ("primary");

public function primarySvc() returns Svc {
    return primary;
}

public function svcClass() returns typedesc<Svc> {
    return Svc;
}

public function newSvc(string name) returns Svc|error {
    Svc s = check new (name);
    return s;
}

public function greet(Svc s, string who) returns string|error {
    return s->greet(who);
}

public function count(Svc s) returns int {
    return s->count();
}

public function user(Svc s, string id) returns string {
    return s->/users/[id](fields = "mail");
}

public function inits() returns int {
    return realInits;
}
`

type stubFixture struct {
	t  *testing.T
	rt *runtime.Runtime
}

// newStubFixture compiles stubSource and starts it with mocking active:
// primary and every Svc created outside it are client stand-ins.
func newStubFixture(t *testing.T) *stubFixture {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Ballerina.toml"), "[package]\norg = \""+stubOrg+"\"\nname = \""+stubModule+"\"\nversion = \"0.1.0\"\n")
	writeFile(t, filepath.Join(dir, "main.bal"), stubSource)

	envPath := os.Getenv(projects.BallerinaEnvVar)
	if envPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		envPath = filepath.Join(home, projects.UserHomeDirName)
	}
	result, err := projects.Load(os.DirFS(dir), ".", projects.ProjectLoadConfig{BallerinaEnvFs: os.DirFS(envPath)})
	if err != nil {
		t.Fatal(err)
	}
	compilation := result.Project().CurrentPackage().Compilation()
	if result.Diagnostics().HasErrors() || compilation.DiagnosticResult().HasErrors() {
		t.Fatalf("stub test project has diagnostics: load=%v compile=%v", result.Diagnostics().Errors(), compilation.DiagnosticResult().Errors())
	}
	pkgs := projects.NewBallerinaBackend(compilation).BIRPackages()

	svcClass := stubOrg + "/" + stubModule + ":Svc"
	plan := &testplan.TestPlan{Mock: testplan.MockPlan{
		Classes: []string{svcClass},
		// As the compiler plugin describes Svc.
		ClientMethods: []testplan.ClientMethods{{
			Class: svcClass,
			Methods: []testplan.Method{
				{Name: "greet", Params: []testplan.Param{{Name: "who"}}},
				{Name: "count"},
			},
			Resources: []testplan.ResourceMethod{
				{Accessor: "get", Path: []string{"users", ""}, Params: []testplan.Param{{Name: "fields"}}},
			},
		}},
	}}
	for _, pkg := range pkgs {
		if pkg.PackageID.OrgName.Value() == stubOrg && pkg.InitFunction != nil {
			plan.Mock.Variables = append(plan.Mock.Variables, primaryTarget(t, pkg))
		}
	}
	testplan.Store(testplan.ModuleKey{Org: stubOrg, Module: stubModule}, plan)

	signals := make(chan pal.Signal)
	t.Cleanup(func() { close(signals) })
	var out strings.Builder
	write := func(p []byte) (int, error) { return out.Write(p) }
	rt := runtime.NewRuntime(pal.Platform{IO: pal.IO{Stdout: write, Stderr: write}, Signals: pal.SignalSource{Signals: signals}},
		result.Project().Environment().TypeEnv())
	f := &stubFixture{t: t, rt: rt}
	f.native("internalActivateMocking", stubOrg, stubModule)
	for _, pkg := range pkgs {
		if err := rt.Init(*pkg); err != nil {
			t.Fatal(err)
		}
	}
	f.native("internalEnterPhase", "suite")
	return f
}

// primaryTarget is the variable target of primary: the position of the
// only new expression in the module's init.
func primaryTarget(t *testing.T, pkg *bir.BIRPackage) testplan.VariableTarget {
	t.Helper()
	for _, bb := range pkg.InitFunction.BasicBlocks {
		for _, ins := range bb.Instructions {
			if obj, ok := ins.(*bir.NewObject); ok {
				pos := obj.Pos
				return testplan.VariableTarget{
					Name: "primary",
					Pos:  testplan.SourcePos{File: pos.FilePath(), Line: pos.StartLine(), Column: pos.StartColumn()},
				}
			}
		}
	}
	t.Fatal("no new expression in the module's init")
	return testplan.VariableTarget{}
}

func (f *stubFixture) invoke(org, module, name string, args ...values.BalValue) (values.BalValue, error) {
	f.t.Helper()
	fn, ok := runtime.LookupFunction(f.rt, org, module, name)
	if !ok {
		f.t.Fatalf("function %s/%s:%s not found", org, module, name)
	}
	return runtime.InvokeFunction(f.rt, fn, args)
}

func (f *stubFixture) native(name string, args ...values.BalValue) values.BalValue {
	f.t.Helper()
	result, err := f.invoke("ballerina", "test", name, args...)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return result
}

func (f *stubFixture) call(name string, args ...values.BalValue) values.BalValue {
	f.t.Helper()
	result, err := f.invoke(stubOrg, stubModule, name, args...)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return result
}

func (f *stubFixture) stub(target values.BalValue, rules ...*values.Map) {
	f.t.Helper()
	args := []values.BalValue{target}
	for _, r := range rules {
		args = append(args, r)
	}
	f.native("stub", args...)
}

// begin starts a test in groups and its one execution.
func (f *stubFixture) begin(groups ...values.BalValue) {
	f.t.Helper()
	f.native("internalBeginTest", groups...)
	f.native("internalBeginExecution")
}

// end ends the execution and the test begin started, and returns the
// failures taken, then the execution's unused rules, then the test's.
func (f *stubFixture) end() []string {
	f.t.Helper()
	failures := f.take()
	failures = append(failures, f.strings("internalEndExecution")...)
	return append(failures, f.strings("internalEndTest")...)
}

// take returns the failures since the last take.
func (f *stubFixture) take() []string {
	f.t.Helper()
	return f.strings("internalTakeFailures", nil)
}

func (f *stubFixture) strings(native string, args ...values.BalValue) []string {
	f.t.Helper()
	list := f.native(native, args...).(*values.List)
	items := make([]string, list.Len())
	for i := range list.Len() {
		items[i] = list.Get(i).(string)
	}
	return items
}

func rule(entries ...values.MapEntry) *values.Map {
	return values.NewMap(semtypes.Mapping, &semtypes.MappingAtomicInner, false, entries)
}

func field(key string, value values.BalValue) values.MapEntry {
	return values.MapEntry{Key: key, Value: value}
}

func list(items ...values.BalValue) *values.List {
	return values.NewList(semtypes.List, &semtypes.ListAtomicInner, false, nil, 0, items)
}

func TestStubLayerPrecedence(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.stub(primary, rule(field("call", "greet"), field("result", "suite")))

	f.begin()
	if got := f.call("greet", primary, "x"); got != "suite" {
		t.Fatalf("got %v, want the suite stub's answer", got)
	}
	f.stub(primary, rule(field("call", "greet"), field("result", "test")))
	if got := f.call("greet", primary, "x"); got != "test" {
		t.Fatalf("got %v, want the test stub's answer first", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}

	f.begin()
	if got := f.call("greet", primary, "x"); got != "suite" {
		t.Fatalf("got %v after the test ended, want the suite stub's answer", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("an unused suite rule failed the test: %v", failures)
	}
}

func TestStubClassVersusIdentity(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	other := f.call("newSvc", "other")

	f.begin()
	f.stub(primary, rule(field("call", "greet"), field("result", "identity")))
	if got := f.call("greet", primary, "x"); got != "identity" {
		t.Fatalf("primary: got %v, want the identity stub's answer", got)
	}
	if got := f.call("greet", other, "x"); got != "other:x" {
		t.Fatalf("other: got %v, want the real answer", got)
	}
	f.end()

	f.begin()
	f.stub(f.call("svcClass"), rule(field("call", "greet"), field("result", "class")))
	for _, s := range []values.BalValue{primary, other} {
		if got := f.call("greet", s, "x"); got != "class" {
			t.Fatalf("got %v, want the class stub's answer for every instance", got)
		}
	}
	f.end()
}

func TestStubRealInitRunsOnceAcrossTests(t *testing.T) {
	f := newStubFixture(t)
	s := f.call("newSvc", "a")
	if got := f.call("inits"); got != int64(0) {
		t.Fatalf("real init ran %v times at creation", got)
	}
	for range 2 {
		f.begin()
		if got := f.call("greet", s, "x"); got != "a:x" {
			t.Fatalf("got %v, want the real answer", got)
		}
		f.end()
	}
	if got := f.call("inits"); got != int64(1) {
		t.Fatalf("real init ran %v times, want once", got)
	}
}

func TestStubRealInitError(t *testing.T) {
	f := newStubFixture(t)
	s := f.call("newSvc", "bad")
	f.begin()
	result := f.call("greet", s, "x")
	if err, ok := result.(*values.Error); !ok || err.Message != "cannot connect to bad" {
		t.Fatalf("got %v, want the real init's error", result)
	}
	if got := panicOf(func() { f.call("count", s) }); got == nil || got.Message != "cannot connect to bad" {
		t.Fatalf("got %v, want a panic with the real init's error for a method without error in its type", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("an unstubbed call failed the test: %v", failures)
	}
}

func TestStubStrictness(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.begin()
	f.stub(primary,
		rule(field("call", "greet"), field("args", list("ann")), field("result", "hi ann")),
		rule(field("call", "count"), field("result", int64(2))))
	result := f.call("greet", primary, "bob")
	if err, ok := result.(*values.Error); !ok || !strings.HasPrefix(err.Message, "unexpected call: stubnative:Svc primary->greet(") {
		t.Fatalf("got %v, want the unexpected-call error", result)
	}
	failures := f.end()
	if len(failures) != 2 {
		t.Fatalf("failures %q, want the unexpected call and the unused count rule", failures)
	}
	unexpected := failures[0]
	for _, want := range []string{`primary->greet("bob")`, `nearest rule: {call: "greet", args: ["ann"], result: "hi ann"}`,
		`$.args[0]  expected "ann"  actual "bob"`} {
		if !strings.Contains(unexpected, want) {
			t.Errorf("unexpected-call failure %q lacks %q", unexpected, want)
		}
	}
	if want := `unused test:stub rule: {call: "count", result: 2}`; failures[1] != want {
		t.Errorf("failure %q, want %q", failures[1], want)
	}
}

func TestStubResults(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.begin()
	f.stub(primary, rule(field("call", "greet"), field("results", list("first", "second"))))
	for _, want := range []string{"first", "second", "second"} {
		if got := f.call("greet", primary, "x"); got != want {
			t.Fatalf("got %v, want %s", got, want)
		}
	}
	calls := f.native("recordedCalls", primary).(*values.List)
	if calls.Len() != 3 {
		t.Fatalf("recorded %d calls, want 3", calls.Len())
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
}

// TestStubScopes checks the lookup order of the scopes (execution, test,
// groups, suite, init) and when each scope's stubs are cleared.
func TestStubScopes(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	answer := func() values.BalValue { return f.call("greet", primary, "x") }
	greets := func(result string) *values.Map { return rule(field("call", "greet"), field("result", result)) }

	f.stub(primary, greets("suite"))
	f.native("internalEnterGroup", "a")
	f.stub(primary, greets("group a"))
	f.native("internalEnterGroup", "b")
	f.stub(primary, greets("group b"))
	f.native("internalEnterPhase", "suite")

	f.native("internalBeginTest", "a")
	f.stub(primary, greets("test"))
	f.native("internalBeginExecution")
	if got := answer(); got != "test" {
		t.Fatalf("got %v, want the test scope's answer before the group's", got)
	}
	f.stub(primary, greets("execution"))
	if got := answer(); got != "execution" {
		t.Fatalf("got %v, want the execution scope's answer first", got)
	}
	if failures := f.strings("internalEndExecution"); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
	f.native("internalBeginExecution")
	if got := answer(); got != "test" {
		t.Fatalf("got %v in the next execution, want the test scope's answer", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("an unused group or suite rule failed the test: %v", failures)
	}

	f.begin("a")
	if got := answer(); got != "group a" {
		t.Fatalf("got %v, want group a's answer", got)
	}
	f.end()
	f.begin("b")
	if got := answer(); got != "group b" {
		t.Fatalf("got %v, want group b's answer", got)
	}
	f.end()

	f.native("internalEndGroup", "a")
	f.begin("a")
	if got := answer(); got != "suite" {
		t.Fatalf("got %v after group a ended, want the suite's answer", got)
	}
	f.end()
}

// TestCreatedScopes checks that test:created counts the clients created at
// start-up and in the suite's hooks in every test, and a client created in a
// scope that has ended in none: a test execution's clients count in that
// execution, beforeAll's in all the test's executions, and a group hook's in
// the group's tests until the group ends.
func TestCreatedScopes(t *testing.T) {
	f := newStubFixture(t)
	svc := f.call("svcClass")
	created := func() string {
		t.Helper()
		lists := f.native("constructorArgs", svc).(*values.List)
		names := make([]string, lists.Len())
		for i := range lists.Len() {
			names[i] = lists.Get(i).(*values.List).Get(0).(string)
		}
		return strings.Join(names, ",")
	}
	check := func(when, want string) {
		t.Helper()
		if got := created(); got != want {
			t.Fatalf("%s: created %q, want %q", when, got, want)
		}
	}
	newSvc := func(name string) {
		t.Helper()
		f.call("newSvc", name)
	}
	end := func() {
		t.Helper()
		if failures := f.end(); len(failures) != 0 {
			t.Fatalf("failures %v", failures)
		}
	}

	check("start-up", "primary")
	f.begin()
	newSvc("a")
	check("test A", "primary,a")
	end()
	f.begin()
	check("test B after test A created a client", "primary")
	end()

	f.native("internalBeginTest")
	newSvc("all")
	f.native("internalBeginExecution")
	newSvc("row1")
	check("first row", "primary,all,row1")
	f.strings("internalEndExecution")
	f.native("internalBeginExecution")
	check("second row", "primary,all")
	end()
	f.begin()
	check("the test after the one with beforeAll", "primary")
	end()

	newSvc("suite")
	f.native("internalEnterGroup", "g")
	newSvc("group")
	f.native("internalEnterPhase", "suite")
	f.begin("g")
	check("a test of the group", "primary,suite,group")
	end()
	f.begin("other")
	check("a test of another group", "primary,suite")
	end()
	f.native("internalEndGroup", "g")
	f.begin("g")
	check("after the group ended", "primary,suite")
	end()
}

// TestStubUnusedTestRule checks that an unused rule set at test level (in
// beforeAll) is reported when the test ends, not when an execution ends.
func TestStubUnusedTestRule(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.native("internalBeginTest")
	f.stub(primary, rule(field("call", "count"), field("result", int64(2))))
	f.native("internalBeginExecution")
	if failures := f.strings("internalEndExecution"); len(failures) != 0 {
		t.Fatalf("execution failures %v, want none", failures)
	}
	if failures := f.strings("internalEndTest"); len(failures) != 1 || failures[0] != `unused test:stub rule: {call: "count", result: 2}` {
		t.Fatalf("test failures %q, want the unused rule", failures)
	}
}

// TestStubFailureOutsideTest checks that a call no rule answers outside a
// test (in a suite hook) is kept for the runner, and that a failure whose
// error the code failed with leaves out its first line.
func TestStubFailureOutsideTest(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.stub(primary, rule(field("call", "greet"), field("args", list("ann"))))
	result := f.call("greet", primary, "bob")
	err, ok := result.(*values.Error)
	if !ok {
		t.Fatalf("got %v, want the unexpected-call error", result)
	}
	if failures := f.take(); len(failures) != 1 || !strings.HasPrefix(failures[0], "unexpected call: ") {
		t.Fatalf("failures %q, want the unexpected call", failures)
	}
	f.call("greet", primary, "bob")
	f.call("greet", primary, "carl")
	if failures := f.strings("internalTakeFailures", err); len(failures) != 2 {
		t.Fatalf("failures %q, want both later calls", failures)
	}
	second := f.call("greet", primary, "bob").(*values.Error)
	failures := f.strings("internalTakeFailures", second)
	if len(failures) != 1 || !strings.HasPrefix(failures[0], "nearest rule: ") {
		t.Fatalf("failures %q, want only the lines after the error's message", failures)
	}
}

// TestStubDuringStartUp checks that a stub set during module initialisation
// (from a test-file variable initialiser) fails with a message saying where
// stubs are set, and is not kept.
func TestStubDuringStartUp(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.native("internalEnterPhase", "start-up")
	_, err := f.invoke("ballerina", "test", "stub", primary, rule(field("call", "count"), field("result", int64(2))))
	want := "test:stub cannot be called during module initialisation; stubs are set in test functions and hooks"
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Fatalf("got %v, want %q", err, want)
	}
	f.native("internalEnterPhase", "suite")
	f.begin()
	if got := f.call("count", primary); got != int64(1) {
		t.Fatalf("got %v, want the real answer: the start-up stub must not be kept", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
}

// TestStubResourceCall checks that a resource call's arguments are named by
// the resource method's parameters.
func TestStubResourceCall(t *testing.T) {
	f := newStubFixture(t)
	primary := f.call("primarySvc")
	f.begin()
	f.stub(primary, rule(field("get", "/users/{id}"), field("query", rule(field("fields", "mail"))), field("result", "stubbed")))
	if got := f.call("user", primary, "7"); got != "stubbed" {
		t.Fatalf("got %v, want the stub's answer", got)
	}
	calls := f.native("recordedCalls", primary).(*values.List)
	if calls.Len() != 1 {
		t.Fatalf("recorded %d calls, want 1", calls.Len())
	}
	call := calls.Get(0).(*values.Map)
	query, _ := call.Get("query")
	if fields, _ := query.(*values.Map).Get("fields"); fields != "mail" {
		t.Fatalf("recorded query %v, want fields: mail", query)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
}

// TestStubRealInitConcurrentFirstUse checks that concurrent first calls on a
// stand-in run its real init once and all get the real answer.
func TestStubRealInitConcurrentFirstUse(t *testing.T) {
	f := newStubFixture(t)
	f.begin()
	// The runtime's call-site caches are not safe for concurrent first use, so
	// another stand-in warms the call sites the real init and greet run.
	if got := f.call("greet", f.call("newSvc", "warm"), "x"); got != "warm:x" {
		t.Fatalf("got %v, want the real answer", got)
	}
	s := f.call("newSvc", "a")
	const callers = 8
	results := make(chan values.BalValue, callers)
	var wg sync.WaitGroup
	for range callers {
		wg.Go(func() {
			result, err := f.invoke(stubOrg, stubModule, "greet", s, "x")
			if err != nil {
				result = err.Error()
			}
			results <- result
		})
	}
	wg.Wait()
	close(results)
	for got := range results {
		if got != "a:x" {
			t.Errorf("got %v, want the real answer", got)
		}
	}
	if got := f.call("inits"); got != int64(2) {
		t.Fatalf("real init ran %v times, want once for each stand-in", got)
	}
	f.end()
}

// TestStubRealInitErrorOnFirstCall checks that the first call after a
// failing real init gets the error the same way later calls do: a panic for
// a method whose type has no error.
func TestStubRealInitErrorOnFirstCall(t *testing.T) {
	f := newStubFixture(t)
	s := f.call("newSvc", "bad")
	f.begin()
	for range 2 {
		if got := panicOf(func() { f.call("count", s) }); got == nil || got.Message != "cannot connect to bad" {
			t.Fatalf("got %v, want a panic with the real init's error", got)
		}
	}
	f.end()
}

// panicOf runs fn and returns the error value it panicked with, or nil.
func panicOf(fn func()) (panicked *values.Error) {
	defer func() {
		if r := recover(); r != nil {
			panicked, _ = r.(*values.Error)
		}
	}()
	fn()
	return nil
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
