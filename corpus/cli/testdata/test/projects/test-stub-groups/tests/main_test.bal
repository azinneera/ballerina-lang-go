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

@test:BeforeGroups {value: ["people"]}
function stubPeople() {
    test:stub(directory, {call: "getEntry", result: {mail: "Ann@People.example.com"}});
}

@test:BeforeGroups {value: ["staff"]}
function stubStaff() {
    test:stub(directory, {call: "getEntry", result: {mail: "Ann@Staff.example.com"}});
}

@test:Config {groups: ["people"]}
function readsPeopleMail() returns error? {
    test:assertEquals(check mailOf("ann"), "ann@people.example.com");
}

@test:Config {groups: ["staff"]}
function readsStaffMail() returns error? {
    test:assertEquals(check mailOf("ann"), "ann@staff.example.com");
}

// No LDAP server listens on the configured port: once both groups have ended, the client is real.
@test:Config {dependsOn: [readsPeopleMail, readsStaffMail]}
function realAfterTheGroups() {
    test:assertError(mailOf("ann"));
}
