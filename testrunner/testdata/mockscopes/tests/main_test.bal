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

function rows() returns map<[string]> => {a: ["ann"], b: ["bob"]};

@test:Config {dataProvider: rows}
function bodyStubPerRow(string uid) returns error? {
    test:stub(directory, {call: "lookup", args: [uid], result: uid + "@example.com"});
    test:assertEquals(check mailOf(uid), uid + "@example.com");
}

function stubForAll() {
    note("beforeAll");
    test:stub(directory, {call: "lookup", result: "all"});
}

function noteAfterAll() {
    note("afterAll");
}

function noteBefore() {
    note("before");
}

function noteAfter() {
    note("after");
}

@test:Config {beforeAll: stubForAll, before: noteBefore, after: noteAfter, afterAll: noteAfterAll}
function singleExecution() returns error? {
    note("test single");
    test:assertEquals(check mailOf("x"), "all");
}

@test:Config {runs: 2, beforeAll: stubForAll, before: noteBefore, after: noteAfter, afterAll: noteAfterAll}
function eachRun() returns error? {
    note("test run");
    test:assertEquals(check mailOf("x"), "all");
}

@test:Config {dataProvider: rows, beforeAll: stubForAll, before: noteBefore, after: noteAfter, afterAll: noteAfterAll}
function eachRow(string uid) returns error? {
    note("test " + uid);
    test:assertEquals(check mailOf(uid), "all");
}

@test:Config {dataProvider: rows, runs: 2, beforeAll: stubForAll, before: noteBefore, after: noteAfter, afterAll: noteAfterAll}
function eachRunOfEachRow(string uid) returns error? {
    note("test " + uid);
    test:assertEquals(check mailOf(uid), "all");
}

@test:BeforeGroups {value: ["g1"]}
function stubGroupOne() {
    test:stub(directory, {call: "lookup", result: "g1"});
}

@test:BeforeGroups {value: ["g2"]}
function stubGroupTwo() {
    test:stub(directory, {call: "lookup", result: "g2"});
}

@test:Config {groups: ["g1"]}
function inGroupOne() returns error? {
    test:assertEquals(check mailOf("x"), "g1");
}

@test:Config {groups: ["g2"]}
function inGroupTwo() returns error? {
    test:assertEquals(check mailOf("x"), "g2");
}

@test:Config {dependsOn: [inGroupOne, inGroupTwo]}
function afterTheGroups() {
    test:assertError(mailOf("x"), message = "no directory for x");
}

@test:BeforeGroups {value: ["g3"]}
function unexpectedCallInGroupHook() {
    test:stub(directory, {call: "lookup", args: ["ann"], result: "ann"});
    string|error mail = mailOf("bob");
    if mail is string {
        note(mail);
    }
}

@test:Config {groups: ["g3"]}
function inGroupThree() {
}

function failingBeforeAll() {
    panic error("setup broke");
}

@test:Config {beforeAll: failingBeforeAll}
function skippedByBeforeAll() {
}

@test:Config {dependsOn: [skippedByBeforeAll]}
function dependentOfSkipped() {
}

function failingAfterAll() {
    panic error("teardown broke");
}

@test:Config {afterAll: failingAfterAll}
function keepsResultAfterAll() {
}

function stubUnused() {
    test:stub(directory, {call: "lookup", args: ["nobody"], result: "x"});
}

@test:Config {beforeAll: stubUnused}
function unusedBeforeAllRule() {
}
