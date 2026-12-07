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

@test:Config
function namesMissingMethods() {
    test:stub(store,
        {call: "lokup"},
        {call: "init"},
        {call: "get"}
    );
    test:stub(ldap:Client, {call: "getEntri"});
}

@test:Config
function namesTwoCalls() {
    test:stub(store,
        {call: "lookup", get: "/orders/{id}"},
        {get: "/orders/{id}", post: "/orders"}
    );
}

@test:Config
function givesResultsTwice() {
    test:stub(store, {call: "close", result: (), results: [()]});
    test:stub(store, {call: "close", results: []});
}

@test:Config
function passesArgumentsThatDoNotFit() {
    test:stub(store,
        {call: "lookup", args: ["a", 1, 2]},
        {call: "lookup", args: [5]},
        {call: "lookup", args: ["a", "two"]}
    );
    test:stub(directory, {call: "compare", args: ["uid=ann", "uid", "ann", "extra"]});
}

@test:Config
function matchesResourcePartsOnMethods() {
    test:stub(store,
        {call: "lookup", query: {sku: "a"}},
        {call: "lookup", path: {sku: "a"}},
        {path: {id: "o-1"}}
    );
}

@test:Config
function returnsValuesThatDoNotFit() {
    test:stub(store,
        {call: "lookup", result: "cheap"},
        {call: "close", result: error("closed")},
        {post: "/orders", result: "created"}
    );
    test:stub(store, {call: "lookup", results: [1.5, true]});
    test:stub(directory, {call: "compare", result: "yes"});
}

@test:Config
function namesMissingResources() {
    test:stub(store,
        {get: "/orders/{id}/lines"},
        {put: "/orders"},
        {get: "/invoices/{id}"},
        {get: "/orders/{id}", args: ["o-1"]}
    );
}

@test:Config
function namesMissingQueryParameters() {
    test:stub(store,
        {get: "/orders/{id}", query: {verbos: true}},
        {get: "/orders/{id}", query: {verbose: "yes"}},
        {get: "/orders/{id}/items", query: {max: 5}}
    );
}

@test:Config
function writesBadPaths() {
    test:stub(store,
        {get: "/orders/{id}", path: {ref: "o-1"}},
        {get: "/orders?id=1"},
        {get: "/orders/{id"}
    );
}

@test:Config
function writesBadHTTPRules() {
    test:httpStub(api,
        {get: "/a", post: "/b"},
        {get: "/a/{id}", path: {name: "1"}},
        {get: "/a?x=1"},
        {get: "/b", headers: {"Content-Type": "text/plain"}},
        {get: "/c", replies: []},
        {get: "/d", status: 200, replies: [{status: 201}]},
        {get: "/e", failure: "down", body: "late"},
        {get: "/f", status: 999},
        {get: "/g", replies: [{status: 42}]},
        {get: "/h", replies: [{failure: "down", status: 500}]},
        {path: {id: "1"}},
        {get: "/i", failure: "down", responseHeaders: {"x-a": "1"}},
        {get: "/j", replies: [{failure: "down", headers: {"x-b": "1"}}]},
        {get: "/k/{id"},
        {get: "/l", body: "early", replies: [{status: 200}]},
        {get: "/m", responseHeaders: {"x-c": "1"}, replies: [{status: 200}]}
    );
}

@test:Config
function writesRulesNeverUsed() {
    test:stub(store,
        {call: "lookup", result: 1.5},
        {call: "lookup", args: ["a", 2], result: 2.5},
        {get: "/orders/{id}", query: {verbose: true}},
        {get: "orders/o-1", query: {verbose: true}},
        {result: 1d},
        {call: "close"}
    );
    test:httpStub(api,
        {get: "/n/{id}", headers: {"x-a": "1"}},
        {get: "/n/7", headers: {"x-a": "1", "x-b": "2"}, status: 201},
        {post: "/n", payload: "p"},
        {post: "/n", payload: "p", query: {q: "1"}}
    );
}
