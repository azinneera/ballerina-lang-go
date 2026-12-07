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

public type Order record {|
    string id;
    int qty;
    decimal total;
|};

final mqtt:Client events = check new ("tcp://localhost:1883", "order-service");

# Publishes an accepted order to "orders/accepted", at least once. An order of 1000 or more is also raised
# on "alerts/high", exactly once and retained, for review.
#
# + 'order - The order
# + return - The id of the accepted order's message, or an error for an invalid order or a failed send
public function accept(Order 'order) returns int|error {
    if 'order.id == "" || 'order.qty <= 0 {
        return error("invalid order");
    }
    mqtt:DeliveryToken token = check events->publish("orders/accepted", {payload: 'order.toString().toBytes(), qos: 1});
    if 'order.total >= 1000d {
        _ = check events->publish("alerts/high", {payload: ('order.id + " needs review").toBytes(), qos: 2, retained: true});
    }
    return token.messageId;
}
