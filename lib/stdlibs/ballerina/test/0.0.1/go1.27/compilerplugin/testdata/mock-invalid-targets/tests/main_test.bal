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

import ballerina/http;
import ballerina/mqtt;
import ballerina/test;
import ballerina/uuid;

@test:Config
function stubsLocalClient() returns error? {
    test:stub(check connect("local"), {call: "isConnected", result: true});
}

@test:Config
function stubsVariableNotSetByNew() {
    test:stub(connected, {call: "isConnected", result: true});
}

@test:Config
function stubsHttpClientVariable() {
    test:stub(api, {call: "get"});
}

@test:Config
function stubsHttpClientClass() {
    test:stub(http:Client, {call: "get"});
}

@test:Config
function httpStubsOtherClass() {
    test:httpStub(mqtt:Client, {get: "/status"});
}

@test:Config
function httpStubsOtherVariable() {
    test:httpStub(counter, {get: "/status"});
}

@test:Config
function messageStubsHttpClientClass() {
    test:MessageStore _ = test:messageStub(http:Client);
}

@test:Config
function messageStubsHttpClientVariable() {
    test:MessageStore _ = test:messageStub(api);
}

@test:Config
function mocksListenerNotSetByNew() returns error? {
    any _ = check test:mockEvent(events, "onMessage");
}

@test:Config
function mocksEventOfNonListenerVariable() returns error? {
    any _ = check test:mockEvent(connected, "onMessage");
}

@test:Config
function mocksEventOfNonListenerClass() returns error? {
    any _ = check test:mockEvent(Counter, "onMessage");
}

@test:Config
function mocksEventOfHttpListener() returns error? {
    any _ = check test:mockEvent(web, "get");
    any _ = check test:mockEvent(http:Listener, "get");
}

@test:Config
function mocksEventWithoutService() returns error? {
    any _ = check test:mockEvent(quiet, "onMessage");
}

@test:Config
function mocksEventOfAmbiguousService() returns error? {
    any _ = check test:mockEvent(feed, "onMessage", [{payload: [1]}]);
}

@test:Config
function mocksEventOfMissingService() returns error? {
    any _ = check test:mockEvent(feed, "onMessage", [{payload: [2]}], 'service = "c");
}

@test:Config
function mocksEventOfMissingMethod() returns error? {
    any _ = check test:mockEvent(feed, "onMesage", [{payload: [3]}], "a");
}

@test:Config
function mocksEventWithTooManyArgs() returns error? {
    any _ = check test:mockEvent(feed, "onMessage", [{payload: [4]}, 1], "a");
}

@test:Config
function mocksEventWithWrongArg() returns error? {
    any _ = check test:mockEvent(feed, "onMessage", ["text"], "b");
}

@test:Config
function mocksEventWithUntypedRecord() returns error? {
    any _ = check test:mockEvent(feed, "onMessage", [{payload: [5]}], "b");
}

@test:Config
function mocksEventOfCollidingCallers() returns error? {
    mqtt:Message message = {payload: [6]};
    any _ = check test:mockEvent(feed, "onMessage", [message], "a");
    any _ = check test:mockEvent(mqtt:Listener, "onMessage", [message], "c");
}

@test:Config
function readsLocalClient() returns error? {
    anydata[][] _ = test:created(check connect("local"));
}

@test:Config
function readsNonClientClass() {
    anydata[][] _ = test:created(Counter);
}

@test:Config
function readsNonClientVariable() {
    anydata[][] _ = test:created(counter);
}

@test:Config
function readsCallsOfUnstubbedClass() {
    test:ClientCall[] _ = test:callsTo(mqtt:Client);
}

@test:Config
function readsCallsOfUnstubbedVariable() {
    test:ClientCall[] _ = test:callsTo(connected);
}

@test:Config
function replacesImportedFunction() {
    test:replaceReturn(uuid:createType4AsString, "id");
}

@test:Config
function replacesLocalFunction() {
    function () returns int local = total;
    test:replaceReturn(local, 2);
}

@test:Replace {target: "missing"}
function fakeMissing() returns int {
    return 0;
}
