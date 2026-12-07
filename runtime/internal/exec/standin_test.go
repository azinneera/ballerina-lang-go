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

package exec_test

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"

	_ "github.com/ballerina-nutcracker/ballerina/lib/rt"
	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const (
	standInOrg    = "testorg"
	standInModule = "standintest"
	svcClassKey   = standInOrg + "/" + standInModule + ":Svc"
)

const standInSource = `
public client class Svc {
    private final string name;

    public function init(string name) {
        self.name = name;
    }

    public function greet() returns string {
        return "real:" + self.name;
    }

    remote function call(string x) returns string {
        return "remote:" + x;
    }

    resource function get items/[string id]() returns string {
        return "item:" + id;
    }
}

public function newSvc() returns Svc {
    return new ("a");
}

public function callGreet(Svc s) returns string {
    return s.greet();
}

public function callRemote(Svc s) returns string {
    return s->call("x");
}

public function callResource(Svc s) returns string {
    return s->/items/["7"];
}

public function startGreet(Svc s) returns string {
    future<string> f = start s.greet();
    return checkpanic wait f;
}

public function startRemote(Svc s) returns string {
    future<string> f = start s->call("y");
    return checkpanic wait f;
}

public function nativeRemote(Svc s) returns string = external;

public function nativeResource(Svc s) returns string = external;

public function nativeDirect(Svc s) returns string = external;

public function nativeNew(Svc s) returns Svc = external;

public function installHook() = external;
`

// newSvcExpr is the new expression in newSvc, whose position the creation
// hook reports.
const newSvcExpr = `new ("a")`

// recordingHandler answers every call with result when handled is set, and
// records each call it is offered.
type recordingHandler struct {
	mu      sync.Mutex
	handled bool
	result  values.BalValue
	calls   []extern.Call
}

func (h *recordingHandler) Handle(_ *extern.Context, _ *values.Object, call *extern.Call) (values.BalValue, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.calls = append(h.calls, *call)
	return h.result, h.handled
}

func (h *recordingHandler) recorded() []extern.Call {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.calls)
}

type creation struct {
	obj      *values.Object
	classKey string
	pos      extern.SourcePos
}

type standInFixture struct {
	t         *testing.T
	rt        *runtime.Runtime
	mu        sync.Mutex
	creations []creation
}

func (f *standInFixture) created() []creation {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.creations)
}

func newStandInFixture(t *testing.T) *standInFixture {
	t.Helper()
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "Ballerina.toml"), "[package]\norg = \""+standInOrg+"\"\nname = \""+standInModule+"\"\nversion = \"0.1.0\"\n")
	writeTestFile(t, filepath.Join(dir, "main.bal"), standInSource)

	envFs, err := ballerinaEnvFS()
	if err != nil {
		t.Fatal(err)
	}
	result, err := projects.Load(os.DirFS(dir), ".", projects.ProjectLoadConfig{BallerinaEnvFs: envFs})
	if err != nil {
		t.Fatal(err)
	}
	compilation := result.Project().CurrentPackage().Compilation()
	if result.Diagnostics().HasErrors() || compilation.DiagnosticResult().HasErrors() {
		t.Fatalf("stand-in test project has diagnostics: load=%v compile=%v", result.Diagnostics().Errors(), compilation.DiagnosticResult().Errors())
	}
	pkgs := projects.NewBallerinaBackend(compilation).BIRPackages()

	rt := runtime.NewRuntime(testPlatform(t), result.Project().Environment().TypeEnv())
	f := &standInFixture{t: t, rt: rt}
	natives := map[string]extern.NativeFunc{
		"installHook": func(ctx *extern.Context, _ []values.BalValue) (values.BalValue, error) {
			ctx.Env.SetObjectCreationHook(func(_ *extern.Context, obj *values.Object, classKey string, pos extern.SourcePos) {
				f.mu.Lock()
				defer f.mu.Unlock()
				f.creations = append(f.creations, creation{obj: obj, classKey: classKey, pos: pos})
			})
			return nil, nil
		},
		"nativeRemote": func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
			s := args[0].(*values.Object)
			h, ok := ctx.LookupRemoteMethod(s, "call")
			if !ok {
				t.Error("remote method call not found")
			}
			return ctx.InvokeMethod(h, []values.BalValue{s, "n"})
		},
		"nativeResource": func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
			s := args[0].(*values.Object)
			h, ok := ctx.LookupResourceMethod(s, "get", []values.BalValue{"items", "9"})
			if !ok {
				t.Error("resource method get items/[id] not found")
			}
			return ctx.InvokeMethod(h, nil)
		},
		"nativeDirect": func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
			return ctx.InvokeMethodDirect(args[0].(*values.Object), "greet", nil)
		},
		"nativeNew": func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
			obj, ok := ctx.NewObject(svcClassKey, args[0].(*values.Object).Type)
			if !ok {
				t.Errorf("class %s not registered", svcClassKey)
			}
			if _, err := ctx.InvokeMethodDirect(obj, "init", []values.BalValue{"b"}); err != nil {
				return nil, err
			}
			return obj, nil
		},
	}
	for name, impl := range natives {
		runtime.RegisterExternFunction(rt, standInOrg, standInModule, name, impl)
	}
	for _, pkg := range pkgs {
		if err := rt.Init(*pkg); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *standInFixture) call(name string, args ...values.BalValue) values.BalValue {
	f.t.Helper()
	fn, ok := runtime.LookupFunction(f.rt, standInOrg, standInModule, name)
	if !ok {
		f.t.Fatalf("function %s not found", name)
	}
	result, err := runtime.InvokeFunction(f.rt, fn, args)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return result
}

func (f *standInFixture) newSvc() *values.Object {
	f.t.Helper()
	return f.call("newSvc").(*values.Object)
}

func TestStandInHandlesCalls(t *testing.T) {
	f := newStandInFixture(t)
	tests := []struct {
		fn       string
		kind     extern.CallKind
		name     string
		accessor string
		path     []values.BalValue
		args     []values.BalValue
	}{
		{fn: "callGreet", kind: extern.CallMethod, name: "greet"},
		{fn: "callRemote", kind: extern.CallRemote, name: "call", args: []values.BalValue{"x"}},
		{fn: "callResource", kind: extern.CallResource, accessor: "get", path: []values.BalValue{"items", "7"}},
		{fn: "startGreet", kind: extern.CallStart, name: "greet"},
		{fn: "startRemote", kind: extern.CallStart, name: "call", args: []values.BalValue{"y"}},
		{fn: "nativeRemote", kind: extern.CallRemote, name: "call", args: []values.BalValue{"n"}},
		{fn: "nativeResource", kind: extern.CallResource, accessor: "get", path: []values.BalValue{"items", "9"}},
	}
	for _, tt := range tests {
		t.Run(tt.fn, func(t *testing.T) {
			s := f.newSvc()
			h := &recordingHandler{handled: true, result: "stub"}
			s.SetStandIn(h)
			if got := f.call(tt.fn, s); got != "stub" {
				t.Fatalf("got %v, want the handler's result", got)
			}
			calls := h.recorded()
			if len(calls) != 1 {
				t.Fatalf("handler saw %d calls, want 1", len(calls))
			}
			c := calls[0]
			if c.Kind != tt.kind || c.Name != tt.name || c.Accessor != tt.accessor ||
				!reflect.DeepEqual(c.Path, tt.path) || !slices.Equal(c.Args, tt.args) {
				t.Fatalf("handler saw %+v", c)
			}
		})
	}
}

func TestStandInDeclinedCallRunsRealMethod(t *testing.T) {
	f := newStandInFixture(t)
	tests := []struct {
		fn   string
		want string
	}{
		{"callGreet", "real:a"},
		{"callRemote", "remote:x"},
		{"callResource", "item:7"},
		{"startGreet", "real:a"},
		{"nativeRemote", "remote:n"},
		{"nativeResource", "item:9"},
	}
	for _, tt := range tests {
		t.Run(tt.fn, func(t *testing.T) {
			s := f.newSvc()
			h := &recordingHandler{}
			s.SetStandIn(h)
			if got := f.call(tt.fn, s); got != tt.want {
				t.Fatalf("got %v, want %s", got, tt.want)
			}
			if len(h.recorded()) != 1 {
				t.Fatalf("handler saw %d calls, want 1", len(h.recorded()))
			}
		})
	}
}

func TestStandInClearedThroughWarmCache(t *testing.T) {
	f := newStandInFixture(t)
	s := f.newSvc()
	if got := f.call("callGreet", s); got != "real:a" {
		t.Fatalf("got %v before any handler", got)
	}
	s.SetStandIn(&recordingHandler{handled: true, result: "stub"})
	if got := f.call("callGreet", s); got != "stub" {
		t.Fatalf("got %v with a handler on a warm call site", got)
	}
	s.SetStandIn(nil)
	if got := f.call("callGreet", s); got != "real:a" {
		t.Fatalf("got %v after clearing the handler", got)
	}
}

func TestStandInInvokeMethodDirectSkipsHandler(t *testing.T) {
	f := newStandInFixture(t)
	s := f.newSvc()
	h := &recordingHandler{handled: true, result: "stub"}
	s.SetStandIn(h)
	if got := f.call("nativeDirect", s); got != "real:a" {
		t.Fatalf("got %v, want the real method's result", got)
	}
	if len(h.recorded()) != 0 {
		t.Fatalf("handler saw %v", h.recorded())
	}
}

func TestStandInNewObject(t *testing.T) {
	f := newStandInFixture(t)
	s := f.newSvc()
	created := f.call("nativeNew", s).(*values.Object)
	if created == s {
		t.Fatal("NewObject returned the existing object")
	}
	if !reflect.DeepEqual(created.Type, s.Type) {
		t.Fatal("NewObject did not keep the given type")
	}
	if got := f.call("callGreet", created); got != "real:b" {
		t.Fatalf("got %v, want normal dispatch on the new object", got)
	}
}

func TestStandInOtherObjectsUnaffected(t *testing.T) {
	f := newStandInFixture(t)
	stubbed := f.newSvc()
	stubbed.SetStandIn(&recordingHandler{handled: true, result: "stub"})
	plain := f.newSvc()
	if plain.StandIn() != nil {
		t.Fatal("a new object has a handler")
	}
	for fn, want := range map[string]string{"callGreet": "real:a", "callRemote": "remote:x", "callResource": "item:7", "nativeRemote": "remote:n"} {
		if got := f.call(fn, plain); got != want {
			t.Fatalf("%s: got %v, want %s", fn, got, want)
		}
	}
}

func TestObjectCreationHook(t *testing.T) {
	f := newStandInFixture(t)
	s := f.newSvc()
	if len(f.created()) != 0 {
		t.Fatal("hook fired before it was installed")
	}
	f.call("installHook")
	first := f.newSvc()
	second := f.newSvc()
	f.call("nativeNew", s)

	line, column := position(t, standInSource, newSvcExpr)
	created := f.created()
	if len(created) != 2 {
		t.Fatalf("hook fired %d times, want once per new", len(created))
	}
	for i, obj := range []*values.Object{first, second} {
		c := created[i]
		if c.obj != obj || c.classKey != svcClassKey || filepath.Base(c.pos.File) != "main.bal" ||
			c.pos.Line != line || c.pos.Column != column {
			t.Fatalf("creation %d = {%s %+v}, want {%s main.bal:%d:%d}", i, c.classKey, c.pos, svcClassKey, line, column)
		}
	}
}

// position returns the zero-based line and column of the first occurrence of
// expr in source, as the compiler's diagnostic positions count them.
func position(t *testing.T, source, expr string) (int, int) {
	t.Helper()
	for i, text := range strings.Split(source, "\n") {
		if column := strings.Index(text, expr); column >= 0 {
			return i, column
		}
	}
	t.Fatalf("%q not in source", expr)
	return 0, 0
}

func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func ballerinaEnvFS() (fs.FS, error) {
	if v := os.Getenv(projects.BallerinaEnvVar); v != "" {
		return os.DirFS(v), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return os.DirFS(filepath.Join(home, projects.UserHomeDirName)), nil
}

func testPlatform(t *testing.T) pal.Platform {
	t.Helper()
	var stdout, stderr bytes.Buffer
	signals := make(chan pal.Signal)
	t.Cleanup(func() { close(signals) })
	return pal.Platform{
		IO:      pal.IO{Stdout: stdout.Write, Stderr: stderr.Write},
		Signals: pal.SignalSource{Signals: signals},
	}
}
