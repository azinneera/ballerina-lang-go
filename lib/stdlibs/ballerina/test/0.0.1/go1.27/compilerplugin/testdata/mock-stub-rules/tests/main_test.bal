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

import ballerina/ldap;
import ballerina/test;

const SKU = "sku-1";

@test:Config
function stubsMethodsAndResources() {
    test:stub(store,
        {call: "lookup", args: [SKU], result: 2.5},
        {call: "lookup", args: [test:anyString, 2], result: error("out of stock")},
        {call: "tag", args: ["a", "b", "c"], result: "3"},
        {call: "close"},
        {get: "/orders/{id}", path: {id: "o-1"}, query: {verbose: true}, result: {id: "o-1"}},
        {get: "orders/o-2/items", query: {size: 5, cursor: ()}, results: [["a"], []]},
        {post: "/orders", query: {payload: {total: 3}}, result: 7},
        {result: ()}
    );
}

@test:Config
function stubsImportedClass() {
    test:stub(ldap:Client,
        {call: "getEntry", args: ["uid=ann"], result: {mail: "ann@example.com"}},
        {call: "compare", args: ["uid=ann", "uid", "ann"], results: [error("busy"), true]}
    );
}

@test:Config
function stubsHTTP() {
    test:httpStub(api,
        {get: "/orders/{id}", path: {id: "1"}, headers: {"content-type": "application/json"}, status: 201, body: {}},
        {post: "/orders", replies: [{status: 503}, {failure: "connection refused"}, {body: "ok"}]},
        {delete: "orders/{id}", failure: "connection reset"}
    );
}

@test:Config
function ordersSpecificRulesFirst() {
    test:stub(store,
        {call: "lookup", args: ["a"], result: 1.5},
        {call: "lookup", args: [test:anyString], result: 2.5},
        {call: "lookup", result: 3.5},
        {get: "orders/o-1", result: {}},
        {get: "/orders/{id}", path: {id: "o-2"}, result: {}},
        {get: "/orders/{id}", query: {verbose: true}, result: {}},
        {get: "/orders/{id}/items", result: []}
    );
    test:httpStub(api,
        {get: "/a/{id}", headers: {"x-a": "1"}, status: 200},
        {get: "/a/{id}", status: 201},
        {post: "/a/{id}", status: 202},
        {get: "/b", payload: {n: 1}},
        {get: "/b", status: 204}
    );
}

@test:Config
function leavesRuleVariablesToRunTime() {
    test:StubRule rule = {call: "lokup"};
    test:stub(store, rule);
}
