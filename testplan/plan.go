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

// Package testplan is the stable, producer-independent contract describing
// every @test:* annotated function found in one module: what tests exist,
// their configuration, and the suite/group/each hooks that apply to them.
//
// This package deliberately has no dependency on the AST or any other
// discovery mechanism, and lives as its own module at the repo root (not
// under cli/internal) specifically so both cli and a root-module compiler
// plugin can import it — see lib/stdlibs/ballerina/test's compilerplugin
// package, the sole producer of a TestPlan (an earlier cli/internal
// AST-walk producer, testdiscovery, was retired once the plugin proved
// itself). Every consumer of a TestPlan depends only on this package, not
// on how a TestPlan was produced, so swapping the producer again later
// wouldn't require changing them.
package testplan

// TestFunction is a discovered @test:Config-annotated function. An execution
// is one call of it: one per data row, and Runs times over for an evaluation
// test.
type TestFunction struct {
	Name            string
	Enable          bool
	Groups          []string
	DependsOn       []string // referenced function names
	Before          string   // referenced function name, "" if none; runs before each execution
	After           string   // referenced function name, "" if none; runs after each execution
	BeforeAll       string   // referenced function name, "" if none; runs once before the first execution
	AfterAll        string   // referenced function name, "" if none; runs once after the last execution
	SerialExecution bool
	DataProvider    string // referenced function name, "" if none
	MinPassRate     float64
	Runs            int
}

// IsEvaluation reports whether t is an evaluation test: Runs or MinPassRate
// differs from its default.
func (t TestFunction) IsEvaluation() bool {
	return t.Runs != 1 || t.MinPassRate != 1.0
}

// SuiteHook is a discovered @test:BeforeSuite/@test:BeforeEach/@test:AfterEach
// function — these are marker annotations with no configurable fields.
type SuiteHook struct {
	Name string
}

// AfterSuiteHook is a discovered @test:AfterSuite function.
type AfterSuiteHook struct {
	Name      string
	AlwaysRun bool
}

// GroupHook is a discovered @test:BeforeGroups/@test:AfterGroups function.
// AlwaysRun is only meaningful for AfterGroups.
type GroupHook struct {
	Name      string
	Groups    []string
	AlwaysRun bool
}

// SourcePos is a position in a source file, with the zero-based line and
// column the compiler's diagnostic positions use.
type SourcePos struct {
	File   string
	Line   int
	Column int
}

// VariableTarget is a module-level variable that a test names as a mocking
// target.
type VariableTarget struct {
	Name string
	// Pos is the position of the new expression that sets the variable.
	Pos SourcePos
}

// Replacement is a function of the module that a test replaces.
type Replacement struct {
	// Target is the replaced function's key (org/module:name).
	Target string
	// Fake is the name of the @test:Replace function that replaces Target for
	// the whole run, or "" when test:replace or test:replaceReturn calls
	// replace Target in the scopes they are made in.
	Fake string
}

// Param is a declared parameter of a client method.
type Param struct {
	Name string
	// IncludedRecord is true for an included record parameter (*R name); its
	// argument is a record holding the named arguments that set R's fields.
	IncludedRecord bool
	// Rest is true for the rest parameter, which is last.
	Rest bool
}

// Method is a remote or plain method of a client class.
type Method struct {
	Name   string
	Params []Param
}

// ResourceMethod is a resource method of a client class.
type ResourceMethod struct {
	Accessor string
	// Path holds each fixed path segment: its text for a literal segment, ""
	// for a path parameter.
	Path []string
	// RestPath is true when a rest path parameter follows Path.
	RestPath bool
	// Params are the parameters after the path.
	Params []Param
}

// ClientMethods describes the methods of a stubbed client class by their
// parameters, so the mocking natives can name the arguments of a call. The
// runtime does not know the parameter names of external methods whose return
// type depends on an argument.
type ClientMethods struct {
	// Class is the class key (org/module:Name).
	Class     string
	Methods   []Method
	Resources []ResourceMethod
}

// EventCaller is a parameter of a remote method of a service test:mockEvent
// can call whose type is a client class, such as mqtt:Caller. test:mockEvent
// passes a recording stand-in of the class for it.
type EventCaller struct {
	// Listener is the class key of the listener the service is attached to.
	Listener string
	// Method is the remote method's name.
	Method string
	// Index is the parameter's position.
	Index int
	// Class is the class key of the parameter's type.
	Class string
}

// MockPlan lists the mocking targets the test files of a module name.
type MockPlan struct {
	// Variables are module-level client variables some stub names; they are
	// created as stand-ins.
	Variables []VariableTarget
	// Classes are the class keys (org/module:Name) some stub names; their
	// instances are created as stand-ins.
	Classes []string
	// CreatedClasses are the class keys of the clients test:created reads;
	// they record constructor arguments only.
	CreatedClasses []string
	// EventListeners are module-level listeners test:mockEvent names.
	EventListeners []VariableTarget
	// EventListenerClasses are the class keys of the listener classes
	// test:mockEvent names; their instances are created as stand-ins.
	EventListenerClasses []string
	// EventCallers are the client-class parameters of the remote methods of
	// the services attached to the listeners in EventListeners and
	// EventListenerClasses.
	EventCallers []EventCaller
	Replacements []Replacement
	// ClientMethods describe every class in Classes and the class of every
	// variable in Variables.
	ClientMethods []ClientMethods
	// TestFiles are the files of the module's test sources, as source
	// positions name them. Objects created in them are never stand-ins.
	TestFiles []string
}

// Mocking phases outside groups and tests, as the runner names them to the
// mocking natives of ballerina/test.
const (
	// MockPhaseStartUp is module initialisation of the package under test.
	MockPhaseStartUp = "start-up"
	// MockPhaseSuite is the rest of the run outside groups and tests.
	MockPhaseSuite = "suite"
)

// MQTTClientClass is the class key of mqtt:Client.
const MQTTClientClass = "ballerina/mqtt:Client"

// MessageSenders returns the client classes test:messageStub answers the
// calls of: their display names by class key. The compiler plugin checks
// message stub targets against it; the mocking natives of ballerina/test
// answer the calls of each.
func MessageSenders() map[string]string {
	return map[string]string{MQTTClientClass: "mqtt:Client"}
}

// Warning is a warning the compiler plugin found in the module's code. bal
// test shows it before running the tests; it never fails the run.
type Warning struct {
	Message string
	// Pos starts the code the warning is about; EndLine and EndColumn end it
	// in the same file, zero-based like Pos.
	Pos       SourcePos
	EndLine   int
	EndColumn int
}

// TestPlan holds every @test:* annotated function found in one module.
type TestPlan struct {
	Tests        []TestFunction
	BeforeSuite  []SuiteHook
	AfterSuite   []AfterSuiteHook
	BeforeEach   []SuiteHook
	AfterEach    []SuiteHook
	BeforeGroups []GroupHook
	AfterGroups  []GroupHook
	Mock         MockPlan
	Warnings     []Warning
}

// HasAny reports whether anything was discovered at all — a module with no
// @test:* annotations anywhere (e.g. no test files, or test files with none).
func (p *TestPlan) HasAny() bool {
	return len(p.Tests) > 0 || len(p.BeforeSuite) > 0 || len(p.AfterSuite) > 0 ||
		len(p.BeforeEach) > 0 || len(p.AfterEach) > 0 || len(p.BeforeGroups) > 0 || len(p.AfterGroups) > 0
}
