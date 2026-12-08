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

any attached = ();

# An event source; the real one polls a feed.
public class Feed {
    public function attach(service object {} s, string[]|string? name = ()) returns error? {
        attached = [s, name];
    }

    public function detach(service object {} s) returns error? {
        attached = s;
    }

    public function 'start() returns error? {
    }

    public function gracefulStop() returns error? {
    }

    public function immediateStop() returns error? {
    }

    public function poll() returns string|error {
        return "real";
    }
}

listener Feed feed = new;

// A call on the listener during module start-up: tests target the listener
// with test:mockEvent, so it is a stand-in that answers no such call.
final string|error firstPoll = feed.poll();

# Returns what the first poll gave.
public function firstPolled() returns string|error {
    return firstPoll;
}

service "orders" on feed {
    remote function onOrder(string id) returns string {
        return id;
    }
}
