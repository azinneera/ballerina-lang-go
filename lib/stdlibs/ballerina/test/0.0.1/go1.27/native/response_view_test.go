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

package native

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/platform/pal"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// fakeResponse answers the payload methods of an http:Response object in a
// test runtime, and counts the calls.
type fakeResponse struct {
	payloads map[string]values.BalValue
	// failures are payload methods whose invocation fails in the runtime.
	failures map[string]error
	calls    map[string]int
}

func (f *fakeResponse) context() *extern.Context {
	dispatch := extern.DispatchHandles{
		LookupObject: func(_ *extern.Context, _ *values.Object, name string) (any, bool) {
			_, ok := f.payloads[name]
			_, fails := f.failures[name]
			return name, ok || fails
		},
		Invoke: func(_ *extern.Context, impl any, _ []values.BalValue) (values.BalValue, error) {
			name := impl.(string)
			f.calls[name]++
			if err, ok := f.failures[name]; ok {
				return nil, err
			}
			return f.payloads[name], nil
		},
	}
	env := extern.InitEnv(pal.Platform{}, semtypes.CreateTypeEnv(), nil, dispatch, extern.MetadataHandles{})
	return extern.CreateContext(env)
}

// newResponse builds an object recognised as an http:Response, with headers
// stored as the http module stores them: a list of values per name.
func newResponse(status int64, headers map[string][]string) *values.Object {
	var entries []values.MapEntry
	for _, name := range slices.Sorted(maps.Keys(headers)) {
		var items []values.BalValue
		for _, v := range headers[name] {
			items = append(items, v)
		}
		entries = append(entries, values.MapEntry{Key: name, Value: list(items...)})
	}
	methodKeys := map[string]string{getTextPayload: responseMethodPrefix + getTextPayload}
	fields := map[string]values.BalValue{statusCodeField: status, headersField: newViewMap(entries)}
	return values.NewObject(semtypes.Object, fields, methodKeys, nil, nil)
}

func TestResponseView(t *testing.T) {
	xmlBody := values.NewXMLText("order")
	bytes := list(int64(1), int64(2))
	payloadError := values.NewErrorWithMessage("malformed payload")
	noContent := values.NewError(semtypes.Error, "no content", nil, noContentError, nil)

	tests := []struct {
		name        string
		contentType string
		payloads    map[string]values.BalValue
		failures    map[string]error
		wantBody    string
		wantCalls   []string
	}{
		{"json", "application/json",
			map[string]values.BalValue{getTextPayload: `{"id":1}`, getJSONPayload: mapping("id", int64(1))},
			nil, `{"id":1}`, []string{getTextPayload, getJSONPayload}},
		{"text", "text/plain", map[string]values.BalValue{getTextPayload: "hello"},
			nil, `"hello"`, []string{getTextPayload}},
		{"xml", "application/xml", map[string]values.BalValue{getTextPayload: "<order/>", getXMLPayload: xmlBody},
			nil, "order", []string{getTextPayload, getXMLPayload}},
		{"binary", "application/octet-stream",
			map[string]values.BalValue{getTextPayload: "\x01\x02", getBinaryPayload: bytes},
			nil, "[1,2]", []string{getTextPayload, getBinaryPayload}},
		{"empty text", "", map[string]values.BalValue{getTextPayload: ""}, nil, "()", []string{getTextPayload}},
		{"no content", "application/json", map[string]values.BalValue{getTextPayload: noContent},
			nil, "()", []string{getTextPayload}},
		{"payload error", "text/plain", map[string]values.BalValue{getTextPayload: payloadError},
			nil, `error("malformed payload")`, []string{getTextPayload}},
		{"payload method fails", "application/json", map[string]values.BalValue{getTextPayload: "{"},
			map[string]error{getJSONPayload: errors.New("invalid JSON")},
			`error("invalid JSON")`, []string{getTextPayload, getJSONPayload}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeResponse{payloads: tt.payloads, failures: tt.failures, calls: map[string]int{}}
			headers := map[string][]string{"X-Trace": {"a", "b"}}
			if tt.contentType != "" {
				headers["Content-Type"] = []string{tt.contentType}
			}
			obj := newResponse(201, headers)
			if !isResponse(obj) {
				t.Fatal("object not recognised as an http:Response")
			}
			view := responseView(fake.context(), obj)
			status, _ := view.Get(viewStatus)
			if status != int64(201) {
				t.Errorf("status = %v, want 201", status)
			}
			viewedHeaders, _ := view.Get(viewHeaders)
			wantHeaders := `{"x-trace":["a","b"]}`
			if tt.contentType != "" {
				wantHeaders = `{"content-type":"` + tt.contentType + `","x-trace":["a","b"]}`
			}
			if got := values.BalString(viewedHeaders, map[uintptr]bool{}); got != wantHeaders {
				t.Errorf("headers = %s, want %s", got, wantHeaders)
			}
			body, _ := view.Get(viewBody)
			if got := values.BalString(body, map[uintptr]bool{}); got != tt.wantBody {
				t.Errorf("body = %s, want %s", got, tt.wantBody)
			}
			for _, name := range tt.wantCalls {
				if fake.calls[name] != 1 {
					t.Errorf("%s called %d times, want 1", name, fake.calls[name])
				}
			}
			if len(fake.calls) != len(tt.wantCalls) {
				t.Errorf("payload calls = %v, want %v", fake.calls, tt.wantCalls)
			}
		})
	}
}

func TestIsResponseRejectsOtherObjects(t *testing.T) {
	obj := values.NewObject(semtypes.Object, nil,
		map[string]string{getTextPayload: "ballerina/mime:Entity." + getTextPayload}, nil, nil)
	if isResponse(obj) {
		t.Fatal("an object of another class is recognised as an http:Response")
	}
}

// TestMatchFailureReadsResponseOnce checks that one assertion reads a
// response's payload once, although it compares and renders it.
func TestMatchFailureReadsResponseOnce(t *testing.T) {
	fake := &fakeResponse{
		payloads: map[string]values.BalValue{getTextPayload: `{"id":1}`, getJSONPayload: mapping("id", int64(1))},
		calls:    map[string]int{},
	}
	res := newResponse(404, map[string][]string{"Content-Type": {"application/json"}})
	table := &matcherTable{}
	expected := mapping("status", int64(200), "body", mapping("id", int64(2)))
	failure, err := table.matchFailure(fake.context(), []values.BalValue{list(res, res), list(expected, expected), "m"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(failure.(string), `"status": 404`) {
		t.Errorf("failure does not show the response's view:\n%s", failure)
	}
	if fake.calls[getTextPayload] != 1 || fake.calls[getJSONPayload] != 1 {
		t.Errorf("payload calls = %v, want one each", fake.calls)
	}
}
