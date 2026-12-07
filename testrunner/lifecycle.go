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

package testrunner

import (
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// resolveTestErrorType returns the concrete runtime semtype of
// ballerina/test:TestError, obtained by invoking its own constructor
// (assert.bal's createBallerinaError) — the only way to get the actual
// distinct type-id birgen assigned it in this compiled program. A bare
// TypeName string match can't tell that type apart from an unrelated type a
// test module defines under the same name.
func resolveTestErrorType(rt *runtime.Runtime) (semtypes.SemType, bool) {
	fn, ok := runtime.LookupFunction(rt, "ballerina", "test", "createBallerinaError")
	if !ok {
		return semtypes.SemType{}, false
	}
	retVal, err := runtime.InvokeFunction(rt, fn, []values.BalValue{"", ""})
	if err != nil {
		return semtypes.SemType{}, false
	}
	errVal, ok := retVal.(*values.Error)
	if !ok {
		return semtypes.SemType{}, false
	}
	return errVal.Type, true
}

// HookFailure records a suite/group/each hook that panicked, tracked
// separately from a test Result's own pass/fail/skip outcome.
type HookFailure struct {
	Hook    string // e.g. "before test suite function"
	Message string
}

// RunReport is one full Run's outcome: every test Result and every
// HookFailure. The live console notices (a test or hook "has failed" as
// execution reaches it) are written directly to Run's w as they happen, not
// collected here — see w's doc comment on Run.
type RunReport struct {
	Results      []Result
	HookFailures []HookFailure
}

// ConsoleEvent is one live console notice in the order Run produced it;
// exactly one field is set.
type ConsoleEvent struct {
	Hook        *HookFailure
	TestFailure *TestFailureNotice
}

// TestFailureNotice is one "has failed" console line: HasSuffix is true for
// a general test or a data-driven row (suffix = key), false only when the
// data provider itself fails before any row exists.
type TestFailureNotice struct {
	Name      string
	Suffix    string
	HasSuffix bool
}

// Run executes a suite: BeforeSuite, every included test in graph.Order with
// its hooks and data provider, then AfterSuite. Each "has failed" notice is
// written to w as it happens; the tests' own output does not go through w.
func Run(w io.Writer, rt *runtime.Runtime, org, module string, plan *testplan.TestPlan, graph *testplan.Graph, included map[string]bool, subKeyFilters SubKeyFilters) RunReport {
	testErrorType, hasTestErrorType := resolveTestErrorType(rt)
	r := &runner{
		w: w, rt: rt, org: org, module: module, plan: plan, graph: graph, included: included,
		byName:           indexByName(plan.Tests),
		perTestSkip:      make(map[string]bool),
		groupTotal:       computeGroupTotals(plan, included),
		groupExecuted:    make(map[string]int),
		groupSkipAfter:   make(map[string]bool),
		subKeyFilters:    subKeyFilters,
		typeCtx:          semtypes.TypeCheckContext(rt.GetTypeEnv()),
		testErrorType:    testErrorType,
		hasTestErrorType: hasTestErrorType,
	}
	return r.run()
}

type runner struct {
	w        io.Writer
	rt       *runtime.Runtime
	org      string
	module   string
	plan     *testplan.TestPlan
	graph    *testplan.Graph
	included map[string]bool
	byName   map[string]testplan.TestFunction

	// shouldSkip is set once a BeforeSuite/BeforeEach/AfterEach hook fails,
	// and never cleared: every remaining test and Each-hook in the run is
	// skipped.
	shouldSkip           bool
	shouldAfterSuiteSkip bool

	// perTestSkip is set on a test by name when one of its dependencies
	// failed or was itself skipped (skip-cascade), or its own BeforeGroups
	// hook failed.
	perTestSkip map[string]bool

	// groupTotal/groupExecuted track each included+enabled group's test
	// count and how many of its tests have run so far, to fire
	// BeforeGroups/AfterGroups exactly once per group.
	groupTotal     map[string]int
	groupExecuted  map[string]int
	groupSkipAfter map[string]bool

	// subKeyFilters restricts which data rows of a data-driven test actually
	// run, per --tests "name#key" entries — see subkey.go. Nil/empty means
	// no sub-key restriction is in effect for any test.
	subKeyFilters SubKeyFilters

	// typeCtx/testErrorType/hasTestErrorType back isTestError — see
	// resolveTestErrorType. hasTestErrorType is false only if ballerina/test
	// itself failed to load, in which case nothing is ever treated as a
	// TestError.
	typeCtx          semtypes.Context
	testErrorType    semtypes.SemType
	hasTestErrorType bool

	hookFailures []HookFailure
}

// isTestError reports whether balErr is specifically ballerina/test:TestError
// — a subtype check against its real distinct type-id, not a name match, so
// a test module's own same-named type is never mistaken for it.
func (r *runner) isTestError(balErr *values.Error) bool {
	return r.hasTestErrorType && semtypes.IsSubtype(r.typeCtx, balErr.Type, r.testErrorType)
}

func indexByName(tests []testplan.TestFunction) map[string]testplan.TestFunction {
	m := make(map[string]testplan.TestFunction, len(tests))
	for _, t := range tests {
		m[t.Name] = t
	}
	return m
}

// computeGroupTotals counts, per group, how many included and enabled tests
// belong to it.
func computeGroupTotals(plan *testplan.TestPlan, included map[string]bool) map[string]int {
	totals := make(map[string]int)
	for _, t := range plan.Tests {
		if included != nil && !included[t.Name] {
			continue
		}
		if !t.Enable {
			continue
		}
		for _, g := range t.Groups {
			totals[g]++
		}
	}
	return totals
}

func (r *runner) run() RunReport {
	r.runSuiteHooks(r.plan.BeforeSuite, beforeSuiteLabel, func(failed bool) {
		if failed {
			r.shouldSkip = true
			r.shouldAfterSuiteSkip = true
		}
	})

	var results []Result
	for _, name := range r.graph.Order {
		if r.included != nil && !r.included[name] {
			continue
		}
		t := r.byName[name]
		if !t.Enable {
			// A disabled test is excluded entirely, not counted as skipped.
			continue
		}
		results = append(results, r.executeOne(t)...)
	}

	r.runAfterSuiteHooks()

	return RunReport{Results: results, HookFailures: r.hookFailures}
}

// Labels of the hooks in hook failures.
const (
	beforeSuiteLabel  = "before test suite function"
	afterSuiteLabel   = "after test suite function"
	beforeGroupsLabel = "before groups function for the test"
	afterGroupsLabel  = "after test group function for the test"
	beforeEachLabel   = "before each function for the test"
	afterEachLabel    = "after each test function for the test"
	beforeLabel       = "before test function for the test"
	afterLabel        = "after test function for the test"
	beforeAllLabel    = "before all test function for the test"
	afterAllLabel     = "after all test function for the test"
)

// executeOne dispatches to the data-driven or plain-test path based on
// whether t has a data provider.
func (r *runner) executeOne(t testplan.TestFunction) []Result {
	if t.DataProvider != "" {
		return r.executeDataDriven(t)
	}
	return []Result{r.executeSingle(t)}
}

// executeSingle runs one plain test through its group/each/before/after
// hooks, dispatching an evaluation test (t.IsEvaluation()) to
// executeEvaluation instead. A failing beforeAll: or before: hook Skips the
// test without invoking it; a failing after: or afterAll: hook doesn't change
// the test's own Result. Either cascades.
func (r *runner) executeSingle(t testplan.TestFunction) Result {
	r.runBeforeGroupHooks(t)

	var result Result
	var shouldSkipDependents bool
	if t.IsEvaluation() {
		result, shouldSkipDependents = r.executeEvaluation(t)
	} else {
		scope := r.beginTestScope(t, true)
		if scope.beforeAllFailed {
			result = Result{Name: t.Name, Status: Skip}
			shouldSkipDependents = true
		} else {
			ex := r.runExecution(t, func() (*values.Error, bool) {
				var failedWith *values.Error
				result, failedWith = r.invoke(t.Name, t.Name, "", nil, GeneralTest)
				return failedWith, false
			})
			switch {
			case ex.skipped:
				result = Result{Name: t.Name, Status: Skip}
				shouldSkipDependents = true
			default:
				result = r.withMockFailures(result, ex.mockFailures, t.Name, "")
				shouldSkipDependents = result.Status == Fail || ex.afterFailed
			}
		}
		unused, afterAllFailed := r.endTestScope(t, scope)
		result = r.withMockFailures(result, unused, t.Name, "")
		shouldSkipDependents = shouldSkipDependents || afterAllFailed || result.Status == Fail
	}

	for _, g := range t.Groups {
		r.groupExecuted[g]++
	}
	r.runAfterGroupHooks(t)

	if shouldSkipDependents {
		r.skipDependents(t)
	}
	return result
}

func (r *runner) skipDependents(t testplan.TestFunction) {
	for _, dep := range r.graph.Dependents[t.Name] {
		r.perTestSkip[dep] = true
	}
}

// executeDataDriven runs a data-driven test: the provider is invoked once
// up front (a failure skips its whole lifecycle, no dependent cascade ever),
// dispatching an evaluation test (t.IsEvaluation()) to
// executeDataDrivenEvaluation instead, with no sub-key filtering applied.
// Each row matching the --tests sub-key filters is one execution, with
// BeforeEach, before:, after: and AfterEach around it; a row not matching
// them does not run at all. beforeAll: and afterAll: run once around the
// executions; a failing beforeAll: skips the test and cascades, and a failing
// afterAll: leaves the rows' results as they are and cascades.
func (r *runner) executeDataDriven(t testplan.TestFunction) []Result {
	rows, testType, err := r.dataProviderRows(t.DataProvider)
	if err != nil {
		writeConsoleEvent(r.w, ConsoleEvent{TestFailure: &TestFailureNotice{Name: t.Name, HasSuffix: false}})
		return []Result{{Name: t.Name, Status: Fail, Message: DataProviderFailedMessage, RawMessage: true}}
	}

	r.runBeforeGroupHooks(t)

	var results []Result
	if t.IsEvaluation() {
		results = r.executeDataDrivenEvaluation(t, rows)
	} else {
		selected := slices.DeleteFunc(slices.Clone(rows), func(row dataRow) bool { return !r.subKeyMatches(t.Name, row.key) })
		scope := r.beginTestScope(t, len(selected) > 0)
		if scope.beforeAllFailed {
			results = append(results, Result{Name: t.Name, Status: Skip})
			r.skipDependents(t)
		} else {
			for _, row := range selected {
				var result Result
				ex := r.runExecution(t, func() (*values.Error, bool) {
					var failedWith *values.Error
					result, failedWith = r.invoke(t.Name, t.Name, row.key, row.args, testType)
					return failedWith, false
				})
				switch {
				case ex.beforeFailed:
					// A before: failure reports this row under the test's bare
					// name, not "name#key" — intentional, not a bug.
					results = append(results, Result{Name: t.Name, Status: Skip})
				case ex.skipped:
					results = append(results, Result{Name: t.Name + "#" + row.key, Status: Skip})
				default:
					results = append(results, r.withMockFailures(result, ex.mockFailures, t.Name, row.key))
				}
			}
		}
		// Unused rules of the test's own stubs fail every row.
		unused, afterAllFailed := r.endTestScope(t, scope)
		for i, result := range results {
			suffix, _ := strings.CutPrefix(result.Name, t.Name+"#")
			results[i] = r.withMockFailures(result, unused, t.Name, suffix)
		}
		if afterAllFailed {
			r.skipDependents(t)
		}
	}

	for _, g := range t.Groups {
		r.groupExecuted[g]++
	}
	r.runAfterGroupHooks(t)

	return results
}

// invoke calls fnName and reports the outcome under testName[#suffix], with
// the error the call failed with, if any. A failure prints "name:" for a
// TestError or a data-driven row, otherwise "name". The failures of the
// mocking natives are not part of the result.
func (r *runner) invoke(fnName, testName, suffix string, args []values.BalValue, testType TestType) (result Result, failedWith *values.Error) {
	resultName := testName
	if suffix != "" {
		resultName = testName + "#" + suffix
	}
	result = Result{Name: resultName, Status: Pass, Type: testType}
	hasSuffix := suffix != ""
	defer func() {
		if rec := recover(); rec != nil {
			result.Status = Fail
			result.Message = panicMessage(rec)
			if balErr, ok := rec.(*values.Error); ok {
				failedWith = balErr
				if r.isTestError(balErr) {
					hasSuffix = true
				}
			}
		}
		if result.Status == Fail {
			writeConsoleEvent(r.w, ConsoleEvent{TestFailure: &TestFailureNotice{Name: testName, Suffix: suffix, HasSuffix: hasSuffix}})
		}
	}()
	fn, ok := runtime.LookupFunction(r.rt, r.org, r.module, fnName)
	if !ok {
		result.Status = Fail
		result.Message = "function " + fnName + " not found"
		return result, nil
	}
	retVal, err := runtime.InvokeFunction(r.rt, fn, args)
	if err != nil {
		result.Status = Fail
		result.Message = err.Error()
	} else if errVal, ok := retVal.(*values.Error); ok {
		result.Status = Fail
		result.Message = panicMessage(errVal)
		failedWith = errVal
		if r.isTestError(errVal) {
			hasSuffix = true
		}
	}
	return result, failedWith
}

// testScope is how the start of a test's mocking scope went.
type testScope struct {
	// beforeAllRan is true when the test's executions are to run: it was not
	// skipped and has executions, so beforeAll: ran (or there is none) and
	// afterAll: runs at the end.
	beforeAllRan bool
	// beforeAllFailed is true when beforeAll: failed; the test is skipped.
	beforeAllFailed bool
}

// beginTestScope starts t's mocking scope and, unless t is skipped or has
// no executions to run, runs its beforeAll: hook.
func (r *runner) beginTestScope(t testplan.TestFunction, hasExecutions bool) testScope {
	r.beginTest(t.Groups)
	if !hasExecutions || r.perTestSkip[t.Name] || r.shouldSkip {
		return testScope{}
	}
	if t.BeforeAll != "" && r.invokeHook(t.BeforeAll, beforeAllLabel, false) {
		return testScope{beforeAllFailed: true}
	}
	return testScope{beforeAllRan: true}
}

// endTestScope runs t's afterAll: hook when its beforeAll: ran, then ends
// the test's mocking scope, returning the unused rules of the stubs set in
// beforeAll: and afterAll: and whether afterAll: failed.
func (r *runner) endTestScope(t testplan.TestFunction, scope testScope) (unused []string, afterAllFailed bool) {
	if scope.beforeAllRan && t.AfterAll != "" {
		afterAllFailed = r.invokeHook(t.AfterAll, afterAllLabel, false)
	}
	return r.endTest(), afterAllFailed
}

// execution is how one execution of a test went.
type execution struct {
	// skipped is true when the test function was not called: the test is
	// skipped, or a BeforeEach or before: hook failed.
	skipped bool
	// beforeFailed is true when before: failed.
	beforeFailed bool
	afterFailed  bool
	// aborted is true when the body stopped the execution before after: and
	// AfterEach.
	aborted bool
	// mockFailures are the execution's mocking failures: calls no stub
	// answered, results that did not fit, unused rules of its stubs.
	mockFailures []string
}

// runExecution runs one execution of t in its own mocking scope: the
// BeforeEach hooks, before:, body, after:, then the AfterEach hooks. body
// calls the test function and returns the error the call failed with, if
// any, and whether to stop before after: and AfterEach. For an evaluation
// test the caller checks for a skip before BeforeEach runs, and a failing
// before: also stops before AfterEach.
func (r *runner) runExecution(t testplan.TestFunction, body func() (failedWith *values.Error, abort bool)) execution {
	r.beginExecution()
	var ex execution
	r.runBeforeEachHooks()
	switch {
	case !t.IsEvaluation() && (r.perTestSkip[t.Name] || r.shouldSkip):
		ex.skipped = true
	case t.Before != "" && r.invokeHook(t.Before, beforeLabel, false):
		ex.skipped, ex.beforeFailed = true, true
		if t.IsEvaluation() {
			r.endExecution()
			return ex
		}
	default:
		failedWith, abort := body()
		ex.mockFailures = r.takeFailures(failedWith)
		if abort {
			ex.aborted = true
			r.endExecution()
			return ex
		}
		if t.After != "" {
			ex.afterFailed = r.invokeHook(t.After, afterLabel, false)
		}
	}
	r.runAfterEachHooks()
	if unused := r.endExecution(); !ex.skipped {
		ex.mockFailures = append(ex.mockFailures, unused...)
	}
	return ex
}

// executeEvaluation runs t.Runs executions of a non-data-driven evaluation
// test, averaging pass/fail across runs against t.MinPassRate.
func (r *runner) executeEvaluation(t testplan.TestFunction) (result Result, shouldSkipDependents bool) {
	// Skip is checked before BeforeEach runs at all, not after — an
	// already-skipped (e.g. failed dependsOn) evaluation runs zero
	// each-hooks.
	if r.perTestSkip[t.Name] || r.shouldSkip {
		return Result{Name: t.Name, Status: Skip}, true
	}
	scope := r.beginTestScope(t, true)
	result, shouldSkipDependents = r.evaluationRuns(t, scope)
	unused, afterAllFailed := r.endTestScope(t, scope)
	result = r.withMockFailures(result, unused, t.Name, "")
	return result, shouldSkipDependents || afterAllFailed || result.Status == Fail
}

func (r *runner) evaluationRuns(t testplan.TestFunction, scope testScope) (Result, bool) {
	if scope.beforeAllFailed {
		return Result{Name: t.Name, Status: Skip}, true
	}
	passed := 0
	anyAfterFailed := false
	var runResults []EvalRun
	for run := 1; run <= t.Runs; run++ {
		if r.perTestSkip[t.Name] || r.shouldSkip {
			return Result{Name: t.Name, Status: Skip}, true
		}
		var ok bool
		var errMsg string
		var hardErr error
		ex := r.runExecution(t, func() (*values.Error, bool) {
			var failedWith *values.Error
			ok, errMsg, failedWith, hardErr = r.invokeEvaluationRun(t.Name, nil, false)
			return failedWith, hardErr != nil
		})
		switch {
		case ex.beforeFailed:
			// A before: failure aborts the whole evaluation immediately,
			// not just this one run, and runs no AfterEach for this
			// execution.
			return Result{Name: t.Name, Status: Skip}, true
		case ex.aborted:
			return Result{Name: t.Name, Status: Fail, Message: hardErr.Error(), RawMessage: true, Type: EvalTest}, true
		}
		anyAfterFailed = anyAfterFailed || ex.afterFailed
		ok, errMsg = withRunMockFailures(ok, errMsg, ex.mockFailures)
		if ok {
			passed++
		}
		runResults = append(runResults, EvalRun{ID: run, ErrorMessage: errMsg})
	}

	result := evaluationResult(t, float64(passed)/float64(t.Runs), runResults)
	return result, result.Status == Fail || anyAfterFailed
}

// executeDataDrivenEvaluation runs every row t.Runs times, each one
// execution, and averages the per-run pass rates.
func (r *runner) executeDataDrivenEvaluation(t testplan.TestFunction, rows []dataRow) []Result {
	if len(rows) == 0 {
		return []Result{{Name: t.Name, Status: Fail, Message: "the data provider returned no data", RawMessage: true, Type: EvalTest}}
	}
	if r.perTestSkip[t.Name] || r.shouldSkip {
		return []Result{{Name: t.Name, Status: Skip}}
	}
	scope := r.beginTestScope(t, true)
	result := r.dataDrivenEvaluationRuns(t, rows, scope)
	unused, afterAllFailed := r.endTestScope(t, scope)
	if afterAllFailed {
		r.skipDependents(t)
	}
	return []Result{r.withMockFailures(result, unused, t.Name, "")}
}

func (r *runner) dataDrivenEvaluationRuns(t testplan.TestFunction, rows []dataRow, scope testScope) Result {
	if scope.beforeAllFailed {
		r.skipDependents(t)
		return Result{Name: t.Name, Status: Skip}
	}
	var cumulativePassRate float64
	var runResults []EvalRun
	for iteration := 1; iteration <= t.Runs; iteration++ {
		passedEntries := 0
		outcomes := make([]EvalOutcome, 0, len(rows))
		for _, row := range rows {
			// Same ordering as executeEvaluation: skip checked before
			// BeforeEach runs, and no AfterEach on a before:/hard-error
			// return.
			if r.perTestSkip[t.Name] || r.shouldSkip {
				return Result{Name: t.Name, Status: Skip}
			}
			var ok bool
			var errMsg string
			var hardErr error
			ex := r.runExecution(t, func() (*values.Error, bool) {
				var failedWith *values.Error
				ok, errMsg, failedWith, hardErr = r.invokeEvaluationRun(t.Name, row.args, true)
				return failedWith, hardErr != nil
			})
			switch {
			case ex.beforeFailed:
				return Result{Name: t.Name, Status: Skip}
			case ex.aborted:
				return Result{Name: t.Name, Status: Fail, Message: hardErr.Error(), RawMessage: true, Type: EvalTest}
			}
			ok, errMsg = withRunMockFailures(ok, errMsg, ex.mockFailures)
			if ok {
				passedEntries++
			}
			outcomes = append(outcomes, EvalOutcome{ID: row.key, ErrorMessage: errMsg})
		}

		passRate := float64(passedEntries) / float64(len(rows))
		cumulativePassRate += passRate
		runResults = append(runResults, EvalRun{ID: iteration, Outcomes: outcomes, PassRate: passRate})
	}

	return evaluationResult(t, cumulativePassRate/float64(t.Runs), runResults)
}

// evaluationResult builds the final Pass/Fail Result for an evaluation test
// given its observed pass rate.
func evaluationResult(t testplan.TestFunction, observedPassRate float64, runs []EvalRun) Result {
	status, verb := Fail, "failed"
	if observedPassRate >= t.MinPassRate {
		status, verb = Pass, "passed"
	}
	return Result{
		Name:       t.Name,
		Status:     status,
		Message:    fmt.Sprintf("evaluation %s with an average pass rate of %s", verb, values.FormatFloat(observedPassRate)),
		RawMessage: true,
		Type:       EvalTest,
		Eval: &EvalSummary{
			TargetPassRate:   t.MinPassRate,
			ObservedPassRate: observedPassRate,
			RunResults:       runs,
		},
	}
}

// invokeEvaluationRun calls fnName once for one run of an evaluation test;
// hardErr is set only for a non-TestError panic, which aborts the whole
// evaluation instead of counting toward the pass rate. failedWith is the
// error the call failed with, if any.
func (r *runner) invokeEvaluationRun(fnName string, args []values.BalValue, isDataDriven bool) (passed bool, errMsg string, failedWith *values.Error, hardErr error) {
	defer func() {
		if rec := recover(); rec != nil {
			if balErr, ok := rec.(*values.Error); ok {
				failedWith = balErr
				if r.isTestError(balErr) {
					errMsg = panicMessage(balErr)
					return
				}
			}
			kind := "evaluation"
			if isDataDriven {
				kind = "data provider"
			}
			hardErr = fmt.Errorf("[fail %s for the function %s]\n%s", kind, fnName, panicMessage(rec))
		}
	}()
	fn, ok := runtime.LookupFunction(r.rt, r.org, r.module, fnName)
	if !ok {
		return false, "", nil, fmt.Errorf("function %s not found", fnName)
	}
	retVal, err := runtime.InvokeFunction(r.rt, fn, args)
	if err != nil {
		return false, "", nil, err
	}
	if errVal, ok := retVal.(*values.Error); ok {
		return false, panicMessage(errVal), errVal, nil
	}
	return true, "", nil, nil
}

// runSuiteHooks runs every hook unconditionally, stopping at the first
// failure and calling onFailure once.
func (r *runner) runSuiteHooks(hooks []testplan.SuiteHook, label string, onFailure func(bool)) {
	for _, h := range hooks {
		if r.invokeHook(h.Name, label, true) {
			onFailure(true)
			return
		}
	}
}

func (r *runner) runAfterSuiteHooks() {
	for _, h := range r.plan.AfterSuite {
		if r.shouldAfterSuiteSkip && !h.AlwaysRun {
			continue
		}
		r.invokeHook(h.Name, afterSuiteLabel, true)
	}
}

func (r *runner) runBeforeEachHooks() {
	if r.shouldSkip {
		return
	}
	for _, h := range r.plan.BeforeEach {
		if r.invokeHook(h.Name, beforeEachLabel, true) {
			r.shouldSkip = true
			return
		}
	}
}

func (r *runner) runAfterEachHooks() {
	if r.shouldSkip {
		return
	}
	for _, h := range r.plan.AfterEach {
		if r.invokeHook(h.Name, afterEachLabel, true) {
			r.shouldSkip = true
			return
		}
	}
}

// runBeforeGroupHooks fires each of t's groups' BeforeGroups hooks once, the
// first time any test in that group runs. A failure skips only t itself but
// marks the group so its AfterGroups hooks skip later too. Stubs the hooks
// set belong to their group.
func (r *runner) runBeforeGroupHooks(t testplan.TestFunction) {
	entered := false
	for _, g := range t.Groups {
		if r.groupExecuted[g] > 0 {
			continue
		}
		hooks := groupHooksFor(r.plan.BeforeGroups, g)
		if len(hooks) == 0 {
			continue
		}
		if r.shouldSkip {
			continue
		}
		r.enterGroup(g)
		entered = true
		for _, h := range hooks {
			if r.invokeHook(h.Name, beforeGroupsLabel, true) {
				r.perTestSkip[t.Name] = true
				r.groupSkipAfter[g] = true
				break
			}
		}
	}
	if entered {
		r.enterSuite()
	}
}

// runAfterGroupHooks fires each of t's groups' AfterGroups hooks once, when
// t is the last test processed in that group, then clears the group's stubs,
// whether or not it has AfterGroups hooks.
func (r *runner) runAfterGroupHooks(t testplan.TestFunction) {
	for _, g := range t.Groups {
		if r.groupExecuted[g] != r.groupTotal[g] {
			continue
		}
		hooks := groupHooksFor(r.plan.AfterGroups, g)
		skip := r.shouldSkip || r.groupSkipAfter[g]
		r.enterGroup(g)
		for _, h := range hooks {
			if skip && !h.AlwaysRun {
				continue
			}
			r.invokeHook(h.Name, afterGroupsLabel, true)
		}
		r.endGroup(g)
	}
}

func groupHooksFor(hooks []testplan.GroupHook, group string) []testplan.GroupHook {
	var matched []testplan.GroupHook
	for _, h := range hooks {
		for _, g := range h.Groups {
			if g == group {
				matched = append(matched, h)
				break
			}
		}
	}
	return matched
}

// invokeHook calls a hook by name, recording a HookFailure and ConsoleEvent
// when it fails and returning true so callers apply their own skip
// semantics. A hook fails when it panics or returns an error, and when a
// call it made to a stubbed client failed (no rule answered it, or its
// result did not fit). includeName is false only for a per-test hook
// (before:, after:, beforeAll:, afterAll:), which has no name of its own to
// report.
func (r *runner) invokeHook(name, label string, includeName bool) (failed bool) {
	message, failedWith, failed := r.callHook(name)
	lines := r.takeFailures(failedWith)
	if !failed && len(lines) == 0 {
		return false
	}
	if failed {
		lines = slices.Insert(lines, 0, message)
	}
	prefix := "\n"
	if includeName {
		prefix = name + "\n"
	}
	r.recordHookFailure(HookFailure{Hook: label, Message: prefix + strings.Join(lines, "\n")})
	return true
}

// callHook calls a hook by name and returns its failure message and the
// error value it failed with, if any.
func (r *runner) callHook(name string) (message string, failedWith *values.Error, failed bool) {
	defer func() {
		if rec := recover(); rec != nil {
			failedWith, _ = rec.(*values.Error)
			message, failed = panicMessage(rec), true
		}
	}()
	fn, ok := runtime.LookupFunction(r.rt, r.org, r.module, name)
	if !ok {
		return "function " + name + " not found", nil, true
	}
	retVal, err := runtime.InvokeFunction(r.rt, fn, nil)
	if err != nil {
		return err.Error(), nil, true
	}
	if errVal, ok := retVal.(*values.Error); ok {
		return panicMessage(errVal), errVal, true
	}
	return "", nil, false
}

func (r *runner) recordHookFailure(hf HookFailure) {
	r.hookFailures = append(r.hookFailures, hf)
	writeConsoleEvent(r.w, ConsoleEvent{Hook: &hf})
}
