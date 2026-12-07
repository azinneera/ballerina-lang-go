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

import ballerina/http;
import ballerina/ldap;

public type Page record {|
    int size = 10;
    string? cursor = ();
|};

public client class Store {
    remote function lookup(string sku, int quantity = 1) returns decimal|error {
        return sku != "" && quantity > 0 ? 1d : 0d;
    }

    remote function tag(string... labels) returns string {
        return labels.length().toString();
    }

    function close() {
    }

    resource function get orders/[string id](boolean verbose = false) returns json {
        return {id, verbose};
    }

    resource function get orders/[string id]/items(*Page page) returns string[] {
        return [id, page.size.toString()];
    }

    resource function post orders(json payload) returns int {
        return payload is () ? 0 : 1;
    }
}

final Store store = new Store();

final ldap:Client directory = check new ({
    hostName: "localhost",
    port: 3899,
    domainName: "cn=admin,dc=example,dc=com",
    password: "secret"
});

final http:Client api = check new ("http://localhost:9591");

public function clients() returns [Store, ldap:Client, http:Client] {
    return [store, directory, api];
}
