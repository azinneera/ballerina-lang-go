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
function stubbedDirectoryAnswers() {
    test:stub(directory, {call: "getEntry", result: {mail: "ann@example.com"}});
    test:assertEquals(mailOrUnknown("ann"), "ann@example.com");
}

// No LDAP server listens on the configured port, so the real client, connected on first use, fails.
@test:Config
function unreachableDirectoryGivesUnknown() {
    test:assertEquals(mailOrUnknown("ann"), "unknown");
    test:assertEquals(mailOrUnknown("bob"), "unknown");
}
