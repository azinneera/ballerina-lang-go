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

package exec

import (
	"fmt"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/bir"
	"github.com/ballerina-nutcracker/ballerina/model"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/runtime/internal/modules"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/values"
)

var remoteMethodPrefix = model.RemoteMethodName("")

// standInOf returns obj's stand-in handler, or nil when it has none.
func standInOf(obj *values.Object) extern.StandInHandler {
	handler := obj.StandIn()
	if handler == nil {
		return nil
	}
	return handler.(extern.StandInHandler)
}

// methodCallKind returns the call kind and declared name of the method that
// methodName (as found in an object's method table) names.
func methodCallKind(methodName string) (extern.CallKind, string) {
	if declared, ok := strings.CutPrefix(methodName, remoteMethodPrefix); ok {
		return extern.CallRemote, declared
	}
	return extern.CallMethod, methodName
}

// resultType returns the type of a call site's result operand, or the zero
// SemType when the call site has none.
func resultType(lhsOp *bir.BIROperand) semtypes.SemType {
	if lhsOp == nil {
		return semtypes.SemType{}
	}
	return lhsOp.VariableDcl.GetType()
}

// startedResultType returns the type of the value the future of a start
// action, whose result operand is lhsOp, completes with.
func startedResultType(ctx *extern.Context, lhsOp *bir.BIROperand) semtypes.SemType {
	return semtypes.FutureEventualType(ctx.TypeCtx(), lhsOp.VariableDcl.GetType())
}

// withStandIn wraps target so that each invocation is first offered to obj's
// stand-in handler, read at invocation time; target runs when obj has no
// handler or the handler declines. argsOffset is the number of leading
// invocation arguments that are not call arguments (1 for the receiver of a
// method handle, 0 for a resource handle). A nil target means no method
// matched, so a declined call fails.
func withStandIn(obj *values.Object, call extern.Call, target *InvokableHandle, argsOffset int) *InvokableHandle {
	var descriptor *bir.BIRFunction
	firstParam := 0
	if target != nil {
		descriptor = target.descriptor
		firstParam = target.firstParam
	}
	return newInvokableHandle(
		func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
			if handler := standInOf(obj); handler != nil {
				offered := call
				offered.Args = args[argsOffset:]
				if result, handled := handler.Handle(ctx, obj, &offered); handled {
					return result, nil
				}
			}
			if target == nil {
				panic(values.NewErrorWithMessage("no matching resource method"))
			}
			return target.invoke(ctx, args)
		},
		descriptor,
		firstParam,
	)
}

// InvokeMethodDirect calls the plain method methodName on obj, bypassing
// obj's stand-in handler for this call only.
func InvokeMethodDirect(ctx *extern.Context, obj *values.Object, methodName string, args []values.BalValue) (values.BalValue, error) {
	handle, ok := lookupByMethodName(ctx, obj, methodName)
	if !ok {
		return nil, fmt.Errorf("method not found: %s", methodName)
	}
	full := make([]values.BalValue, 0, 1+len(args))
	full = append(full, obj)
	full = append(full, args...)
	return Invoke(ctx, handle, full)
}

// NewObject creates an object of the registered class classKey with type ty,
// without running its init.
func NewObject(ctx *extern.Context, classKey string, ty semtypes.SemType) (*values.Object, bool) {
	tmpl := ctx.Env.Registry.(*modules.Registry).GetClassTemplate(classKey)
	if tmpl == nil {
		return nil, false
	}
	return newObjectFromTemplate(tmpl, ty), true
}
