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
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/decimal"
	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/platform/palnative"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const httpStubModule = "httpstubnative"

// httpStubSource calls an http:Client in the ways the HTTP stub covers.
// Every http:Client it creates is a stand-in; one no stub covers is real.
const httpStubSource = `
import ballerina/http;
import ballerina/test;

public type Order record {|
    string id;
    int qty;
|};

public function newClient(string url) returns http:Client|error {
    // The test server speaks HTTP/1.1 only.
    http:Client c = check new (url, {httpVersion: "1.1"});
    return c;
}

public function clientClass() returns typedesc<http:Client> {
    return http:Client;
}

public function getOrder(http:Client c, string path) returns Order|error {
    return c->get(path);
}

public function getJson(http:Client c, string path) returns json|error {
    return c->get(path);
}

public function getResponse(http:Client c, string path) returns http:Response|error {
    return c->get(path);
}

public function orderOf(http:Client c, string id, int size) returns Order|error {
    return c->/orders/[id](headers = {"X-Key": "k"}, size = size);
}

public function charge(http:Client c, decimal amount) returns json|error {
    return c->/charges.post({amount, currency: "EUR"});
}

public function chargeRequest(http:Client c) returns json|error {
    http:Request req = new;
    req.setTextPayload("{\"amount\": 10}", "application/json");
    return c->post("/charges?retry=true&tag=a&tag=b", req);
}

public function header(http:Response r, string name) returns string|error {
    return r.getHeader(name);
}

public function text(http:Response r) returns string|error {
    return r.getTextPayload();
}

public function reason(http:Response r) returns string {
    return r.reasonPhrase;
}

public function headerMap(http:Response r) returns map<string[]>|error {
    map<string[]> headers = {};
    foreach string name in r.getHeaderNames() {
        string[] vals = [];
        foreach string v in check r.getHeaders(name) {
            vals.push(v);
        }
        headers[name.toLowerAscii()] = vals;
    }
    return headers;
}

public function anyText() returns test:Matcher {
    return test:anyString;
}

public function anyNumber() returns test:Matcher {
    return test:anyInt;
}

public function getText(http:Client c, string path) returns string|error {
    return c->get(path);
}

public function getOptionalText(http:Client c, string path) returns string?|error {
    return c->get(path);
}

public function getXml(http:Client c, string path) returns xml|error {
    return c->get(path);
}

public function getBytes(http:Client c, string path) returns byte[]|error {
    return c->get(path);
}

public function getForm(http:Client c, string path) returns map<string>|error {
    return c->get(path);
}

public function getNothing(http:Client c, string path) returns error? {
    return c->get(path);
}

public function xmlValue() returns xml {
    return xml ` + "`" + `<order id="o1"><qty>2</qty></order>` + "`" + `;
}

public function bytesValue() returns byte[] {
    return [1, 2, 255];
}

public function sendHeaders(http:Client c) returns json|error {
    http:Request req = new;
    req.setHeader("X-A", "1");
    req.addHeader("X-B", "r");
    req.setHeader("X-C", "kept");
    return c->post("/h", req, headers = {"X-A": "2", "X-B": ["s"], "X-D": ["t", "u"]});
}

public function postText(http:Client c) returns json|error {
    return c->post("/t", "hello");
}

public function postXml(http:Client c) returns json|error {
    return c->post("/x", xmlValue());
}

public function postBytes(http:Client c) returns json|error {
    return c->post("/b", bytesValue());
}

public function postJson(http:Client c) returns json|error {
    return c->post("/j", {amount: 10.5d, currency: "EUR", items: [1, 2]});
}

public function postMediaType(http:Client c) returns json|error {
    return c->post("/m", "a=1&b=x+y", headers = {"Content-Type": "text/plain"}, mediaType = "application/x-www-form-urlencoded");
}

public function postLastContentType(http:Client c) returns json|error {
    return c->post("/l", {a: 1}, headers = {"Content-Type": ["application/vnd.a+json", "application/vnd.b+json"]});
}

public function requestJson(http:Client c) returns json|error {
    http:Request req = new;
    req.setJsonPayload({a: 1, b: [true, "x"]});
    return c->put("/rj", req);
}

public function requestText(http:Client c) returns json|error {
    http:Request req = new;
    req.setTextPayload("hi there");
    return c->put("/rt", req);
}

public function requestXml(http:Client c) returns json|error {
    http:Request req = new;
    req.setXmlPayload(xmlValue());
    return c->put("/rx", req);
}

public function requestBytes(http:Client c) returns json|error {
    http:Request req = new;
    req.setBinaryPayload(bytesValue());
    return c->put("/rb", req);
}

public function requestForm(http:Client c) returns json|error {
    http:Request req = new;
    req.setTextPayload("a=1&b=x+y", "application/x-www-form-urlencoded");
    return c->put("/rf", req);
}

public function resourceQuery(http:Client c) returns json|error {
    string id = "a b/c";
    return c->/orders/[id]/lines(tags = ["a", "b"], q = "x y&z", n = 2, ok = true);
}

public function remoteQuery(http:Client c) returns json|error {
    return c->get("/p%20q/r?x=1%262&x=3&y=");
}
`

const httpClientClass = "ballerina/http:Client"

// httpClientMethods describes the http:Client methods httpStubSource calls,
// as the compiler plugin does (its test checks it does).
var httpClientMethods = testplan.ClientMethods{
	Class: httpClientClass,
	Methods: []testplan.Method{
		{Name: "get", Params: []testplan.Param{{Name: "path"}, {Name: "headers"}, {Name: "targetType"}}},
		{Name: "post", Params: []testplan.Param{{Name: "path"}, {Name: "message"}, {Name: "headers"}, {Name: "mediaType"}, {Name: "targetType"}}},
		{Name: "put", Params: []testplan.Param{{Name: "path"}, {Name: "message"}, {Name: "headers"}, {Name: "mediaType"}, {Name: "targetType"}}},
	},
	Resources: []testplan.ResourceMethod{
		{Accessor: "get", RestPath: true, Params: []testplan.Param{{Name: "headers"}, {Name: "targetType"}, {Name: "params", IncludedRecord: true}}},
		{Accessor: "post", RestPath: true, Params: []testplan.Param{{Name: "message"}, {Name: "headers"}, {Name: "mediaType"}, {Name: "targetType"}, {Name: "params", IncludedRecord: true}}},
	},
}

type httpStubFixture struct {
	*stubFixture
	class values.BalValue
}

func newHTTPStubFixture(t *testing.T) *httpStubFixture {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Ballerina.toml"), "[package]\norg = \""+stubOrg+"\"\nname = \""+httpStubModule+"\"\nversion = \"0.1.0\"\n")
	writeFile(t, filepath.Join(dir, "main.bal"), httpStubSource)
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
		t.Fatalf("http stub test project has diagnostics: load=%v compile=%v", result.Diagnostics().Errors(), compilation.DiagnosticResult().Errors())
	}
	pkgs := projects.NewBallerinaBackend(compilation).BIRPackages()
	testplan.Store(testplan.ModuleKey{Org: stubOrg, Module: httpStubModule}, &testplan.TestPlan{Mock: testplan.MockPlan{
		Classes:       []string{httpClientClass},
		ClientMethods: []testplan.ClientMethods{httpClientMethods},
	}})

	signals := make(chan pal.Signal)
	t.Cleanup(func() { close(signals) })
	var out strings.Builder
	write := func(p []byte) (int, error) { return out.Write(p) }
	platform := pal.Platform{
		IO:      pal.IO{Stdout: write, Stderr: write},
		Signals: pal.SignalSource{Signals: signals},
		HTTP:    pal.HTTP{NewClient: palnative.NewHTTPClient},
	}
	rt := runtime.NewRuntime(platform, result.Project().Environment().TypeEnv())
	f := &httpStubFixture{stubFixture: &stubFixture{t: t, rt: rt}}
	f.native("internalActivateMocking", stubOrg, httpStubModule)
	for _, pkg := range pkgs {
		if err := rt.Init(*pkg); err != nil {
			t.Fatal(err)
		}
	}
	f.native("internalEnterPhase", "suite")
	f.class = f.call("clientClass")
	return f
}

func (f *httpStubFixture) call(name string, args ...values.BalValue) values.BalValue {
	f.t.Helper()
	result, err := f.invoke(stubOrg, httpStubModule, name, args...)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return result
}

func (f *httpStubFixture) client(url string) values.BalValue {
	f.t.Helper()
	c := f.call("newClient", url)
	if err, ok := c.(*values.Error); ok {
		f.t.Fatalf("newClient: %s", err.Message)
	}
	return c
}

func (f *httpStubFixture) httpStub(target values.BalValue, rules ...*values.Map) {
	f.t.Helper()
	args := []values.BalValue{target}
	for _, r := range rules {
		args = append(args, r)
	}
	f.native("httpStub", args...)
}

// TestHTTPStubMatchesRequest checks matching on verb, path template, query,
// headers and payload, for resource and remote calls, and the recorded shape.
func TestHTTPStubMatchesRequest(t *testing.T) {
	f := newHTTPStubFixture(t)
	c := f.client("http://127.0.0.1:1")

	f.begin()
	f.httpStub(c, rule(field("get", "/orders/{id}"), field("path", rule(field("id", "o1"))),
		field("query", rule(field("size", int64(2)))), field("headers", rule(field("x-key", "k"))),
		field("body", rule(field("id", "o1"), field("qty", int64(2))))))
	order, ok := f.call("orderOf", c, "o1", int64(2)).(*values.Map)
	if !ok {
		t.Fatalf("got %v, want the stub's order", order)
	}
	if qty, _ := order.Get("qty"); qty != int64(2) {
		t.Fatalf("got %v, want qty 2", order)
	}
	calls := f.native("recordedCalls", c).(*values.List)
	recorded := values.String(calls, map[uintptr]bool{})
	for _, want := range []string{`"get":"/orders/o1"`, `"query":{"size":"2"}`, `"headers":{"x-key":"k"}`} {
		if !strings.Contains(recorded, want) {
			t.Errorf("recorded %s lacks %s", recorded, want)
		}
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}

	f.begin()
	f.httpStub(c, rule(field("post", "/charges"), field("query", rule(field("retry", "true"), field("tag", list("a", "b")))),
		field("headers", rule(field("content-type", "application/json"))),
		field("payload", rule(field("amount", int64(10)))), field("status", int64(201)), field("body", "ok")))
	if got := f.call("chargeRequest", c); got != "ok" {
		t.Fatalf("got %v, want the stub's answer to a remote call with an http:Request", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
}

// TestHTTPStubUnexpectedCall checks the unexpected-call failure in the HTTP
// rule shape.
func TestHTTPStubUnexpectedCall(t *testing.T) {
	f := newHTTPStubFixture(t)
	c := f.client("http://127.0.0.1:1")
	f.begin()
	f.httpStub(c, rule(field("post", "/charges"), field("payload", rule(field("currency", "USD")))))
	result := f.call("charge", c, decimal.FromInt64(10))
	if err, ok := result.(*values.Error); !ok || !strings.HasPrefix(err.Message, "unexpected call: http:Client->post /charges  {") {
		t.Fatalf("got %v, want the unexpected-call error", result)
	}
	failures := f.end()
	if len(failures) != 1 {
		t.Fatalf("failures %q, want the unexpected call only", failures)
	}
	for _, want := range []string{`nearest rule: {post: "/charges", payload: {currency: "USD"}}`, `$.payload.currency  expected "USD"  actual "EUR"`} {
		if !strings.Contains(failures[0], want) {
			t.Errorf("failure %q lacks %q", failures[0], want)
		}
	}
}

// TestHTTPStubReplies checks that replies answer one per call, the last
// repeating, and that a failure is a transport error.
func TestHTTPStubReplies(t *testing.T) {
	f := newHTTPStubFixture(t)
	c := f.client("http://127.0.0.1:1")
	f.begin()
	f.httpStub(f.class, rule(field("get", "/x"), field("replies", list(
		rule(field("failure", "connection refused")),
		rule(field("status", int64(200)), field("body", "fine"))))))
	if err, ok := f.call("getJson", c, "/x").(*values.Error); !ok || err.Message != "connection refused" {
		t.Fatalf("got %v, want the transport error", err)
	}
	for range 2 {
		if got := f.call("getJson", c, "/x"); got != "fine" {
			t.Fatalf("got %v, want the last reply", got)
		}
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %v", failures)
	}
}

// conformanceCase is one response, from a real server and from a stub rule.
type conformanceCase struct {
	name        string
	fn          string
	status      int
	contentType string
	body        string
	// reply is the stub rule's reply; the test adds the headers the server
	// sends besides content-type to its responseHeaders.
	reply *values.Map
}

// TestHTTPStubConformance compares what a call returns for a stub's reply
// with what it returns for the same response from a real server.
func TestHTTPStubConformance(t *testing.T) {
	f := newHTTPStubFixture(t)
	order := rule(field("id", "o1"), field("qty", int64(2)))
	xmlBody := f.call("xmlValue")
	bytesBody := f.call("bytesValue")
	const orderJSON = `{"id":"o1","qty":2}`
	const orderXML = `<order id="o1"><qty>2</qty></order>`
	const orderBytes = "\x01\x02\xff"
	cases := []conformanceCase{
		{"200 bound to a record", "getOrder", 200, "application/json", orderJSON, rule(field("body", order))},
		{"200 bound to json", "getJson", 200, "application/json", orderJSON, rule(field("body", order))},
		{"200 that does not fit the record", "getOrder", 200, "application/json", `{"id":7}`,
			rule(field("body", rule(field("id", int64(7)))))},
		{"text bound to a string", "getText", 200, "text/plain", "hello", rule(field("body", "hello"))},
		{"xml bound to xml", "getXml", 200, "application/xml", orderXML, rule(field("body", xmlBody))},
		{"octet-stream bound to bytes", "getBytes", 200, "application/octet-stream", orderBytes, rule(field("body", bytesBody))},
		{"form bound to a string map", "getForm", 200, "application/x-www-form-urlencoded", "a=1&b=x+y&a=2",
			rule(field("body", "a=1&b=x+y&a=2"), field("responseHeaders", rule(field("content-type", "application/x-www-form-urlencoded"))))},
		{"text that does not fit bytes", "getBytes", 200, "text/plain", "hello", rule(field("body", "hello"))},
		{"empty body bound to a nilable target", "getOptionalText", 200, "", "", rule()},
		{"empty body bound to a record", "getOrder", 200, "", "", rule()},
		{"nil target", "getNothing", 200, "application/json", orderJSON, rule(field("body", order))},
		{"404", "getOrder", 404, "application/json", `{"message":"no order"}`,
			rule(field("status", int64(404)), field("body", rule(field("message", "no order"))))},
		{"503", "getJson", 503, "text/plain", "maintenance", rule(field("status", int64(503)), field("body", "maintenance"))},
		{"400 with an xml body", "getJson", 400, "application/xml", orderXML, rule(field("status", int64(400)), field("body", xmlBody))},
		{"500 with an octet-stream body", "getJson", 500, "application/octet-stream", orderBytes,
			rule(field("status", int64(500)), field("body", bytesBody))},
		{"499 without a registered reason", "getJson", 499, "", "", rule(field("status", int64(499)))},
		{"http:Response for 404", "getResponse", 404, "text/plain", "gone", rule(field("status", int64(404)), field("body", "gone"))},
		{"http:Response for 200", "getResponse", 200, "application/json", orderJSON, rule(field("body", order))},
		{"http:Response with xml", "getResponse", 200, "application/xml", orderXML, rule(field("body", xmlBody))},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f.t = t
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				// No Date header: a stub reply has only the headers its rule names.
				w.Header()["Date"] = nil
				if tc.contentType != "" {
					w.Header().Set("Content-Type", tc.contentType)
				}
				w.Header().Set("X-Trace", "t-1")
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()

			f.begin()
			fromServer := f.call(tc.fn, f.client(server.URL), "/o1")
			f.end()

			f.begin()
			f.httpStub(f.class, withServerHeaders(tc.reply, len(tc.body)))
			stubbed := f.call(tc.fn, f.client("http://127.0.0.1:1"), "/o1")
			if failures := f.end(); len(failures) != 0 {
				t.Fatalf("failures %v", failures)
			}
			f.assertSameResult(fromServer, stubbed)
		})
	}

	t.Run("transport failure", func(t *testing.T) {
		f.t = t
		server := httptest.NewServer(http.NotFoundHandler())
		url := server.URL
		server.Close()
		f.begin()
		fromServer, ok := f.call("getJson", f.client(url), "/o1").(*values.Error)
		f.end()
		if !ok {
			t.Fatalf("real call got %v, want an error", fromServer)
		}
		f.begin()
		f.httpStub(f.class, rule(field("failure", "connection refused")))
		stubbed, ok := f.call("getJson", f.client("http://127.0.0.1:1"), "/o1").(*values.Error)
		f.end()
		if !ok || stubbed.Message != "connection refused" || stubbed.TypeName != fromServer.TypeName {
			t.Fatalf("stub got %+v, want an error of the real one's type %q with the failure as message", stubbed, fromServer.TypeName)
		}
	})
}

// withServerHeaders returns reply with the headers the test server sends
// besides content-type added to its responseHeaders: x-trace and the
// content-length of a body of n bytes.
func withServerHeaders(reply *values.Map, n int) *values.Map {
	headers := []values.MapEntry{field("x-trace", "t-1"), field("content-length", strconv.Itoa(n))}
	var entries []values.MapEntry
	for _, key := range reply.Keys() {
		value, _ := reply.Get(key)
		if key == "responseHeaders" {
			own := value.(*values.Map)
			for _, name := range own.Keys() {
				v, _ := own.Get(name)
				headers = append(headers, field(name, v))
			}
			continue
		}
		entries = append(entries, field(key, value))
	}
	return rule(append(entries, field("responseHeaders", rule(headers...)))...)
}

// assertSameResult compares a real call's result with a stubbed one's:
// errors by message (the reason phrase for a status error), type and whole
// detail; responses by status, reason phrase, every header and the body text;
// other values by value.
func (f *httpStubFixture) assertSameResult(fromServer, stubbed values.BalValue) {
	t := f.t
	t.Helper()
	switch r := fromServer.(type) {
	case *values.Error:
		s, ok := stubbed.(*values.Error)
		if !ok {
			t.Fatalf("stub got %v, want an error like %v", stubbed, r)
		}
		if s.Message != r.Message || s.TypeName != r.TypeName {
			t.Fatalf("stub error %q (%s), want %q (%s)", s.Message, s.TypeName, r.Message, r.TypeName)
		}
		if !values.DeepEquals(r.Detail, s.Detail) {
			t.Fatalf("detail: stub %v, want %v", values.String(s.Detail, nil), values.String(r.Detail, nil))
		}
	case *values.Object:
		s, ok := stubbed.(*values.Object)
		if !ok {
			t.Fatalf("stub got %v, want an http:Response", stubbed)
		}
		rs, _ := r.Get("statusCode")
		ss, _ := s.Get("statusCode")
		if rs != ss {
			t.Fatalf("status: stub %v, want %v", ss, rs)
		}
		for _, fn := range []string{"reason", "headerMap", "text"} {
			rv := f.call(fn, r)
			sv := f.call(fn, s)
			if !values.DeepEquals(rv, sv) {
				t.Fatalf("%s: stub %v, want %v", fn, values.String(sv, nil), values.String(rv, nil))
			}
		}
	default:
		if !values.DeepEquals(fromServer, stubbed) {
			t.Fatalf("stub got %v, want %v", values.String(stubbed, nil), values.String(fromServer, nil))
		}
	}
}

// receivedRequest is a request as the test server received it.
type receivedRequest struct {
	method  string
	path    string
	query   url.Values
	headers map[string][]string
	body    []byte
}

// transportHeaders are the request headers Go's transport adds, which the
// HTTP stub does not see.
var transportHeaders = []string{"accept-encoding", "content-length", "user-agent"}

// TestHTTPStubRequestConformance compares the request a stub records for a
// call with the request the real client sends for it: method, path and
// query decoded, merged headers, content type and payload.
func TestHTTPStubRequestConformance(t *testing.T) {
	f := newHTTPStubFixture(t)
	var received receivedRequest
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		received = receivedRequest{method: strings.ToLower(r.Method), path: r.URL.Path, query: r.URL.Query(), body: body,
			headers: make(map[string][]string)}
		for name, vals := range r.Header {
			if name = strings.ToLower(name); !slices.Contains(transportHeaders, name) {
				received.headers[name] = vals
			}
		}
	}))
	defer server.Close()
	fns := []string{
		"sendHeaders", "postText", "postXml", "postBytes", "postJson", "postMediaType", "postLastContentType",
		"requestJson", "requestText", "requestXml", "requestBytes", "requestForm", "resourceQuery", "remoteQuery",
	}
	for _, fn := range fns {
		t.Run(fn, func(t *testing.T) {
			f.t = t
			f.begin()
			if err, ok := f.call(fn, f.client(server.URL)).(*values.Error); ok {
				t.Fatalf("real call: %s", err.Message)
			}
			f.end()

			f.begin()
			f.httpStub(f.class, rule())
			f.call(fn, f.client("http://127.0.0.1:1"))
			calls := f.native("recordedCalls", f.class).(*values.List)
			if failures := f.end(); len(failures) != 0 {
				t.Fatalf("failures %v", failures)
			}
			recorded := calls.Get(calls.Len() - 1).(*values.Map)
			if path, ok := recorded.Get(received.method); !ok || path != received.path {
				t.Errorf("stub recorded %s, want %s %s", values.String(recorded, nil), received.method, received.path)
			}
			if got := wireValues(recorded, "query"); !reflect.DeepEqual(got, map[string][]string(received.query)) {
				t.Errorf("query: stub %v, want %v", got, received.query)
			}
			if got := wireValues(recorded, "headers"); !reflect.DeepEqual(got, received.headers) {
				t.Errorf("headers: stub %v, want %v", got, received.headers)
			}
			payload, _ := recorded.Get("payload")
			assertSamePayload(t, payload, received)
		})
	}
}

// wireValues reads the field name of a recorded call, a map of a string or
// a list of strings per name, as wire values.
func wireValues(recorded *values.Map, name string) map[string][]string {
	wire := make(map[string][]string)
	m, ok := recorded.Get(name)
	if !ok {
		return wire
	}
	for _, key := range m.(*values.Map).Keys() {
		value, _ := m.(*values.Map).Get(key)
		switch v := value.(type) {
		case string:
			wire[key] = []string{v}
		case *values.List:
			for i := range v.Len() {
				wire[key] = append(wire[key], v.Get(i).(string))
			}
		}
	}
	return wire
}

// assertSamePayload compares the payload a stub recorded with the body the
// server received, read by its content type.
func assertSamePayload(t *testing.T, payload values.BalValue, received receivedRequest) {
	t.Helper()
	contentType := strings.Join(received.headers["content-type"], ",")
	var sent []byte
	list, isList := payload.(*values.List)
	switch p := payload.(type) {
	case nil:
	case string:
		sent = []byte(p)
	case values.XMLValue:
		sent = []byte(p.XMLString())
	default:
		if isList && strings.Contains(contentType, "octet-stream") {
			sent = list.ToByteSlice()
			break
		}
		var err error
		if sent, err = values.ToJSONByteArray(payload); err != nil {
			t.Fatal(err)
		}
	}
	if strings.Contains(contentType, "json") {
		var want, got any
		if err := json.Unmarshal(received.body, &want); err != nil {
			t.Fatalf("server body %q: %v", received.body, err)
		}
		if err := json.Unmarshal(sent, &got); err != nil {
			t.Fatalf("stub payload %q: %v", sent, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("payload: stub %s, want %s", sent, received.body)
		}
		return
	}
	if string(sent) != string(received.body) {
		t.Errorf("payload: stub %q, want %q", sent, received.body)
	}
}

// TestHTTPStubQueryAsText checks that query values are compared in the text
// form they are sent in, for resource and remote calls alike, and that
// matchers apply to that text.
func TestHTTPStubQueryAsText(t *testing.T) {
	f := newHTTPStubFixture(t)
	c := f.client("http://127.0.0.1:1")
	order := rule(field("id", "o1"), field("qty", int64(2)))
	calls := map[string]func() values.BalValue{
		"resource": func() values.BalValue { return f.call("orderOf", c, "o1", int64(2)) },
		"remote":   func() values.BalValue { return f.call("getOrder", c, "/orders/o1?size=2") },
	}
	for style, call := range calls {
		for _, size := range []values.BalValue{int64(2), "2", f.call("anyText")} {
			f.begin()
			f.httpStub(c, rule(field("get", "/orders/{id}"), field("query", rule(field("size", size))), field("body", order)))
			if _, ok := call().(*values.Map); !ok {
				t.Errorf("%s call: query {size: %s} did not match", style, values.String(size, nil))
			}
			if failures := f.end(); len(failures) != 0 {
				t.Errorf("%s call: query {size: %s}: failures %v", style, values.String(size, nil), failures)
			}
		}
		f.begin()
		f.httpStub(c, rule(field("get", "/orders/{id}"), field("query", rule(field("size", f.call("anyNumber")))), field("body", order)))
		call()
		if failures := f.end(); len(failures) != 1 || !strings.Contains(failures[0], `$.query.size  expected any int  actual "2"`) {
			t.Errorf("%s call: got failures %q, want the query's text to fail anyInt", style, failures)
		}
	}
}
