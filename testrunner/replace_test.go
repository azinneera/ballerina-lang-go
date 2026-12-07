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
	"strings"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/testrunner"
)

// TestRun_FunctionReplacement covers test:replace, test:replaceReturn,
// test:calls and @test:Replace: a fake with logic, values in sequence (an
// error, then a value), a number converted to the return type, defaultable,
// named and rest parameters with a high arity, calls through a function
// value from another module, the scopes (execution, beforeAll, group,
// BeforeSuite, @test:Replace for the run) and the reset after them; values
// beyond the calls in group and suite scope; a replacement per data row;
// never-returning (a fake that panics, recorded), nil-returning, recursive
// and isolated functions, the last called from a worker and through start.
func TestRun_FunctionReplacement(t *testing.T) {
	t.Parallel()
	_, report, out := runMocked(t, "mockreplace")
	byName := resultsByName(report.Results)
	for _, name := range []string{
		"suiteHookScope", "fakeWithLogic", "realAfterTheTest", "valuesInSequence", "retryAfterError",
		"numberConverted", "defaultsNamedAndRest", "restPassedToFake", "suiteReplacement",
		"testReplacementBeforeSuiteReplacement", "beforeAllScope", "groupScope", "realAfterTheScopes",
		"everyValueReturned", "lastValueRepeats", "neverReturning", "nilReturning", "recursive",
		"recursiveRealAfterTheTest", "replacedPerRow#fake", "replacedPerRow#values", "replacedPerRow#real",
	} {
		wantStatus(t, byName, name, testrunner.Pass)
	}
	if t.Failed() {
		t.Logf("output:\n%s", out)
	}
}

// TestRun_FunctionReplacementFailures covers a replacement that is never
// called, test:replaceReturn values never returned in an execution and in
// beforeAll, and values that do not fit the return type: a string for an int
// and a map for a record, which is not converted.
func TestRun_FunctionReplacementFailures(t *testing.T) {
	t.Parallel()
	_, report, _ := runMocked(t, "mockreplace")
	byName := resultsByName(report.Results)
	unused := wantStatus(t, byName, "unusedReplacement", testrunner.Fail)
	if unused.Message != "unused replacement: test:replaceReturn(count)" {
		t.Errorf("unusedReplacement message = %q", unused.Message)
	}
	notFit := wantStatus(t, byName, "valueDoesNotFit", testrunner.Fail)
	if want := `test:replaceReturn(count) value "many" does not fit the return type 'int'`; !strings.Contains(notFit.Message, want) {
		t.Errorf("valueDoesNotFit message = %q, want it to contain %q", notFit.Message, want)
	}
	for _, name := range []string{"valueNeverReturned", "beforeAllValueNeverReturned"} {
		r := wantStatus(t, byName, name, testrunner.Fail)
		if want := "test:replaceReturn value 2 of 'count' was never returned"; r.Message != want {
			t.Errorf("%s message = %q, want %q", name, r.Message, want)
		}
	}
	record := wantStatus(t, byName, "recordNotConverted", testrunner.Fail)
	if want := `test:replaceReturn(item) value {sku: "x"} does not fit the return type`; !strings.Contains(record.Message, want) {
		t.Errorf("recordNotConverted message = %q, want it to contain %q", record.Message, want)
	}
}
