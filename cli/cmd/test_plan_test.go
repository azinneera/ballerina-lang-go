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

//go:build !js && !wasm

package main

import (
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/ballerina-nutcracker/ballerina/testplan"
)

func TestFilterPlan_KeepsWarnings(t *testing.T) {
	t.Parallel()
	warnings := []testplan.Warning{{
		Message:   "'airline.url' reads a field of a client that tests stub; it reads nil until the real client is created",
		Pos:       testplan.SourcePos{File: "main.bal", Line: 3, Column: 11},
		EndLine:   3,
		EndColumn: 22,
	}}
	plan := &testplan.TestPlan{
		Tests:    []testplan.TestFunction{{Name: "testA"}, {Name: "testB"}},
		Warnings: warnings,
	}
	filtered := filterPlan(plan, map[string]bool{"testB": true})
	if len(filtered.Tests) != 1 || filtered.Tests[0].Name != "testB" {
		t.Errorf("tests = %+v, want only testB", filtered.Tests)
	}
	if !slices.Equal(filtered.Warnings, warnings) {
		t.Errorf("warnings = %+v, want %+v", filtered.Warnings, warnings)
	}
}

func TestPrintPlanWarnings(t *testing.T) {
	t.Parallel()
	fsys := fstest.MapFS{"main.bal": {Data: []byte("function f() returns string {\n    return airline.url;\n}\n")}}
	var out strings.Builder
	printPlanWarnings(fsys, &out, []testplan.Warning{{
		Message:   "'airline.url' reads a field of a client that tests stub; it reads nil until the real client is created",
		Pos:       testplan.SourcePos{File: "main.bal", Line: 1, Column: 11},
		EndLine:   1,
		EndColumn: 22,
	}}, true)
	want := "warning: 'airline.url' reads a field of a client that tests stub; it reads nil until the real client is created\n" +
		" --> main.bal:2:12\n" +
		"  |\n" +
		"2 |     return airline.url;\n" +
		"  |            ^^^^^^^^^^^\n" +
		"\n"
	if out.String() != want {
		t.Errorf("output =\n%q\nwant\n%q", out.String(), want)
	}
}
