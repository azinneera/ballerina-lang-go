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
function notFoundView() {
    test:assertMatches(notFound("o-9"), {
        status: 404,
        headers: {"x-order-id": "o-9", "cache-control": ["no-store", "private"], "content-type": test:anyString},
        body: {message: "order o-9 not found"}
    });
}

@test:Config
function emptyBodyIsNil() {
    test:assertMatches(emptyOk(), {status: 204, body: ()});
}

@test:Config
function statusMismatch() {
    test:assertMatches(notFound("o-1"), {status: 200, body: {message: "ok"}});
}

@test:Config
function nestedResponse() {
    test:assertMatches({id: "o-2", response: notFound("o-2")}, {response: {status: 200}});
}
