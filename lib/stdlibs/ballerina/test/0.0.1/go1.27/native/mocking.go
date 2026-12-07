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

	"github.com/ballerina-nutcracker/ballerina/runtime"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// unimplementedMockingFunctions are the mocking functions declared in
// ballerina/test whose natives are not written yet. Each one fails when
// called.
var unimplementedMockingFunctions = []string{
	"mockEvent",
	"replace",
	"replaceReturn",
	"calls",
}

func registerUnimplementedMocking(rt *runtime.Runtime) {
	for _, name := range unimplementedMockingFunctions {
		runtime.RegisterExternFunction(rt, orgName, moduleName, name, notImplemented(name))
	}
}

func notImplemented(name string) extern.NativeFunc {
	return func(_ *extern.Context, _ []values.BalValue) (values.BalValue, error) {
		return nil, fmt.Errorf("%s:%s is not implemented yet", moduleName, name)
	}
}
