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
function bookingReferenceInUpperCase() returns error? {
    test:stub(airline, {call: "book", result: "ba1-ok"});
    test:assertEquals(check bookFlight("BA1"), "BA1-OK");
}

@test:Config
function soldOutFlightFails() {
    test:stub(airline, {call: "book", args: ["XX9"], result: error("sold out")});
    test:assertError(bookFlight("XX9"), message = "sold out");
}
