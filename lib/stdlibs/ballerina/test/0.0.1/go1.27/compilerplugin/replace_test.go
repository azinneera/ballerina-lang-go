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

package compilerplugin_test

import (
	"path/filepath"
	"reflect"
	"slices"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/bir"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/tools/diagnostics"
)

// replacedCheckKey is the lookup key of the native the inserted replacement
// check calls first.
const replacedCheckKey = "ballerina/test:internalReplaced"

// checkedFunctions returns the names of the functions of the package
// org/name whose BIR calls the replacement check.
func checkedFunctions(t *testing.T, compilation *projects.PackageCompilation, org string) []string {
	t.Helper()
	var names []string
	for _, pkg := range projects.NewBallerinaBackend(compilation).BIRPackages() {
		if pkg.PackageID.OrgName.Value() != org {
			continue
		}
		for i := range pkg.Functions {
			fn := &pkg.Functions[i]
			if slices.ContainsFunc(fn.BasicBlocks, callsReplacedCheck) {
				names = append(names, fn.Name.Value())
			}
		}
	}
	slices.Sort(names)
	return names
}

func callsReplacedCheck(bb bir.BIRBasicBlock) bool {
	call, ok := bb.Terminator.(*bir.Call)
	return ok && call.FunctionLookupKey == replacedCheckKey
}

// TestReplace_InsertsCheckInTestBuildOnly checks that the replacement check
// is inserted into the replaced functions (a block body, an expression body
// and a @test:Replace target) of a test build and nowhere else, and that a
// production build, which compiles no test files, has none.
func TestReplace_InsertsCheckInTestBuildOnly(t *testing.T) {
	t.Parallel()
	test := loadProject(t, "mock-replace", false)
	if diag := test.DiagnosticResult(); diag.HasErrors() {
		t.Fatalf("unexpected compilation errors: %v", diag.Diagnostics())
	}
	if got, want := checkedFunctions(t, test, "testorg"), []string{"half", "notify", "price"}; !reflect.DeepEqual(got, want) {
		t.Errorf("test build: functions with the check = %v, want %v", got, want)
	}
	plan, ok := testplan.Load(testplan.ModuleKey{Org: "testorg", Module: "mockreplace"})
	if !ok {
		t.Fatal("plugin did not stash a TestPlan")
	}
	wantReplacements := []testplan.Replacement{
		{Target: "testorg/mockreplace:price"},
		{Target: "testorg/mockreplace:half"},
		{Target: "testorg/mockreplace:notify", Fake: "quietNotify"},
	}
	if got := plan.Mock.Replacements; !reflect.DeepEqual(got, wantReplacements) {
		t.Errorf("Replacements = %+v, want %+v", got, wantReplacements)
	}

	production := loadProject(t, "mock-replace", true)
	if diag := production.DiagnosticResult(); diag.HasErrors() {
		t.Fatalf("unexpected compilation errors: %v", diag.Diagnostics())
	}
	if got := checkedFunctions(t, production, "testorg"); len(got) != 0 {
		t.Errorf("production build: functions with the check = %v, want none", got)
	}
}

// TestReplace_InvalidReplacements checks the compile errors of replacements,
// each reported where it points.
func TestReplace_InvalidReplacements(t *testing.T) {
	t.Parallel()
	compilation := loadTestdataProject(t, "mock-replace-invalid")
	tests := []struct {
		message string
		// at is the text the diagnostic points at in tests/main_test.bal.
		at string
	}{
		{"the type 'function(string) returns string' of the replacement is not a subtype of the type " +
			"'function(string) returns decimal' of 'price'", "function(string sku) returns string"},
		{"the replacement of 'price' calls 'price'; a replacement cannot call the function it replaces", "price(sku) + 1d"},
		{"value of type 'string' is not compatible with the return type 'decimal|error' of 'fetchRate'", `"1.1");`},
		{"test:replaceReturn needs at least one value", "test:replaceReturn(fetchRate);"},
		{"test:calls target 'total' is not replaced by any test", "total);"},
		{"test:replaceReturn target 'rounded' is an external function; wrap the call in a function of this module", "rounded, 1"},
		{"the type 'function(string) returns string' of the replacement is not a subtype of the type " +
			"'function(string) returns decimal|error' of 'fetchRate'", `@test:Replace {target: "fetchRate"}`},
	}
	diags := compilation.DiagnosticResult().Diagnostics()
	if len(diags) != len(tests) {
		t.Errorf("got %d diagnostics, want %d: %v", len(diags), len(tests), diags)
	}
	de := compilation.DiagnosticEnv()
	for _, tt := range tests {
		line, column := fixturePosition(t, "mock-replace-invalid", filepath.Join("tests", "main_test.bal"), tt.at)
		found := slices.ContainsFunc(diags, func(d diagnostics.Diagnostic) bool {
			loc := d.Location()
			return d.Message() == tt.message && de.StartLine(loc) == line && de.StartColumn(loc) == column
		})
		if !found {
			t.Errorf("no diagnostic %q at %d:%d in %v", tt.message, line, column, diags)
		}
	}
}
