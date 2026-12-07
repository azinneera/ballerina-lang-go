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
	"fmt"
	"maps"
	"net/url"
	"slices"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/decimal"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// The HTTP stub knows http:Client by its class key and its methods by their
// parameter names. It does not import the http module: it reads requests
// and builds results with its own copy of the client's rules (httpbinding.go),
// which the conformance test compares with the real client.
const (
	httpClientClass = "ballerina/http:Client"
	// requestMethodField is the http:Request field holding the method, which
	// forward sends.
	requestMethodField = "method"
	getHeaderNames     = "getHeaderNames"
	getHeaders         = "getHeaders"
)

// Parameters of the http:Client methods.
const (
	paramPath       = "path"
	paramHTTPVerb   = "httpVerb"
	paramMessage    = "message"
	paramRequest    = "request"
	paramHeaders    = "headers"
	paramMediaType  = "mediaType"
	paramTargetType = "targetType"
)

// methodForward is the remote method of http:Client that sends the method of
// its request.
const methodForward = "forward"

// Fields of test:HttpRule and test:HttpReply that are not in test:StubRule.
const (
	ruleHeaders         = "headers"
	rulePayload         = "payload"
	ruleStatus          = "status"
	ruleBody            = "body"
	ruleResponseHeaders = "responseHeaders"
	ruleFailure         = "failure"
	ruleReplies         = "replies"
	replyHeaders        = "headers"
	// defaultStatus is the status of a rule that names none.
	defaultStatus int64 = 200
)

// httpCall is a call on an http:Client stand-in as HTTP rules see it: the
// request it sends.
type httpCall struct {
	target string
	// verb is the lower-case HTTP method.
	verb string
	// path holds the path segments as strings.
	path  []values.BalValue
	query []values.MapEntry
	// headers are the request's headers with lower-case names, including
	// content-type: a header sent once as a string, a repeated one as a list.
	headers *values.Map
	// payload is the request body as data; hasPayload is true when the
	// method takes a message.
	payload    values.BalValue
	hasPayload bool
	// targetType is the typedesc the call binds the response to; nil for
	// head.
	targetType *values.TypeDesc
}

// newHTTPCall reads the request call sends from its arguments, named by the
// method's parameters.
func newHTTPCall(ctx *extern.Context, s *standIn, call *extern.Call) (*httpCall, error) {
	v := &httpCall{target: s.name}
	if call.Accessor != "" {
		v.verb = call.Accessor
		v.path = make([]values.BalValue, len(call.Path))
		for i, seg := range call.Path {
			v.path[i] = values.String(seg, map[uintptr]bool{})
		}
	} else {
		v.verb = call.Name
	}
	args, err := bindArgs(ctx, s, call)
	if err != nil {
		return nil, err
	}
	var message, headers, mediaType values.BalValue
	for _, arg := range args {
		switch {
		case arg.param.IncludedRecord:
			if v.query, err = queryEntries(clientQuery(arg.value.(*values.Map))); err != nil {
				return nil, err
			}
		case arg.param.Name == paramPath:
			path, ok := arg.value.(string)
			if !ok {
				return nil, argMismatch(arg, "a string")
			}
			if err := v.parseRemotePath(path); err != nil {
				return nil, err
			}
		case arg.param.Name == paramHTTPVerb:
			verb, ok := arg.value.(string)
			if !ok {
				return nil, argMismatch(arg, "a string")
			}
			v.verb = verb
		case arg.param.Name == paramMessage, arg.param.Name == paramRequest:
			message, v.hasPayload = arg.value, true
		case arg.param.Name == paramHeaders:
			headers = arg.value
		case arg.param.Name == paramMediaType:
			mediaType = arg.value
		case arg.param.Name == paramTargetType:
			targetType, ok := arg.value.(*values.TypeDesc)
			if !ok {
				return nil, argMismatch(arg, "a typedesc")
			}
			v.targetType = targetType
		default:
			return nil, fmt.Errorf("test:httpStub does not know parameter '%s' of http:Client", arg.param.Name)
		}
	}
	if call.Name == methodForward {
		verb, err := forwardedMethod(message)
		if err != nil {
			return nil, err
		}
		v.verb = verb
	}
	v.verb = strings.ToLower(v.verb)
	v.headers, v.payload, err = requestData(ctx, s.mocking.bodyTypes.get(ctx), message, headers, mediaType)
	return v, err
}

// argMismatch is the error for an argument that is not of the kind its
// parameter of http:Client takes.
func argMismatch(arg boundArg, kind string) error {
	return fmt.Errorf("its argument for parameter '%s' is not %s", arg.param.Name, kind)
}

// forwardedMethod returns the method of the http:Request forward sends.
func forwardedMethod(message values.BalValue) (string, error) {
	req, ok := message.(*values.Object)
	if !ok {
		return "", errors.New("its request is not an http:Request")
	}
	method, _ := req.Get(requestMethodField)
	verb, ok := method.(string)
	if !ok {
		return "", errors.New("its request has no method")
	}
	return verb, nil
}

// requestData returns the headers and the body, as data, of the request a
// client call with message, headers and mediaType sends. As the client does:
// the headers of an http:Request message come first; a header argument given
// as a string replaces them, one given as a list adds to them; the content
// type is mediaType when given, else the last content-type header, else
// inferred from the message. A value message is its own body as data; an
// http:Request's body is read through its payload methods by content type.
func requestData(ctx *extern.Context, types *httpTypes, message, headers, mediaType values.BalValue) (*values.Map, values.BalValue, error) {
	wire := make(map[string][]string)
	req, isRequest := message.(*values.Object)
	if isRequest {
		if err := requestHeaders(ctx, req, wire); err != nil {
			return nil, nil, err
		}
	}
	if m, ok := headers.(*values.Map); ok {
		mergeHeaders(wire, m)
	}
	contentType := lastValue(wire[contentTypeHeader])
	if mt, ok := mediaType.(string); ok && mt != "" {
		contentType = mt
	}
	if contentType == "" && message != nil && !isRequest {
		contentType = defaultContentType(ctx, types, message)
	}
	if contentType != "" {
		wire[contentTypeHeader] = []string{contentType}
	}
	payload := message
	if isRequest {
		payload = bodyView(ctx, req, contentType)
	}
	return headerData(wire), payload, nil
}

// requestHeaders adds the headers of the http:Request req to wire, read
// through its header methods.
func requestHeaders(ctx *extern.Context, req *values.Object, wire map[string][]string) error {
	names, err := invokeMethod(ctx, req, getHeaderNames)
	if err != nil {
		return err
	}
	list := names.(*values.List)
	for i := range list.Len() {
		name := list.Get(i).(string)
		vals, err := invokeMethod(ctx, req, getHeaders, name)
		if err != nil {
			return err
		}
		wire[strings.ToLower(name)] = stringList(vals.(*values.List))
	}
	return nil
}

// invokeMethod calls the plain method name of obj with args.
func invokeMethod(ctx *extern.Context, obj *values.Object, name string, args ...values.BalValue) (values.BalValue, error) {
	result, err := ctx.InvokeMethodDirect(obj, name, args)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", name, err)
	}
	if e, ok := result.(*values.Error); ok {
		return nil, fmt.Errorf("%s: %s", name, e.Message)
	}
	return result, nil
}

// mergeHeaders adds a header argument (map<string|string[]>) to wire as the
// client does: names in lower case, a string replacing the values, a list
// adding to them.
func mergeHeaders(wire map[string][]string, headers *values.Map) {
	for _, key := range headers.Keys() {
		name := strings.ToLower(key)
		value, _ := headers.Get(key)
		switch v := value.(type) {
		case string:
			wire[name] = []string{v}
		case *values.List:
			wire[name] = append(slices.Clone(wire[name]), stringList(v)...)
		}
	}
}

func stringList(list *values.List) []string {
	strs := make([]string, list.Len())
	for i := range list.Len() {
		strs[i], _ = list.Get(i).(string)
	}
	return strs
}

func lastValue(vals []string) string {
	if len(vals) == 0 {
		return ""
	}
	return vals[len(vals)-1]
}

// headerData returns wire headers as data in name order: a header sent once
// as a string, a repeated one as a list.
func headerData(wire map[string][]string) *values.Map {
	var entries []values.MapEntry
	for _, name := range slices.Sorted(maps.Keys(wire)) {
		vals := wire[name]
		var value values.BalValue = vals[0]
		if len(vals) != 1 {
			items := make([]values.BalValue, len(vals))
			for i, s := range vals {
				items[i] = s
			}
			value = newViewList(items)
		}
		entries = append(entries, values.MapEntry{Key: name, Value: value})
	}
	return newViewMap(entries)
}

// parseRemotePath reads the path argument of a remote method: its segments
// and its query.
func (v *httpCall) parseRemotePath(raw string) error {
	path, rawQuery, _ := strings.Cut(raw, "?")
	if trimmed := strings.Trim(path, "/"); trimmed != "" {
		for _, seg := range strings.Split(trimmed, "/") {
			decoded, err := url.PathUnescape(seg)
			if err != nil {
				return fmt.Errorf("its path cannot be read: %w", err)
			}
			v.path = append(v.path, decoded)
		}
	}
	query, err := queryEntries(rawQuery)
	if err != nil {
		return err
	}
	v.query = query
	return nil
}

// clientQuery is the query string the client sends for the query arguments
// of a resource call (http_native.go, queryParamString and
// queryParamValueString): each value in its string form, a list as one
// value of comma-separated members.
func clientQuery(params *values.Map) string {
	pairs := make([]string, 0, params.Len())
	for _, key := range params.Keys() {
		value, _ := params.Get(key)
		var text string
		if list, ok := value.(*values.List); ok {
			members := make([]string, list.Len())
			for i := range list.Len() {
				members[i] = url.QueryEscape(values.String(list.Get(i), nil))
			}
			text = strings.Join(members, ",")
		} else {
			text = url.QueryEscape(values.String(value, nil))
		}
		pairs = append(pairs, url.QueryEscape(key)+"="+text)
	}
	return strings.Join(pairs, "&")
}

// queryEntries reads a query string as a server does, in name order: a
// parameter sent once as a string, a repeated one as a list of strings.
func queryEntries(rawQuery string) ([]values.MapEntry, error) {
	query, err := url.ParseQuery(rawQuery)
	if err != nil {
		return nil, fmt.Errorf("its query cannot be read: %w", err)
	}
	entries := make([]values.MapEntry, 0, len(query))
	for _, name := range slices.Sorted(maps.Keys(query)) {
		vals := query[name]
		if len(vals) == 1 {
			entries = append(entries, values.MapEntry{Key: name, Value: vals[0]})
			continue
		}
		items := make([]values.BalValue, len(vals))
		for i, s := range vals {
			items[i] = s
		}
		entries = append(entries, values.MapEntry{Key: name, Value: newViewList(items)})
	}
	return entries, nil
}

// queryText is the query part of a rule with its values in the text form
// they are sent in, as the call's query holds them: a boolean or a number
// in its string form, a list member by member. Matchers and strings stay as
// they are.
func queryText(want values.BalValue) values.BalValue {
	switch w := want.(type) {
	case *values.Map:
		entries := make([]values.MapEntry, 0, w.Len())
		for _, key := range w.Keys() {
			value, _ := w.Get(key)
			entries = append(entries, values.MapEntry{Key: key, Value: queryText(value)})
		}
		return newViewMap(entries)
	case *values.List:
		items := make([]values.BalValue, w.Len())
		for i := range w.Len() {
			items[i] = queryText(w.Get(i))
		}
		return newViewList(items)
	case bool, int64, float64, *decimal.Decimal:
		return values.String(w, nil)
	}
	return want
}

// pathWithQuery shows the path and the query, e.g. "/v1/flights?from=CMB".
func (v *httpCall) pathWithQuery() string {
	text := pathText(v.path)
	if len(v.query) == 0 {
		return text
	}
	params := make([]string, len(v.query))
	for i, e := range v.query {
		params[i] = e.Key + "=" + values.String(e.Value, map[uintptr]bool{})
	}
	return text + "?" + strings.Join(params, "&")
}

// describe shows the call as a failure message does, e.g.
// `http:Client payments->post /v1/charges  {"amount":10}`.
func (v *httpCall) describe(r *renderer) string {
	text := v.target + "->" + v.verb + " " + v.pathWithQuery()
	if v.hasPayload && v.payload != nil {
		text += "  " + r.compact(v.payload)
	}
	return text
}

// record returns the call in the shape of HTTP rules:
// {get: "/v1/orders/ABC123", query: {...}, headers: {...}, payload: ...}.
func (v *httpCall) record(ctx *extern.Context) *values.Map {
	entries := []values.MapEntry{{Key: v.verb, Value: pathText(v.path)}}
	if len(v.query) > 0 {
		query := make([]values.MapEntry, len(v.query))
		for i, e := range v.query {
			query[i] = values.MapEntry{Key: e.Key, Value: toAnydata(ctx, e.Value)}
		}
		entries = append(entries, values.MapEntry{Key: ruleQuery, Value: newViewMap(query)})
	}
	if v.headers.Len() > 0 {
		entries = append(entries, values.MapEntry{Key: ruleHeaders, Value: v.headers})
	}
	if v.hasPayload {
		entries = append(entries, values.MapEntry{Key: rulePayload, Value: toAnydata(ctx, v.payload)})
	}
	return newViewMap(entries)
}

// compareRule adds to c every way the call differs from the request parts of
// rule; parts the rule leaves out are not compared. Path parameters bind the
// segments as strings, as the request sends them.
func (v *httpCall) compareRule(c *comparison, rule *values.Map) {
	var bound []values.MapEntry
	for _, verb := range accessors {
		template, ok := rule.Get(verb)
		if !ok {
			continue
		}
		path := rootPath + "." + verb
		if verb != v.verb {
			c.add(path, c.compact(template), c.compact(v.verb+" "+pathText(v.path)))
			continue
		}
		var matched bool
		bound, matched = matchTemplate(template.(string), v.path)
		if !matched {
			c.add(path, c.compact(template), c.compact(pathText(v.path)))
		}
	}
	if want, ok := rule.Get(rulePath); ok {
		c.compare(newViewMap(bound), want, rootPath+"."+rulePath)
	}
	if want, ok := rule.Get(ruleQuery); ok {
		c.compare(newViewMap(v.query), queryText(want), rootPath+"."+ruleQuery)
	}
	if want, ok := rule.Get(ruleHeaders); ok {
		c.compare(v.headers, want, rootPath+"."+ruleHeaders)
	}
	if want, ok := rule.Get(rulePayload); ok {
		c.compare(v.payload, want, rootPath+"."+rulePayload)
	}
}

// answerHTTP answers call from rule's next reply as the client would: a
// failure as a transport error (the client's are plain errors with the
// transport's message), otherwise the response converted to what the call
// asks for.
func (m *mocking) answerHTTP(ctx *extern.Context, view *httpCall, call *extern.Call, rule *stubRule) (values.BalValue, bool) {
	m.mu.Lock()
	n := rule.calls
	rule.calls++
	m.mu.Unlock()
	reply, headersField := rule.spec, ruleResponseHeaders
	if replies, ok := rule.spec.Get(ruleReplies); ok {
		list := replies.(*values.List)
		if list.Len() == 0 {
			return m.failHTTP(ctx, call, "stub rule "+newRenderer(ctx).literal(rule.spec)+" has no replies")
		}
		reply, headersField = list.Get(min(n, list.Len()-1)).(*values.Map), replyHeaders
	}
	if failure, ok := reply.Get(ruleFailure); ok && failure != nil {
		return values.NewErrorWithMessage(failure.(string)), true
	}
	resp := stubResponse{status: defaultStatus, headers: make(map[string][]string)}
	if s, ok := reply.Get(ruleStatus); ok {
		resp.status = s.(int64)
	}
	resp.body, _ = reply.Get(ruleBody)
	if headers, ok := reply.Get(headersField); ok {
		mergeHeaders(resp.headers, headers.(*values.Map))
	}
	result, err := m.clientResult(ctx, resp, view.targetType, call.ExpectedType)
	if err != nil {
		return m.failHTTP(ctx, call, fmt.Sprintf("stub reply for %s cannot be given: %s", view.describe(newRenderer(ctx)), err))
	}
	return result, true
}

// failHTTP fails the test with msg and gives the call the error.
func (m *mocking) failHTTP(ctx *extern.Context, call *extern.Call, msg string) (values.BalValue, bool) {
	failed := values.NewErrorWithMessage(msg)
	m.fail(msg, failed)
	return failCall(ctx.TypeCtx(), call.ExpectedType, failed)
}
