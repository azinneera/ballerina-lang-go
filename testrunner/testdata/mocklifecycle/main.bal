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

# A directory client; the real one has no directory to ask.
public client class Directory {
    remote function lookup(string uid) returns string|error {
        return error("no directory for " + uid);
    }
}

final Directory directory = new;

string[] events = [];

# Returns the mail address of a user.
public function mailOf(string uid) returns string|error {
    return directory->lookup(uid);
}

# Records that something happened.
public function note(string event) {
    events.push(event);
}

# Returns what happened, oldest first.
public function trace() returns string[] {
    return events;
}
