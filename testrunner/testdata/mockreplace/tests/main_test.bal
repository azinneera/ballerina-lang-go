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

@test:Replace {target: "sendMail"}
function fakeMail(string to) returns string => "fake:" + to;

@test:BeforeSuite
function replaceForSuite() {
    test:replaceReturn(tax, 0d, 9d);
}

@test:Config
function suiteHookScope() {
    test:assertEquals(tax(100d), 0d);
}

@test:Config
function fakeWithLogic() {
    test:replace(price, function(string sku) returns decimal => sku == "book" ? 2d : 0d);
    test:assertEquals(quote("book", 3), 6d);
}

@test:Config {dependsOn: [fakeWithLogic]}
function realAfterTheTest() {
    test:assertEquals(quote("book", 1), 12d);
}

@test:Config
function valuesInSequence() {
    test:replaceReturn(price, 2d, 3d);
    test:assertEquals(cartTotal(["a", "b", "c"]), 8d);
    anydata[][] args = from test:FunctionCall c in test:calls(price) select c.args;
    test:assertEquals(args, [["a"], ["b"], ["c"]]);
}

@test:Config
function retryAfterError() returns error? {
    test:replaceReturn(fetchRate, error("timeout"), 1.5d);
    test:assertEquals(check convert(10d, "EUR"), 15d);
    test:FunctionCall[] calls = test:calls(fetchRate);
    test:assertEquals(calls.length(), 2);
    test:assertEquals(calls[0].args, ["EUR"]);
    test:assertTrue(calls[0].result is error);
    test:assertEquals(calls[1].result, 1.5d);
}

@test:Config
function numberConverted() {
    test:replaceReturn(price, 4);
    test:assertEquals(quote("pen", 2), 8d);
}

@test:Config
function defaultsNamedAndRest() {
    test:replaceReturn(ship, 3d);
    test:assertEquals(shipFast() + shipGift(), 6d);
    test:FunctionCall[] calls = test:calls(ship);
    test:assertEquals(calls[0].args, ["NL", 1.5d, 2, true, false, "post", []]);
    test:assertEquals(calls[1].args, ["BE", 2d, 1, false, true, "dhl", ["fragile", "gift"]]);
}

@test:Config
function restPassedToFake() {
    test:replace(ship, function(string country, decimal weight, int boxes, boolean express, boolean insured,
            string carrier, string... notes) returns decimal =>
        country == "BE" && carrier == "dhl" && insured && !express ? <decimal>(notes.length() * boxes) + weight : 0d);
    test:assertEquals(shipGift(), 4d);
}

@test:Config
function suiteReplacement() {
    test:assertEquals(welcome("ann"), "fake:ann@example.com");
    test:assertEquals(test:calls(sendMail)[0].args, ["ann@example.com"]);
}

@test:Config
function testReplacementBeforeSuiteReplacement() {
    test:replaceReturn(sendMail, "test");
    test:assertEquals(welcome("bob"), "test");
}

function replaceForAll() {
    test:replaceReturn(price, 5d);
}

@test:Config {runs: 2, beforeAll: replaceForAll}
function beforeAllScope() {
    test:assertEquals(quote("book", 1), 5d);
}

@test:BeforeGroups {value: ["cheap"]}
function replaceForGroup() {
    test:replaceReturn(price, 1d, 7d);
}

@test:Config {groups: ["cheap"]}
function groupScope() {
    test:assertEquals(quote("book", 2), 2d);
}

@test:Config {dependsOn: [groupScope, beforeAllScope]}
function realAfterTheScopes() {
    test:assertEquals(quote("book", 1), 12d);
}

@test:Config
function unusedReplacement() {
    test:replaceReturn(count, 1);
}

@test:Config
function valueDoesNotFit() {
    string many = "many";
    test:replaceReturn(count, many);
    test:assertEquals(count(), 0);
}

@test:Config
function valueNeverReturned() {
    test:replaceReturn(count, 1, 2);
    test:assertEquals(count(), 1);
}

@test:Config
function everyValueReturned() {
    test:replaceReturn(count, 1, 2);
    test:assertEquals([count(), count()], [1, 2]);
}

@test:Config
function lastValueRepeats() {
    test:replaceReturn(count, 1, 2);
    test:assertEquals([count(), count(), count()], [1, 2, 2]);
}

function replaceTwoForAll() {
    test:replaceReturn(count, 1, 2);
}

@test:Config {beforeAll: replaceTwoForAll}
function beforeAllValueNeverReturned() {
    test:assertEquals(count(), 1);
}

@test:Config
function recordNotConverted() {
    map<anydata> raw = {sku: "x"};
    test:replaceReturn(item, raw);
    string|error sku = trap itemSku("a");
    test:assertTrue(sku is error);
}

@test:Config
function neverReturning() {
    test:replace(stop, function(string reason) returns never {
        panic error("fake " + reason);
    });
    int|error guarded = trap guard(-1);
    test:assertTrue(guarded is error && guarded.message() == "fake negative");
    test:FunctionCall[] calls = test:calls(stop);
    test:assertEquals(calls.length(), 1);
    test:assertEquals(calls[0].args, ["negative"]);
    anydata|error result = calls[0].result;
    test:assertTrue(result is error && result.message() == "fake negative");
}

@test:Config
function nilReturning() {
    test:replaceReturn(audit, ());
    test:replaceReturn(price, 3d);
    test:assertEquals(checkout("pen"), 3d);
    test:assertEquals(test:calls(audit)[0].args, ["checkout pen"]);
}

@test:Config
function recursive() {
    test:replace(factorial, function(int n) returns int => n * 100);
    test:assertEquals(factorial(3), 300);
    test:assertEquals(test:calls(factorial).length(), 1);
}

@test:Config {dependsOn: [recursive]}
function recursiveRealAfterTheTest() {
    test:assertEquals(factorial(5), 120);
}

function parseRows() returns map<[string, int]> => {
    fake: ["fake", 1],
    values: ["values", 2],
    real: ["real", 42]
};

@test:Config {dataProvider: parseRows}
function replacedPerRow(string how, int want) returns error? {
    if how == "fake" {
        test:replace(parse, isolated function(string text) returns int|error => text.length() - 1);
    } else if how == "values" {
        test:replaceReturn(parse, 2);
    }
    test:assertEquals(check parseInWorker("42"), want);
    test:assertEquals(check parseStarted("42"), want);
    if how != "real" {
        test:assertEquals(test:calls(parse).length(), 2);
    }
}
