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
function knownUserIsPresent() {
    test:stub(directory, {call: "compare", result: true});
    test:assertEquals(presence("ann"), "present");
}

// Runs after knownUserIsPresent: its stub and recorded call do not carry over, so the real client is
// used, and no LDAP server listens on the configured port.
@test:Config
function unreachableDirectoryIsUnknown() {
    test:assertEquals(presence("ann"), "unknown");
    test:assertEquals(test:callsTo(directory).length(), 1);
}
