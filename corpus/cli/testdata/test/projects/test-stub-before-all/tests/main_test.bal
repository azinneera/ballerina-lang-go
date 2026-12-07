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

function stubDirectory() {
    test:stub(directory, {call: "getEntry", result: {mail: "Ann@Example.com"}});
}

function rows() returns map<[string]> => {first: ["ann"], second: ["ann"]};

// A beforeAll stub answers every execution of its test.
@test:Config {dataProvider: rows, beforeAll: stubDirectory}
function everyRow(string uid) returns error? {
    test:assertEquals(check mailOf(uid), "ann@example.com");
}

@test:Config {runs: 2, beforeAll: stubDirectory}
function everyRun() returns error? {
    test:assertEquals(check mailOf("ann"), "ann@example.com");
}

@test:Config {beforeAll: stubDirectory}
function singleExecution() returns error? {
    test:assertEquals(check mailOf("ann"), "ann@example.com");
}

// No LDAP server listens on the configured port: after the tests above, the client is real.
@test:Config {dependsOn: [everyRow, everyRun, singleExecution]}
function realAfterTheTests() {
    test:assertError(mailOf("ann"));
}
