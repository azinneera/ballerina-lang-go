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
function publishesAcceptedOrder() returns error? {
    test:MessageStore sent = test:messageStub(events);
    int messageId = check accept({id: "A1", qty: 2, total: 20.5});
    test:assertMatches(sent.messages(), [
        {destination: "orders/accepted", body: {id: "A1", qty: 2, total: 20.5}, properties: {qos: 1, retained: false}}
    ]);
    test:assertTrue(messageId > 0);
}

@test:Config
function raisesLargeOrder() returns error? {
    test:MessageStore sent = test:messageStub(events);
    _ = check accept({id: "B7", qty: 1, total: 1200});
    test:assertMatches(sent.messages(), [
        {destination: "orders/accepted", body: {id: "B7"}},
        {destination: "alerts/high", body: "B7 needs review", properties: {qos: 2, retained: true}}
    ]);
}

@test:Config
function rejectsInvalidOrder() {
    test:MessageStore sent = test:messageStub(events);
    test:assertError(accept({id: "C1", qty: 0, total: 5}), message = "invalid order");
    test:assertMatches(sent.messages(), []);
}

@test:Config
function sendsAreCalls() returns error? {
    test:MessageStore _ = test:messageStub(events);
    _ = check accept({id: "D4", qty: 3, total: 9});
    test:assertMatches(test:callsTo(events), [{call: "publish", args: ["orders/accepted", {qos: 1}]}]);
}
