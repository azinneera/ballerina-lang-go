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
import ballerina/uuid;

@test:Config
function replacesImportedFunction() {
    test:replaceReturn(uuid:createType4AsString, "order-1");
    test:assertEquals(orderId(), "order-1");
}

@test:Config
function fakeOfAnotherType() {
    test:replace(price, function(string sku) returns string => sku);
    test:assertEquals(price("book"), 10d);
}

@test:Config
function fakeCallsTarget() {
    test:replace(price, function(string sku) returns decimal => price(sku) + 1d);
    test:assertEquals(price("book"), 11d);
}

@test:Config
function valueOfAnotherType() returns error? {
    test:replaceReturn(fetchRate, "1.1");
    test:assertEquals(check fetchRate("EUR"), 1.1d);
}

@test:Config
function callsOfUnreplaced() {
    test:assertEquals(stock(), 1);
    test:assertEquals(test:calls(stock).length(), 1);
}

@test:Replace {target: "sendMail"}
function fakeMail(string to) returns string {
    return to;
}
