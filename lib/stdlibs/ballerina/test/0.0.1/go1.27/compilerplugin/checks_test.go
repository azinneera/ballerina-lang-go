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
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/tools/diagnostics"
)

// TestCheckRules_Valid checks that rules that fit the methods, resources and
// return types of their clients, and rules given as variables, compile, and
// that the plan holds the targets of those rules.
func TestCheckRules_Valid(t *testing.T) {
	t.Parallel()
	plan := loadStubRules(t)
	if len(plan.Warnings) != 0 {
		t.Errorf("unexpected warnings: %+v", plan.Warnings)
	}
	mock := plan.Mock
	if got, want := mock.Classes, []string{"ballerina/ldap:Client"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Classes = %v, want %v", got, want)
	}
	variables := make([]string, len(mock.Variables))
	for i, v := range mock.Variables {
		variables[i] = v.Name
	}
	if want := []string{"store", "api"}; !reflect.DeepEqual(variables, want) {
		t.Errorf("Variables = %v, want %v", variables, want)
	}
	classes := make([]string, len(mock.ClientMethods))
	for i, described := range mock.ClientMethods {
		classes[i] = described.Class
	}
	if want := []string{storeKey, "ballerina/ldap:Client", "ballerina/http:Client"}; !reflect.DeepEqual(classes, want) {
		t.Errorf("ClientMethods classes = %v, want %v", classes, want)
	}
}

// storeKey is the class key of the client class of the mock-stub-rules
// fixture.
const storeKey = "testorg/mockstubrules:Store"

// loadStubRules compiles the mock-stub-rules fixture, which must compile, and
// returns its plan.
func loadStubRules(t *testing.T) testplan.TestPlan {
	t.Helper()
	compilation := loadTestdataProject(t, "mock-stub-rules")
	if diag := compilation.DiagnosticResult(); diag.HasErrors() {
		t.Fatalf("unexpected compilation errors: %v", diag.Diagnostics())
	}
	plan, ok := testplan.Load(testplan.ModuleKey{Org: "testorg", Module: "mockstubrules"})
	if !ok {
		t.Fatal("plugin did not stash a TestPlan")
	}
	return *plan
}

// TestCheckRules_Invalid checks that each rule that cannot match a call of
// its client, or answer one, is a compile error at the part of the rule at
// fault.
func TestCheckRules_Invalid(t *testing.T) {
	t.Parallel()
	const (
		store = "'mockstubrulesinvalid:Store'"
		stub  = "test:stub rule "
		http  = "test:httpStub rule "
	)
	compilation := loadTestdataProject(t, "mock-stub-rules-invalid")
	tests := []struct {
		message string
		// line is text of the line the diagnostic is on, and at the text it
		// points at in that line, in tests/main_test.bal.
		line, at string
	}{
		{stub + "'call': 'lokup' is not a remote or plain method of " + store, `{call: "lokup"}`, `"lokup"`},
		{stub + "'call': 'init' is not a remote or plain method of " + store, `{call: "init"}`, `"init"`},
		{stub + "'call': 'get' is not a remote or plain method of " + store, `{call: "get"}`, `"get"`},
		{stub + "'call': 'getEntri' is not a remote or plain method of 'ldap:Client'", `{call: "getEntri"}`, `"getEntri"`},

		{stub + "names both 'call' and 'get', so it matches no call",
			`{call: "lookup", get: "/orders/{id}"}`, `"/orders/{id}"`},
		{stub + "names both 'get' and 'post', so it matches no call",
			`{get: "/orders/{id}", post: "/orders"}`, `"/orders"}`},

		{stub + "gives both 'result' and 'results'; give one", `{call: "close", result: (), results: [()]}`, `[()]`},
		{stub + "'results' needs at least one value", `{call: "close", results: []}`, `[]`},

		{stub + "'args' gives 3 arguments, but 'lookup' of " + store + " takes 2",
			`{call: "lookup", args: ["a", 1, 2]}`, `["a", 1, 2]`},
		{stub + "'args': argument 1 does not fit parameter 'sku' of 'lookup' of " + store,
			`{call: "lookup", args: [5]}`, `5]`},
		{stub + "'args': argument 2 does not fit parameter 'quantity' of 'lookup' of " + store,
			`{call: "lookup", args: ["a", "two"]}`, `"two"`},
		{stub + "'args' gives 4 arguments, but 'compare' of 'ldap:Client' takes 3",
			`"extra"]}`, `["uid=ann"`},

		{stub + "'query' cannot match a method call; match the arguments of a method with 'args'",
			`{call: "lookup", query: {sku: "a"}}`, `{sku: "a"}`},
		{stub + "'path' cannot match a method call; match the arguments of a method with 'args'",
			`{call: "lookup", path: {sku: "a"}}`, `{sku: "a"}`},
		{stub + "'path' needs a path template in 'get', 'post', 'put', 'patch' or 'delete'",
			`{path: {id: "o-1"}}`, `{id: "o-1"}`},

		{stub + "'result': value of type 'string' does not fit the return type 'decimal|error' of 'lookup' of " + store,
			`{call: "lookup", result: "cheap"}`, `"cheap"`},
		{stub + "'result': value of type 'error' does not fit the return type 'nil' of 'close' of " + store,
			`{call: "close", result: error("closed")}`, `error("closed")`},
		{stub + "'results': value 2 of type 'boolean' does not fit the return type 'decimal|error' of 'lookup' of " + store,
			`{call: "lookup", results: [1.5, true]}`, `true]`},
		{stub + "'result': value of type 'string' does not fit the return type 'int' of 'post /orders' of " + store,
			`{post: "/orders", result: "created"}`, `"created"`},
		{stub + "'result': value of type 'string' does not fit the return type 'boolean|error' of 'compare' of 'ldap:Client'",
			`{call: "compare", result: "yes"}`, `"yes"`},

		{stub + "'get': " + store + " has no 'get' resource whose path fits '/orders/{id}/lines'",
			`{get: "/orders/{id}/lines"}`, `"/orders/{id}/lines"`},
		{stub + "'put': " + store + " has no 'put' resource whose path fits '/orders'", `{put: "/orders"}`, `"/orders"`},
		{stub + "'get': " + store + " has no 'get' resource whose path fits '/invoices/{id}'",
			`{get: "/invoices/{id}"}`, `"/invoices/{id}"`},
		{stub + "'args' cannot match a resource call; match its arguments by name with 'query'",
			`{get: "/orders/{id}", args: ["o-1"]}`, `["o-1"]`},

		{stub + "'query' names 'verbos', which is not a parameter of 'get /orders/{id}' of " + store,
			`query: {verbos: true}`, `verbos`},
		{stub + "'query': the value of 'verbose' does not fit its parameter of 'get /orders/{id}' of " + store,
			`query: {verbose: "yes"}`, `"yes"`},
		{stub + "'query' names 'max', which is not a parameter of 'get /orders/{id}/items' of " + store,
			`query: {max: 5}`, `max`},

		{stub + "'path' names 'ref', which is not a parameter of the path template", `path: {ref: "o-1"}`, `ref`},
		{stub + "'get': path '/orders?id=1' has a query; match it with 'query'", `{get: "/orders?id=1"}`, `"/orders?id=1"`},
		{stub + "'get': segment '{id' of path '/orders/{id' is not a path parameter; write a path parameter as '{name}'",
			`{get: "/orders/{id"}`, `"/orders/{id"`},

		{http + "names both 'get' and 'post', so it matches no call", `{get: "/a", post: "/b"}`, `"/b"`},
		{http + "'path' names 'name', which is not a parameter of the path template", `path: {name: "1"}`, `name`},
		{http + "'get': path '/a?x=1' has a query; match it with 'query'", `{get: "/a?x=1"}`, `"/a?x=1"`},
		{http + "'headers' names 'Content-Type'; request headers are matched by their lower-case names, 'content-type'",
			`"Content-Type": "text/plain"`, `"Content-Type"`},
		{http + "'replies' needs at least one reply", `{get: "/c", replies: []}`, `[]`},
		{http + "gives both 'replies' and 'status'; give each response in 'replies'",
			`{get: "/d", status: 200, replies: [{status: 201}]}`, `200`},
		{http + "gives both 'failure' and 'body'; a failure has no response",
			`{get: "/e", failure: "down", body: "late"}`, `"late"`},
		{http + "'status' 999 is not an HTTP status code; give one from 100 to 599", `{get: "/f", status: 999}`, `999`},
		{"test:httpStub reply 'status' 42 is not an HTTP status code; give one from 100 to 599",
			`{get: "/g", replies: [{status: 42}]}`, `42`},
		{"test:httpStub reply gives both 'failure' and 'status'; a failure has no response",
			`{get: "/h", replies: [{failure: "down", status: 500}]}`, `500`},
		{http + "'path' needs a path template in 'get', 'post', 'put', 'patch' or 'delete'",
			`{path: {id: "1"}}`, `{id: "1"}`},
		{http + "gives both 'failure' and 'responseHeaders'; a failure has no response",
			`{get: "/i", failure: "down"`, `{"x-a": "1"}`},
		{"test:httpStub reply gives both 'failure' and 'headers'; a failure has no response",
			`{get: "/j", replies:`, `{"x-b": "1"}`},
		{http + "'get': segment '{id' of path '/k/{id' is not a path parameter; write a path parameter as '{name}'",
			`{get: "/k/{id"}`, `"/k/{id"`},
		{http + "gives both 'replies' and 'body'; give each response in 'replies'",
			`{get: "/l", body:`, `"early"`},
		{http + "gives both 'replies' and 'responseHeaders'; give each response in 'replies'",
			`{get: "/m", responseHeaders:`, `{"x-c": "1"}`},

		{stub + "is never used: rule 1 before it matches every call it matches",
			`{call: "lookup", args: ["a", 2], result: 2.5}`, `{call`},
		{stub + "is never used: rule 3 before it matches every call it matches",
			`{get: "orders/o-1", query: {verbose: true}}`, `{get`},
		{stub + "is never used: rule 5 before it matches every call it matches", `{call: "close"}`, `{call`},
		{http + "is never used: rule 1 before it matches every call it matches", `{get: "/n/7"`, `{get`},
		{http + "is never used: rule 3 before it matches every call it matches",
			`{post: "/n", payload: "p", query: {q: "1"}}`, `{post`},
	}
	diags := compilation.DiagnosticResult().Diagnostics()
	if len(diags) != len(tests) {
		t.Errorf("got %d diagnostics, want %d: %v", len(diags), len(tests), diags)
	}
	de := compilation.DiagnosticEnv()
	for _, tt := range tests {
		line, column := fixtureLinePosition(t, "mock-stub-rules-invalid", filepath.Join("tests", "main_test.bal"), tt.line, tt.at)
		found := slices.ContainsFunc(diags, func(d diagnostics.Diagnostic) bool {
			loc := d.Location()
			return d.Message() == tt.message && de.StartLine(loc) == line && de.StartColumn(loc) == column
		})
		if !found {
			t.Errorf("no diagnostic %q at %d:%d in %v", tt.message, line, column, diags)
		}
	}
}

// fixtureLinePosition returns the zero-based line of the first line of a
// testdata file that contains lineText, and the column of at in that line.
func fixtureLinePosition(t *testing.T, project, file, lineText, at string) (int, int) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", project, file))
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range strings.Split(string(content), "\n") {
		if !strings.Contains(text, lineText) {
			continue
		}
		column := strings.Index(text, at)
		if column < 0 {
			t.Fatalf("%q not in line %d of %s/%s", at, i+1, project, file)
		}
		return i, column
	}
	t.Fatalf("%q not in %s/%s", lineText, project, file)
	return 0, 0
}
