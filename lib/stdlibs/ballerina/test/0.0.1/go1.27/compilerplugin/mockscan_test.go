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

	"github.com/ballerina-nutcracker/ballerina/bir"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/tools/diagnostics"
)

const (
	mqttClientKey = "ballerina/mqtt:Client"
	ldapClientKey = "ballerina/ldap:Client"
	// mqttListenerKey is the class key of mqtt:Listener.
	mqttListenerKey = "ballerina/mqtt:Listener"
)

func loadMockTargets(t *testing.T) (*projects.PackageCompilation, testplan.TestPlan) {
	t.Helper()
	compilation := loadTestdataProject(t, "mock-targets")
	if diag := compilation.DiagnosticResult(); diag.HasErrors() {
		t.Fatalf("unexpected compilation errors: %v", diag.Diagnostics())
	}
	plan, ok := testplan.Load(testplan.ModuleKey{Org: "testorg", Module: "mocktargets"})
	if !ok {
		t.Fatal("plugin did not stash a TestPlan")
	}
	return compilation, *plan
}

func TestScanMocks_Targets(t *testing.T) {
	t.Parallel()
	_, plan := loadMockTargets(t)
	mock := plan.Mock

	if got, want := mock.Classes, []string{ldapClientKey, mqttClientKey}; !reflect.DeepEqual(got, want) {
		t.Errorf("Classes = %v, want %v", got, want)
	}
	if got, want := mock.CreatedClasses, []string{mqttClientKey, ldapClientKey}; !reflect.DeepEqual(got, want) {
		t.Errorf("CreatedClasses = %v, want %v", got, want)
	}
	assertVariables(t, "Variables", mock.Variables, "alerts", `new ("tcp://localhost:1883", "alerts")`)
	assertVariables(t, "EventListeners", mock.EventListeners, "orders", `new ("tcp://localhost:1883", "orders"`)
	if got, want := mock.EventListenerClasses, []string{mqttListenerKey}; !reflect.DeepEqual(got, want) {
		t.Errorf("EventListenerClasses = %v, want %v", got, want)
	}
	wantCallers := []testplan.EventCaller{{Listener: mqttListenerKey, Method: "onMessage", Index: 1, Class: "ballerina/mqtt:Caller"}}
	if !reflect.DeepEqual(mock.EventCallers, wantCallers) {
		t.Errorf("EventCallers = %+v, want %+v", mock.EventCallers, wantCallers)
	}
	if len(mock.TestFiles) != 1 || filepath.Base(mock.TestFiles[0]) != "main_test.bal" {
		t.Errorf("TestFiles = %v, want only main_test.bal", mock.TestFiles)
	}
	wantReplacements := []testplan.Replacement{
		{Target: "testorg/mocktargets:fetchLimit"},
		{Target: "testorg/mocktargets:sendAudit"},
		{Target: "testorg/mocktargets:sendAudit", Fake: "fakeAudit"},
	}
	if !reflect.DeepEqual(mock.Replacements, wantReplacements) {
		t.Errorf("Replacements = %+v, want %+v", mock.Replacements, wantReplacements)
	}
}

// assertVariables checks that targets holds only name, positioned at the
// zero-based line and column of newExpr in the fixture's main.bal.
func assertVariables(t *testing.T, field string, targets []testplan.VariableTarget, name, newExpr string) {
	t.Helper()
	if len(targets) != 1 {
		t.Fatalf("%s = %+v, want only %s", field, targets, name)
	}
	line, column := fixturePosition(t, "mock-targets", "main.bal", newExpr)
	got := targets[0]
	if got.Name != name || filepath.Base(got.Pos.File) != "main.bal" || got.Pos.Line != line || got.Pos.Column != column {
		t.Errorf("%s = %+v, want %s at main.bal:%d:%d", field, targets, name, line, column)
	}
}

// TestScanMocks_PositionMatchesBIR checks that the position the scan records
// for a variable's new expression equals the position BIR gives the NewObject
// of that expression, which the runtime's creation hook reports.
// TestScanMocks_ClientMethods checks the parameters the plan gives for the
// methods of a stubbed http:Client, whose methods are external and
// dependently typed, so the runtime does not know their parameter names.
func TestScanMocks_ClientMethods(t *testing.T) {
	t.Parallel()
	compilation := loadTestdataProject(t, "mock-http")
	if diag := compilation.DiagnosticResult(); diag.HasErrors() {
		t.Fatalf("unexpected compilation errors: %v", diag.Diagnostics())
	}
	plan, ok := testplan.Load(testplan.ModuleKey{Org: "testorg", Module: "mockhttp"})
	if !ok {
		t.Fatal("plugin did not stash a TestPlan")
	}
	described := plan.Mock.ClientMethods
	if len(described) != 1 || described[0].Class != "ballerina/http:Client" {
		t.Fatalf("ClientMethods = %+v, want http:Client only", described)
	}
	param := func(name string) testplan.Param { return testplan.Param{Name: name} }
	query := testplan.Param{Name: "params", IncludedRecord: true}
	i := slices.IndexFunc(described[0].Methods, func(m testplan.Method) bool { return m.Name == "post" })
	if i < 0 {
		t.Fatalf("Methods = %+v, want post", described[0].Methods)
	}
	wantPost := []testplan.Param{param("path"), param("message"), param("headers"), param("mediaType"), param("targetType")}
	if got := described[0].Methods[i].Params; !reflect.DeepEqual(got, wantPost) {
		t.Errorf("post params = %+v, want %+v", got, wantPost)
	}
	j := slices.IndexFunc(described[0].Resources, func(r testplan.ResourceMethod) bool { return r.Accessor == "get" })
	if j < 0 {
		t.Fatalf("Resources = %+v, want get", described[0].Resources)
	}
	wantGet := testplan.ResourceMethod{
		Accessor: "get",
		RestPath: true,
		Params:   []testplan.Param{param("headers"), param("targetType"), query},
	}
	if got := described[0].Resources[j]; !reflect.DeepEqual(got, wantGet) {
		t.Errorf("get resource = %+v, want %+v", got, wantGet)
	}
}

// TestScanMocks_ResourcePaths checks the paths the plan gives for the
// resource methods of a stubbed class: a literal segment by its text, a path
// parameter as "".
func TestScanMocks_ResourcePaths(t *testing.T) {
	t.Parallel()
	described := loadStubRules(t).Mock.ClientMethods
	i := slices.IndexFunc(described, func(c testplan.ClientMethods) bool { return c.Class == storeKey })
	if i < 0 {
		t.Fatalf("ClientMethods = %+v, want %s", described, storeKey)
	}
	want := []testplan.ResourceMethod{
		{Accessor: "get", Path: []string{"orders", ""}, Params: []testplan.Param{{Name: "verbose"}}},
		{Accessor: "get", Path: []string{"orders", "", "items"}, Params: []testplan.Param{{Name: "page", IncludedRecord: true}}},
		{Accessor: "post", Path: []string{"orders"}, Params: []testplan.Param{{Name: "payload"}}},
	}
	if got := described[i].Resources; !reflect.DeepEqual(got, want) {
		t.Errorf("Resources = %+v, want %+v", got, want)
	}
}

func TestScanMocks_PositionMatchesBIR(t *testing.T) {
	t.Parallel()
	compilation, plan := loadMockTargets(t)
	targets := slices.Concat(plan.Mock.Variables, plan.Mock.EventListeners)
	if len(targets) == 0 {
		t.Fatal("no variable targets scanned")
	}
	for _, target := range targets {
		found := false
		for _, pkg := range projects.NewBallerinaBackend(compilation).BIRPackages() {
			for _, obj := range newObjects(pkg) {
				pos := obj.Pos
				if pos.FilePath() == target.Pos.File && pos.StartLine() == target.Pos.Line && pos.StartColumn() == target.Pos.Column {
					found = true
				}
			}
		}
		if !found {
			t.Errorf("no BIR NewObject at %+v, the scanned position of %s", target.Pos, target.Name)
		}
	}
}

func newObjects(pkg *bir.BIRPackage) []*bir.NewObject {
	fns := make([]*bir.BIRFunction, 0, len(pkg.Functions)+1)
	for i := range pkg.Functions {
		fns = append(fns, &pkg.Functions[i])
	}
	if pkg.InitFunction != nil {
		fns = append(fns, pkg.InitFunction)
	}
	var result []*bir.NewObject
	for _, fn := range fns {
		for _, bb := range fn.BasicBlocks {
			for _, ins := range bb.Instructions {
				if obj, ok := ins.(*bir.NewObject); ok {
					result = append(result, obj)
				}
			}
		}
	}
	return result
}

// TestScanMocks_InvalidTargets checks that every target the scan cannot
// record is a compile error, reported at the target.
func TestScanMocks_InvalidTargets(t *testing.T) {
	t.Parallel()
	compilation := loadTestdataProject(t, "mock-invalid-targets")
	tests := []struct {
		message string
		// at is the text the diagnostic points at in tests/main_test.bal.
		at string
	}{
		{"test:stub target is not a class or a module-level variable", `check connect("local"), {call`},
		{"'connected' is not set by 'new'; stub its client class instead", "connected, {call"},
		{"test:stub target 'api' is an http:Client; use test:httpStub", `api, {call`},
		{"test:stub target 'http:Client' is an http:Client; use test:httpStub", `http:Client, {call`},
		{"test:httpStub target 'mqtt:Client' is not an http:Client; use test:stub", `mqtt:Client, {get`},
		{"test:httpStub target 'counter' is not an http:Client; use test:stub", `counter, {get`},
		{"test:messageStub target 'http:Client' is not a message sender; test:messageStub supports mqtt:Client", "http:Client);"},
		{"test:messageStub target 'api' is not a message sender; test:messageStub supports mqtt:Client", "api);"},
		{"'events' is not set by 'new'; test:mockEvent needs a listener set by 'new'", `events, "onMessage"`},
		{"test:mockEvent target 'connected' is not a listener class or a module-level listener variable", `connected, "onMessage"`},
		{"test:mockEvent target 'Counter' is not a listener class or a module-level listener variable", `Counter, "onMessage"`},
		{"test:mockEvent target 'web' is a listener of a service callers connect to; call the service with its client",
			`web, "get"`},
		{"test:mockEvent target 'http:Listener' is a listener of a service callers connect to; call the service with its client",
			`http:Listener, "get"`},
		{"test:mockEvent target 'quiet' has no service declared on it", `quiet, "onMessage"`},
		{"test:mockEvent target 'feed' has several services declared on it; name one with 'service",
			`feed, "onMessage", [{payload: [1]}]`},
		{"test:mockEvent target 'feed' has no service declared at 'c'", `"c")`},
		{"'onMesage' is not a remote method of the service on 'feed'", `"onMesage"`},
		{"test:mockEvent passes 2 arguments to 'onMessage', which takes 1; test:mockEvent passes 'caller' itself",
			`[{payload: [4]}, 1]`},
		{"test:mockEvent argument 1 does not fit parameter 'message' of 'onMessage'", `"text"`},
		{"pass a value of type 'mqtt:Message' to test:mockEvent; declare it first, e.g. 'mqtt:Message message = {...}'",
			`{payload: [5]}`},
		{"test:mockEvent cannot tell the Caller of 'onMessage' apart: services 'a' and 'c' on 'mqtt:Listener' " +
			"take different client classes at parameter 2 ('mqtt:Caller' and 'mqtt:Client')", `mqtt:Listener, "onMessage", [message], "c"`},
		{"test:created target is not a client class or a module-level client variable set by 'new'", `check connect("local"));`},
		{"test:created target 'Counter' is not a client class or a module-level client variable set by 'new'", "Counter);"},
		{"test:created target 'counter' is not a client class or a module-level client variable set by 'new'", "counter);"},
		{"test:callsTo target 'mqtt:Client' is not stubbed by any test", "mqtt:Client);"},
		{"test:callsTo target 'connected' is not stubbed by any test", "connected);"},
		{"test:replaceReturn target 'uuid:createType4AsString' is not a function of module 'mockinvalidtargets'; " +
			"wrap the call in a function of this module", "uuid:createType4AsString,"},
		{"test:replaceReturn target 'local' is not a function of module 'mockinvalidtargets'; " +
			"wrap the call in a function of this module", "local, 2"},
		{"@test:Replace target 'missing' is not a module-level function of module 'mockinvalidtargets'",
			`@test:Replace {target: "missing"}`},
	}
	diags := compilation.DiagnosticResult().Diagnostics()
	if len(diags) != len(tests) {
		t.Errorf("got %d diagnostics, want %d: %v", len(diags), len(tests), diags)
	}
	de := compilation.DiagnosticEnv()
	for _, tt := range tests {
		line, column := fixturePosition(t, "mock-invalid-targets", filepath.Join("tests", "main_test.bal"), tt.at)
		found := slices.ContainsFunc(diags, func(d diagnostics.Diagnostic) bool {
			loc := d.Location()
			return d.Message() == tt.message && de.StartLine(loc) == line && de.StartColumn(loc) == column
		})
		if !found {
			t.Errorf("no diagnostic %q at %d:%d in %v", tt.message, line, column, diags)
		}
	}
}

// fixturePosition returns the zero-based line and column of the first
// occurrence of expr in a testdata file.
func fixturePosition(t *testing.T, project, file, expr string) (int, int) {
	t.Helper()
	content, err := os.ReadFile(filepath.Join("testdata", project, file))
	if err != nil {
		t.Fatal(err)
	}
	for i, text := range strings.Split(string(content), "\n") {
		if column := strings.Index(text, expr); column >= 0 {
			return i, column
		}
	}
	t.Fatalf("%q not in %s/%s", expr, project, file)
	return 0, 0
}
