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

final mqtt:Client audit = check new ("tcp://localhost:1883", "payment-auditor");

service "payments" on new mqtt:Listener("tcp://localhost:1883", "payment-handler", "payments/#", manualAcks = true) {
    # Records a payment in the audit log, then acknowledges it. A payment that cannot be acknowledged
    # is reported on "payments/unacked" and the handler fails.
    #
    # + message - The payment
    # + caller - Acknowledges the payment
    # + return - An error if the payment cannot be recorded or acknowledged
    remote function onMessage(mqtt:Message message, mqtt:Caller caller) returns error? {
        _ = check audit->publish("audit/payments", {payload: message.payload});
        error? acked = caller->complete();
        if acked is error {
            _ = check audit->publish("payments/unacked", {payload: message.payload});
            return acked;
        }
    }
}
