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

function dn(string uid) returns string => "uid=" + uid + ",ou=people";

# Returns the user's mail address in lower case.
public function mailOf(string uid) returns string|error {
    Person person = check directory->getEntry(dn(uid));
    return person.mail.toLowerAscii();
}

# Tells whether the directory knows the user, asking twice when the directory is busy.
public function isPresent(string uid) returns boolean|error {
    foreach int _ in 1 ... 2 {
        boolean|error found = directory->compare(dn(uid), "uid", uid);
        if found is boolean {
            return found;
        }
    }
    return error("directory unavailable");
}
