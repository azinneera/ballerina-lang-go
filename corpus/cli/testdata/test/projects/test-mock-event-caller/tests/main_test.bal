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

import ballerina/mqtt;
import ballerina/test;

// No broker runs: the inline listener of the service is not started, because these tests name its
// class in test:mockEvent.

@test:Config
function paymentIsAuditedThenAcked() returns error? {
    test:MessageStore sent = test:messageStub(audit);
    mqtt:Message payment = {payload: "p-1".toBytes()};
    _ = check test:mockEvent(mqtt:Listener, "onMessage", [payment]);
    test:assertMatches(sent.messages(), [{destination: "audit/payments", body: "p-1"}]);
    test:assertMatches(test:callsTo(mqtt:Caller), [{call: "complete"}]);
}

@test:Config
function failedAckIsReported() {
    test:MessageStore sent = test:messageStub(audit);
    test:stub(mqtt:Caller, {call: "complete", result: error("connection lost")});
    mqtt:Message payment = {payload: "p-2".toBytes()};
    any|error result = test:mockEvent(mqtt:Listener, "onMessage", [payment], 'service = "payments");
    test:assertError(result, message = "connection lost");
    test:assertMatches(sent.messages(), [{destination: "audit/payments"}, {destination: "payments/unacked", body: "p-2"}]);
}
