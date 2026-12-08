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
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/platform/palnative"
	"github.com/ballerina-nutcracker/ballerina/projects"
	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

const messageStubModule = "messagestubnative"

// messageStubSource calls an mqtt:Client in the ways the message stub
// covers. Every mqtt:Client and Svc it creates is a stand-in; one no stub
// covers is real.
const messageStubSource = `
import ballerina/mqtt;
import ballerina/test;

public client class Svc {
    remote function ping() returns string|error {
        return "real";
    }
}

public function newClient(string url) returns mqtt:Client|error {
    mqtt:Client c = check new (url, "message-stub-test");
    return c;
}

public function mqttClientClass() returns typedesc<mqtt:Client> {
    return mqtt:Client;
}

public function newSvc() returns Svc {
    return new;
}

public function svcClass() returns typedesc<Svc> {
    return Svc;
}

public function ping(Svc s) returns string|error {
    return s->ping();
}

public function publish(mqtt:Client c, string topic, byte[] payload, int qos, boolean retained)
        returns mqtt:DeliveryToken|mqtt:Error {
    return c->publish(topic, {payload, qos, retained});
}

public function publishWithProperties(mqtt:Client c, string topic, byte[] payload, string responseTopic,
        byte[] correlationData) returns mqtt:DeliveryToken|mqtt:Error {
    return c->publish(topic, {payload, properties: {responseTopic, correlationData}});
}

public function isConnected(mqtt:Client c) returns boolean|mqtt:Error {
    return c->isConnected();
}

public function close(mqtt:Client c) returns mqtt:Error? {
    return c->close();
}

public function disconnect(mqtt:Client c) returns mqtt:Error? {
    return c->disconnect();
}

public function reconnect(mqtt:Client c) returns mqtt:Error? {
    return c->reconnect();
}

public function subscribe(mqtt:Client c) returns mqtt:Error? {
    return c->subscribe("orders/#");
}

public function messages(test:MessageStore store) returns test:Message[] {
    return store.messages();
}
`

type messageStubFixture struct {
	*stubFixture
}

func newMessageStubFixture(t *testing.T) *messageStubFixture {
	t.Helper()
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "Ballerina.toml"), "[package]\norg = \""+stubOrg+"\"\nname = \""+messageStubModule+"\"\nversion = \"0.1.0\"\n")
	writeFile(t, filepath.Join(dir, "main.bal"), messageStubSource)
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
		t.Fatalf("message stub test project has diagnostics: load=%v compile=%v", result.Diagnostics().Errors(), compilation.DiagnosticResult().Errors())
	}
	pkgs := projects.NewBallerinaBackend(compilation).BIRPackages()
	testplan.Store(testplan.ModuleKey{Org: stubOrg, Module: messageStubModule}, &testplan.TestPlan{Mock: testplan.MockPlan{
		Classes: []string{testplan.MQTTClientClass, stubOrg + "/" + messageStubModule + ":Svc"},
	}})

	signals := make(chan pal.Signal)
	t.Cleanup(func() { close(signals) })
	var out strings.Builder
	write := func(p []byte) (int, error) { return out.Write(p) }
	platform := pal.Platform{
		IO:      pal.IO{Stdout: write, Stderr: write},
		Signals: pal.SignalSource{Signals: signals},
		Net:     pal.Net{Dial: palnative.Dial},
	}
	rt := runtime.NewRuntime(platform, result.Project().Environment().TypeEnv())
	f := &messageStubFixture{stubFixture: &stubFixture{t: t, rt: rt}}
	f.native("internalActivateMocking", stubOrg, messageStubModule)
	for _, pkg := range pkgs {
		if err := rt.Init(*pkg); err != nil {
			t.Fatal(err)
		}
	}
	f.native("internalEnterPhase", "suite")
	return f
}

func (f *messageStubFixture) call(name string, args ...values.BalValue) values.BalValue {
	f.t.Helper()
	result, err := f.invoke(stubOrg, messageStubModule, name, args...)
	if err != nil {
		f.t.Fatalf("%s: %v", name, err)
	}
	return result
}

func (f *messageStubFixture) client(url string) values.BalValue {
	f.t.Helper()
	c := f.call("newClient", url)
	if err, ok := c.(*values.Error); ok {
		f.t.Fatalf("newClient: %s", err.Message)
	}
	return c
}

// messages returns the messages store recorded, as JSON text each.
func (f *messageStubFixture) messages(store values.BalValue) []string {
	f.t.Helper()
	list := f.call("messages", store).(*values.List)
	texts := make([]string, list.Len())
	for i := range list.Len() {
		texts[i] = values.String(list.Get(i), map[uintptr]bool{})
	}
	return texts
}

func bytesOf(text string) *values.List {
	items := make([]values.BalValue, len(text))
	for i := range len(text) {
		items[i] = int64(text[i])
	}
	return list(items...)
}

// noBroker is the URL of a port nothing listens on.
const noBroker = "tcp://127.0.0.1:1"

// TestMessageStubRecordsSends checks the mqtt:Client method map: publish is
// recorded and gets a delivery token, the other methods it covers answer, and
// a call it does not cover fails, all without a broker.
func TestMessageStubRecordsSends(t *testing.T) {
	f := newMessageStubFixture(t)
	c := f.client(noBroker)
	f.begin()
	store := f.native("messageStub", c)
	token := f.call("publish", c, "orders/created", bytesOf(`{"id":"A1","qty":2}`), int64(1), true)
	if got := values.String(token, map[uintptr]bool{}); got != `{"messageId":1,"topic":"orders/created"}` {
		t.Fatalf("token %s, want messageId 1 and the topic", got)
	}
	token = f.call("publish", c, "orders/raw", bytesOf("plain text"), int64(0), false)
	if got := values.String(token, map[uintptr]bool{}); got != `{"messageId":0,"topic":"orders/raw"}` {
		t.Fatalf("token %s, want messageId 0 for QoS 0", got)
	}
	f.call("publish", c, "orders/bin", list(int64(0xff), int64(0xfe)), int64(2), false)
	f.call("publishWithProperties", c, "orders/rpc", bytesOf("[1,2]"), "orders/reply", bytesOf("k"))
	want := []string{
		`{"destination":"orders/created","body":{"id":"A1","qty":2},"properties":{"qos":1,"retained":true}}`,
		`{"destination":"orders/raw","body":"plain text","properties":{"qos":0,"retained":false}}`,
		`{"destination":"orders/bin","body":[255,254],"properties":{"qos":2,"retained":false}}`,
		`{"destination":"orders/rpc","body":[1,2],"properties":{"qos":1,"retained":false,"responseTopic":"orders/reply","correlationData":[107]}}`,
	}
	if got := f.messages(store); !reflect.DeepEqual(got, want) {
		t.Fatalf("messages\n%q\nwant\n%q", got, want)
	}
	if got := f.call("isConnected", c); got != true {
		t.Fatalf("isConnected %v, want true", got)
	}
	if got := f.call("close", c); got != nil {
		t.Fatalf("close %v, want nil", got)
	}
	err, ok := f.call("subscribe", c).(*values.Error)
	const wantErr = `test:messageStub cannot answer 'mqtt:Client->subscribe("orders/#")'; use test:stub for 'mqtt:Client->subscribe'`
	if !ok || err.Message != wantErr {
		t.Fatalf("subscribe gave %v, want %q", err, wantErr)
	}
	calls := values.String(f.native("recordedCalls", c), map[uintptr]bool{})
	for _, call := range []string{`"call":"publish"`, `"call":"isConnected"`, `"call":"close"`, `"call":"subscribe"`} {
		if !strings.Contains(calls, call) {
			t.Errorf("recorded calls %s lack %s", calls, call)
		}
	}
	if failures := f.end(); len(failures) != 1 || failures[0] != wantErr {
		t.Fatalf("failures %q, want the subscribe failure only", failures)
	}
	if got := f.messages(store); len(got) != 4 {
		t.Fatalf("the store holds %d messages after the test, want the 4 it recorded", len(got))
	}

	f.begin()
	result := f.call("publish", c, "orders/created", bytesOf("x"), int64(1), false)
	if err, ok := result.(*values.Error); !ok || !strings.Contains(strings.ToLower(err.Message), "connect") {
		t.Fatalf("got %v after the test ended, want the real client's connection error", result)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
}

// TestMessageStubClientErrors checks that a send the client refuses returns
// its error, records nothing and does not fail the test.
func TestMessageStubClientErrors(t *testing.T) {
	f := newMessageStubFixture(t)
	c := f.client(noBroker)
	f.begin()
	store := f.native("messageStub", c)
	for _, tt := range []struct {
		topic string
		qos   int64
		want  string
	}{
		{"orders", 3, "Invalid QoS value: 3. Allowed values are 0, 1 and 2"},
		{"orders/+", 1, "The topic name MUST NOT contain any wildcard characters (#+)"},
		{"", 1, "Invalid topic length, should be in range[1, 65535]!"},
	} {
		err, ok := f.call("publish", c, tt.topic, bytesOf("x"), tt.qos, false).(*values.Error)
		if !ok || err.Message != tt.want || err.TypeName != "Error" {
			t.Errorf("publish to %q with QoS %d gave %v, want mqtt error %q", tt.topic, tt.qos, err, tt.want)
		}
	}
	if got := f.messages(store); len(got) != 0 {
		t.Fatalf("messages %q, want none", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
}

// TestMessageStubWithRules checks that test:stub rules on the same target are
// tried first: they make a send fail and answer a call the map does not cover.
func TestMessageStubWithRules(t *testing.T) {
	f := newMessageStubFixture(t)
	c := f.client(noBroker)
	f.begin()
	store := f.native("messageStub", c)
	f.stub(c, rule(field("call", "publish"), field("args", list("orders/failing")), field("result", values.NewErrorWithMessage("broker down"))),
		rule(field("call", "subscribe")))
	f.call("publish", c, "orders/ok", bytesOf("1"), int64(1), false)
	if err, ok := f.call("publish", c, "orders/failing", bytesOf("2"), int64(1), false).(*values.Error); !ok || err.Message != "broker down" {
		t.Fatalf("publish answered by the rule gave %v, want its error", err)
	}
	if got := f.call("subscribe", c); got != nil {
		t.Fatalf("subscribe gave %v, want the rule's nil result", got)
	}
	if got := f.messages(store); len(got) != 1 || !strings.Contains(got[0], `"orders/ok"`) {
		t.Fatalf("messages %q, want the send no rule answered", got)
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
}

// TestMessageStubScopes checks that a message stub set at suite level lasts
// the run and that a test's own message stub records in its own store.
func TestMessageStubScopes(t *testing.T) {
	f := newMessageStubFixture(t)
	c := f.client(noBroker)
	suite := f.native("messageStub", f.call("mqttClientClass"))

	f.begin()
	own := f.native("messageStub", c)
	f.call("publish", c, "first", bytesOf("1"), int64(1), false)
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
	f.begin()
	f.call("publish", c, "second", bytesOf("2"), int64(1), false)
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}

	if got := f.messages(own); len(got) != 1 || !strings.Contains(got[0], `"first"`) {
		t.Fatalf("the test's store holds %q, want the first send", got)
	}
	if got := f.messages(suite); len(got) != 1 || !strings.Contains(got[0], `"second"`) {
		t.Fatalf("the suite's store holds %q, want the second send", got)
	}
}

// TestMessageStubConnectionState checks that isConnected answers as the
// client's connection methods leave it: connected at first, not after close
// or disconnect, and again after reconnect.
func TestMessageStubConnectionState(t *testing.T) {
	f := newMessageStubFixture(t)
	c := f.client(noBroker)
	f.begin()
	f.native("messageStub", c)
	for _, step := range []struct {
		method string
		want   bool
	}{
		{"", true},
		{"close", false},
		{"reconnect", true},
		{"disconnect", false},
		{"reconnect", true},
	} {
		if step.method != "" {
			if got := f.call(step.method, c); got != nil {
				t.Fatalf("%s gave %v, want nil", step.method, got)
			}
		}
		if got := f.call("isConnected", c); got != step.want {
			t.Fatalf("isConnected %v after %q, want %v", got, step.method, step.want)
		}
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
}

// messageStubError returns the error a test:messageStub call panics with.
func (f *messageStubFixture) messageStubError(target values.BalValue) string {
	f.t.Helper()
	panicked := panicOf(func() { f.native("messageStub", target) })
	if panicked == nil {
		f.t.Fatal("test:messageStub succeeded, want a panic")
	}
	return panicked.Message
}

// TestMessageStubTwiceInScope checks that a second message stub of the same
// target in the same scope (suite, group, test or execution) fails, while
// message stubs of the target in different scopes each record the sends made
// while theirs is the nearest scope.
func TestMessageStubTwiceInScope(t *testing.T) {
	f := newMessageStubFixture(t)
	c := f.client(noBroker)
	class := f.call("mqttClientClass")
	const twice = " in this scope; use the store it returned"

	suite := f.native("messageStub", class)
	if got := f.messageStubError(class); got != "test:messageStub was already called for the class"+twice {
		t.Fatalf("a second suite message stub of the class failed with %q, want %q", got, twice)
	}
	f.native("internalEnterGroup", "g")
	group := f.native("messageStub", c)
	if got := f.messageStubError(c); got != "test:messageStub was already called for 'mqtt:Client'"+twice {
		t.Fatalf("a second group message stub failed with %q, want %q", got, twice)
	}
	f.native("internalBeginTest", "g")
	f.call("publish", c, "group", bytesOf("1"), int64(1), false)
	test := f.native("messageStub", c)
	if got := f.messageStubError(c); !strings.Contains(got, twice) {
		t.Fatalf("a second test message stub failed with %q, want %q", got, twice)
	}
	f.native("internalBeginExecution")
	first := f.native("messageStub", c)
	if got := f.messageStubError(c); !strings.Contains(got, twice) {
		t.Fatalf("a second execution message stub failed with %q, want %q", got, twice)
	}
	f.call("publish", c, "first", bytesOf("2"), int64(1), false)
	if failures := f.take(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
	f.strings("internalEndExecution")
	f.native("internalBeginExecution")
	second := f.native("messageStub", c)
	f.call("publish", c, "second", bytesOf("3"), int64(1), false)
	f.strings("internalEndExecution")
	f.call("publish", c, "test", bytesOf("4"), int64(1), false)
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures %q", failures)
	}
	f.native("internalEndGroup", "g")
	f.native("internalEnterPhase", "suite")
	f.call("publish", c, "suite", bytesOf("5"), int64(1), false)

	for _, tt := range []struct {
		name  string
		store values.BalValue
		topic string
	}{
		{"suite", suite, `"suite"`},
		{"group", group, `"group"`},
		{"test", test, `"test"`},
		{"first execution", first, `"first"`},
		{"second execution", second, `"second"`},
	} {
		if got := f.messages(tt.store); len(got) != 1 || !strings.Contains(got[0], tt.topic) {
			t.Errorf("the %s store holds %q, want the send to %s", tt.name, got, tt.topic)
		}
	}
}

// TestMessageStubOnOtherClass checks the run-time safety net: a message stub
// whose class target covers a stand-in that is not a supported sender fails
// the call.
func TestMessageStubOnOtherClass(t *testing.T) {
	f := newMessageStubFixture(t)
	svc := f.call("newSvc")
	f.begin()
	f.native("messageStub", f.call("svcClass"))
	const want = "test:messageStub cannot answer calls of 'messagestubnative:Svc'; it answers mqtt:Client calls only"
	if err, ok := f.call("ping", svc).(*values.Error); !ok || err.Message != want {
		t.Fatalf("got %v, want %q", err, want)
	}
	if failures := f.end(); len(failures) != 1 || failures[0] != want {
		t.Fatalf("failures %q", failures)
	}
}

// brokerPublish is a PUBLISH packet the broker received.
type brokerPublish struct {
	topic           string
	payload         []byte
	qos             byte
	retain          bool
	responseTopic   string
	correlationData []byte
}

// publishRecorder records the PUBLISH packets the broker receives.
type publishRecorder struct {
	mochi.HookBase
	received chan brokerPublish
}

func (h *publishRecorder) ID() string { return "publish-recorder" }

func (h *publishRecorder) Provides(b byte) bool { return b == mochi.OnPublish }

func (h *publishRecorder) OnPublish(_ *mochi.Client, pk packets.Packet) (packets.Packet, error) {
	h.received <- brokerPublish{
		topic:           pk.TopicName,
		payload:         bytes.Clone(pk.Payload),
		qos:             pk.FixedHeader.Qos,
		retain:          pk.FixedHeader.Retain,
		responseTopic:   pk.Properties.ResponseTopic,
		correlationData: bytes.Clone(pk.Properties.CorrelationData),
	}
	return pk, nil
}

// startBroker starts an in-process MQTT broker on a loopback port and returns
// its URL and the packets it receives.
func startBroker(t *testing.T) (string, <-chan brokerPublish) {
	t.Helper()
	probe, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no loopback network: %v", err)
	}
	_ = probe.Close()
	server := mochi.New(&mochi.Options{Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	recorder := &publishRecorder{received: make(chan brokerPublish, 16)}
	if err := server.AddHook(new(allowAll), nil); err != nil {
		t.Fatal(err)
	}
	if err := server.AddHook(recorder, nil); err != nil {
		t.Fatal(err)
	}
	listener := listeners.NewTCP(listeners.Config{ID: "tcp", Address: "127.0.0.1:0"})
	if err := server.AddListener(listener); err != nil {
		t.Fatal(err)
	}
	if err := server.Serve(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		done := make(chan struct{})
		go func() {
			_ = server.Close()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
		}
	})
	return "tcp://" + listener.Address(), recorder.received
}

// allowAll admits every client and every publish.
type allowAll struct {
	mochi.HookBase
}

func (h *allowAll) ID() string { return "allow-all" }

func (h *allowAll) Provides(b byte) bool {
	return b == mochi.OnConnectAuthenticate || b == mochi.OnACLCheck
}

func (h *allowAll) OnConnectAuthenticate(*mochi.Client, packets.Packet) bool { return true }

func (h *allowAll) OnACLCheck(*mochi.Client, string, bool) bool { return true }

// sendCase is one publish, made through the real client and through the
// message stub.
type sendCase struct {
	name string
	fn   string
	args []values.BalValue
}

// TestMessageStubConformance compares what the message stub records and
// returns with what the real mqtt:Client sends to a broker and returns: the
// topic, payload, QoS, retain flag and properties of each send, the delivery
// token, and the errors of sends the client refuses.
func TestMessageStubConformance(t *testing.T) {
	url, received := startBroker(t)
	f := newMessageStubFixture(t)
	c := f.client(url)
	cases := []sendCase{
		{"json object, QoS 1", "publish", []values.BalValue{"orders/created", bytesOf(`{"id":"A1","qty":2,"price":9.5}`), int64(1), false}},
		{"json array, retained", "publish", []values.BalValue{"orders/batch", bytesOf(`[{"id":"A1"},{"id":"B2"}]`), int64(1), true}},
		{"text, QoS 0", "publish", []values.BalValue{"orders/note", bytesOf("hello"), int64(0), false}},
		{"numeric text", "publish", []values.BalValue{"sensors/t", bytesOf("21.5"), int64(1), false}},
		{"bytes, QoS 2", "publish", []values.BalValue{"orders/bin", list(int64(0xff), int64(0x00), int64(0x80)), int64(2), false}},
		{"properties", "publishWithProperties", []values.BalValue{"orders/rpc", bytesOf(`{"q":1}`), "orders/reply", bytesOf("corr-1")}},
		{"empty response topic, correlation data", "publishWithProperties", []values.BalValue{"orders/rpc", bytesOf("x"), "", bytesOf("corr-2")}},
		{"empty correlation data", "publishWithProperties", []values.BalValue{"orders/rpc", bytesOf("y"), "orders/reply", bytesOf("")}},
		{"invalid UTF-8 text", "publish", []values.BalValue{"orders/text", list(int64('c'), int64('a'), int64('f'), int64(0xe9)), int64(1), false}},
	}
	var real []brokerPublish
	var realResults []values.BalValue
	f.begin()
	for _, tc := range cases {
		realResults = append(realResults, f.call(tc.fn, append([]values.BalValue{c}, tc.args...)...))
		select {
		case p := <-received:
			real = append(real, p)
		case <-time.After(5 * time.Second):
			t.Fatalf("%s: the broker received nothing", tc.name)
		}
	}
	longTopic := strings.Repeat("t", 65536)
	refused := []values.BalValue{
		f.call("publish", c, "orders/+", bytesOf("x"), int64(1), false),
		f.call("publish", c, "orders", bytesOf("x"), int64(5), false),
		f.call("publish", c, longTopic, bytesOf("x"), int64(1), false),
	}
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures with the real client %q", failures)
	}

	f.begin()
	store := f.native("messageStub", c)
	var stubResults []values.BalValue
	for _, tc := range cases {
		stubResults = append(stubResults, f.call(tc.fn, append([]values.BalValue{c}, tc.args...)...))
	}
	stubRefused := []values.BalValue{
		f.call("publish", c, "orders/+", bytesOf("x"), int64(1), false),
		f.call("publish", c, "orders", bytesOf("x"), int64(5), false),
		f.call("publish", c, longTopic, bytesOf("x"), int64(1), false),
	}
	recorded := f.call("messages", store).(*values.List)
	if failures := f.end(); len(failures) != 0 {
		t.Fatalf("failures with the message stub %q", failures)
	}
	select {
	case p := <-received:
		t.Fatalf("the broker received %+v from a message-stubbed client", p)
	default:
	}

	if recorded.Len() != len(cases) {
		t.Fatalf("recorded %d messages, want %d", recorded.Len(), len(cases))
	}
	for i, tc := range cases {
		assertSameSend(t, tc.name, real[i], recorded.Get(i).(*values.Map))
		realToken, stubToken := realResults[i].(*values.Map), stubResults[i].(*values.Map)
		realTopic, _ := realToken.Get("topic")
		stubTopic, _ := stubToken.Get("topic")
		if realTopic != stubTopic {
			t.Errorf("%s: token topic %v, the real client's %v", tc.name, stubTopic, realTopic)
		}
		realID, _ := realToken.Get("messageId")
		stubID, _ := stubToken.Get("messageId")
		if (realID == int64(0)) != (stubID == int64(0)) {
			t.Errorf("%s: token messageId %v, the real client's %v", tc.name, stubID, realID)
		}
	}
	for i := range refused {
		realErr, ok1 := refused[i].(*values.Error)
		stubErr, ok2 := stubRefused[i].(*values.Error)
		if !ok1 || !ok2 || realErr.Message != stubErr.Message || realErr.TypeName != stubErr.TypeName {
			t.Errorf("refused send %d: stub gave %v, the real client %v", i, stubRefused[i], refused[i])
		}
	}
}

// assertSameSend compares a recorded test:Message with what the broker
// received for the same send.
func assertSameSend(t *testing.T, name string, received brokerPublish, recorded *values.Map) {
	t.Helper()
	if got, _ := recorded.Get("destination"); got != received.topic {
		t.Errorf("%s: destination %v, the broker got topic %q", name, got, received.topic)
	}
	props, _ := recorded.Get("properties")
	properties := props.(*values.Map)
	if got, _ := properties.Get("qos"); got != int64(received.qos) {
		t.Errorf("%s: qos %v, the broker got %d", name, got, received.qos)
	}
	if got, _ := properties.Get("retained"); got != received.retain {
		t.Errorf("%s: retained %v, the broker got %v", name, got, received.retain)
	}
	rt, hasRT := properties.Get("responseTopic")
	if hasRT != (received.responseTopic != "") || (hasRT && rt != received.responseTopic) {
		t.Errorf("%s: responseTopic %v, the broker got %q", name, rt, received.responseTopic)
	}
	cd, hasCD := properties.Get("correlationData")
	if hasCD != (received.correlationData != nil) || (hasCD && !bytes.Equal(cd.(*values.List).ToByteSlice(), received.correlationData)) {
		t.Errorf("%s: correlationData %v, the broker got %v", name, cd, received.correlationData)
	}
	body, _ := recorded.Get("body")
	switch b := body.(type) {
	case string:
		if b != string(received.payload) {
			t.Errorf("%s: body %q, the broker got %q", name, b, received.payload)
		}
	case *values.Map, *values.List:
		if text, err := values.ToJSONByteArray(b); err == nil && jsonEqual(text, received.payload) {
			return
		}
		if list, ok := b.(*values.List); ok && bytes.Equal(list.ToByteSlice(), received.payload) {
			return
		}
		t.Errorf("%s: body %s, the broker got %q", name, values.String(b, map[uintptr]bool{}), received.payload)
	default:
		t.Errorf("%s: body %v of an unexpected kind", name, body)
	}
}

// jsonEqual reports whether a and b are the same JSON document.
func jsonEqual(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	return reflect.DeepEqual(x, y)
}
