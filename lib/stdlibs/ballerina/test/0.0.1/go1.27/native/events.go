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
	"slices"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// fnMockEvent is the name of test:mockEvent.
const fnMockEvent = "mockEvent"

// The methods of a listener that a listener stand-in answers.
const (
	listenerAttach        = "attach"
	listenerDetach        = "detach"
	listenerStart         = "start"
	listenerGracefulStop  = "gracefulStop"
	listenerImmediateStop = "immediateStop"
)

// addListener makes obj the listener stand-in s. m.mu must be held.
func (m *mocking) addListener(obj *values.Object, s *standIn) {
	obj.SetStandIn(s)
	m.listeners = append(m.listeners, obj)
}

// handleListener answers a call on the listener stand-in s: init, start and
// the stops do nothing, so the listener never connects; attach and detach
// keep the services test:mockEvent calls. Any other call fails.
func (m *mocking) handleListener(ctx *extern.Context, s *standIn, call *extern.Call) (values.BalValue, bool) {
	if call.Kind == extern.CallMethod {
		switch call.Name {
		case initMethod, listenerStart, listenerGracefulStop, listenerImmediateStop:
			return nil, true
		case listenerAttach:
			s.attach(call.Args[0].(*values.Object), attachPointText(call.Args[1]))
			return nil, true
		case listenerDetach:
			s.detach(call.Args[0].(*values.Object))
			return nil, true
		}
	}
	msg := "unexpected call: " + callText(s.name, call) + "; the listener is not started, since test:mockEvent targets it"
	failed := values.NewErrorWithMessage(msg)
	m.fail(msg, failed)
	return failCall(ctx.TypeCtx(), call.ExpectedType, failed)
}

func (s *standIn) attach(service *values.Object, attachPoint string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.services = append(s.services, attachedService{service: service, attachPoint: attachPoint})
}

func (s *standIn) detach(service *values.Object) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.services = slices.DeleteFunc(s.services, func(a attachedService) bool { return a.service == service })
}

// attachPointText is an attach point as test:mockEvent's 'service names it:
// the string, the resource path ("/orders/new"), or "" when there is none.
func attachPointText(v values.BalValue) string {
	switch p := v.(type) {
	case string:
		return p
	case *values.List:
		segments := make([]string, p.Len())
		for i := range p.Len() {
			segments[i] = values.String(p.Get(i), map[uintptr]bool{})
		}
		return "/" + strings.Join(segments, "/")
	default:
		return ""
	}
}

// mockEvent implements test:mockEvent(listener, method, args, 'service): it
// calls remote method method of the service attached to the listener with
// args, each converted to its parameter's type, and a caller stand-in for
// each parameter whose type is a client class the plan names, and returns
// what the method returns.
func (m *mocking) mockEvent(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	tc := ctx.TypeCtx()
	method := args[1].(string)
	given := args[2].(*values.List)
	name, named := args[3].(string)
	listener, svc, err := m.eventService(tc, args[0], name, named)
	if err != nil {
		return nil, err
	}
	h, ok := ctx.LookupRemoteMethod(svc.service, method)
	if !ok {
		return nil, fmt.Errorf("'%s' is not a remote method of the service on '%s'", method, listener.name)
	}
	sig, ok := ctx.MethodSignature(h)
	if !ok {
		return nil, fmt.Errorf("cannot read the parameters of '%s'", method)
	}
	// The plan lists caller parameters by listener class, method name and
	// index, one class each (the compiler rejects two); another service on a
	// listener of the class may have a method of the same name with another
	// parameter at that index, so an entry applies where this method has a
	// client parameter there.
	listed := m.eventCallers(listener.classKey, method)
	callers := make(map[int]string, len(listed))
	for i, p := range sig.Params {
		if class, ok := listed[i]; ok && semtypes.IsClientObject(tc, p.Type) {
			callers[i] = class
		}
	}
	if takes := len(sig.Params) - len(callers); given.Len() != takes {
		return nil, fmt.Errorf(apiName(fnMockEvent)+" passes %d arguments to '%s', which takes %d", given.Len(), method, takes)
	}
	callArgs := []values.BalValue{svc.service}
	next := 0
	for i, p := range sig.Params {
		if class, isCaller := callers[i]; isCaller {
			caller, ok := ctx.NewObject(class, p.Type)
			if !ok {
				return nil, fmt.Errorf("class '%s' of parameter '%s' of '%s' is not registered", class, p.Name, method)
			}
			caller.SetStandIn(newStandIn(standInCaller, m, class, ""))
			callArgs = append(callArgs, caller)
			continue
		}
		arg := given.Get(next)
		next++
		if !belongsTo(tc, arg, p.Type) {
			converted, err := values.CloneWithType(tc, arg, p.Type)
			if err != nil {
				return nil, fmt.Errorf(apiName(fnMockEvent)+" argument %d does not fit parameter '%s' of '%s': %s",
					next, p.Name, method, err.Message)
			}
			arg = converted
		}
		callArgs = append(callArgs, arg)
	}
	return ctx.InvokeMethod(h, callArgs)
}

// eventService returns the service test:mockEvent calls and the listener
// stand-in it is attached to: the one service attached to the target (a
// listener stand-in, or every listener stand-in of a class), or the one
// attached at name when named.
func (m *mocking) eventService(tc semtypes.Context, target values.BalValue, name string, named bool) (*standIn, attachedService, error) {
	var listeners []*values.Object
	var describe string
	m.mu.Lock()
	switch t := target.(type) {
	case *values.TypeDesc:
		describe = "the listeners of the class"
		for _, l := range m.listeners {
			if semtypes.IsSubtype(tc, l.Type, t.Constraint()) {
				listeners = append(listeners, l)
			}
		}
	case *values.Object:
		if slices.Contains(m.listeners, t) {
			listeners = []*values.Object{t}
			describe = "'" + t.StandIn().(*standIn).name + "'"
		}
	}
	m.mu.Unlock()
	if len(listeners) == 0 {
		return nil, attachedService{}, errors.New(apiName(fnMockEvent) + " target is not a listener the test plan names, created outside the test files")
	}
	var owners []*standIn
	var services []attachedService
	for _, l := range listeners {
		s := l.StandIn().(*standIn)
		s.mu.Lock()
		for _, svc := range s.services {
			if !named || svc.attachPoint == name {
				owners = append(owners, s)
				services = append(services, svc)
			}
		}
		s.mu.Unlock()
	}
	switch {
	case len(services) == 0 && named:
		return nil, attachedService{}, fmt.Errorf("no service is attached at '%s' to %s", name, describe)
	case len(services) == 0:
		return nil, attachedService{}, fmt.Errorf("no service is attached to %s", describe)
	case len(services) > 1:
		return nil, attachedService{}, fmt.Errorf("several services are attached to %s; name one with 'service", describe)
	}
	return owners[0], services[0], nil
}

// eventCallers returns the class keys of the parameters of method, a remote
// method of a service on a listener of the class listenerKey, that get caller
// stand-ins, by parameter position.
func (m *mocking) eventCallers(listenerKey, method string) map[int]string {
	m.mu.Lock()
	defer m.mu.Unlock()
	callers := make(map[int]string)
	for _, c := range m.plan.EventCallers {
		if c.Listener == listenerKey && c.Method == method {
			callers[c.Index] = c.Class
		}
	}
	return callers
}

// answerCaller answers a call on a caller stand-in that no stub covers: it
// returns nil when the method's return type admits nil, and otherwise fails
// the call. A method with no fixed signature (an external one whose return
// type depends on an argument) returns the type the call site expects.
func (m *mocking) answerCaller(ctx *extern.Context, s *standIn, self *values.Object, call *extern.Call) (values.BalValue, bool) {
	tc := ctx.TypeCtx()
	returnType := call.ExpectedType
	if h, ok := lookupMethod(ctx, self, call.Name); ok {
		if sig, hasSignature := ctx.MethodSignature(h); hasSignature {
			returnType = sig.ReturnType
		}
	}
	if semtypes.IsNever(returnType) || !semtypes.IsEmpty(tc, semtypes.Intersect(returnType, semtypes.Nil)) {
		return nil, true
	}
	msg := "'" + callText(displayClass(s.classKey), call) + "' needs a result; give it one with " + apiName(fnStub)
	failed := values.NewErrorWithMessage(msg)
	m.fail(msg, failed)
	return failCall(tc, call.ExpectedType, failed)
}

// lookupMethod resolves the remote or plain method name of obj.
func lookupMethod(ctx *extern.Context, obj *values.Object, name string) (extern.MethodHandle, bool) {
	if h, ok := ctx.LookupRemoteMethod(obj, name); ok {
		return h, true
	}
	return ctx.LookupObjectMethod(obj, name)
}
