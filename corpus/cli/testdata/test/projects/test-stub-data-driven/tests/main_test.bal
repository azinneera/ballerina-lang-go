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

function users() returns map<[string, string]> => {ann: ["ann", "Ann@Example.com"], bob: ["bob", "Bob@Example.com"]};

// Each row is its own execution: its stub and recorded calls are its own.
@test:Config {dataProvider: users}
function readsMailOfEachUser(string uid, string mail) returns error? {
    test:stub(directory, {call: "getEntry", args: ["uid=" + uid + ",ou=people"], result: {mail}});
    test:assertEquals(check mailOf(uid), mail.toLowerAscii());
    test:assertMatches(test:callsTo(directory), [{call: "getEntry", args: ["uid=" + uid + ",ou=people", ()]}]);
}

function knownAndUnknown() returns map<[string]> => {known: ["ann"], unknown: ["carl"]};

// Only the row whose call no rule answers fails.
@test:Config {dataProvider: knownAndUnknown}
function failsOnlyTheUnansweredRow(string uid) returns error? {
    test:stub(directory, {call: "getEntry", args: ["uid=ann,ou=people"], result: {mail: "ann@example.com"}});
    test:assertEquals(check mailOf(uid), "ann@example.com");
}
