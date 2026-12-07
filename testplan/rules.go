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

package testplan

// Fields of the rules of ballerina/test stubs (test:StubRule, test:HttpRule
// and test:HttpReply) and of the calls test:callsTo returns
// (test:ClientCall). The compiler plugin checks rules by these names and the
// stubs read them at run time.
const (
	RuleCall    = "call"
	RulePath    = "path"
	RuleQuery   = "query"
	RuleArgs    = "args"
	RuleResult  = "result"
	RuleResults = "results"
	// RuleHeaders is the request headers of a test:HttpRule and the
	// response headers of a test:HttpReply.
	RuleHeaders = "headers"
	// RulePayload is the request payload of a test:HttpRule and of a
	// test:ClientCall.
	RulePayload         = "payload"
	RuleStatus          = "status"
	RuleBody            = "body"
	RuleResponseHeaders = "responseHeaders"
	RuleFailure         = "failure"
	RuleReplies         = "replies"
)

// RuleAccessors are the fields a rule names a path template under: the
// resource accessors of test:stub and the HTTP methods of test:httpStub.
var RuleAccessors = []string{"get", "post", "put", "patch", "delete"}
