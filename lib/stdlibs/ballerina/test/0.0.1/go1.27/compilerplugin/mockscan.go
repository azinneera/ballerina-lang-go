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

// Positions of the arguments of test:mockEvent after the listener.
const (
	mockEventMethod = 1 + iota
	mockEventArgs
	mockEventService
)

// connectionListeners are the class keys of the listeners of services callers
// connect to. Tests call those services with their ordinary client, so
// test:mockEvent does not drive them.
var connectionListeners = []string{"ballerina/http:Listener", "ballerina/udp:Listener"}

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
	// eventCallerServices are the services the entries of mock.EventCallers
	// were read from.
	eventCallerServices map[testplan.EventCaller]*ast.BLangService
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

		eventCallerServices: make(map[testplan.EventCaller]*ast.BLangService),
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
// A class is stubbed when some stub names it or a variable of it; the caller
// classes test:mockEvent passes stand-ins of record their calls too.
func (s *mockScanner) checkCallsToTarget(target ast.BLangExpression) {
	if ref, ok := s.classRef(target); ok {
		key := s.symbolKey(ref)
		if slices.Contains(s.mock.Classes, key) || slices.Contains(s.stubbedVariableClasses, key) ||
			slices.ContainsFunc(s.mock.EventCallers, func(c testplan.EventCaller) bool { return c.Class == key }) {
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
		s.scanMockEvent(inv)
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
		senders := testplan.MessageSenders()
		if _, ok := senders[key]; ok {
			return true
		}
		hint = " is not a message sender; test:messageStub supports " +
			strings.Join(slices.Sorted(maps.Values(senders)), ", ")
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

// scanMockEvent records the listener a test:mockEvent call names (a listener
// class, or a module-level listener variable set by new) and the caller
// parameters of the services declared on it, and checks the call against the
// service it calls.
func (s *mockScanner) scanMockEvent(inv *ast.BLangInvocation) {
	target := inv.ArgExprs[0]
	var class model.SymbolRef
	var on func(listener ast.BLangExpression) bool
	variable, isVariable := s.listenerVariable(target)
	if ref, ok := s.classRef(target); ok && s.isListener(ref) {
		class = ref
		on = func(listener ast.BLangExpression) bool {
			created, ok := s.createdClass(listener)
			return ok && created == ref
		}
	} else if isVariable {
		newExpr, isNew := newExpression(variable)
		if !isNew {
			s.reportNotSetByNew(fnMockEvent, target, variable)
			return
		}
		class = newExpr.ClassSymbol
		on = func(listener ast.BLangExpression) bool {
			ref, ok := s.referencedSymbol(listener)
			return ok && ref == variable.Symbol()
		}
	} else {
		s.compilerCtx.SemanticError(
			targetPhrase(fnMockEvent, target)+" is not a listener class or a module-level listener variable",
			target.GetPosition(),
		)
		return
	}
	key := s.symbolKey(class)
	if slices.Contains(connectionListeners, key) {
		s.compilerCtx.SemanticError(
			targetPhrase(fnMockEvent, target)+" is a listener of a service callers connect to; call the service with its client",
			target.GetPosition(),
		)
		return
	}
	if isVariable {
		s.addVariable(fnMockEvent, target, &s.mock.EventListeners, variable)
	} else {
		s.mock.EventListenerClasses = appendNew(s.mock.EventListenerClasses, key)
	}
	var services []*ast.BLangService
	for _, svc := range s.pkg.Services {
		if slices.ContainsFunc(svc.AttachedExprs, on) {
			services = append(services, svc)
			if !s.addEventCallers(key, svc, target) {
				return
			}
		}
	}
	s.checkMockEvent(inv, services)
}

// listenerVariable returns the module-level listener variable expr refers to.
func (s *mockScanner) listenerVariable(expr ast.BLangExpression) (*ast.BLangVariable, bool) {
	v, ok := s.moduleVariable(expr)
	if !ok || !s.isListener(v.Symbol()) {
		return nil, false
	}
	return v, true
}

// createdClass returns the class whose new expression gives the value of a
// listener expression: an inline new, or a module-level variable set by new.
func (s *mockScanner) createdClass(listener ast.BLangExpression) (model.SymbolRef, bool) {
	switch expr := unwrapCheck(listener).(type) {
	case *ast.BLangNewExpression:
		return expr.ClassSymbol, true
	case *ast.BLangVarRef:
		if v, ok := s.moduleVariable(expr); ok {
			if newExpr, isNew := newExpression(v); isNew {
				return newExpr.ClassSymbol, true
			}
		}
	}
	return model.SymbolRef{}, false
}

// addEventCallers records the parameters of the remote methods of svc, a
// service on a listener of the class listenerKey, whose type is a client class: test:mockEvent passes stand-ins for them.
// Entries are keyed by listener class, method name and parameter position,
// so a parameter of another client class at the same position of a method of
// the same name of another service on a listener of the class is a compile
// error, reported at target. It reports whether there was none.
func (s *mockScanner) addEventCallers(listenerKey string, svc *ast.BLangService, target ast.BLangExpression) bool {
	for _, name := range slices.Sorted(maps.Keys(svc.Methods)) {
		fn := svc.Methods[name]
		if !fn.IsRemote() {
			continue
		}
		for i := range fn.RequiredParams {
			class, ok := s.callerClass(&fn.RequiredParams[i])
			if !ok {
				continue
			}
			caller := testplan.EventCaller{
				Listener: listenerKey,
				Method:   model.StripRemotePrefix(name),
				Index:    i,
				Class:    s.symbolKey(class),
			}
			j := slices.IndexFunc(s.mock.EventCallers, func(c testplan.EventCaller) bool {
				return c.Listener == caller.Listener && c.Method == caller.Method && c.Index == caller.Index
			})
			if j < 0 {
				s.mock.EventCallers = append(s.mock.EventCallers, caller)
				s.eventCallerServices[caller] = svc
				continue
			}
			recorded := s.mock.EventCallers[j]
			if recorded.Class == caller.Class {
				continue
			}
			s.compilerCtx.SemanticError(
				fmt.Sprintf("test:mockEvent cannot tell the Caller of '%s' apart: services %s and %s on '%s' "+
					"take different client classes at parameter %d ('%s' and '%s')",
					caller.Method, s.serviceName(s.eventCallerServices[recorded]), s.serviceName(svc), displayClass(listenerKey),
					i+1, displayClass(recorded.Class), displayClass(caller.Class)),
				target.GetPosition(),
			)
			return false
		}
	}
	return true
}

// serviceName names a service in a diagnostic: by its attach point, or by
// the line it is declared on when it has none.
func (s *mockScanner) serviceName(svc *ast.BLangService) string {
	if name := attachPointText(svc); name != "" {
		return "'" + name + "'"
	}
	return fmt.Sprintf("at line %d", s.compilerCtx.DiagnosticEnv().StartLine(svc.GetPosition())+1)
}

// displayClass shows the class key org/module:Class as module:Class, with
// the module's last name component.
func displayClass(key string) string {
	_, qualified, _ := strings.Cut(key, "/")
	module, class, _ := strings.Cut(qualified, ":")
	if i := strings.LastIndexByte(module, '.'); i >= 0 {
		module = module[i+1:]
	}
	return module + ":" + class
}

// callerClass returns the client class a parameter's type names, such as
// mqtt:Caller.
func (s *mockScanner) callerClass(param *ast.BLangVariable) (model.SymbolRef, bool) {
	typeRef, ok := param.TypeNode().(*ast.BLangUserDefinedType)
	if !ok {
		return model.SymbolRef{}, false
	}
	ref := typeRef.Symbol()
	if !s.isClass(ref) || !semtypes.IsClientObject(s.typeCtx, s.compilerCtx.SymbolType(ref)) {
		return model.SymbolRef{}, false
	}
	return ref, true
}

// checkMockEvent checks a test:mockEvent call against services, the services
// declared on its listener: the service it picks, its remote method and the
// arguments for that method's parameters other than its callers. A method,
// service name or argument list that is not known at compile time is checked
// when the test runs.
func (s *mockScanner) checkMockEvent(inv *ast.BLangInvocation, services []*ast.BLangService) {
	target := inv.ArgExprs[0]
	listener, _ := targetName(target)
	if len(services) == 0 {
		s.compilerCtx.SemanticError(targetPhrase(fnMockEvent, target)+" has no service declared on it", target.GetPosition())
		return
	}
	serviceArg := inv.ArgExprs[mockEventService]
	name, named, known := optionalString(serviceArg)
	if !known {
		return
	}
	if named {
		services = slices.DeleteFunc(slices.Clone(services), func(svc *ast.BLangService) bool {
			return attachPointText(svc) != name
		})
	}
	switch {
	case len(services) == 0:
		s.compilerCtx.SemanticError(
			fmt.Sprintf("%s has no service declared at '%s'", targetPhrase(fnMockEvent, target), name),
			serviceArg.GetPosition(),
		)
		return
	case len(services) > 1:
		s.compilerCtx.SemanticError(
			targetPhrase(fnMockEvent, target)+" has several services declared on it; name one with 'service",
			target.GetPosition(),
		)
		return
	}
	methodArg := inv.ArgExprs[mockEventMethod]
	method, ok := constantString(methodArg)
	if !ok {
		return
	}
	fn, ok := remoteMethod(services[0], method)
	if !ok {
		s.compilerCtx.SemanticError(
			fmt.Sprintf("'%s' is not a remote method of the service on '%s'", method, listener),
			methodArg.GetPosition(),
		)
		return
	}
	s.checkEventArgs(inv.ArgExprs[mockEventArgs], method, fn)
}

// checkEventArgs checks the arguments test:mockEvent passes to the remote
// method fn: one for each parameter whose type is not a client class, of a
// type that can fit the parameter's.
func (s *mockScanner) checkEventArgs(argsExpr ast.BLangExpression, method string, fn *ast.BLangFunction) {
	var args []ast.BLangExpression
	switch list := argsExpr.(type) {
	case *ast.BLangDefaultArg:
	case *ast.BLangListConstructorExpr:
		if slices.Contains(list.SpreadMembers, true) {
			return
		}
		args = list.Exprs
	default:
		return
	}
	var params []*ast.BLangVariable
	var callers []string
	for i := range fn.RequiredParams {
		param := &fn.RequiredParams[i]
		if _, isCaller := s.callerClass(param); isCaller {
			callers = append(callers, "'"+identifierValue(param.Name)+"'")
			continue
		}
		params = append(params, param)
	}
	if len(args) != len(params) {
		msg := fmt.Sprintf("test:mockEvent passes %d arguments to '%s', which takes %d", len(args), method, len(params))
		if len(callers) > 0 {
			msg += "; test:mockEvent passes " + strings.Join(callers, ", ") + " itself"
		}
		s.compilerCtx.SemanticError(msg, argsExpr.GetPosition())
		return
	}
	for i, arg := range args {
		if s.checkUntypedRecordArg(arg, params[i]) {
			continue
		}
		paramType := s.compilerCtx.SymbolType(params[i].Symbol())
		if semtypes.IsEmpty(s.typeCtx, semtypes.Intersect(arg.Type(), paramType)) {
			s.compilerCtx.SemanticError(
				fmt.Sprintf("test:mockEvent argument %d does not fit parameter '%s' of '%s'",
					i+1, identifierValue(params[i].Name), method),
				arg.GetPosition(),
			)
		}
	}
}

// checkUntypedRecordArg reports a mapping constructor test:mockEvent passes
// for a parameter of a record type: the conversion to the parameter's type
// does not fill the record's default fields, so the argument must be a value
// of that type. It reports whether it reported one.
func (s *mockScanner) checkUntypedRecordArg(arg ast.BLangExpression, param *ast.BLangVariable) bool {
	if _, ok := arg.(*ast.BLangMappingConstructorExpr); !ok {
		return false
	}
	var msg string
	switch typeNode := param.TypeNode().(type) {
	case *ast.BLangUserDefinedType:
		if _, ok := s.compilerCtx.GetSymbol(typeNode.Symbol()).(*model.RecordSymbol); !ok {
			return false
		}
		typeName := typeNode.TypeName.Value
		if alias := typeNode.PkgAlias.Value; alias != "" {
			typeName = alias + ":" + typeName
		}
		msg = fmt.Sprintf("pass a value of type '%s' to test:mockEvent; declare it first, e.g. '%s %s = {...}'",
			typeName, typeName, identifierValue(param.Name))
	case *ast.BLangRecordType:
		msg = fmt.Sprintf("pass a value of the record type of parameter '%s' to test:mockEvent; declare it first",
			identifierValue(param.Name))
	default:
		return false
	}
	s.compilerCtx.SemanticError(msg, arg.GetPosition())
	return true
}

// remoteMethod returns the remote method name of svc.
func remoteMethod(svc *ast.BLangService, name string) (*ast.BLangFunction, bool) {
	for key, fn := range svc.Methods {
		if fn.IsRemote() && model.StripRemotePrefix(key) == name {
			return fn, true
		}
	}
	return nil, false
}

// attachPointText is a service's attach point as test:mockEvent's 'service
// names it: the string, the resource path ("/orders/new"), or "" when there
// is none.
func attachPointText(svc *ast.BLangService) string {
	switch {
	case svc.AttachPointLiteral != nil:
		text, _ := svc.AttachPointLiteral.Value.(string)
		return text
	case svc.AbsoluteResourcePath != nil:
		segments := make([]string, len(svc.AbsoluteResourcePath))
		for i, seg := range svc.AbsoluteResourcePath {
			segments[i] = seg.Value
		}
		return "/" + strings.Join(segments, "/")
	default:
		return ""
	}
}

// constantString returns the value of a string expression whose type is a
// singleton, such as a literal.
func constantString(expr ast.BLangExpression) (string, bool) {
	shape := semtypes.SingleShape(expr.Type())
	if shape.IsEmpty() {
		return "", false
	}
	value, ok := shape.Get().Value.(string)
	return value, ok
}

// optionalString reads an argument of type string?: value and given are the
// string, if one is passed; known is false when the argument is not a
// constant.
func optionalString(expr ast.BLangExpression) (value string, given, known bool) {
	if _, ok := expr.(*ast.BLangDefaultArg); ok {
		return "", false, true
	}
	shape := semtypes.SingleShape(expr.Type())
	if shape.IsEmpty() {
		return "", false, false
	}
	switch v := shape.Get().Value.(type) {
	case nil:
		return "", false, true
	case string:
		return v, true, true
	default:
		return "", false, false
	}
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
	if !ok || !s.isClass(ref) {
		return model.SymbolRef{}, false
	}
	return ref, true
}

// isClass reports whether ref is a class.
func (s *mockScanner) isClass(ref model.SymbolRef) bool {
	return s.compilerCtx.SymbolKind(ref) == model.SymbolKindType && s.compilerCtx.SymbolIsClass(ref)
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
		s.reportNotSetByNew(fn, target, v)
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

// reportNotSetByNew reports v, which target of test function fn refers to,
// as not set by new.
func (s *mockScanner) reportNotSetByNew(fn string, target ast.BLangExpression, v *ast.BLangVariable) {
	hint := "stub its client class instead"
	if fn == fnMockEvent {
		hint = "test:mockEvent needs a listener set by 'new'"
	}
	s.compilerCtx.SemanticError(fmt.Sprintf("'%s' is not set by 'new'; %s", identifierValue(v.Name), hint), target.GetPosition())
}

func (s *mockScanner) addReplacement(r testplan.Replacement) {
	if !slices.Contains(s.mock.Replacements, r) {
		s.mock.Replacements = append(s.mock.Replacements, r)
	}
}

// newExpression returns the new expression that initialises v, looking
// through check and checkpanic.
func newExpression(v *ast.BLangVariable) (*ast.BLangNewExpression, bool) {
	e, ok := unwrapCheck(v.Expr).(*ast.BLangNewExpression)
	return e, ok
}

// unwrapCheck returns the expression check and checkpanic apply to.
func unwrapCheck(expr ast.BLangActionOrExpression) ast.BLangActionOrExpression {
	for {
		switch e := expr.(type) {
		case *ast.BLangCheckedExpr:
			expr = e.Expr
		case *ast.BLangCheckPanickedExpr:
			expr = e.Expr
		default:
			return expr
		}
	}
}

// targetPhrase names the first argument of test function fn in a
// diagnostic: by its name when it is a reference.
func targetPhrase(fn string, target ast.BLangExpression) string {
	phrase := "test:" + fn + " target"
	if name, ok := targetName(target); ok {
		return phrase + " '" + name + "'"
	}
	return phrase
}

// targetName is the name a reference refers to, with its module alias.
func targetName(target ast.BLangExpression) (string, bool) {
	ref, ok := target.(*ast.BLangVarRef)
	if !ok {
		return "", false
	}
	name := identifierValue(ref.VariableName)
	if alias := identifierValue(ref.PkgAlias); alias != "" {
		name = alias + ":" + name
	}
	return name, true
}

func appendNew(list []string, value string) []string {
	if slices.Contains(list, value) {
		return list
	}
	return append(list, value)
}
