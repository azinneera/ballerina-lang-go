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

test:MessageStore? beforeAllStore = ();
test:MessageStore? groupStore = ();

function stubEventsForAllRows() {
    beforeAllStore = test:messageStub(events);
}

function rows() returns map<[string]> => {first: ["R1"], second: ["R2"]};

// A beforeAll message stub records the sends of every execution of its test.
@test:Config {dataProvider: rows, beforeAll: stubEventsForAllRows}
function everyRowIsRecorded(string id) returns error? {
    _ = check accept({id, qty: 1, total: 5});
    test:Message[] sent = (<test:MessageStore>beforeAllStore).messages();
    test:assertMatches(sent[sent.length() - 1], {destination: "orders/accepted", body: {id}});
}

// A message stub set in the test itself is nearer than the beforeAll one: it records the send.
@test:Config {beforeAll: stubEventsForAllRows}
function ownStubRecords() returns error? {
    test:MessageStore own = test:messageStub(events);
    _ = check accept({id: "N1", qty: 1, total: 5});
    test:assertMatches(own.messages(), [{destination: "orders/accepted", body: {id: "N1"}}]);
    test:assertMatches((<test:MessageStore>beforeAllStore).messages(), []);
}

@test:BeforeGroups {value: ["alerts"]}
function stubEventsForAlerts() {
    groupStore = test:messageStub(events);
}

// A BeforeGroups message stub records the sends of every test of the group, in one store.
@test:Config {groups: ["alerts"]}
function raisesFirstAlert() returns error? {
    _ = check accept({id: "G1", qty: 1, total: 1500});
    test:assertMatches((<test:MessageStore>groupStore).messages(), [
        {destination: "orders/accepted", body: {id: "G1"}},
        {destination: "alerts/high", body: "G1 needs review"}
    ]);
}

@test:Config {groups: ["alerts"], dependsOn: [raisesFirstAlert]}
function raisesSecondAlert() returns error? {
    _ = check accept({id: "G2", qty: 2, total: 2000});
    test:assertMatches((<test:MessageStore>groupStore).messages(), [
        {destination: "orders/accepted", body: {id: "G1"}},
        {destination: "alerts/high", body: "G1 needs review"},
        {destination: "orders/accepted", body: {id: "G2"}},
        {destination: "alerts/high", body: "G2 needs review"}
    ]);
}

// No MQTT broker listens on the configured port: once the tests and the group have ended, the client is
// real.
@test:Config {dependsOn: [everyRowIsRecorded, ownStubRecords, raisesSecondAlert]}
function realAfterTheScopes() {
    test:assertError(accept({id: "Z9", qty: 1, total: 5}));
}
