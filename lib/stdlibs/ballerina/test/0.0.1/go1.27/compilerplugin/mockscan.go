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

package compilerplugin

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ballerina-nutcracker/ballerina/ast"
	"github.com/ballerina-nutcracker/ballerina/context"
	"github.com/ballerina-nutcracker/ballerina/model"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
)

// Mocking functions and annotations of ballerina/test the scan reads.
const (
	fnStub          = "stub"
	fnHTTPStub      = "httpStub"
	fnMessageStub   = "messageStub"
	fnCreated       = "created"
	fnCallsTo       = "callsTo"
	fnMockEvent     = "mockEvent"
	fnReplace       = "replace"
	fnReplaceReturn = "replaceReturn"
	annotReplace    = "Replace"
	fieldTarget     = "target"
	// httpClientClass is the class key of http:Client, whose calls only
	// test:httpStub answers.
	httpClientClass = "ballerina/http:Client"
)

// messageSenderClasses are the class keys of the senders test:messageStub
// answers for, as their display names.
var messageSenderClasses = map[string]string{
	"ballerina/mqtt:Client": "mqtt:Client",
}

// mockScanner collects the mocking targets the test files of a module name.
type mockScanner struct {
	compilerCtx *context.CompilerContext
	typeCtx     semtypes.Context
	pkg         *ast.BLangPackage
	module      testplan.ModuleKey
	alias       string
	moduleVars  map[model.SymbolRef]*ast.BLangVariable
	mock        *testplan.MockPlan
	// stubbedVariableClasses are the class keys of the stubbed variables.
	stubbedVariableClasses []string
	// stubbedClasses are the class symbols of every stub target, by class
	// key, in the order the stubs name them.
	stubbedClasses    map[string]model.SymbolRef
	stubbedClassOrder []string
	// callsToTargets are the arguments of test:callsTo, checked once every
	// stub is known.
	callsToTargets []ast.BLangExpression
}

// scanMocks fills plan.Mock from the test functions of pkg.
func scanMocks(compilerCtx *context.CompilerContext, pkg *ast.BLangPackage, alias string, plan *testplan.TestPlan) {
	s := &mockScanner{
		compilerCtx:    compilerCtx,
		typeCtx:        semtypes.ContextFrom(compilerCtx.GetTypeEnv()),
		pkg:            pkg,
		module:         moduleKey(pkg),
		alias:          alias,
		moduleVars:     make(map[model.SymbolRef]*ast.BLangVariable, len(pkg.GlobalVars)),
		mock:           &plan.Mock,
		stubbedClasses: make(map[string]model.SymbolRef),
	}
	for _, v := range pkg.GlobalVars {
		s.moduleVars[v.Symbol()] = v
	}
	for _, fn := range pkg.Functions {
		if !fn.IsTestable() {
			continue
		}
		s.mock.TestFiles = appendNew(s.mock.TestFiles, compilerCtx.DiagnosticEnv().FileName(fn.GetPosition()))
		name := identifierValue(fn.Name)
		s.scanReplaceAnnotation(fn, name)
		ast.Walk(s, fn)
	}
	for _, target := range s.callsToTargets {
		s.checkCallsToTarget(target)
	}
	for _, key := range s.stubbedClassOrder {
		s.mock.ClientMethods = append(s.mock.ClientMethods, s.clientMethods(key, s.stubbedClasses[key]))
	}
}

// addStubbedClass records the class of a stub target.
func (s *mockScanner) addStubbedClass(key string, ref model.SymbolRef) {
	if _, ok := s.stubbedClasses[key]; !ok {
		s.stubbedClasses[key] = ref
		s.stubbedClassOrder = append(s.stubbedClassOrder, key)
	}
}

// clientMethods describes the remote, plain and resource methods of the
// class ref by their parameters.
func (s *mockScanner) clientMethods(key string, ref model.SymbolRef) testplan.ClientMethods {
	described := testplan.ClientMethods{Class: key}
	if atom := semtypes.ToObjectAtomicType(s.typeCtx, s.compilerCtx.SymbolType(ref)); atom != nil {
		if table, ok := s.compilerCtx.ObjectMethodTable(atom); ok {
			for _, name := range slices.Sorted(maps.Keys(table.Methods)) {
				described.Methods = append(described.Methods, testplan.Method{
					Name:   model.StripRemotePrefix(name),
					Params: s.params(table.Methods[name]),
				})
			}
		}
	}
	class, ok := s.compilerCtx.GetSymbol(ref).(model.ClassSymbol)
	if !ok {
		return described
	}
	for _, resourceRef := range class.ResourceMethods() {
		resource, ok := s.compilerCtx.GetSymbol(resourceRef).(model.ResourceMethodSymbol)
		if !ok {
			continue
		}
		method := testplan.ResourceMethod{Accessor: resource.MethodName(), Params: s.params(resourceRef)}
		if path := semtypes.ToListAtomicType(s.compilerCtx.GetTypeEnv(), resource.PathListType()); path != nil {
			for _, seg := range path.InitialMembers() {
				literal := ""
				if shape := semtypes.SingleShape(seg); shape.IsPresent() {
					literal, _ = shape.Get().Value.(string)
				}
				method.Path = append(method.Path, literal)
			}
			method.RestPath = !semtypes.IsNever(path.Rest())
		}
		described.Resources = append(described.Resources, method)
	}
	return described
}

// params describes the parameters of the function ref.
func (s *mockScanner) params(ref model.SymbolRef) []testplan.Param {
	sig, ok := s.compilerCtx.GetFunctionSignature(ref)
	if !ok {
		return nil
	}
	params := make([]testplan.Param, len(sig.ParamNames))
	for i, name := range sig.ParamNames {
		params[i] = testplan.Param{
			Name:           name,
			IncludedRecord: sig.ParamFlags[i]&model.ParamFlagIncludedRecordParam != 0,
			Rest:           sig.ParamFlags[i]&model.ParamFlagRestParam != 0,
		}
	}
	return params
}

// checkCallsToTarget reports a test:callsTo target that no test stubs: only
// stand-ins record calls, so the calls of any other target are never known.
// A class is stubbed when some stub names it or a variable of it.
func (s *mockScanner) checkCallsToTarget(target ast.BLangExpression) {
	if ref, ok := s.classRef(target); ok {
		key := s.symbolKey(ref)
		if slices.Contains(s.mock.Classes, key) || slices.Contains(s.stubbedVariableClasses, key) {
			return
		}
	} else if v, ok := s.moduleVariable(target); ok {
		name := identifierValue(v.Name)
		if slices.ContainsFunc(s.mock.Variables, func(t testplan.VariableTarget) bool { return t.Name == name }) {
			return
		}
	}
	s.compilerCtx.SemanticError(targetPhrase(fnCallsTo, target)+" is not stubbed by any test", target.GetPosition())
}

func (s *mockScanner) Visit(node ast.BLangNode) ast.Visitor {
	if inv, ok := node.(*ast.BLangInvocation); ok {
		s.scanInvocation(inv)
	}
	return s
}

func (s *mockScanner) VisitTypeData(*ast.TypeData) ast.Visitor {
	return nil
}

func (s *mockScanner) scanInvocation(inv *ast.BLangInvocation) {
	if inv.PkgAlias == nil || inv.PkgAlias.GetValue() != s.alias || len(inv.ArgExprs) == 0 {
		return
	}
	fn := identifierValue(inv.Name)
	target := inv.ArgExprs[0]
	switch fn {
	case fnStub, fnHTTPStub, fnMessageStub:
		s.scanStubTarget(fn, target)
	case fnCreated:
		s.scanCreatedTarget(target)
	case fnCallsTo:
		s.callsToTargets = append(s.callsToTargets, target)
	case fnMockEvent:
		s.scanEventTarget(target)
	case fnReplace, fnReplaceReturn:
		key, ok := s.ownFunctionKey(target)
		if !ok {
			s.compilerCtx.SemanticError(
				fmt.Sprintf("%s is not a function of module '%s'; wrap the call in a function of this module",
					targetPhrase(fn, target), s.module.Module),
				target.GetPosition(),
			)
			return
		}
		s.addReplacement(testplan.Replacement{Target: key})
	}
}

func (s *mockScanner) scanStubTarget(fn string, target ast.BLangExpression) {
	if ref, ok := s.classRef(target); ok {
		key := s.symbolKey(ref)
		if !s.checkStubKind(fn, target, key) {
			return
		}
		s.mock.Classes = appendNew(s.mock.Classes, key)
		s.addStubbedClass(key, ref)
		return
	}
	v, ok := s.moduleVariable(target)
	if !ok {
		s.compilerCtx.SemanticError(
			targetPhrase(fn, target)+" is not a class or a module-level variable",
			target.GetPosition(),
		)
		return
	}
	newExpr, isNew := newExpression(v)
	if isNew && !s.checkStubKind(fn, target, s.symbolKey(newExpr.ClassSymbol)) {
		return
	}
	if s.addVariable(fn, target, &s.mock.Variables, v) {
		key := s.symbolKey(newExpr.ClassSymbol)
		s.stubbedVariableClasses = appendNew(s.stubbedVariableClasses, key)
		s.addStubbedClass(key, newExpr.ClassSymbol)
	}
}

// checkStubKind reports a stub function that cannot answer the calls of the
// class key its target creates: only test:httpStub answers http:Client calls,
// and it answers no others; test:messageStub answers the senders it knows
// only. It reports whether fn fits the class.
func (s *mockScanner) checkStubKind(fn string, target ast.BLangExpression, key string) bool {
	var hint string
	switch {
	case fn == fnMessageStub:
		if _, ok := messageSenderClasses[key]; ok {
			return true
		}
		hint = " is not a message sender; test:messageStub supports " +
			strings.Join(slices.Sorted(maps.Values(messageSenderClasses)), ", ")
	case fn == fnStub && key == httpClientClass:
		hint = " is an http:Client; use test:httpStub"
	case fn == fnHTTPStub && key != httpClientClass:
		hint = " is not an http:Client; use test:stub"
	default:
		return true
	}
	s.compilerCtx.SemanticError(targetPhrase(fn, target)+hint, target.GetPosition())
	return false
}

// scanEventTarget records the listener test:mockEvent names: a listener
// class, or a module-level listener variable set by new.
func (s *mockScanner) scanEventTarget(target ast.BLangExpression) {
	if ref, ok := s.classRef(target); ok && s.isListener(ref) {
		s.mock.EventListenerClasses = appendNew(s.mock.EventListenerClasses, s.symbolKey(ref))
		return
	}
	if ref, ok := s.referencedSymbol(target); ok {
		if v, isVar := s.moduleVars[ref]; isVar && s.isListener(ref) {
			s.addVariable(fnMockEvent, target, &s.mock.EventListeners, v)
			return
		}
	}
	s.compilerCtx.SemanticError(
		targetPhrase(fnMockEvent, target)+" is not a listener class or a module-level listener variable",
		target.GetPosition(),
	)
}

// isListener reports whether the type of ref is a listener object type: its
// attach method takes a service object, and it has the other methods of
// Ballerina's listener type.
func (s *mockScanner) isListener(ref model.SymbolRef) bool {
	ty := s.compilerCtx.SymbolType(ref)
	attach := semtypes.ObjectMemberType(s.typeCtx, semtypes.StringConst("attach"), ty)
	if semtypes.IsZero(attach) {
		return false
	}
	params := semtypes.FunctionParamListType(s.typeCtx, attach)
	if semtypes.IsZero(params) {
		return false
	}
	svc := semtypes.ListMemberTypeInnerVal(s.typeCtx, params, semtypes.IntConst(0))
	attachPoint := semtypes.ListMemberTypeInnerVal(s.typeCtx, params, semtypes.IntConst(1))
	return semtypes.IsSubtype(s.typeCtx, svc, semtypes.CreateServiceObject(s.typeCtx)) &&
		semtypes.IsSubtype(s.typeCtx, ty, semtypes.ListenerTy(s.typeCtx, svc, attachPoint))
}

// scanCreatedTarget records the class whose constructor arguments
// test:created reads: a client class, or the client class of a module-level
// variable set by new.
func (s *mockScanner) scanCreatedTarget(target ast.BLangExpression) {
	ref, ok := s.classRef(target)
	if !ok {
		if v, isVar := s.moduleVariable(target); isVar {
			if newExpr, isNew := newExpression(v); isNew {
				ref, ok = newExpr.ClassSymbol, true
			}
		}
	}
	if !ok || !semtypes.IsClientObject(s.typeCtx, s.compilerCtx.SymbolType(ref)) {
		s.compilerCtx.SemanticError(
			targetPhrase(fnCreated, target)+" is not a client class or a module-level client variable set by 'new'",
			target.GetPosition(),
		)
		return
	}
	s.mock.CreatedClasses = appendNew(s.mock.CreatedClasses, s.symbolKey(ref))
}

// scanReplaceAnnotation records each @test:Replace on fn, whose target must
// name a module-level function or variable of this module.
func (s *mockScanner) scanReplaceAnnotation(fn *ast.BLangFunction, fakeName string) {
	for _, att := range fn.GetAnnotationAttachments() {
		if !isTestAnnotation(att, s.alias) || identifierValue(att.AnnotationName) != annotReplace {
			continue
		}
		target, ok := stringField(mappingFields(att.Expr), fieldTarget)
		if !ok {
			s.compilerCtx.SemanticError("the target of @test:Replace must be a string constant", att.GetPosition())
			continue
		}
		if !s.isModuleMember(target) {
			s.compilerCtx.SemanticError(
				fmt.Sprintf("@test:Replace target '%s' is not a module-level function or variable of module '%s'",
					target, s.module.Module),
				att.GetPosition(),
			)
			continue
		}
		s.addReplacement(testplan.Replacement{Target: s.module.Org + "/" + s.module.Module + ":" + target, Fake: fakeName})
	}
}

// isModuleMember reports whether name is a function outside the test files,
// or a variable, at module level.
func (s *mockScanner) isModuleMember(name string) bool {
	return slices.ContainsFunc(s.pkg.Functions, func(fn *ast.BLangFunction) bool {
		return !fn.IsTestable() && identifierValue(fn.Name) == name
	}) || slices.ContainsFunc(s.pkg.GlobalVars, func(v *ast.BLangVariable) bool {
		return identifierValue(v.Name) == name
	})
}

// classRef returns the class symbol expr refers to.
func (s *mockScanner) classRef(expr ast.BLangExpression) (model.SymbolRef, bool) {
	ref, ok := s.referencedSymbol(expr)
	if !ok || s.compilerCtx.SymbolKind(ref) != model.SymbolKindType || !s.compilerCtx.SymbolIsClass(ref) {
		return model.SymbolRef{}, false
	}
	return ref, true
}

// ownFunctionKey returns the key (org/module:name) of the function of this
// module expr refers to.
func (s *mockScanner) ownFunctionKey(expr ast.BLangExpression) (string, bool) {
	ref, ok := s.referencedSymbol(expr)
	if !ok || s.compilerCtx.SymbolKind(ref) != model.SymbolKindFunction {
		return "", false
	}
	pkg := s.compilerCtx.SymbolPackage(ref)
	if pkg.Organization != s.module.Org || pkg.Package != s.module.Module {
		return "", false
	}
	return s.symbolKey(ref), true
}

// moduleVariable returns the module-level variable expr refers to.
func (s *mockScanner) moduleVariable(expr ast.BLangExpression) (*ast.BLangVariable, bool) {
	ref, ok := s.referencedSymbol(expr)
	if !ok {
		return nil, false
	}
	v, ok := s.moduleVars[ref]
	return v, ok
}

func (s *mockScanner) referencedSymbol(expr ast.BLangExpression) (model.SymbolRef, bool) {
	varRef, ok := expr.(*ast.BLangVarRef)
	if !ok {
		return model.SymbolRef{}, false
	}
	return s.compilerCtx.UnnarrowedSymbol(varRef.Symbol()), true
}

// symbolKey builds the lookup key of a module-level symbol the way BIR
// generation does.
func (s *mockScanner) symbolKey(ref model.SymbolRef) string {
	pkg := s.compilerCtx.SymbolPackage(ref)
	return pkg.Organization + "/" + pkg.Package + ":" + s.compilerCtx.SymbolName(ref)
}

// addVariable records v, which target of test function fn refers to, in
// targets with the position of the new expression that sets it. A variable
// not set by new cannot be matched by position, so it is a compile error.
// It reports whether v is a target.
func (s *mockScanner) addVariable(fn string, target ast.BLangExpression, targets *[]testplan.VariableTarget, v *ast.BLangVariable) bool {
	name := identifierValue(v.Name)
	newExpr, ok := newExpression(v)
	if !ok {
		hint := "stub its client class instead"
		if fn == fnMockEvent {
			hint = "test:mockEvent needs a listener set by 'new'"
		}
		s.compilerCtx.SemanticError(fmt.Sprintf("'%s' is not set by 'new'; %s", name, hint), target.GetPosition())
		return false
	}
	if slices.ContainsFunc(*targets, func(t testplan.VariableTarget) bool { return t.Name == name }) {
		return true
	}
	de := s.compilerCtx.DiagnosticEnv()
	pos := newExpr.GetPosition()
	*targets = append(*targets, testplan.VariableTarget{
		Name: name,
		Pos:  testplan.SourcePos{File: de.FileName(pos), Line: de.StartLine(pos), Column: de.StartColumn(pos)},
	})
	return true
}

func (s *mockScanner) addReplacement(r testplan.Replacement) {
	if !slices.Contains(s.mock.Replacements, r) {
		s.mock.Replacements = append(s.mock.Replacements, r)
	}
}

// newExpression returns the new expression that initialises v, looking
// through check and checkpanic.
func newExpression(v *ast.BLangVariable) (*ast.BLangNewExpression, bool) {
	expr := v.Expr
	for {
		switch e := expr.(type) {
		case *ast.BLangCheckedExpr:
			expr = e.Expr
		case *ast.BLangCheckPanickedExpr:
			expr = e.Expr
		case *ast.BLangNewExpression:
			return e, true
		default:
			return nil, false
		}
	}
}

// targetPhrase names the first argument of test function fn in a
// diagnostic: by its name when it is a reference.
func targetPhrase(fn string, target ast.BLangExpression) string {
	phrase := "test:" + fn + " target"
	ref, ok := target.(*ast.BLangVarRef)
	if !ok {
		return phrase
	}
	name := identifierValue(ref.VariableName)
	if alias := identifierValue(ref.PkgAlias); alias != "" {
		name = alias + ":" + name
	}
	return phrase + " '" + name + "'"
}

func appendNew(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}
