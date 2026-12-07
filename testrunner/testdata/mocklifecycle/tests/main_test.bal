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

function failingAfterAll() {
    panic error("teardown broke");
}

@test:Config {afterAll: failingAfterAll}
function afterAllFailsOnce() {
}

@test:Config {dependsOn: [afterAllFailsOnce]}
function dependsOnOnce() {
}

@test:Config {runs: 2, afterAll: failingAfterAll}
function afterAllFailsAfterRuns() {
}

@test:Config {dependsOn: [afterAllFailsAfterRuns]}
function dependsOnRuns() {
}

@test:Config {dataProvider: rows, afterAll: failingAfterAll}
function afterAllFailsAfterRows(string uid) {
    test:assertNotEquals(uid, "");
}

@test:Config {dependsOn: [afterAllFailsAfterRows]}
function dependsOnRows() {
}

@test:Config {dataProvider: rows, runs: 2, afterAll: failingAfterAll}
function afterAllFailsAfterRunsOfRows(string uid) {
    test:assertNotEquals(uid, "");
}

@test:Config {dependsOn: [afterAllFailsAfterRunsOfRows]}
function dependsOnRunsOfRows() {
}

@test:BeforeGroups {value: ["g1"]}
function stubGroupOne() {
    test:stub(directory, {call: "lookup", args: ["a"], result: "A"});
}

@test:BeforeGroups {value: ["g2"]}
function stubGroupTwo() {
    test:stub(directory, {call: "lookup", args: ["b"], result: "B"});
}

@test:Config {groups: ["g1"]}
function group1First() returns error? {
    test:assertEquals(check mailOf("a"), "A");
}

@test:Config {groups: ["g2"]}
function group2First() returns error? {
    test:assertEquals(check mailOf("b"), "B");
}

@test:Config {groups: ["g1", "g2"]}
function group3InBoth() returns error? {
    test:assertEquals(check mailOf("a"), "A");
    test:assertEquals(check mailOf("b"), "B");
}

@test:Config {groups: ["g2"]}
function group4TwoAsksForOne() returns error? {
    _ = check mailOf("a");
}

@test:Config {groups: ["g1"]}
function group5OneLast() returns error? {
    test:assertEquals(check mailOf("a"), "A");
}

@test:Config {groups: ["g2"]}
function group6TwoLast() returns error? {
    test:assertEquals(check mailOf("b"), "B");
}

@test:Config {dependsOn: [group1First, group2First, group3InBoth, group5OneLast, group6TwoLast]}
function groupStubsCleared() {
    test:assertError(mailOf("a"), message = "no directory for a");
    test:assertError(mailOf("b"), message = "no directory for b");
}

function stubThenFailBefore() {
    test:stub(directory, {call: "lookup", args: ["y"], result: "Y"});
    panic error("before broke");
}

@test:Config {before: stubThenFailBefore}
function scope1BeforeFails() {
}

@test:Config
function scope2AfterBeforeFailed() {
    test:assertError(mailOf("y"), message = "no directory for y");
}

function stubForAll() {
    test:stub(directory, {call: "lookup", args: ["z"], result: "Z"});
}

@test:Config {beforeAll: stubForAll}
function scope3BodyPanics() {
    test:stub(directory, {call: "lookup", args: ["q"], result: "Q"});
    panic error("body broke");
}

@test:Config
function scope4AfterPanic() {
    test:assertError(mailOf("z"), message = "no directory for z");
    test:assertError(mailOf("q"), message = "no directory for q");
}

function failingAfter() {
    panic error("after broke");
}

@test:Config {after: failingAfter}
function scope5AfterFails() returns error? {
    test:stub(directory, {call: "lookup", args: ["w"], result: "W"});
    test:assertEquals(check mailOf("w"), "W");
}

@test:Config
function scope6AfterAfterFailed() {
    test:assertError(mailOf("w"), message = "no directory for w");
}
