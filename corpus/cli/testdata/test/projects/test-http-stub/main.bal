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

# A journey of a booking, as the airline's API returns it.
public type Journey record {
    string id;
    string origin;
    string destination;
};

# A cancellation request.
type Cancellation record {
    string reason;
};

const API_KEY = "k-1";

final http:Client airline = check new ("http://localhost:9591/v1");

service /trips on new http:Listener(9590) {

    # The journeys of booking `ref` for the passenger's last name.
    resource function get [string ref]/journeys(http:Request req) returns http:Response {
        string lastName = req.getQueryParamValue("lastName") ?: "";
        Journey[]|error journeys = airline->/orders/[ref]/journeys(headers = {"x-api-key": API_KEY}, lastName = lastName);
        return respond(journeys);
    }

    # Cancels booking `ref` for the reason in the request body.
    resource function post [string ref]/cancel(http:Request req) returns http:Response|error {
        json body = check req.getJsonPayload();
        Cancellation cancellation = check body.cloneWithType();
        json|error result = airline->post("/orders/" + ref + "/cancellation", {reason: cancellation.reason});
        return respond(result);
    }

    # The seat map of `flight`. The airline answers 503 while it reloads, so one retry is made.
    resource function get flights/[string flight]/seats() returns http:Response {
        json|error seats = airline->/flights/[flight]/seats;
        if seats is error && statusOf(seats) == 503 {
            seats = airline->/flights/[flight]/seats;
        }
        return respond(seats);
    }
}

# Answers with `result` as JSON, or with an error status: the airline's own 4xx, 502 for its 5xx,
# 500 for anything else.
function respond(anydata|error result) returns http:Response {
    http:Response res = new;
    if result is error {
        int? status = statusOf(result);
        if status is () {
            res.statusCode = 500;
        } else {
            res.statusCode = status >= 500 ? 502 : status;
        }
        res.setJsonPayload({message: result.message()});
        return res;
    }
    json|error body = result.cloneWithType();
    if body is error {
        res.statusCode = 500;
        res.setJsonPayload({message: body.message()});
        return res;
    }
    res.setJsonPayload(body);
    return res;
}

# The HTTP status of an error the airline client returned for a response, if any: the client's
# message for a 4xx or 5xx response is the status's reason phrase.
function statusOf(error err) returns int? {
    string message = err.message();
    if message == "Not Found" {
        return 404;
    }
    if message == "Service Unavailable" {
        return 503;
    }
    return ();
}
