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
	"strings"

	"github.com/ballerina-nutcracker/ballerina/bir"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// The mocking natives of ballerina/test the runner calls. They are not
// declared in Ballerina, so test code cannot call them.
const (
	testOrg           = "ballerina"
	testModule        = "test"
	activateMockingFn = "internalActivateMocking"
	enterPhaseFn      = "internalEnterPhase"
	enterGroupFn      = "internalEnterGroup"
	endGroupFn        = "internalEndGroup"
	beginTestFn       = "internalBeginTest"
	endTestFn         = "internalEndTest"
	beginExecutionFn  = "internalBeginExecution"
	endExecutionFn    = "internalEndExecution"
	takeFailuresFn    = "internalTakeFailures"
)

// ActivateMocking makes the objects the mocking plan of module org/module
// names stand-ins as they are created. Call it before the first Init.
func ActivateMocking(rt *runtime.Runtime, org, module string) error {
	_, err := invokeTestNative(rt, activateMockingFn, org, module)
	return err
}

// InitRootPackage initialises the package under test: its module
// initialisation runs in the start-up phase, after which the run is in the
// suite phase. A call to a stubbed client that module initialisation made and
// no stub answered stops the run.
func InitRootPackage(rt *runtime.Runtime, pkg bir.BIRPackage) error {
	if _, err := invokeTestNative(rt, enterPhaseFn, testplan.MockPhaseStartUp); err != nil {
		return err
	}
	if err := rt.Init(pkg); err != nil {
		return err
	}
	failures, err := nativeStrings(rt, takeFailuresFn, nil)
	if err != nil {
		return err
	}
	if len(failures) > 0 {
		return fmt.Errorf("module initialisation failed:\n%s", strings.Join(failures, "\n"))
	}
	_, err = invokeTestNative(rt, enterPhaseFn, testplan.MockPhaseSuite)
	return err
}

func invokeTestNative(rt *runtime.Runtime, name string, args ...values.BalValue) (values.BalValue, error) {
	fn, ok := runtime.LookupFunction(rt, testOrg, testModule, name)
	if !ok {
		return nil, fmt.Errorf("%s/%s has no function %s", testOrg, testModule, name)
	}
	return runtime.InvokeFunction(rt, fn, args)
}

// nativeStrings calls a native that returns string[].
func nativeStrings(rt *runtime.Runtime, name string, args ...values.BalValue) ([]string, error) {
	result, err := invokeTestNative(rt, name, args...)
	if err != nil {
		return nil, err
	}
	list := result.(*values.List)
	items := make([]string, list.Len())
	for i := range list.Len() {
		items[i] = list.Get(i).(string)
	}
	return items, nil
}

// mockScope calls a native that moves the mocking scope. The run cannot go
// on without it.
func (r *runner) mockScope(name string, args ...values.BalValue) {
	if _, err := invokeTestNative(r.rt, name, args...); err != nil {
		panic(fmt.Sprintf("%s: %v", name, err))
	}
}

// mockFailures calls a native that returns mocking failures; a native that
// fails gives a failure naming it.
func (r *runner) mockFailures(name string, args ...values.BalValue) []string {
	failures, err := nativeStrings(r.rt, name, args...)
	if err != nil {
		return []string{fmt.Sprintf("%s: %v", name, err)}
	}
	return failures
}

// enterSuite returns to the suite scope after group hooks: stubs set next
// last the whole run.
func (r *runner) enterSuite() {
	r.mockScope(enterPhaseFn, testplan.MockPhaseSuite)
}

// enterGroup starts the scope of group's hooks: their stubs answer for the
// group's tests.
func (r *runner) enterGroup(group string) {
	r.mockScope(enterGroupFn, group)
}

// endGroup clears the stubs of group after its last test.
func (r *runner) endGroup(group string) {
	r.mockScope(endGroupFn, group)
}

// beginTest starts the mocking scope of a test in groups: stubs set in
// beforeAll: and afterAll: answer for all its executions.
func (r *runner) beginTest(groups []string) {
	args := make([]values.BalValue, len(groups))
	for i, g := range groups {
		args[i] = g
	}
	r.mockScope(beginTestFn, args...)
}

// endTest ends the mocking scope of a test and returns the unused rules of
// the stubs set in its beforeAll: and afterAll: hooks.
func (r *runner) endTest() []string {
	return r.mockFailures(endTestFn)
}

// beginExecution starts the mocking scope of one execution: its stubs and
// recorded calls start empty.
func (r *runner) beginExecution() {
	r.mockScope(beginExecutionFn)
}

// endExecution ends the mocking scope of one execution and returns the
// unused rules of its stubs.
func (r *runner) endExecution() []string {
	return r.mockFailures(endExecutionFn)
}

// takeFailures returns the mocking failures since the last take: calls no
// stub rule answered and stub results that did not fit. failedWith is the
// error the function that made the calls failed with, or nil; a failure
// whose call gave the function that error leaves out the line that repeats
// its message.
func (r *runner) takeFailures(failedWith *values.Error) []string {
	var arg values.BalValue
	if failedWith != nil {
		arg = failedWith
	}
	return r.mockFailures(takeFailuresFn, arg)
}

// withRunMockFailures returns the outcome of one evaluation run with the
// run's mocking failures: they fail the run and are added to its message.
func withRunMockFailures(passed bool, errMsg string, failures []string) (bool, string) {
	if len(failures) == 0 {
		return passed, errMsg
	}
	message := strings.Join(failures, "\n")
	if errMsg != "" {
		message = errMsg + "\n" + message
	}
	return false, message
}

// withMockFailures returns result with mocking failures: a pass becomes a
// failure with them as its message, and they are added to the message of a
// failure. testName and suffix name the test in the console notice of a pass
// that becomes a failure.
func (r *runner) withMockFailures(result Result, failures []string, testName, suffix string) Result {
	if len(failures) == 0 || result.Status == Skip {
		return result
	}
	if result.Status == Fail {
		result.Message += "\n" + strings.Join(failures, "\n")
		return result
	}
	result.Status = Fail
	result.Message = strings.Join(failures, "\n")
	writeConsoleEvent(r.w, ConsoleEvent{TestFailure: &TestFailureNotice{Name: testName, Suffix: suffix, HasSuffix: suffix != ""}})
	return result
}
