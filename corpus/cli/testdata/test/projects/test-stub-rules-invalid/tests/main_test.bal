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

import ballerina/test;

@test:Config
function misspeltMethod() returns error? {
    test:stub(directory, {call: "getEntri", result: {mail: "Ann@Example.com"}});
    test:assertEquals(check mailOf("ann"), "ann@example.com");
}

@test:Config
function tooManyArguments() returns error? {
    test:stub(directory, {call: "compare", args: ["uid=ann,ou=people", "uid", "ann", "exact"], result: true});
    test:assertTrue(check isPresent("ann"));
}

@test:Config
function resultOfAnotherType() returns error? {
    test:stub(directory, {call: "compare", result: "yes"});
    test:assertTrue(check isPresent("ann"));
}

@test:Config
function methodCallMatchedByPath() returns error? {
    test:stub(directory, {call: "compare", path: {uid: "ann"}, result: true});
    test:assertTrue(check isPresent("ann"));
}

@test:Config
function upperCaseHeader() returns error? {
    test:httpStub(rates, {get: "/rates/{currency}", headers: {"Accept": "application/json"}, body: {rate: 0.92}});
    test:assertEquals(check rateOf("eur"), 0.92d);
}

@test:Config
function queryInPath() returns error? {
    test:httpStub(rates, {get: "/rates/EUR?date=today", body: {rate: 0.92}});
    test:assertEquals(check rateOf("eur"), 0.92d);
}

@test:Config
function ruleNeverUsed() returns error? {
    test:httpStub(rates,
        {get: "/rates/{currency}", body: {rate: 1.0}},
        {get: "/rates/EUR", body: {rate: 0.92}}
    );
    test:assertEquals(check rateOf("eur"), 0.92d);
}

@test:Config
function failureWithStatus() {
    test:httpStub(rates, {get: "/rates/{currency}", failure: "connection refused", status: 503});
    test:assertError(rateOf("eur"), message = "connection refused");
}
