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

// No broker runs: the listener `orders` is not started, because these tests call its handler with
// test:mockEvent.

@test:Config
function orderReservesItsStock() returns error? {
    test:httpStub(inventory, {post: "/reservations", status: 201, body: {id: "r-1"}});
    mqtt:Message message = {topic: "orders/o-1", payload: "SKU-7*3".toBytes()};
    _ = check test:mockEvent(orders, "onMessage", [message]);
    test:assertMatches(test:callsTo(inventory), [{post: "/reservations", payload: {orderId: "o-1", sku: "SKU-7", qty: 3}}]);
}

@test:Config
function messageWithoutQuantityIsRejected() {
    mqtt:Message message = {topic: "orders/o-2", payload: "SKU-7".toBytes()};
    any|error result = test:mockEvent(orders, "onMessage", [message]);
    test:assertError(result, message = "order message 'SKU-7' has no quantity");
}

@test:Config
function inventoryOutageFailsTheMessage() {
    test:httpStub(inventory, {post: "/reservations", status: 503});
    mqtt:Message message = {topic: "orders/o-3", payload: "SKU-7*1".toBytes()};
    any|error result = test:mockEvent(orders, "onMessage", [message]);
    test:assertError(result, message = "Service Unavailable");
}
