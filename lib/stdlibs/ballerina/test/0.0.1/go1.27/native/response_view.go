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
	"strings"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// An http:Response is recognised by the lookup key of its getTextPayload
// method and read through its own fields and payload methods, so this
// package does not import the http module.
const (
	responseMethodPrefix = "ballerina/http:Response."
	getTextPayload       = "getTextPayload"
	getJSONPayload       = "getJsonPayload"
	getXMLPayload        = "getXmlPayload"
	getBinaryPayload     = "getBinaryPayload"
	statusCodeField      = "statusCode"
	headersField         = "$headers"
	contentTypeHeader    = "content-type"
	// noContentError is the type of the error a payload method returns for
	// a response without a body.
	noContentError = "NoContentError"
	viewStatus     = "status"
	viewHeaders    = "headers"
	viewBody       = "body"
)

// isResponse reports whether obj is an http:Response.
func isResponse(obj *values.Object) bool {
	key, ok := obj.MethodLookupKey(getTextPayload)
	return ok && strings.HasPrefix(key, responseMethodPrefix)
}

// responseView reads the http:Response obj as {status, headers, body}.
// Header names are lower case; a header sent once is a string and a repeated
// one a list. The body is () when empty, otherwise decoded by content type
// (JSON, XML, text for text and form types, bytes); a payload error is kept as the body.
func responseView(ctx *extern.Context, obj *values.Object) *values.Map {
	status, _ := obj.Get(statusCodeField)
	headers, contentType := headerView(obj)
	return newViewMap([]values.MapEntry{
		{Key: viewStatus, Value: status},
		{Key: viewHeaders, Value: headers},
		{Key: viewBody, Value: bodyView(ctx, obj, contentType)},
	})
}

// headerView returns the response's headers and its content type.
func headerView(obj *values.Object) (*values.Map, string) {
	stored, _ := obj.Get(headersField)
	headers, ok := stored.(*values.Map)
	if !ok {
		return newViewMap(nil), ""
	}
	var entries []values.MapEntry
	contentType := ""
	for _, name := range headers.Keys() {
		value, _ := headers.Get(name)
		if list, ok := value.(*values.List); ok && list.Len() == 1 {
			value = list.Get(0)
		}
		name = strings.ToLower(name)
		if s, ok := value.(string); ok && name == contentTypeHeader {
			contentType = s
		}
		entries = append(entries, values.MapEntry{Key: name, Value: value})
	}
	return newViewMap(entries), contentType
}

func bodyView(ctx *extern.Context, obj *values.Object, contentType string) values.BalValue {
	text := invokePayload(ctx, obj, getTextPayload)
	switch t := text.(type) {
	case string:
		if t == "" {
			return nil
		}
	case *values.Error:
		if t.TypeName == noContentError {
			return nil
		}
	}
	switch {
	case strings.Contains(contentType, "json"):
		return invokePayload(ctx, obj, getJSONPayload)
	case strings.Contains(contentType, "xml"):
		return invokePayload(ctx, obj, getXMLPayload)
	case contentType == "" || strings.HasPrefix(contentType, "text/") || formMediaType.MatchString(baseMediaType(contentType)):
		return text
	default:
		return invokePayload(ctx, obj, getBinaryPayload)
	}
}

// invokePayload calls the payload method name of obj; a failure is
// returned as an error value.
func invokePayload(ctx *extern.Context, obj *values.Object, name string) values.BalValue {
	handle, ok := ctx.LookupObjectMethod(obj, name)
	if !ok {
		return values.NewErrorWithMessage("http:Response has no method " + name)
	}
	result, err := ctx.InvokeMethod(handle, []values.BalValue{obj})
	if err != nil {
		return values.NewErrorWithMessage(err.Error())
	}
	return result
}

func newViewMap(entries []values.MapEntry) *values.Map {
	return values.NewMap(semtypes.Mapping, &semtypes.MappingAtomicInner, false, entries)
}

func newViewList(items []values.BalValue) *values.List {
	return values.NewList(semtypes.List, &semtypes.ListAtomicInner, false, nil, 0, items)
}
