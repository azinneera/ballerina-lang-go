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

final ldap:Client directory = check new ({
    hostName: "localhost",
    port: 3899,
    domainName: "cn=admin,dc=example,dc=com",
    password: "secret"
});

# Tells whether the directory knows the user: "present", "absent", or "unknown" when it cannot be asked.
public function presence(string uid) returns string {
    string dn = "uid=" + uid + ",ou=people";
    boolean|error found = directory->compare(dn, "uid", uid);
    if found is error {
        return "unknown";
    }
    return found ? "present" : "absent";
}
