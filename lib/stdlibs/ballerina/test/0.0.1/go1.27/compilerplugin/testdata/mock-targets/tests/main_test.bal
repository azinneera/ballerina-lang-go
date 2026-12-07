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
import ballerina/mqtt;
import ballerina/test;

@test:Config
function stubDirectory() {
    test:stub(ldap:Client, {call: "getEntry", result: ()});
}

@test:Config
function stubAlerts() {
    test:MessageStore _ = test:messageStub(mqtt:Client);
}

@test:Config
function stubsVariable() {
    test:stub(alerts, {call: "isConnected", result: true});
    test:MessageStore _ = test:messageStub(alerts);
    test:ClientCall[] _ = test:callsTo(alerts);
}

@test:Config
function readsCreated() {
    anydata[][] _ = test:created(audit);
    anydata[][] _ = test:created(target = ldap:Client);
}

@test:Config
function mocksEvent() returns error? {
    mqtt:Message message = {payload: "o-1".toBytes()};
    any _ = check test:mockEvent(orders, "onMessage", [message]);
    test:ClientCall[] _ = test:callsTo(mqtt:Caller);
}

@test:Config
function mocksEventOfClass() returns error? {
    mqtt:Message message = {payload: "o-1".toBytes()};
    any _ = check test:mockEvent(mqtt:Listener, "onMessage", [message], 'service = "orders");
}

@test:Config
function replacesFunctions() {
    test:replaceReturn(fetchLimit, 5d);
    test:replace(sendAudit, fakeAudit);
}

@test:Replace {target: "sendAudit"}
function fakeAudit(string message) returns string {
    return "fake:" + message;
}
