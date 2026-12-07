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

import mockreplace.util;

public function price(string sku) returns decimal => sku == "book" ? 12d : 1d;

public function quote(string sku, int qty) returns decimal => price(sku) * <decimal>qty;

public function cartTotal(string[] skus) returns decimal => util:sumOver(skus, price);

public function fetchRate(string currency) returns decimal|error {
    return error("rates service not reachable for " + currency);
}

public function convert(decimal amount, string currency) returns decimal|error {
    decimal|error rate = fetchRate(currency);
    if rate is error {
        rate = fetchRate(currency);
    }
    return amount * check rate;
}

public function ship(string country, decimal weight, int boxes, boolean express, boolean insured,
        string carrier = "post", string... notes) returns decimal {
    decimal cost = weight * (express ? 4d : 2d) * <decimal>boxes + (insured ? 1d : 0d);
    if country != "NL" {
        cost += 5d;
    }
    return carrier == "post" ? cost : cost + <decimal>notes.length();
}

public function shipFast() returns decimal => ship("NL", 1.5d, 2, express = true, insured = false);

public function shipGift() returns decimal => ship("BE", 2d, 1, false, true, "dhl", "fragile", "gift");

public function sendMail(string to) returns string => "sent:" + to;

public function welcome(string user) returns string => sendMail(user + "@example.com");

public function tax(decimal amount) returns decimal => amount * 0.21d;

public function count() returns int => 0;

public type Item record {|
    string sku;
|};

public function item(string sku) returns Item => {sku};

public function itemSku(string sku) returns string => item(sku).sku;

public function stop(string reason) returns never {
    panic error(reason);
}

public function guard(int n) returns int {
    if n < 0 {
        stop("negative");
    }
    return n;
}

string[] events = [];

public function audit(string event) {
    events.push(event);
}

public function checkout(string sku) returns decimal {
    audit("checkout " + sku);
    return price(sku);
}

public isolated function parse(string text) returns int|error => int:fromString(text);

public function parseInWorker(string text) returns int|error {
    worker w returns int|error {
        return parse(text);
    }
    return wait w;
}

public function parseStarted(string text) returns int|error {
    future<int|error> f = start parse(text);
    return wait f;
}

public function factorial(int n) returns int => n <= 1 ? 1 : n * factorial(n - 1);
