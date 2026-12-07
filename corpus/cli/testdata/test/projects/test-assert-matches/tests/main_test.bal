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
function orderMatches() returns error? {
    Order o = check placeOrder("book", 2, 7.5);
    test:assertMatches(o, {id: test:anyUuid, item: "book", qty: test:anyInt, total: 15, tags: test:contains("book")});
    test:assertMatches(o.tags, [test:anyString, test:ofType(string)]);
    test:assertMatches(o, test:ofType(Order));
}

@test:Config
function rejectsZeroQty() {
    test:assertError(placeOrder("book", 0, 7.5), message = "qty must be positive");
    test:assertError(placeOrder("book", 0, 7.5), messageContains = "positive");
}

@test:Config
function orderMismatch() returns error? {
    Order o = check placeOrder("pen", 3, 2);
    // The id is random, so the failing comparison leaves it out of the actual value.
    test:assertMatches({item: o.item, total: o.total, tags: o.tags}, {item: "book", total: 5, tags: ["new", "pen", "sale"]});
}

@test:Config
function errorMismatch() {
    test:assertError(placeOrder("pen", 0, 2), messageContains = "negative");
}

type Priced record {|
    decimal total;
|};

type Counted record {|
    int total;
|};

@test:Config
function ofTypeDoesNotConvert() {
    Counted counted = {total: 2};
    test:assertMatches(counted, test:ofType(Priced));
}

type NotFoundError distinct error;

@test:Config
function errorTypeMismatch() {
    test:assertError(placeOrder("pen", 0, 2), NotFoundError, message = "qty must be positive");
}
