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

final mqtt:Client alerts = check new ("tcp://localhost:1883", "alerter");

# Raises an alert for the order on "alerts/high". The topic is misspelt, so a test expecting "alerts/high"
# fails on the publish below.
#
# + orderId - The order to raise
# + return - An error if the send fails
public function raise(string orderId) returns error? {
    _ = check alerts->publish("alert/high", {payload: orderId.toBytes()});
}

# Subscribes to acknowledgements of raised alerts.
#
# + return - An error if the subscription fails
public function watchAcks() returns error? {
    check alerts->subscribe("alerts/ack");
}
