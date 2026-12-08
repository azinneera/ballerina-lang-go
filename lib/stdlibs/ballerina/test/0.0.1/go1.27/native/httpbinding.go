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

// This file is the HTTP stub's copy of what http:Client does with a response:
// it turns a stub reply into the value a real call returns for the same
// response. Each rule names the place in the http module's client natives it
// copies (lib/stdlibs/ballerina/http/.../native), so drift is easy to check;
// TestHTTPStubConformance in httpstub_test.go compares the two against a
// local server, through Ballerina code only.

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// Media types by which the client picks how to read a body; the patterns are
// the client's (client_binding.go, the variables at its top).
var (
	jsonMediaType  = regexp.MustCompile(`^(application|text)/(.*[.+-]|)json$`)
	xmlMediaType   = regexp.MustCompile(`^(application|text)/(.*[.+-]|)xml$`)
	textMediaType  = regexp.MustCompile(`^(text)/(.*[.+-]|)plain$`)
	octetMediaType = regexp.MustCompile(`^(application)/(.*[.+-]|)octet-stream$`)
	formMediaType  = regexp.MustCompile(`^(application)/(.*[.+-]|)x-www-form-urlencoded$`)
)

// Default content types of a body, by its type, as the client sends a value
// message and a service sends a returned value (payload_binding.go,
// outboundPayload).
const (
	textPlain        = "text/plain"
	applicationXML   = "application/xml"
	applicationOctet = "application/octet-stream"
	applicationJSON  = "application/json"
)

// http:Response, built by its class and filled through its own methods.
const (
	httpResponseClass = "ballerina/http:Response"
	reasonPhraseField = "reasonPhrase"
	addHeader         = "addHeader"
	setTextPayload    = "setTextPayload"
	setXMLPayload     = "setXmlPayload"
	setBinaryPayload  = "setBinaryPayload"
	setJSONPayload    = "setJsonPayload"
)

// Error type names and detail fields the client gives status and binding
// errors (client_binding.go, statusCodeError and payloadBindingError).
const (
	clientRequestError        = "ClientRequestError"
	remoteServerError         = "RemoteServerError"
	payloadBindingClientError = "PayloadBindingClientError"
	detailStatusCode          = "statusCode"
	detailHeaders             = "headers"
	detailBody                = "body"
)

// stubResponse is a stub reply as a server response.
type stubResponse struct {
	status  int64
	headers map[string][]string
	body    values.BalValue
}

// httpTypes are the types the client reads bodies as.
type httpTypes struct {
	byteArray semtypes.SemType
	stringMap semtypes.SemType
	json      semtypes.SemType
}

// bodyTypes defines the httpTypes of a runtime once.
type bodyTypes struct {
	once  sync.Once
	types httpTypes
}

// get returns the httpTypes, defining them in the type environment of ctx on
// the first call.
func (b *bodyTypes) get(ctx *extern.Context) *httpTypes {
	b.once.Do(func() {
		env := ctx.TypeEnv()
		byteArray := semtypes.NewListDefinition()
		stringMap := semtypes.NewMappingDefinition()
		b.types = httpTypes{
			byteArray: byteArray.Define(env, nil, semtypes.ListRest(semtypes.Byte)),
			stringMap: stringMap.Define(env, nil, semtypes.String),
			json:      semtypes.CreateJSON(ctx.TypeCtx()),
		}
	})
	return &b.types
}

// defaultContentType is the content type a body is sent with when none is
// given (payload_binding.go, outboundPayload).
func defaultContentType(ctx *extern.Context, types *httpTypes, body values.BalValue) string {
	switch body.(type) {
	case string:
		return textPlain
	case values.XMLValue:
		return applicationXML
	}
	if belongsTo(ctx.TypeCtx(), body, types.byteArray) {
		return applicationOctet
	}
	return applicationJSON
}

// baseMediaType is the content type without parameters, in lower case, as the
// client matches it (client_binding.go, baseContentType).
func baseMediaType(contentType string) string {
	base, _, _ := strings.Cut(contentType, ";")
	return strings.ToLower(strings.TrimSpace(base))
}

// clientResult returns what a client call returns for resp (client_binding.go,
// bindResponse): the response itself when the target type admits an object
// (or the call has no target type, as head), the client's error for a 4xx or
// 5xx status, otherwise the body bound to the target type. expected is the
// call site's type, for head. A reply that no server could send, such as a
// map body with a text content type, is a Go error.
func (m *mocking) clientResult(ctx *extern.Context, resp stubResponse, target *values.TypeDesc, expected semtypes.SemType) (values.BalValue, error) {
	tc := ctx.TypeCtx()
	types := m.bodyTypes.get(ctx)
	contentType := lastValue(resp.headers[contentTypeHeader])
	if resp.body != nil && contentType == "" {
		contentType = defaultContentType(ctx, types, resp.body)
		resp.headers[contentTypeHeader] = []string{contentType}
	}
	if target == nil {
		return buildResponse(ctx, types, resp, semtypes.Intersect(expected, semtypes.Object), contentType)
	}
	ty := target.Constraint()
	if responseTy := semtypes.Intersect(ty, semtypes.Object); !semtypes.IsEmpty(tc, responseTy) {
		return buildResponse(ctx, types, resp, responseTy, contentType)
	}
	if resp.status >= 400 && resp.status <= 599 {
		return statusError(ctx, types, resp, baseMediaType(contentType))
	}
	return bindBody(ctx, types, resp.body, ty, baseMediaType(contentType))
}

// buildResponse builds the http:Response of type ty a real call returns:
// status, reason phrase, headers and body, set through its own methods.
func buildResponse(ctx *extern.Context, types *httpTypes, resp stubResponse, ty semtypes.SemType, contentType string) (values.BalValue, error) {
	obj, ok := ctx.NewObject(httpResponseClass, ty)
	if !ok {
		return nil, fmt.Errorf("class '%s' is not registered", httpResponseClass)
	}
	if _, err := invokeMethod(ctx, obj, initMethod); err != nil {
		return nil, err
	}
	obj.Put(statusCodeField, resp.status)
	obj.Put(reasonPhraseField, reasonPhrase(resp.status))
	for _, name := range slices.Sorted(maps.Keys(resp.headers)) {
		for _, v := range resp.headers[name] {
			if _, err := invokeMethod(ctx, obj, addHeader, name, v); err != nil {
				return nil, err
			}
		}
	}
	if resp.body == nil {
		return obj, nil
	}
	setter, payload := setJSONPayload, resp.body
	switch body := resp.body.(type) {
	case string:
		setter = setTextPayload
	case values.XMLValue:
		setter = setXMLPayload
	default:
		if belongsTo(ctx.TypeCtx(), body, types.byteArray) {
			setter = setBinaryPayload
		} else {
			converted, err := values.CloneWithType(ctx.TypeCtx(), body, types.json)
			if err != nil {
				return nil, fmt.Errorf("its body is not JSON: %s", err.Message)
			}
			payload = converted
		}
	}
	if _, err := invokeMethod(ctx, obj, setter, payload, contentType); err != nil {
		return nil, err
	}
	return obj, nil
}

// reasonPhrase is the client's message for a status (client_binding.go,
// reasonPhrase): the registered phrase, else "status code N".
func reasonPhrase(status int64) string {
	if phrase := http.StatusText(int(status)); phrase != "" {
		return phrase
	}
	return "status code " + strconv.FormatInt(status, 10)
}

// statusError is the client's error for a 4xx or 5xx response
// (client_binding.go, statusCodeError): the reason phrase as message,
// ClientRequestError or RemoteServerError, and the status, headers (each a
// list of values) and body (read by content type) as detail.
func statusError(ctx *extern.Context, types *httpTypes, resp stubResponse, mediaType string) (values.BalValue, error) {
	var body values.BalValue
	if resp.body != nil {
		var err error
		if body, err = bodyAs(ctx, types, resp.body, mediaType); err != nil {
			return nil, err
		}
	}
	headers := make([]values.MapEntry, 0, len(resp.headers))
	for _, name := range slices.Sorted(maps.Keys(resp.headers)) {
		items := make([]values.BalValue, len(resp.headers[name]))
		for i, v := range resp.headers[name] {
			items[i] = v
		}
		headers = append(headers, values.MapEntry{Key: name, Value: newViewList(items)})
	}
	detail := newViewMap([]values.MapEntry{
		{Key: detailStatusCode, Value: resp.status},
		{Key: detailHeaders, Value: newViewMap(headers)},
		{Key: detailBody, Value: body},
	})
	typeName := clientRequestError
	if resp.status >= 500 {
		typeName = remoteServerError
	}
	return values.NewError(semtypes.Error, reasonPhrase(resp.status), nil, typeName, detail), nil
}

// bodyAs is body as the client reads a body of mediaType (client_binding.go,
// statusErrorPayload): JSON, XML, bytes for octet-stream, text otherwise.
func bodyAs(ctx *extern.Context, types *httpTypes, body values.BalValue, mediaType string) (values.BalValue, error) {
	switch {
	case jsonMediaType.MatchString(mediaType):
		return jsonBody(ctx, types, body)
	case xmlMediaType.MatchString(mediaType):
		return xmlBody(body, mediaType)
	case octetMediaType.MatchString(mediaType):
		return bytesBody(ctx, types, body, mediaType)
	default:
		return textBody(body, mediaType)
	}
}

// bindBody binds a 2xx (or other non-error) body to target as the client
// does (client_binding.go, performDataBinding and the builders after it): ()
// for a nil target or an empty body a nilable target admits; then by media
// type, or by the target type when the media type is absent or unknown.
func bindBody(ctx *extern.Context, types *httpTypes, body values.BalValue, target semtypes.SemType, mediaType string) (values.BalValue, error) {
	tc := ctx.TypeCtx()
	if semtypes.IsSubtype(tc, target, semtypes.Nil) {
		return nil, nil
	}
	if body == nil && admitsType(tc, target, semtypes.Nil) {
		return nil, nil
	}
	switch {
	case xmlMediaType.MatchString(mediaType):
		if semtypes.IsEmpty(tc, semtypes.Intersect(target, semtypes.XML)) {
			return incompatibleTarget(tc, target, mediaType), nil
		}
		return bindAs(ctx, target, semtypes.XML, func() (values.BalValue, error) { return xmlBody(body, mediaType) })
	case textMediaType.MatchString(mediaType):
		switch {
		case narrowsTo(tc, target, semtypes.String), admitsType(tc, target, semtypes.String):
			return bindAs(ctx, target, semtypes.String, func() (values.BalValue, error) { return textBody(body, mediaType) })
		case narrowsTo(tc, target, types.byteArray), admitsType(tc, target, types.byteArray):
			return bindAs(ctx, target, types.byteArray, func() (values.BalValue, error) { return bytesBody(ctx, types, body, mediaType) })
		}
		return incompatibleTarget(tc, target, mediaType), nil
	case formMediaType.MatchString(mediaType):
		switch {
		case narrowsTo(tc, target, types.stringMap), admitsType(tc, target, types.stringMap):
			return bindAs(ctx, target, types.stringMap, func() (values.BalValue, error) { return formBody(ctx, types, body, mediaType) })
		case narrowsTo(tc, target, semtypes.String), admitsType(tc, target, semtypes.String):
			return bindAs(ctx, target, semtypes.String, func() (values.BalValue, error) { return textBody(body, mediaType) })
		}
		return incompatibleTarget(tc, target, mediaType), nil
	case octetMediaType.MatchString(mediaType):
		if narrowsTo(tc, target, types.byteArray) || admitsType(tc, target, types.byteArray) {
			return bindAs(ctx, target, types.byteArray, func() (values.BalValue, error) { return bytesBody(ctx, types, body, mediaType) })
		}
		return incompatibleTarget(tc, target, mediaType), nil
	case jsonMediaType.MatchString(mediaType):
		return bindJSON(ctx, types, body, target)
	}
	// No usable content type: by the target type (client_binding.go,
	// builderFromType).
	switch {
	case narrowsTo(tc, target, semtypes.String):
		return bindAs(ctx, target, semtypes.String, func() (values.BalValue, error) { return textBody(body, mediaType) })
	case narrowsTo(tc, target, semtypes.XML):
		return bindAs(ctx, target, semtypes.XML, func() (values.BalValue, error) { return xmlBody(body, mediaType) })
	case narrowsTo(tc, target, types.byteArray):
		return bindAs(ctx, target, types.byteArray, func() (values.BalValue, error) { return bytesBody(ctx, types, body, mediaType) })
	}
	return bindJSON(ctx, types, body, target)
}

// bindAs reads the body with read, as the builder type builderTy, and
// converts it to target unless target admits builderTy (client_binding.go,
// bindAtTarget).
func bindAs(ctx *extern.Context, target, builderTy semtypes.SemType, read func() (values.BalValue, error)) (values.BalValue, error) {
	payload, err := read()
	if err != nil {
		return nil, err
	}
	tc := ctx.TypeCtx()
	if admitsType(tc, target, builderTy) {
		return payload, nil
	}
	bound, convErr := values.CloneWithType(tc, payload, target)
	if convErr != nil {
		return payloadBindingError(convErr), nil
	}
	return bound, nil
}

// bindJSON reads the body as JSON and converts it to target
// (client_binding.go, jsonPayloadBuilder). An empty body fails to parse, with
// the message the client's JSON decoder gives.
func bindJSON(ctx *extern.Context, types *httpTypes, body values.BalValue, target semtypes.SemType) (values.BalValue, error) {
	if body == nil {
		return values.NewErrorWithMessage("failed to parse JSON payload: EOF"), nil
	}
	payload, err := jsonBody(ctx, types, body)
	if err != nil {
		return nil, err
	}
	bound, convErr := values.CloneWithType(ctx.TypeCtx(), payload, target)
	if convErr != nil {
		return payloadBindingError(convErr), nil
	}
	return bound, nil
}

// payloadBindingError is the client's binding error (client_binding.go,
// payloadBindingError).
func payloadBindingError(cause *values.Error) *values.Error {
	return values.NewError(semtypes.Error, "Payload binding failed: "+cause.Message, cause, payloadBindingClientError, nil)
}

// incompatibleTarget is the client's error for a target its media type cannot
// fill (client_binding.go, incompatibleTargetError).
func incompatibleTarget(tc semtypes.Context, target semtypes.SemType, mediaType string) *values.Error {
	message := "incompatible '" + semtypes.ToString(tc, target) + "' found for '" + mediaType + "' mime type"
	return values.NewError(semtypes.Error, message, nil, payloadBindingClientError, nil)
}

// narrowsTo reports whether target, without (), fits builderTy
// (client_binding.go, narrowsTo).
func narrowsTo(tc semtypes.Context, target, builderTy semtypes.SemType) bool {
	bare := semtypes.Diff(target, semtypes.Nil)
	return !semtypes.IsEmpty(tc, bare) && semtypes.IsSubtype(tc, bare, builderTy)
}

// admitsType reports whether target admits every member value
// (client_binding.go, admits).
func admitsType(tc semtypes.Context, target, member semtypes.SemType) bool {
	return semtypes.IsSubtype(tc, member, target)
}

// The body readers below take the stub's body, which is data, as a server
// would send it with the content type: a body that does not fit the content
// type (a map sent as text, say) is an error of the stub rule.

func misfit(body values.BalValue, mediaType string) error {
	return fmt.Errorf("a %T body cannot be sent as '%s'", body, mediaType)
}

func jsonBody(ctx *extern.Context, types *httpTypes, body values.BalValue) (values.BalValue, error) {
	if _, isString := body.(string); isString {
		return nil, misfit(body, applicationJSON)
	}
	converted, err := values.CloneWithType(ctx.TypeCtx(), body, types.json)
	if err != nil {
		return nil, fmt.Errorf("its body is not JSON: %s", err.Message)
	}
	return converted, nil
}

func textBody(body values.BalValue, mediaType string) (values.BalValue, error) {
	switch b := body.(type) {
	case nil:
		return "", nil
	case string:
		return b, nil
	}
	return nil, misfit(body, mediaType)
}

func xmlBody(body values.BalValue, mediaType string) (values.BalValue, error) {
	if x, ok := body.(values.XMLValue); ok {
		return x, nil
	}
	return nil, misfit(body, mediaType)
}

func bytesBody(ctx *extern.Context, types *httpTypes, body values.BalValue, mediaType string) (values.BalValue, error) {
	var items []values.BalValue
	switch b := body.(type) {
	case nil:
	case string:
		for _, c := range []byte(b) {
			items = append(items, int64(c))
		}
	default:
		if !belongsTo(ctx.TypeCtx(), body, types.byteArray) {
			return nil, misfit(body, mediaType)
		}
		return body, nil
	}
	return values.NewList(types.byteArray, semtypes.ToListAtomicType(ctx.TypeEnv(), types.byteArray), false, nil, 0, items), nil
}

// formBody reads a form body; a repeated key keeps its last value
// (client_binding.go, formDataValue).
func formBody(ctx *extern.Context, types *httpTypes, body values.BalValue, mediaType string) (values.BalValue, error) {
	text, isString := body.(string)
	if !isString {
		return nil, misfit(body, mediaType)
	}
	parsed, err := url.ParseQuery(text)
	if err != nil {
		return values.NewError(semtypes.Error, "Payload binding failed: "+err.Error(), nil, payloadBindingClientError, nil), nil
	}
	tc := ctx.TypeCtx()
	form := values.NewMap(types.stringMap, semtypes.ToMappingAtomicType(tc, types.stringMap), false, nil)
	for _, key := range slices.Sorted(maps.Keys(parsed)) {
		vals := parsed[key]
		form.Put(tc, key, vals[len(vals)-1])
	}
	return form, nil
}
