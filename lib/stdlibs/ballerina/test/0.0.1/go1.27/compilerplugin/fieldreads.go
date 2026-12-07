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

	"github.com/ballerina-nutcracker/ballerina/ast"
	"github.com/ballerina-nutcracker/ballerina/testplan"
)

// fieldReadScanner finds the places the package's own code (not its test
// files) reads a field of a module-level client variable some test stubs:
// the stand-in has no fields, so the read gives nil until the real client is
// created.
type fieldReadScanner struct {
	s *mockScanner
	// assigned are the field accesses that are the target of an assignment,
	// which write the field rather than read it.
	assigned map[*ast.BLangFieldBaseAccess]bool
}

// warnStubbedFieldReads adds a warning to the plan for each read of a field
// of a variable in the plan's stubbed variables by the package's own code.
func (s *mockScanner) warnStubbedFieldReads() {
	if len(s.mock.Variables) == 0 {
		return
	}
	ast.Walk(&fieldReadScanner{s: s, assigned: make(map[*ast.BLangFieldBaseAccess]bool)}, s.pkg)
}

func (f *fieldReadScanner) Visit(node ast.BLangNode) ast.Visitor {
	switch n := node.(type) {
	case *ast.BLangAssignment:
		if access, ok := n.VarRef.(*ast.BLangFieldBaseAccess); ok {
			f.assigned[access] = true
		}
	case *ast.BLangFieldBaseAccess:
		f.checkRead(n)
	}
	return f
}

func (f *fieldReadScanner) VisitTypeData(*ast.TypeData) ast.Visitor {
	return nil
}

// checkRead warns about access, unless it is in a test file, writes the
// field, or is not of a stubbed variable.
func (f *fieldReadScanner) checkRead(access *ast.BLangFieldBaseAccess) {
	if f.assigned[access] {
		return
	}
	pos := access.GetPosition()
	if slices.Contains(f.s.mock.TestFiles, f.s.compilerCtx.DiagnosticEnv().FileName(pos)) {
		return
	}
	v, ok := f.s.moduleVariable(access.Expr)
	if !ok {
		return
	}
	name := identifierValue(v.Name)
	if !slices.ContainsFunc(f.s.mock.Variables, func(t testplan.VariableTarget) bool { return t.Name == name }) {
		return
	}
	f.s.warn(access, fmt.Sprintf("'%s.%s' reads a field of a client that tests stub; it reads nil until the real client is created",
		name, identifierValue(access.Field)))
}

// warn adds a warning about node to the plan.
func (s *mockScanner) warn(node ast.BLangNode, message string) {
	de := s.compilerCtx.DiagnosticEnv()
	pos := node.GetPosition()
	s.plan.Warnings = append(s.plan.Warnings, testplan.Warning{
		Message:   message,
		Pos:       testplan.SourcePos{File: de.FileName(pos), Line: de.StartLine(pos), Column: de.StartColumn(pos)},
		EndLine:   de.EndLine(pos),
		EndColumn: de.EndColumn(pos),
	})
}
