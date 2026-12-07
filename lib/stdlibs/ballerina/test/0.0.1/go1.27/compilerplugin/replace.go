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
	"slices"
	"strconv"

	"github.com/ballerina-nutcracker/ballerina/ast"
	"github.com/ballerina-nutcracker/ballerina/model"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/tools/diagnostics"
)

// The functions of ballerina/test the inserted replacement check calls. They
// are not public: test code cannot call them.
const (
	internalReplacedFn        = "internalReplaced"
	internalCallReplacementFn = "internalCallReplacement"
)

// scanReplace checks a test:replace or test:replaceReturn call and records
// the function it replaces.
func (s *mockScanner) scanReplace(fn string, inv *ast.BLangInvocation) {
	target := inv.ArgExprs[0]
	targetFn, ok := s.ownFunction(target)
	if !ok {
		s.compilerCtx.SemanticError(
			fmt.Sprintf("%s is not a function of module '%s'; wrap the call in a function of this module",
				targetPhrase(fn, target), s.module.Module),
			target.GetPosition(),
		)
		return
	}
	if !s.checkReplaceable(targetPhrase(fn, target), targetFn, target.GetPosition()) {
		return
	}
	switch fn {
	case fnReplace:
		fake := inv.ArgExprs[1]
		s.checkFakeType(targetFn, s.compilerCtx.SymbolType(targetFn.Symbol()), fake.Type(), fake.GetPosition())
		if fakeFn, isOwn := s.ownFunction(fake); isOwn {
			s.checkFakeCalls(targetFn, fakeFn)
		} else {
			s.checkFakeCalls(targetFn, fake)
		}
	case fnReplaceReturn:
		s.checkReturnValues(targetFn, inv)
	}
	s.addReplaced(targetFn, "")
}

// scanReplaceAnnotation records each @test:Replace on fn, whose target must
// name a module-level function of this module outside the test files.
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
		i := slices.IndexFunc(s.pkg.Functions, func(f *ast.BLangFunction) bool {
			return !f.IsTestable() && identifierValue(f.Name) == target
		})
		if i < 0 {
			s.compilerCtx.SemanticError(
				fmt.Sprintf("@test:Replace target '%s' is not a module-level function of module '%s'", target, s.module.Module),
				att.GetPosition(),
			)
			continue
		}
		targetFn := s.pkg.Functions[i]
		if !s.checkReplaceable("@test:Replace target '"+target+"'", targetFn, att.GetPosition()) {
			continue
		}
		s.checkFakeType(targetFn, s.compilerCtx.SymbolType(targetFn.Symbol()), s.compilerCtx.SymbolType(fn.Symbol()), att.GetPosition())
		s.checkFakeCalls(targetFn, fn)
		s.addReplaced(targetFn, fakeName)
	}
}

// checkReplaceable reports a target function the check cannot be inserted
// into: an external function has no body. It reports whether targetFn can
// be replaced.
func (s *mockScanner) checkReplaceable(phrase string, targetFn *ast.BLangFunction, pos diagnostics.Location) bool {
	if _, external := targetFn.Body.(*ast.BLangExternFunctionBody); !external {
		return true
	}
	s.compilerCtx.SemanticError(phrase+" is an external function; wrap the call in a function of this module", pos)
	return false
}

// checkFakeType reports a replacement whose type is not a subtype of the
// type of the function it replaces.
func (s *mockScanner) checkFakeType(targetFn *ast.BLangFunction, targetType, fakeType semtypes.SemType, pos diagnostics.Location) {
	if semtypes.IsSubtype(s.typeCtx, fakeType, targetType) {
		return
	}
	s.compilerCtx.SemanticError(
		fmt.Sprintf("the type '%s' of the replacement is not a subtype of the type '%s' of '%s'",
			semtypes.ToString(s.typeCtx, fakeType), semtypes.ToString(s.typeCtx, targetType), identifierValue(targetFn.Name)),
		pos,
	)
}

// checkFakeCalls reports each call of targetFn in fake, a replacement of it:
// the call would reach the replacement again.
func (s *mockScanner) checkFakeCalls(targetFn *ast.BLangFunction, fake ast.BLangNode) {
	ast.Walk(&targetCallFinder{s: s, target: targetFn}, fake)
}

// targetCallFinder reports the calls of target in the nodes it walks.
type targetCallFinder struct {
	s      *mockScanner
	target *ast.BLangFunction
}

func (f *targetCallFinder) Visit(node ast.BLangNode) ast.Visitor {
	inv, ok := node.(*ast.BLangInvocation)
	if !ok || inv.Expr != nil {
		return f
	}
	if ref, resolved := inv.RawSymbol.(*model.SymbolRef); resolved && f.s.compilerCtx.UnnarrowedSymbol(*ref) == f.target.Symbol() {
		name := identifierValue(f.target.Name)
		f.s.compilerCtx.SemanticError(
			fmt.Sprintf("the replacement of '%s' calls '%s'; a replacement cannot call the function it replaces", name, name),
			inv.GetPosition(),
		)
	}
	return f
}

func (f *targetCallFinder) VisitTypeData(*ast.TypeData) ast.Visitor {
	return nil
}

// checkReturnValues checks the values of a test:replaceReturn call: there is
// at least one, and each constant one fits the return type of targetFn.
// Other values are checked when they are returned.
func (s *mockScanner) checkReturnValues(targetFn *ast.BLangFunction, inv *ast.BLangInvocation) {
	values := inv.ArgExprs[1:]
	if len(values) == 0 {
		s.compilerCtx.SemanticError("test:replaceReturn needs at least one value", inv.GetPosition())
		return
	}
	returnType := s.returnType(targetFn)
	for _, value := range values {
		valueType := value.Type()
		if semtypes.SingleShape(valueType).IsEmpty() || s.fitsReturnType(valueType, returnType) {
			continue
		}
		s.compilerCtx.SemanticError(
			fmt.Sprintf("value of type '%s' is not compatible with the return type '%s' of '%s'",
				semtypes.ToString(s.typeCtx, semtypes.WidenToBasicTypes(valueType)),
				semtypes.ToString(s.typeCtx, returnType), identifierValue(targetFn.Name)),
			value.GetPosition(),
		)
	}
}

// fitsReturnType reports whether a constant of type valueType can be
// returned for returnType: it belongs to it, or it is a number and a whole
// numeric type belongs to returnType, so test:replaceReturn converts it.
func (s *mockScanner) fitsReturnType(valueType, returnType semtypes.SemType) bool {
	if semtypes.IsSubtype(s.typeCtx, valueType, returnType) {
		return true
	}
	return semtypes.IsSubtype(s.typeCtx, valueType, semtypes.Number) &&
		slices.ContainsFunc(numericTypes, func(ty semtypes.SemType) bool {
			return semtypes.IsSubtype(s.typeCtx, ty, returnType)
		})
}

// numericTypes are the numeric basic types, between which constants are
// converted.
var numericTypes = []semtypes.SemType{semtypes.Int, semtypes.Float, semtypes.Decimal}

// returnType is the return type of fn.
func (s *mockScanner) returnType(fn *ast.BLangFunction) semtypes.SemType {
	sig, _ := s.compilerCtx.FunctionTypedSignature(fn.Symbol())
	return sig.ReturnType
}

// checkCallsTarget reports a test:calls target that no test replaces: only
// calls of a replaced function are recorded.
func (s *mockScanner) checkCallsTarget(target ast.BLangExpression) {
	if fn, ok := s.ownFunction(target); ok && slices.Contains(s.replaced, fn) {
		return
	}
	s.compilerCtx.SemanticError(targetPhrase(fnCalls, target)+" is not replaced by any test", target.GetPosition())
}

// ownFunction returns the module-level function of this module expr refers
// to.
func (s *mockScanner) ownFunction(expr ast.BLangExpression) (*ast.BLangFunction, bool) {
	ref, ok := s.referencedSymbol(expr)
	if !ok {
		return nil, false
	}
	fn, ok := s.functions[ref]
	return fn, ok
}

// addReplaced records that fn is replaced: by the @test:Replace function
// fake, or by test:replace or test:replaceReturn calls when fake is "".
func (s *mockScanner) addReplaced(fn *ast.BLangFunction, fake string) {
	if !slices.Contains(s.replaced, fn) {
		s.replaced = append(s.replaced, fn)
	}
	r := testplan.Replacement{Target: s.symbolKey(fn.Symbol()), Fake: fake}
	if !slices.Contains(s.mock.Replacements, r) {
		s.mock.Replacements = append(s.mock.Replacements, r)
	}
}

// insertReplacementChecks inserts at the top of every replaced function
//
//	if test:internalReplaced(key) { return <R> test:internalCallReplacement(key, [p1, ..., pn]); }
//
// where key is the function's key (org/module:name), R its return type and
// p1, ..., pn its parameters, the rest parameter as its list. The function
// keeps its signature, so every call of it is replaced: with any arguments,
// from any module and through function values. exported is the symbol space
// of ballerina/test.
func (s *mockScanner) insertReplacementChecks(exported model.ExportedSymbolSpace) error {
	if len(s.replaced) == 0 {
		return nil
	}
	replaced, err := s.testFunction(exported, internalReplacedFn)
	if err != nil {
		return err
	}
	callReplacement, err := s.testFunction(exported, internalCallReplacementFn)
	if err != nil {
		return err
	}
	for _, fn := range s.replaced {
		s.insertReplacementCheck(fn, replaced, callReplacement)
	}
	return nil
}

// testFunction returns the function name of ballerina/test.
func (s *mockScanner) testFunction(exported model.ExportedSymbolSpace, name string) (model.SymbolRef, error) {
	ref, ok := exported.GetInternalSymbol(name)
	if !ok || s.compilerCtx.SymbolKind(ref) != model.SymbolKindFunction {
		return model.SymbolRef{}, fmt.Errorf("%sfunction %s not found", internalErrorPrefix, name)
	}
	return ref, nil
}

// insertReplacementCheck inserts the replacement check at the top of fn; an
// expression body becomes a block that returns the expression after it.
func (s *mockScanner) insertReplacementCheck(fn *ast.BLangFunction, replaced, callReplacement model.SymbolRef) {
	pos := fn.GetPosition()
	key := s.symbolKey(fn.Symbol())
	params := make([]ast.BLangExpression, 0, len(fn.RequiredParams)+1)
	for i := range fn.RequiredParams {
		params = append(params, s.paramRef(&fn.RequiredParams[i], pos))
	}
	if fn.RestParam != nil {
		params = append(params, s.paramRef(fn.RestParam, pos))
	}
	args := &ast.BLangListConstructorExpr{Exprs: params}
	args.Ty = semtypes.List
	args.AtomicType = semtypes.ListAtomicInner
	args.SetPosition(pos)

	returnType := s.returnType(fn)
	castType := &ast.BLangValueType{}
	castType.SetTypeData(ast.TypeData{Type: returnType})
	castType.SetPosition(pos)
	cast := &ast.BLangTypeConversionExpr{
		Expression:     s.testCall(callReplacement, pos, keyLiteral(key, pos), args),
		TypeDescriptor: castType,
	}
	cast.Ty = returnType
	cast.SetPosition(pos)
	ret := &ast.BLangReturn{Expr: cast}
	ret.SetPosition(pos)

	check := &ast.BLangIf{Expr: s.testCall(replaced, pos, keyLiteral(key, pos))}
	check.Body.Stmts = []ast.StatementNode{ret}
	check.Body.SetPosition(pos)
	check.SetScope(fn.Scope())
	check.SetPosition(pos)

	switch body := fn.Body.(type) {
	case *ast.BLangBlockFunctionBody:
		body.InitStmts = slices.Insert(body.InitStmts, 0, ast.StatementNode(check))
	case *ast.BLangExprFunctionBody:
		bodyReturn := &ast.BLangReturn{Expr: body.Expr}
		bodyReturn.SetPosition(body.GetPosition())
		block := &ast.BLangBlockFunctionBody{Stmts: []ast.StatementNode{check, bodyReturn}}
		block.SetPosition(body.GetPosition())
		fn.Body = block
	}
}

// testCall returns a call of the ballerina/test function ref with args.
func (s *mockScanner) testCall(ref model.SymbolRef, pos diagnostics.Location, args ...ast.BLangExpression) *ast.BLangInvocation {
	sig, _ := s.compilerCtx.FunctionTypedSignature(ref)
	inv := &ast.BLangInvocation{PkgAlias: identifierAt(s.alias, pos)}
	inv.Name = identifierAt(s.compilerCtx.SymbolName(ref), pos)
	inv.ArgExprs = args
	inv.SetSymbol(ref)
	inv.Ty = sig.ReturnType
	inv.SetPosition(pos)
	return inv
}

// paramRef returns a reference to the parameter param.
func (s *mockScanner) paramRef(param *ast.BLangVariable, pos diagnostics.Location) *ast.BLangVarRef {
	ref := &ast.BLangVarRef{VariableName: identifierAt(identifierValue(param.Name), pos)}
	ref.SetSymbol(param.Symbol())
	ref.Ty = s.compilerCtx.SymbolType(param.Symbol())
	ref.SetPosition(pos)
	return ref
}

func keyLiteral(key string, pos diagnostics.Location) *ast.BLangLiteral {
	lit := &ast.BLangLiteral{Value: key, OriginalValue: strconv.Quote(key)}
	lit.Ty = semtypes.String
	lit.SetPosition(pos)
	return lit
}

func identifierAt(name string, pos diagnostics.Location) *ast.BLangIdentifier {
	id := &ast.BLangIdentifier{Value: name}
	id.SetPosition(pos)
	return id
}
