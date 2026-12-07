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
import ballerina/test;

final http:Client trips = check new ("http://localhost:9590/trips");

@test:Config
function journeysAskTheAirlineByBookingAndName() returns error? {
    test:httpStub(airline, {
        get: "/orders/{ref}/journeys",
        path: {ref: "ABC123"},
        query: {lastName: "Doe"},
        headers: {"x-api-key": "k-1"},
        body: [{id: "j1", origin: "CMB", destination: "DXB"}]
    });
    Journey[] journeys = check trips->/ABC123/journeys(lastName = "Doe");
    test:assertMatches(journeys, [{id: "j1", destination: "DXB"}]);
    test:ClientCall[] calls = test:callsTo(airline);
    test:assertMatches(calls, [{get: "/orders/ABC123/journeys", query: {lastName: "Doe"}, headers: {"x-api-key": "k-1"}}]);
}

@test:Config
function unknownBookingIsNotFound() returns error? {
    test:httpStub(airline, {get: "/orders/{ref}/journeys", status: 404, body: {message: "no such booking"}});
    http:Response res = check trips->/XYZ/journeys(lastName = "Doe");
    test:assertMatches(res, {status: 404, body: {message: "Not Found"}});
}

@test:Config
function airlineOutageIsBadGateway() returns error? {
    test:httpStub(airline, {get: "/orders/{ref}/journeys", status: 503});
    http:Response res = check trips->/ABC123/journeys(lastName = "Doe");
    test:assertMatches(res, {status: 502, body: {message: "Service Unavailable"}});
}

@test:Config
function journeysTheCodeCannotReadAreAnError() returns error? {
    test:httpStub(airline, {get: "/orders/{ref}/journeys", body: [{id: 7}]});
    http:Response res = check trips->/ABC123/journeys(lastName = "Doe");
    test:assertEquals(res.statusCode, 500);
}

@test:Config
function cancellationPostsTheReason() returns error? {
    test:httpStub(airline, {
        post: "/orders/{ref}/cancellation",
        payload: {reason: "ill"},
        status: 201,
        body: {status: "CANCELLED"}
    });
    http:Response res = check trips->/ABC123/cancel.post({reason: "ill"});
    test:assertMatches(res, {status: 200, body: {status: "CANCELLED"}});
    test:ClientCall[] calls = test:callsTo(airline);
    test:assertMatches(calls, [{post: "/orders/ABC123/cancellation", headers: {"content-type": "application/json"}, payload: {reason: "ill"}}]);
}

@test:Config
function seatMapIsRetriedOnceAfterAnOutage() returns error? {
    test:httpStub(airline, {
        get: "/flights/{flight}/seats",
        replies: [{status: 503}, {body: {free: ["1A", "2C"]}}]
    });
    http:Response res = check trips->/flights/UL225/seats;
    test:assertMatches(res, {status: 200, body: {free: ["1A", "2C"]}});
    test:assertEquals(test:callsTo(airline).length(), 2);
}

// The airline as a real service, for the test that does not stub the client.
service /v1 on new http:Listener(9591) {
    resource function get orders/[string ref]/journeys(http:Request req) returns json {
        string? lastName = req.getQueryParamValue("lastName");
        return [{id: ref + "-1", origin: "CMB", destination: lastName == "Doe" ? "DXB" : "LHR"}];
    }
}

@test:Config
function unstubbedClientCallsTheRealAirline() returns error? {
    Journey[] journeys = check trips->/ABC123/journeys(lastName = "Doe");
    test:assertMatches(journeys, [{id: "ABC123-1", destination: "DXB"}]);
}
