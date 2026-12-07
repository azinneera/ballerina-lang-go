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

# A message a client sent.
#
# For `mqtt:Client->publish`: `destination` is the topic; `body` is the payload as a JSON object or
# array when the payload is one in UTF-8, otherwise as a string when it is UTF-8 text, otherwise as
# `byte[]`; `properties` holds `qos` and `retained`, plus `responseTopic` and `correlationData` when
# the message gives them.
#
# + destination - Topic, queue, subject or routing key
# + body - The message body
# + properties - Per connector, e.g. MQTT `qos` and `retained`
public type Message record {|
    string destination = "";
    anydata body;
    map<anydata> properties = {};
|};

# What a message sender sent, oldest first. Sends are recorded, not delivered.
public isolated class MessageStore {
    # The messages the code sent, oldest first.
    #
    # + return - The messages
    public isolated function messages() returns Message[] {
        Message[]|error messages = storedMessages(self).cloneWithType();
        if messages is error {
            panic messages;
        }
        return messages;
    }
}

isolated function storedMessages(MessageStore store) returns anydata = external;

# Opts a message sender in: as long as the place this is called from lasts (the test execution, a
# `beforeAll`, a group's hooks or the suite), its sends are recorded in the returned store, not
# delivered. Supported senders: `mqtt:Client` (`publish` is recorded and returns a delivery token;
# `close`, `disconnect` and `reconnect` return nil; `isConnected` returns true; any other call fails the
# test). `test:stub` rules on the same target are tried first, so they answer the other calls or make a
# send fail. `test:callsTo` still lists every call.
#
# + target - A sender the package creates (a module-level variable set by `new`), or a sender class
# + return - The store the sends are recorded in
public function messageStub(ClientTarget target) returns MessageStore {
    MessageStore store = new;
    addMessageStub(target, store);
    return store;
}

isolated function addMessageStub(ClientTarget target, MessageStore store) = external;

# Calls remote method `method` of the service attached to `listener` and returns its result. The call does
# not go through the listener: a listener used with `mockEvent` is not started.
#
# + 'listener - The listener the service is attached to: a module-level listener variable set by `new`, or a
# listener class (every instance created outside the test files, including inline ones such as
# `service on new kafka:Listener(...)`)
# + method - The remote method, e.g. "onMessage"
# + args - The method's arguments
# + 'service - The service's attach point, when several are attached (for a class, to listeners of that class)
# + return - What the handler returned
public isolated function mockEvent(object {}|typedesc<object {}> 'listener, string method, any[] args = [],
        string? 'service = ()) returns any|error = external;
