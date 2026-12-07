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
import ballerina/mqtt;

public class Counter {
    int count = 0;
}

final Counter counter = new;

final mqtt:Client connected = checkpanic connect("connected");

final mqtt:Listener events = checkpanic listen();

final http:Client api = check new ("http://localhost:9090");

listener mqtt:Listener feed = new ("tcp://localhost:1883", "feed", "feed/#");

listener mqtt:Listener quiet = new ("tcp://localhost:1883", "quiet", "quiet/#");

listener http:Listener web = new (9090);

service "a" on feed {
    remote function onMessage(mqtt:Message message, mqtt:Caller caller) returns error? {
        if message.payload.length() > 0 {
            check caller->complete();
        }
    }
}

service "b" on feed {
    remote function onMessage(mqtt:Message message) returns error? {
        if message.payload.length() == 0 {
            return error("empty");
        }
    }
}

listener mqtt:Listener alarms = new ("tcp://localhost:1883", "alarms", "alarms/#");

service "c" on alarms {
    remote function onMessage(mqtt:Message message, mqtt:Client relay) returns error? {
        if message.payload.length() > 0 {
            _ = check relay->publish("relayed", message);
        }
    }
}

service on web {
    resource function get status() returns string {
        return "ok";
    }
}

public function connect(string id) returns mqtt:Client|error {
    return new ("tcp://localhost:1883", id);
}

public function listen() returns mqtt:Listener|error {
    return new ("tcp://localhost:1883", "events", "events/#");
}

public function total() returns int {
    return counter.count;
}
