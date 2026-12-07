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

// The receipts the suite's sendReceipt received: email and total.
[string, decimal][] receipts = [];

@test:Replace {target: "sendReceipt"}
function keepReceipt(string email, decimal total) returns error? {
    receipts.push([email, total]);
}

@test:Config
function quoteMultipliesTheUnitPrice() {
    test:replace(basePrice, function(string sku) returns decimal => sku == "book" ? 10d : 0d);
    test:assertEquals(quote("book", 3), 30d);
}

@test:Config
function cartTotalPricesEveryItem() {
    test:replaceReturn(basePrice, 2d, 3d);
    test:assertEquals(cartTotal(["book", "pen", "pen"]), 8d);
    anydata[][] priced = from test:FunctionCall c in test:calls(basePrice) select c.args;
    test:assertEquals(priced, [["book"], ["pen"], ["pen"]]);
}

@test:Config
function convertRetriesOnce() returns error? {
    test:replaceReturn(fetchRate, error("timeout"), 1.1d);
    test:assertEquals(check convert(100d, "EUR"), 110d);
    test:FunctionCall[] calls = test:calls(fetchRate);
    test:assertEquals(calls.length(), 2);
    test:assertEquals(calls[1].args, ["EUR"]);
}

@test:Config
function convertGivesUpAfterTwoErrors() {
    test:replaceReturn(fetchRate, error("timeout"));
    test:assertError(convert(100d, "EUR"), message = "timeout");
    test:assertEquals(test:calls(fetchRate).length(), 2);
}

@test:Config
function promoPricePassesBothCodes() {
    test:replace(discount, function(decimal amount, decimal rate, string... codes) returns decimal =>
        amount * rate + <decimal>codes.length());
    test:assertEquals(promoPrice(100d), 88d);
    test:assertEquals(test:calls(discount)[0].args, [100d, 0.1d, ["XMAS", "VIP"]]);
}

@test:Config
function memberCheckoutTakesTwentyPercent() returns error? {
    test:replaceReturn(basePrice, 10d);
    test:replaceReturn(shipping, 4d);
    test:assertEquals(check checkout("ann@example.com", "book", 2, true), 20d);
    test:assertEquals(test:calls(discount).length(), 0);
    test:assertEquals(test:calls(shipping)[0].args, ["NL", 1.0d, 1, false, false, "post"]);
    test:assertEquals(receipts[receipts.length() - 1], ["ann@example.com", 20d]);
}

@test:Config
function checkoutSendsTheReceipt() returns error? {
    test:replaceReturn(basePrice, 10d);
    test:replaceReturn(shipping, 0d);
    test:assertEquals(check checkout("bob@example.com", "pen", 1, false), 9d);
    test:assertEquals(test:calls(sendReceipt), [{args: ["bob@example.com", 9d], result: ()}]);
}
