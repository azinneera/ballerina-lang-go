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

package extern

import (
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// StandInHandler intercepts calls on an object. Install one on an object with
// values.Object.SetStandIn. The runtime offers every method, remote, resource
// and start call on that object to Handle before dispatching it, including
// calls resolved through Context.LookupObjectMethod, LookupRemoteMethod,
// LookupResourceMethod and LookupResourceMethodByPath. Calls made through a
// function value of a method (obj.m) are not offered.
//
// When handled is true, result is the call's result and the method does not
// run. When handled is false, the method runs as if no handler were
// installed. To fail the call, Handle panics with the error value.
type StandInHandler interface {
	Handle(ctx *Context, self *values.Object, call *Call) (result values.BalValue, handled bool)
}

// CallKind tells how a call reached a stand-in handler.
type CallKind int

const (
	// CallMethod is a call of a plain method, including init.
	CallMethod CallKind = iota
	// CallRemote is a call of a remote method.
	CallRemote
	// CallResource is a call of a resource method.
	CallResource
	// CallStart is a method or resource call made with start.
	CallStart
)

// Call describes a call offered to a StandInHandler.
type Call struct {
	Kind CallKind
	// Name is the declared method name, without remote-method mangling. It is
	// empty for resource calls.
	Name string
	// Accessor is the resource accessor (e.g. "get") of a resource call.
	// A resource call is identified by Accessor and Path only.
	Accessor string
	// Path holds a value for every path segment of a resource call.
	Path []values.BalValue
	// Args are the call's arguments, without the receiver and, for resource
	// calls, without the path.
	Args []values.BalValue
	// ExpectedType is the type of the call site's result variable (for a
	// start call, the type its future completes with). The zero SemType, which
	// reads as never, means there is no expected type: the call site has no
	// result variable or the call came through a native lookup.
	ExpectedType semtypes.SemType
	// LookupKey is the lookup key of the method the call resolves to. For
	// resource calls on the BIR call path it is always empty, because they are
	// offered to the handler before the resource is resolved, so a stand-in
	// needs no matching resource; handlers must not rely on it for resource
	// calls.
	LookupKey string
}

// SourcePos is a position in a source file.
type SourcePos struct {
	File   string
	Line   int
	Column int
}

// ObjectCreationHook is called for every object a new expression creates,
// after the object exists and before its init runs. classKey is the lookup
// key of the object's class and pos the position of the new expression.
// Install one with Env.SetObjectCreationHook.
type ObjectCreationHook func(ctx *Context, obj *values.Object, classKey string, pos SourcePos)

// InvokeMethodDirect calls the plain method name on obj with args (without
// the receiver), bypassing obj's stand-in handler for this call. Calls the
// method makes, including calls on obj itself, are dispatched as usual.
func (c *Context) InvokeMethodDirect(obj *values.Object, name string, args []values.BalValue) (values.BalValue, error) {
	return c.Env.dispatch.InvokeDirect(c, obj, name, args)
}

// NewObject creates an object of the registered class classKey with type ty,
// without running its init. The second return is false when no class is
// registered under classKey.
func (c *Context) NewObject(classKey string, ty semtypes.SemType) (*values.Object, bool) {
	return c.Env.dispatch.NewObject(c, classKey, ty)
}
