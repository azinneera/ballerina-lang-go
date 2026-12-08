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
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// Names of the ways a function is replaced, for messages.
const (
	fnReplace         = "test:replace"
	fnReplaceReturn   = "test:replaceReturn"
	annotationReplace = "@test:Replace"
)

// replacement replaces a function of the module under test: calls of it
// call a fake (test:replace, @test:Replace) or return the next of a list of
// values (test:replaceReturn). It lasts as long as the scope it is set in.
type replacement struct {
	// key is the replaced function's key, org/module:name.
	key string
	// by names the way it was set, for messages.
	by string
	// invoke calls the fake with the call's arguments; nil for
	// test:replaceReturn.
	invoke func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error)
	// results are test:replaceReturn's values, one per call, the last
	// repeating.
	results []values.BalValue
	calls   int
}

// describe shows the replacement in failure messages.
func (r *replacement) describe() string {
	_, name, _ := strings.Cut(r.key, ":")
	return r.by + "(" + name + ")"
}

// unreached describes what of a replacement set for an execution or a test
// the code never reached: the replacement when it was never called, else each
// test:replaceReturn value beyond the calls made (the last value repeating
// for further calls is fine).
func (r *replacement) unreached() []values.BalValue {
	if r.calls == 0 {
		return []values.BalValue{r.describe() + " was never called"}
	}
	var lines []values.BalValue
	for i := r.calls; i < len(r.results); i++ {
		lines = append(lines, fmt.Sprintf("%s value %d was never returned", r.describe(), i+1))
	}
	return lines
}

// functionCall is a call of a replaced function, for test:calls: its
// arguments and result as anydata (or their string form), or the error it
// returned.
type functionCall struct {
	key    string
	args   *values.List
	result values.BalValue
}

// replace implements test:replace(original, replacement).
func (m *mocking) replace(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	fake := args[1].(*values.Function)
	return nil, m.addStub(ctx.TypeCtx(), fnReplace, &stub{replacement: &replacement{
		key: args[0].(*values.Function).LookupKey,
		by:  fnReplace,
		invoke: func(ctx *extern.Context, callArgs []values.BalValue) (values.BalValue, error) {
			return ctx.InvokeFunctionValue(fake, callArgs)
		},
	}})
}

// replaceReturn implements test:replaceReturn(original, values...).
func (m *mocking) replaceReturn(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	if len(args) < 2 {
		return nil, errors.New(fnReplaceReturn + " needs at least one value")
	}
	return nil, m.addStub(ctx.TypeCtx(), fnReplaceReturn, &stub{replacement: &replacement{
		key:     args[0].(*values.Function).LookupKey,
		by:      fnReplaceReturn,
		results: slices.Clone(args[1:]),
	}})
}

// suiteReplacement is the replacement the @test:Replace function fake of
// module org/module sets for the whole run. The fake is looked up when it is
// called: the module is not registered before its initialisation starts.
func suiteReplacement(org, module string, r testplan.Replacement) *replacement {
	return &replacement{
		key: r.Target,
		by:  annotationReplace,
		invoke: func(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
			fn, ok := ctx.LookupFunction(org, module, r.Fake)
			if !ok {
				return nil, fmt.Errorf("@test:Replace function '%s' of %s/%s not found", r.Fake, org, module)
			}
			return ctx.InvokeFunction(fn, args)
		},
	}
}

// replacementFor returns the nearest replacement of the function key: of the
// execution, the test, the active groups, then the suite (which holds the
// @test:Replace fakes); the latest in a scope first. It returns nil when none
// replaces it. m.mu must be held.
func (m *mocking) replacementFor(key string) *replacement {
	for _, layer := range m.layers() {
		for _, s := range slices.Backward(layer) {
			if s.replacement != nil && s.replacement.key == key {
				return s.replacement
			}
		}
	}
	return nil
}

// replaced implements internalReplaced(key), which the check inserted at
// the top of a replaced function calls: whether a replacement of it is in
// place. The replacement found is the one the internalCallReplacement that
// follows on the same strand uses, so a scope that ends in between does not
// take it away; when none is in place, the real function runs.
func (m *mocking) replaced(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	r := m.replacementFor(args[0].(string))
	if r == nil {
		return false, nil
	}
	m.checked[ctx.StrandID] = r
	return true, nil
}

// callReplacement implements internalCallReplacement(key, args), which the
// check inserted at the top of a replaced function calls with its arguments
// (a rest parameter as one list) after internalReplaced returned true: it
// gives the call to the replacement that check found and records it for
// test:calls.
func (m *mocking) callReplacement(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	key := args[0].(string)
	m.mu.Lock()
	r, ok := m.checked[ctx.StrandID]
	delete(m.checked, ctx.StrandID)
	if !ok {
		m.mu.Unlock()
		return nil, fmt.Errorf("call of the replacement of '%s' without a check before it", key)
	}
	r.calls++
	call := r.calls
	m.mu.Unlock()
	sig, err := functionSignature(ctx, key)
	if err != nil {
		return nil, err
	}
	params := args[1].(*values.List)
	callArgs := make([]values.BalValue, params.Len())
	for i := range params.Len() {
		callArgs[i] = params.Get(i)
	}
	var result values.BalValue
	if r.invoke != nil {
		if result, err = m.callFake(ctx, r, callArgs, sig.RestParam != nil); err != nil {
			return nil, err
		}
	} else {
		result = m.nextResult(ctx, r, call, sig.ReturnType)
		m.recordFunctionCall(ctx, key, callArgs, result)
	}
	return result, nil
}

// callFake calls r's fake with args and records the call. A call that fails
// or panics is recorded with its error before the failure goes on.
func (m *mocking) callFake(ctx *extern.Context, r *replacement, args []values.BalValue, hasRest bool) (values.BalValue, error) {
	defer func() {
		if p := recover(); p != nil {
			m.recordFunctionCall(ctx, r.key, args, panicError(p))
			panic(p)
		}
	}()
	result, err := r.invoke(ctx, spreadRest(args, hasRest))
	if err != nil {
		m.recordFunctionCall(ctx, r.key, args, values.NewErrorWithMessage(err.Error()))
		return nil, err
	}
	m.recordFunctionCall(ctx, r.key, args, result)
	return result, nil
}

// recordFunctionCall records a call of the replaced function key with args
// and result for test:calls: an error as it is, any other value as anydata.
func (m *mocking) recordFunctionCall(ctx *extern.Context, key string, args []values.BalValue, result values.BalValue) {
	recorded := result
	if _, isError := result.(*values.Error); !isError {
		recorded = toAnydata(ctx, result)
	}
	call := functionCall{key: key, args: anydataList(ctx, args), result: recorded}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.functionCalls = append(m.functionCalls, call)
}

// numericTypes are the types a test:replaceReturn number is converted to
// when the return type does not include its own, the lossless ones first.
var numericTypes = []semtypes.SemType{semtypes.Decimal, semtypes.Float, semtypes.Int}

// nextResult returns test:replaceReturn's value for its call number call
// (from 1). A number is converted to a numeric type of the replaced
// function's return type; any other value that does not belong to the return
// type fails the test, and the call gets the failure as an error when the
// return type admits one, else it panics.
func (m *mocking) nextResult(ctx *extern.Context, r *replacement, call int, returnType semtypes.SemType) values.BalValue {
	tc := ctx.TypeCtx()
	value := r.results[min(call, len(r.results))-1]
	if belongsTo(tc, value, returnType) {
		return value
	}
	if converted, ok := convertNumber(tc, value, returnType); ok {
		return converted
	}
	msg := fmt.Sprintf("%s value %s does not fit the return type '%s'",
		r.describe(), newRenderer(ctx).literal(value), semtypes.ToString(tc, returnType))
	failed := values.NewErrorWithMessage(msg)
	m.fail(msg, failed)
	result, _ := failCall(tc, returnType, failed)
	return result
}

// convertNumber converts value, when it is a number, to the first of
// numericTypes that belongs to returnType and holds it.
func convertNumber(tc semtypes.Context, value values.BalValue, returnType semtypes.SemType) (values.BalValue, bool) {
	isNumber := slices.ContainsFunc(numericTypes, func(ty semtypes.SemType) bool {
		return belongsTo(tc, value, ty)
	})
	if !isNumber {
		return nil, false
	}
	for _, ty := range numericTypes {
		if !semtypes.IsSubtype(tc, ty, returnType) {
			continue
		}
		if converted, err := values.CloneWithType(tc, value, ty); err == nil {
			return converted, true
		}
	}
	return nil, false
}

// functionSignature returns the signature of the function key,
// org/module:name.
func functionSignature(ctx *extern.Context, key string) (extern.FunctionSignature, error) {
	org, rest, _ := strings.Cut(key, "/")
	module, name, _ := strings.Cut(rest, ":")
	fn, ok := ctx.LookupFunction(org, module, name)
	if !ok {
		return extern.FunctionSignature{}, fmt.Errorf("function '%s' not found", key)
	}
	sig, ok := ctx.FunctionSignature(fn)
	if !ok {
		return extern.FunctionSignature{}, fmt.Errorf("function '%s' has no signature", key)
	}
	return sig, nil
}

// spreadRest returns args as a call passes them: a rest parameter's list
// (the last argument when hasRest) as its members.
func spreadRest(args []values.BalValue, hasRest bool) []values.BalValue {
	if !hasRest {
		return args
	}
	rest := args[len(args)-1].(*values.List)
	spread := slices.Clone(args[:len(args)-1])
	for i := range rest.Len() {
		spread = append(spread, rest.Get(i))
	}
	return spread
}

// recordedFunctionCalls returns the calls of the replaced function target
// recorded in the current execution, oldest first.
func (m *mocking) recordedFunctionCalls(target values.BalValue) []functionCall {
	key := target.(*values.Function).LookupKey
	m.mu.Lock()
	defer m.mu.Unlock()
	var calls []functionCall
	for _, c := range m.functionCalls {
		if c.key == key {
			calls = append(calls, c)
		}
	}
	return calls
}

// functionCallArgs implements functionCallArgs(target), the arguments of
// each recorded call, for test:calls.
func (m *mocking) functionCallArgs(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	calls := m.recordedFunctionCalls(args[0])
	lists := make([]values.BalValue, len(calls))
	for i, c := range calls {
		lists[i] = c.args
	}
	return newAnyList(ctx, lists), nil
}

// functionCallResult implements functionCallResult(target, index), the
// result of a recorded call, for test:calls.
func (m *mocking) functionCallResult(_ *extern.Context, args []values.BalValue) (values.BalValue, error) {
	calls := m.recordedFunctionCalls(args[0])
	index := args[1].(int64)
	if index < 0 || index >= int64(len(calls)) {
		return nil, fmt.Errorf("no recorded call %d", index)
	}
	return calls[index].result, nil
}
