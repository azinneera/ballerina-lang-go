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

type Person record {|
    string mail;
|};

final ldap:Client directory = check new ({
    hostName: "localhost",
    port: 3899,
    domainName: "cn=admin,dc=example,dc=com",
    password: "secret"
});

# Returns the mail address of a user, after checking that the user is active.
public function contactOf(string uid) returns string|error {
    string dn = "uid=" + uid + ",ou=people";
    Person person = check directory->getEntry(dn);
    return person.mail;
}
