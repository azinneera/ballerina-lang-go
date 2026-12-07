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
	"fmt"
	"slices"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/testplan"
)

// TestWarnStubbedFieldReads checks that each read of a field of a stubbed
// client variable by the package's own code is a warning in the plan at the
// field access, and that writes, method calls, reads of variables no test
// stubs and reads in test files are not.
func TestWarnStubbedFieldReads(t *testing.T) {
	t.Parallel()
	compilation := loadTestdataProject(t, "mock-field-reads")
	if diag := compilation.DiagnosticResult(); diag.HasErrors() {
		t.Fatalf("unexpected compilation errors: %v", diag.Diagnostics())
	}
	plan, ok := testplan.Load(testplan.ModuleKey{Org: "testorg", Module: "mockfieldreads"})
	if !ok {
		t.Fatal("plugin did not stash a TestPlan")
	}
	const message = "'%s' reads a field of a client that tests stub; it reads nil until the real client is created"
	tests := []struct {
		line, at string
	}{
		{"public final string bookingUrl = airline.url;", "airline.url"},
		{`return airline.url + "/bookings";`, "airline.url"},
		{"return airline.retries;", "airline.retries"},
	}
	var want []testplan.Warning
	for _, tt := range tests {
		line, column := fixtureLinePosition(t, "mock-field-reads", "main.bal", tt.line, tt.at)
		want = append(want, testplan.Warning{
			Message:   fmt.Sprintf(message, tt.at),
			Pos:       testplan.SourcePos{File: "main.bal", Line: line, Column: column},
			EndLine:   line,
			EndColumn: column + len(tt.at),
		})
	}
	if !slices.Equal(plan.Warnings, want) {
		t.Errorf("warnings =\n%+v\nwant\n%+v", plan.Warnings, want)
	}
}
