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
	"testing"

	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// TestMethodParamsPrefersSpecificPath checks that a resource call names its
// arguments by the most specific resource method that fits its path, and
// that only a tie is ambiguous.
func TestMethodParamsPrefersSpecificPath(t *testing.T) {
	const class = "testorg/shop:Orders"
	params := func(name string) []testplan.Param { return []testplan.Param{{Name: name}} }
	m := &mocking{plan: testplan.MockPlan{ClientMethods: []testplan.ClientMethods{{
		Class: class,
		Resources: []testplan.ResourceMethod{
			{Accessor: "get", Path: []string{"orders", ""}, Params: params("byId")},
			{Accessor: "get", Path: []string{"orders", "special"}, Params: params("special")},
			{Accessor: "get", Path: []string{"orders"}, RestPath: true, Params: params("rest")},
			{Accessor: "get", Path: []string{"orders"}, Params: params("all")},
			{Accessor: "get", Path: []string{"", "special"}, Params: params("anySpecial")},
			{Accessor: "put", Path: []string{"orders", ""}, Params: params("first")},
			{Accessor: "put", Path: []string{"orders", ""}, Params: params("second")},
		},
	}}}}
	tests := []struct {
		accessor string
		path     []values.BalValue
		want     string
	}{
		{"get", []values.BalValue{"orders", "special"}, "special"},
		{"get", []values.BalValue{"orders", "o1"}, "byId"},
		{"get", []values.BalValue{"orders"}, "all"},
		{"get", []values.BalValue{"orders", "o1", "lines"}, "rest"},
		{"get", []values.BalValue{"carts", "special"}, "anySpecial"},
	}
	for _, tt := range tests {
		got, err := m.methodParams(class, &extern.Call{Accessor: tt.accessor, Path: tt.path})
		if err != nil || len(got) != 1 || got[0].Name != tt.want {
			t.Errorf("%s %v: got %+v, %v; want the parameters of %s", tt.accessor, tt.path, got, err, tt.want)
		}
	}
	if got, err := m.methodParams(class, &extern.Call{Accessor: "put", Path: []values.BalValue{"orders", "o1"}}); err == nil {
		t.Errorf("put of two equally specific methods: got %+v, want an ambiguity error", got)
	}
}
