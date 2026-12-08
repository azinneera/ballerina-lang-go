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
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// initMethod is the name of an object's init method.
const initMethod = "init"

// standInKind tells what a stand-in does with the calls it is offered.
type standInKind int

const (
	// standInClient answers from the stubs that cover it, and otherwise runs
	// its real init once for the whole run and passes the call through.
	standInClient standInKind = iota
	// standInRecorder records the constructor arguments, then removes
	// itself so the object is real.
	standInRecorder
	// standInListener is a listener test:mockEvent targets: it is never
	// started, and it records the services attached to it.
	standInListener
	// standInCaller is a client test:mockEvent passes to a handler, such as
	// mqtt:Caller: it answers from the stubs that cover it, and otherwise
	// records the call and returns nil.
	standInCaller
)

// attachedService is a service attached to a listener stand-in.
type attachedService struct {
	service *values.Object
	// attachPoint is the attach point as test:mockEvent's 'service names it.
	attachPoint string
}

// standIn is the stand-in handler installed on an object the plan names.
type standIn struct {
	kind    standInKind
	mocking *mocking
	// classKey is the lookup key of the object's class.
	classKey string
	// name shows the object in failure messages, e.g. "ldap:Client directory".
	name string

	mu       sync.Mutex
	initArgs []values.BalValue
	// services are the services attached to a listener stand-in.
	services []attachedService

	initOnce sync.Once
	// initCtx is the context the real init runs on, while it runs; calls the
	// real init makes on the object pass through.
	initCtx     atomic.Pointer[extern.Context]
	initFailure *values.Error

	// disconnected is true once a message stub answered the client's close
	// or disconnect, until it answers its reconnect.
	disconnected atomic.Bool
}

func newStandIn(kind standInKind, m *mocking, classKey, variable string) *standIn {
	name := displayClass(classKey)
	if variable != "" {
		name += " " + variable
	}
	return &standIn{kind: kind, mocking: m, classKey: classKey, name: name}
}

// stubKind is the kind of stub that answers the object's calls: by its class,
// an HTTP stub for an http:Client, a generic one for any other client.
func (s *standIn) stubKind() stubKind {
	if s.classKey == httpClientClass {
		return stubHTTP
	}
	return stubGeneric
}

// displayClass shows a class key (org/module:Name) as Ballerina source
// refers to it, e.g. "ldap:Client".
func displayClass(classKey string) string {
	_, qualified, _ := strings.Cut(classKey, "/")
	module, class, _ := strings.Cut(qualified, ":")
	if i := strings.LastIndexByte(module, '.'); i >= 0 {
		module = module[i+1:]
	}
	return module + ":" + class
}

func (s *standIn) Handle(ctx *extern.Context, self *values.Object, call *extern.Call) (values.BalValue, bool) {
	if s.kind == standInListener {
		return s.mocking.handleListener(ctx, s, call)
	}
	if call.Kind == extern.CallMethod && call.Name == initMethod {
		s.mocking.recordCreated(self, call.Args)
		if s.kind == standInRecorder {
			self.SetStandIn(nil)
			return nil, false
		}
		s.mu.Lock()
		s.initArgs = slices.Clone(call.Args)
		s.mu.Unlock()
		return nil, true
	}
	if s.kind == standInRecorder || s.initCtx.Load() == ctx {
		return nil, false
	}
	return s.mocking.handle(ctx, s, self, call)
}

// realInit runs the object's real init once, with the saved constructor
// arguments, and returns its error, if any: the error it returned or the
// value it panicked with.
//
// The object is module state, so the real init runs once for the whole run,
// not once per test: the test that first calls the object unstubbed runs it,
// and later tests find the object real. A failing real init is remembered
// too: every later unstubbed call, in any test, gets the same error, and the
// init is not tried again.
//
// Calls the real init makes on the object from its own strand pass through
// to the real methods. Calls on the object from strands the real init starts
// are not told apart from the code's calls: a stub in place answers them,
// and without one they wait for the real init to end.
func (s *standIn) realInit(ctx *extern.Context, self *values.Object) *values.Error {
	s.initOnce.Do(func() {
		s.initCtx.Store(ctx)
		defer s.initCtx.Store(nil)
		defer func() {
			if r := recover(); r != nil {
				s.initFailure = panicError(r)
			}
		}()
		s.mu.Lock()
		args := s.initArgs
		s.mu.Unlock()
		result, err := ctx.InvokeMethodDirect(self, initMethod, args)
		if err != nil {
			s.initFailure = values.NewErrorWithMessage(err.Error())
			return
		}
		if e, ok := result.(*values.Error); ok {
			s.initFailure = e
		}
	})
	return s.initFailure
}

// panicError returns the error a panic value stands for.
func panicError(r any) *values.Error {
	switch e := r.(type) {
	case *values.Error:
		return e
	case error:
		return values.NewErrorWithMessage(e.Error())
	default:
		return values.NewErrorWithMessage(fmt.Sprint(r))
	}
}
