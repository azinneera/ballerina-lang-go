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

package testrunner_test

import (
	"io"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/testrunner"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// runMocked compiles a fixture, starts it with mocking active and runs every
// test.
func runMocked(t *testing.T, name string) (*runtime.Runtime, testrunner.RunReport, string) {
	t.Helper()
	rt, plan := compileAndStart(t, name, true)
	graph, err := testplan.BuildGraph(plan)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	var sb strings.Builder
	report := testrunner.Run(&sb, rt, "testorg", name, plan, graph, nil, nil)
	return rt, report, sb.String()
}

// trace returns what the fixture's note function recorded, oldest first.
func trace(t *testing.T, rt *runtime.Runtime, module string) []string {
	t.Helper()
	fn, ok := runtime.LookupFunction(rt, "testorg", module, "trace")
	if !ok {
		t.Fatal("no trace function")
	}
	traced, err := runtime.InvokeFunction(rt, fn, nil)
	if err != nil {
		t.Fatal(err)
	}
	list := traced.(*values.List)
	got := make([]string, list.Len())
	for i := range list.Len() {
		got[i] = list.Get(i).(string)
	}
	return got
}

func wantStatus(t *testing.T, byName map[string]testrunner.Result, name string, want testrunner.Status) testrunner.Result {
	t.Helper()
	got, ok := byName[name]
	if !ok {
		t.Fatalf("no result for %s", name)
	}
	if got.Status != want {
		t.Errorf("%s: got %v (%s), want %v", name, got.Status, got.Message, want)
	}
	return got
}

// TestRun_MockingScopes covers where stubs last: one execution for a stub
// in the test function (each data row sets its own), every execution for a
// stub in beforeAll (runs, rows, runs × rows), the group's tests for a stub
// in BeforeGroups (cleared after the group with no AfterGroups); and the
// order of beforeAll, before, the test, after and afterAll.
func TestRun_MockingScopes(t *testing.T) {
	t.Parallel()
	rt, report, out := runMocked(t, "mockscopes")
	byName := resultsByName(report.Results)
	for _, name := range []string{
		"bodyStubPerRow#a", "bodyStubPerRow#b", "singleExecution", "eachRun", "eachRow#a", "eachRow#b",
		"eachRunOfEachRow", "inGroupOne", "inGroupTwo", "afterTheGroups", "keepsResultAfterAll",
	} {
		wantStatus(t, byName, name, testrunner.Pass)
	}

	once := func(body ...string) []string {
		return slices.Concat([]string{"beforeAll"}, body, []string{"afterAll"})
	}
	execution := func(test string) []string { return []string{"before", "test " + test, "after"} }
	// Tests run in name order: eachRow, eachRun, eachRunOfEachRow,
	// singleExecution.
	want := slices.Concat(
		once(slices.Concat(execution("ann"), execution("bob"))...),
		once(slices.Concat(execution("run"), execution("run"))...),
		once(slices.Concat(execution("ann"), execution("bob"), execution("ann"), execution("bob"))...),
		once(execution("single")...),
	)
	if got := trace(t, rt, "mockscopes"); !reflect.DeepEqual(got, want) {
		t.Errorf("hook order:\n got %v\nwant %v", got, want)
	}
	if strings.Contains(out, "bodyStubPerRow") {
		t.Errorf("a data row failed: %s", out)
	}
}

// TestRun_MockingHookFailures covers beforeAll and afterAll failures, a call
// no stub answers in a hook, and an unused rule of a beforeAll stub.
func TestRun_MockingHookFailures(t *testing.T) {
	t.Parallel()
	_, report, _ := runMocked(t, "mockscopes")
	byName := resultsByName(report.Results)
	wantStatus(t, byName, "skippedByBeforeAll", testrunner.Skip)
	wantStatus(t, byName, "dependentOfSkipped", testrunner.Skip)
	wantStatus(t, byName, "keepsResultAfterAll", testrunner.Pass)
	wantStatus(t, byName, "inGroupThree", testrunner.Skip)
	unused := wantStatus(t, byName, "unusedBeforeAllRule", testrunner.Fail)
	if want := `unused test:stub rule: {call: "lookup", args: ["nobody"], result: "x"}`; unused.Message != want {
		t.Errorf("unusedBeforeAllRule: got %q, want %q", unused.Message, want)
	}

	hookFailure := func(label, contains string) {
		t.Helper()
		if !slices.ContainsFunc(report.HookFailures, func(h testrunner.HookFailure) bool {
			return h.Hook == label && strings.Contains(h.Message, contains)
		}) {
			t.Errorf("no %q failure containing %q in %+v", label, contains, report.HookFailures)
		}
	}
	hookFailure("before all test function for the test", "setup broke")
	hookFailure("after all test function for the test", "teardown broke")
	hookFailure("before groups function for the test",
		`unexpectedCallInGroupHook`+"\n"+`unexpected call: mockscopes:Directory directory->lookup("bob")`)
	if len(report.HookFailures) != 3 {
		t.Errorf("hook failures %+v, want 3", report.HookFailures)
	}
}

// TestRun_MockingEachHookPerRow checks that BeforeEach runs for every data
// row, so its stub answers each row, and that a failure stays with its row.
func TestRun_MockingEachHookPerRow(t *testing.T) {
	t.Parallel()
	_, report, _ := runMocked(t, "mockeach")
	byName := resultsByName(report.Results)
	wantStatus(t, byName, "everyRowMeetsTheStub#a", testrunner.Pass)
	wantStatus(t, byName, "everyRowMeetsTheStub#b", testrunner.Pass)
	wantStatus(t, byName, "failureStaysWithItsRow#a", testrunner.Pass)
	failed := wantStatus(t, byName, "failureStaysWithItsRow#b", testrunner.Fail)
	want := `unexpected call: mockeach:Directory directory->lookup("bob")` + "\n" +
		`nearest rule: {call: "lookup", args: ["ann"], result: "each"}` + "\n" +
		`  $.args[0]  expected "ann"  actual "bob"`
	if failed.Message != want {
		t.Errorf("failureStaysWithItsRow#b: got %q, want %q", failed.Message, want)
	}
}

// TestRun_AfterAllFailureSkipsDependents checks that a failing afterAll
// leaves the test's own results as they are and skips its dependents, for a
// plain test, runs, data rows and runs × rows.
func TestRun_AfterAllFailureSkipsDependents(t *testing.T) {
	t.Parallel()
	_, report, _ := runMocked(t, "mocklifecycle")
	byName := resultsByName(report.Results)
	for _, name := range []string{
		"afterAllFailsOnce", "afterAllFailsAfterRuns", "afterAllFailsAfterRows#a", "afterAllFailsAfterRows#b",
		"afterAllFailsAfterRunsOfRows",
	} {
		wantStatus(t, byName, name, testrunner.Pass)
	}
	for _, name := range []string{"dependsOnOnce", "dependsOnRuns", "dependsOnRows", "dependsOnRunsOfRows"} {
		wantStatus(t, byName, name, testrunner.Skip)
	}
	failures := slices.DeleteFunc(slices.Clone(report.HookFailures), func(h testrunner.HookFailure) bool {
		return h.Hook != "after all test function for the test"
	})
	if len(failures) != 4 {
		t.Errorf("afterAll failures %+v, want 4", failures)
	}
}

// TestRun_GroupStubs checks that a test in two groups sees the stubs of
// both, that interleaved groups answer only their own tests, and that no
// group stub answers once the groups are over.
func TestRun_GroupStubs(t *testing.T) {
	t.Parallel()
	_, report, _ := runMocked(t, "mocklifecycle")
	byName := resultsByName(report.Results)
	for _, name := range []string{
		"group1First", "group2First", "group3InBoth", "group5OneLast", "group6TwoLast", "groupStubsCleared",
	} {
		wantStatus(t, byName, name, testrunner.Pass)
	}
	other := wantStatus(t, byName, "group4TwoAsksForOne", testrunner.Fail)
	if want := `unexpected call: mocklifecycle:Directory directory->lookup("a")`; !strings.Contains(other.Message, want) {
		t.Errorf("group4TwoAsksForOne: got %q, want it to contain %q", other.Message, want)
	}
}

// TestRun_ScopeClearedAfterFailures checks that the stubs of a test are gone
// for the next test after its before fails, its body panics and its after
// fails.
func TestRun_ScopeClearedAfterFailures(t *testing.T) {
	t.Parallel()
	_, report, _ := runMocked(t, "mocklifecycle")
	byName := resultsByName(report.Results)
	wantStatus(t, byName, "scope1BeforeFails", testrunner.Skip)
	wantStatus(t, byName, "scope3BodyPanics", testrunner.Fail)
	wantStatus(t, byName, "scope5AfterFails", testrunner.Pass)
	for _, name := range []string{"scope2AfterBeforeFailed", "scope4AfterPanic", "scope6AfterAfterFailed"} {
		wantStatus(t, byName, name, testrunner.Pass)
	}
}

// TestRun_UnselectedRowsRunNoHooks checks that with --tests "eachRow#a"
// only row a runs BeforeEach, before, after and AfterEach, and beforeAll and
// afterAll run once around it.
func TestRun_UnselectedRowsRunNoHooks(t *testing.T) {
	t.Parallel()
	rt, plan := compileAndStart(t, "mocksubkey", true)
	graph, err := testplan.BuildGraph(plan)
	if err != nil {
		t.Fatalf("BuildGraph: %v", err)
	}
	included := map[string]bool{"eachRow": true}
	report := testrunner.Run(io.Discard, rt, "testorg", "mocksubkey", plan, graph, included,
		testrunner.ParseSubKeyFilters("eachRow#a"))
	if len(report.Results) != 1 || report.Results[0].Name != "eachRow#a" || report.Results[0].Status != testrunner.Pass {
		t.Fatalf("results %+v, want eachRow#a passing only", report.Results)
	}
	want := []string{"beforeAll", "BeforeEach", "before", "test ann", "after", "AfterEach", "afterAll"}
	if got := trace(t, rt, "mocksubkey"); !reflect.DeepEqual(got, want) {
		t.Errorf("hook order:\n got %v\nwant %v", got, want)
	}
}

// TestInitRootPackage_StubDuringStartUpStopsTheRun checks that a stub set
// during module start-up, from a test-file variable initialiser, stops the run
// with a message saying where stubs are set.
func TestInitRootPackage_StubDuringStartUpStopsTheRun(t *testing.T) {
	t.Parallel()
	_, _, err := compileAndInit(t, "mockstartup", true)
	if err == nil {
		t.Fatal("initialisation succeeded, want it to stop on the stub")
	}
	want := "test:stub cannot be called during module initialisation; stubs are set in test functions and hooks"
	if !strings.Contains(err.Error(), want) {
		t.Errorf("got %q, want it to contain %q", err.Error(), want)
	}
}

// TestInitRootPackage_UnexpectedCallStopsTheRun checks that a call a
// stand-in does not answer during module start-up stops the run with a
// message naming it.
func TestInitRootPackage_UnexpectedCallStopsTheRun(t *testing.T) {
	t.Parallel()
	_, _, err := compileAndInit(t, "mockstartupcall", true)
	if err == nil {
		t.Fatal("initialisation succeeded, want it to stop on the unexpected call")
	}
	want := "module initialisation failed:\n" + `unexpected call: mockstartupcall:Feed feed.poll; the listener is not started`
	if !strings.HasPrefix(err.Error(), want) {
		t.Errorf("got %q, want it to start with %q", err.Error(), want)
	}
}
