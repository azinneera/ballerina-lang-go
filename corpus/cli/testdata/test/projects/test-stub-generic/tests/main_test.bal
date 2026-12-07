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

import ballerina/ldap;
import ballerina/test;

@test:Config
function readsMail() returns error? {
    test:stub(directory, {call: "getEntry", args: ["uid=ann,ou=people"], result: {mail: "Ann@Example.com"}});
    test:assertEquals(check mailOf("ann"), "ann@example.com");
    test:assertMatches(test:callsTo(directory), [{call: "getEntry", args: test:contains("uid=ann,ou=people")}]);
}

@test:Config
function reportsDirectoryFailure() {
    test:stub(directory, {call: "getEntry", result: error("directory down")});
    test:assertError(mailOf("bob"), message = "directory down");
}

@test:Config
function retriesBusyDirectory() returns error? {
    test:stub(directory, {call: "compare", results: [error("busy"), true]});
    test:assertTrue(check isPresent("ann"));
    test:assertEquals(test:callsTo(directory).length(), 2);
}

@test:Config
function classTargetAnswersEveryClient() returns error? {
    test:stub(ldap:Client, {call: "compare", result: false});
    test:assertFalse(check isPresent("ann"));
}
