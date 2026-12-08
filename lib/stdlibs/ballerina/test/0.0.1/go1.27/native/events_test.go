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

package native_test

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/bir"
	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const eventModule = "eventnative"

// eventSource has a listener class whose lifecycle methods count their
// calls, a caller client class whose real methods give values a stand-in
// never gives, and two services on listeners of the class: one on a
// module-level listener, one on an inline one.
const eventSource = `
int attaches = 0;
int starts = 0;
int stops = 0;
any lastService = ();
string[]|string? lastAttachPoint = ();

public class Feed {
    public function init(string name) returns error? {
        if name == "" {
            return error("no name");
        }
    }

    public function attach(service object {} s, string[]|string? name = ()) returns error? {
        attaches += 1;
        lastService = s;
        lastAttachPoint = name;
    }

    public function detach(service object {} s) returns error? {
        lastService = s;
    }

    public function 'start() returns error? {
        starts += 1;
    }

    public function gracefulStop() returns error? {
        stops += 1;
    }

    public function immediateStop() returns error? {
        stops += 1;
    }

    public function poll() returns string {
        return "real";
    }
}

public client class Ack {
    remote function complete() returns error? {
        return error("real complete");
    }

    remote function token() returns string {
        return "real";
    }
}

public type Order record {|
    string id;
    int qty;
|};

listener Feed feed = new ("orders");

service "orders" on feed {
    remote function onOrder(Order o, Ack ack) returns string|error {
        check ack->complete();
        return o.id + ":" + o.qty.toString();
    }

    remote function onToken(Ack ack) returns string {
        return ack->token();
    }
}

service "audit" on new Feed("audit") {
    remote function onOrder(Order o) returns string {
        return "audit:" + o.id;
    }
}

public function feedListener() returns Feed {
    return feed;
}

public function feedClass() returns typedesc<Feed> {
    return Feed;
}

public function ackClass() returns typedesc<Ack> {
    return Ack;
}

public function lifecycle() returns int[] {
    return [attaches, starts, stops];
}

public function poll() returns string {
    return feed.poll();
}
`

type eventFixture struct {
	*stubFixture
}

// newEventFixture compiles eventSource and starts it with mocking active,
// with the plan the compiler plugin makes for tests that call
// test:mockEvent(feed, ...) and test:mockEvent(Feed, ...).
func newEventFixture(t *testing.T) *eventFixture {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Ballerina.toml"), "[package]\norg = \""+stubOrg+"\"\nname = \""+eventModule+"\"\nversion = \"0.1.0\"\n")
	writeFile(t, filepath.Join(dir, "main.bal"), eventSource)
	envPath := os.Getenv(projects.BallerinaEnvVar)
	if envPath == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			t.Fatal(err)
		}
		envPath = filepath.Join(home, projects.UserHomeDirName)
	}
	result, err := projects.Load(os.DirFS(dir), ".", projects.ProjectLoadConfig{BallerinaEnvFs: os.DirFS(envPath)})
	if err != nil {
		t.Fatal(err)
	}
	compilation := result.Project().CurrentPackage().Compilation()
	if result.Diagnostics().HasErrors() || compilation.DiagnosticResult().HasErrors() {
		t.Fatalf("event test project has diagnostics: load=%v compile=%v", result.Diagnostics().Errors(), compilation.DiagnosticResult().Errors())
	}
	pkgs := projects.NewBallerinaBackend(compilation).BIRPackages()

	feedClass := stubOrg + "/" + eventModule + ":Feed"
	ackClass := stubOrg + "/" + eventModule + ":Ack"
	plan := &testplan.TestPlan{Mock: testplan.MockPlan{
		EventListenerClasses: []string{feedClass},
		EventCallers: []testplan.EventCaller{
			{Listener: feedClass, Method: "onOrder", Index: 1, Class: ackClass},
			{Listener: feedClass, Method: "onToken", Index: 0, Class: ackClass},
		},
	}}
	for _, pkg := range pkgs {
		if pkg.PackageID.OrgName.Value() == stubOrg && pkg.InitFunction != nil {
			plan.Mock.EventListeners = append(plan.Mock.EventListeners, feedTarget(t, pkg))
		}
	}
	testplan.Store(testplan.ModuleKey{Org: stubOrg, Module: eventModule}, plan)

	signals := make(chan pal.Signal)
	t.Cleanup(func() { close(signals) })
	var out strings.Builder
	write := func(p []byte) (int, error) { return out.Write(p) }
	rt := runtime.NewRuntime(pal.Platform{IO: pal.IO{Stdout: write, Stderr: write}, Signals: pal.SignalSource{Signals: signals}},
		result.Project().Environment().TypeEnv())
	f := &eventFixture{stubFixture: &stubFixture{t: t, rt: rt}}
	f.native("internalActivateMocking", stubOrg, eventModule)
	for _, pkg := range pkgs {
		if err := rt.Init(*pkg); err != nil {
			t.Fatal(err)
		}
	}
	f.native("internalEnterPhase", "suite")
	return f
}

// feedTarget is the variable target of feed: the position of the new
// expression on the line that declares it.
func feedTarget(t *testing.T, pkg *bir.BIRPackage) testplan.VariableTarget {
	t.Helper()
	line := slices.IndexFunc(strings.Split(eventSource, "\n"), func(text string) bool {
		return strings.HasPrefix(text, "listener Feed feed")
	})
	for _, bb := range pkg.InitFunction.BasicBlocks {
		for _, ins := range bb.Instructions {
			if obj, ok := ins.(*bir.NewObject); ok && obj.Pos.StartLine() == line {
				pos := obj.Pos
				return testplan.VariableTarget{
					Name: "feed",
					Pos:  testplan.SourcePos{File: pos.FilePath(), Line: pos.StartLine(), Column: pos.StartColumn()},
				}
			}
		}
	}
	t.Fatal("no new expression for feed in the module's init")
	return testplan.VariableTarget{}
}

func (f *eventFixture) call(name string, args ...values.BalValue) values.BalValue {
	f.t.Helper()
	result, err := f.invoke(stubOrg, eventModule, name, args...)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return result
}

// mockEvent calls test:mockEvent and returns its result, or the message of
// the error it failed with.
func (f *eventFixture) mockEvent(target values.BalValue, method string, service values.BalValue, args ...values.BalValue) (result values.BalValue, failed string) {
	f.t.Helper()
	var err error
	if p := panicOf(func() {
		result, err = f.invoke("ballerina", "test", "mockEvent", target, method, list(args...), service)
	}); p != nil {
		return nil, p.Message
	}
	if err != nil {
		return nil, err.Error()
	}
	return result, ""
}

func order(id string, qty int64) *values.Map {
	return rule(field("id", id), field("qty", qty))
}

func (f *eventFixture) lifecycle() []int64 {
	f.t.Helper()
	list := f.call("lifecycle").(*values.List)
	counts := make([]int64, list.Len())
	for i := range list.Len() {
		counts[i] = list.Get(i).(int64)
	}
	return counts
}

// TestMockEventListenerStandIn checks that a listener test:mockEvent targets
// is never started: its init, attach, start and stops do not run, so it
// needs no server, and any other call fails.
func TestMockEventListenerStandIn(t *testing.T) {
	f := newEventFixture(t)
	f.rt.Listen()
	f.rt.GracefulStop()
	if got := f.lifecycle(); !reflect.DeepEqual(got, []int64{0, 0, 0}) {
		t.Fatalf("attaches, starts, stops = %v, want none", got)
	}

	f.begin()
	if got := panicOf(func() { f.call("poll") }); got == nil || !strings.HasPrefix(got.Message, "unexpected call: eventnative:Feed feed.poll") {
		t.Fatalf("poll panicked with %v, want the unexpected call", got)
	}
	if failures := f.end(); len(failures) != 1 || !strings.Contains(failures[0], "the listener is not started") {
		t.Fatalf("failures %v, want the unexpected poll", failures)
	}
}

// TestMockEventPicksService checks how test:mockEvent finds the service: by
// the listener variable, by the listener class and attach point, and the
// failures when the choice is not one service.
func TestMockEventPicksService(t *testing.T) {
	f := newEventFixture(t)
	feed := f.call("feedListener")
	class := f.call("feedClass")
	f.begin()
	if got, failed := f.mockEvent(feed, "onOrder", nil, order("o-1", 2)); got != "o-1:2" {
		t.Fatalf("mockEvent(feed) = %v (%s), want o-1:2", got, failed)
	}
	if got, failed := f.mockEvent(class, "onOrder", "audit", order("o-2", 1)); got != "audit:o-2" {
		t.Fatalf("mockEvent(Feed, audit) = %v (%s), want audit:o-2", got, failed)
	}
	if got, failed := f.mockEvent(class, "onOrder", "orders", order("o-3", 1)); got != "o-3:1" {
		t.Fatalf("mockEvent(Feed, orders) = %v (%s), want o-3:1", got, failed)
	}
	failures := map[string]string{
		"several services are attached to the listeners of the class; name one with 'service": failedOf(f.mockEvent(class, "onOrder", nil, order("o", 1))),
		"no service is attached at 'nope' to 'eventnative:Feed feed'":                         failedOf(f.mockEvent(feed, "onOrder", "nope", order("o", 1))),
		"'onOrders' is not a remote method of the service on 'eventnative:Feed feed'":         failedOf(f.mockEvent(feed, "onOrders", nil, order("o", 1))),
		"test:mockEvent passes 0 arguments to 'onOrder', which takes 1":                       failedOf(f.mockEvent(feed, "onOrder", nil)),
		// The inline listener has no variable; its class names it.
		"'onOrders' is not a remote method of the service on 'eventnative:Feed'": failedOf(f.mockEvent(class, "onOrders", "audit", order("o", 1))),
	}
	for want, got := range failures {
		if got != want {
			t.Errorf("failed with %q, want %q", got, want)
		}
	}
	if got := failedOf(f.mockEvent(feed, "onOrder", nil, "o-4")); !strings.HasPrefix(got, "test:mockEvent argument 1 does not fit parameter 'o' of 'onOrder'") {
		t.Errorf("a string for an Order failed with %q", got)
	}
	f.end()
}

func failedOf(_ values.BalValue, failed string) string {
	return failed
}

// TestMockEventCaller checks the caller stand-in test:mockEvent passes: an
// unstubbed call is recorded and returns nil, a method whose return type does
// not admit nil fails the test, and a stub rule answers instead.
func TestMockEventCaller(t *testing.T) {
	f := newEventFixture(t)
	feed := f.call("feedListener")
	ack := f.call("ackClass")

	f.begin()
	if got, failed := f.mockEvent(feed, "onOrder", nil, order("o-1", 1)); got != "o-1:1" {
		t.Fatalf("got %v (%s), want the handler's result after an unstubbed complete", got, failed)
	}
	calls := f.native("recordedCalls", ack).(*values.List)
	if calls.Len() != 1 || values.String(calls.Get(0), map[uintptr]bool{}) != `{"call":"complete"}` {
		t.Fatalf("recorded calls %v, want complete", values.String(calls, map[uintptr]bool{}))
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}

	f.begin()
	if _, failed := f.mockEvent(feed, "onToken", nil); failed != "'eventnative:Ack->token' needs a result; give it one with test:stub" {
		t.Fatalf("onToken failed with %q, want the needs-a-value failure", failed)
	}
	if failures := f.end(); !reflect.DeepEqual(failures, []string{"'eventnative:Ack->token' needs a result; give it one with test:stub"}) {
		t.Fatalf("failures %v, want the needs-a-value failure", failures)
	}

	f.begin()
	f.stub(ack, rule(field("call", "complete"), field("result", values.NewErrorWithMessage("broker gone"))),
		rule(field("call", "token"), field("result", "t-1")))
	got, _ := f.mockEvent(feed, "onOrder", nil, order("o-2", 1))
	if err, ok := got.(*values.Error); !ok || err.Message != "broker gone" {
		t.Fatalf("got %v, want the stubbed complete's error from the handler", got)
	}
	if got, failed := f.mockEvent(feed, "onToken", nil); got != "t-1" {
		t.Fatalf("got %v (%s), want the stubbed token", got, failed)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
}
