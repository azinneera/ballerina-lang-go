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

final mqtt:Client alerts = check new ("tcp://localhost:1883", "alerts");

final mqtt:Client audit = checkpanic new ("tcp://localhost:1883", "audit");

listener mqtt:Listener orders = new ("tcp://localhost:1883", "orders", "orders/#");

service "orders" on orders {
    remote function onMessage(mqtt:Message message, mqtt:Caller caller) returns error? {
        if message.payload.length() > 0 {
            check caller->complete();
        }
    }
}

public function clients() returns [mqtt:Client, mqtt:Client, mqtt:Listener] {
    return [alerts, audit, orders];
}

public function fetchLimit(string id) returns decimal {
    return id.length() > 0 ? 10d : 0d;
}

public function sendAudit(string message) returns string {
    return "audit:" + message;
}
