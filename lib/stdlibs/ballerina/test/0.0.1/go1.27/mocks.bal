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

# A client the package creates (a module-level variable set by `new`), or a client class (every instance
# created outside the test files). A class target matches every stubbed client whose class has a shape that
# fits it, so a stub on an empty `client class Foo {}` also covers an `http:Client`; a call that the stub's
# kind cannot answer (an `http:Client` call under `test:stub`, for example) fails at run time.
public type ClientTarget object {}|typedesc<object {}>;

# One rule of a generic stub: the input to match (any part may be left out) and the output.
#
# + get - Resource call with the `get` accessor: the path as the code calls it; `{name}` is a path parameter
# + post - Resource call with the `post` accessor
# + put - Resource call with the `put` accessor
# + patch - Resource call with the `patch` accessor
# + delete - Resource call with the `delete` accessor
# + call - Remote or plain method name
# + path - Matchers for path parameters by name
# + query - Named arguments of resource calls, matched partially
# + args - Positional arguments, values or matchers; trailing ones may be left out
# + result - The value or error to return; left out: nil
# + results - One result per call, the last repeating (instead of `result`)
public type StubRule record {|
    string get?;
    string post?;
    string put?;
    string patch?;
    string delete?;
    string call?;
    map<any> path?;
    map<any> query?;
    any[] args?;
    any|error result?;
    (any|error)[] results?;
|};

# Answers calls to `target` from `rules`, tried in order, for as long as the place it is called in lasts, like
# a variable: the test execution (the test function, `before`, `after`, `@test:BeforeEach`, `@test:AfterEach`),
# all executions of a test (`beforeAll`, `afterAll`), a group's tests (`@test:BeforeGroups`) or the whole run
# (`@test:BeforeSuite`). A call looks in the nearest scope first. A rule set for an execution or a test that
# answers no call fails the test. Calling it during module initialisation (from a test-file variable
# initialiser) stops the run: stubs are set in test functions and hooks.
#
# + target - The client or client class
# + rules - The rules
public isolated function stub(ClientTarget target, StubRule... rules) = external;

# One response of an HTTP stub.
#
# + status - Status code; 2xx bodies are bound to the type the code asks for, 4xx/5xx become the client's error
# + body - Response body
# + headers - Response headers
# + failure - A transport failure instead of a response, e.g. "connection refused"
public type HttpReply record {|
    int status = 200;
    anydata body = ();
    map<string|string[]> headers = {};
    string? failure = ();
|};

# One rule of an HTTP stub.
#
# Query values are compared in the text form they are sent in, for resource calls (`size = 2`) and
# remote calls (`"/orders?size=2"`) alike: `query: {size: 2}` and `query: {size: "2"}` match both.
# Matchers apply to that text, so `test:anyString` matches a parameter sent once and `test:anyInt`
# matches none. A parameter repeated in a path's query is a list of strings; a list passed to a
# resource method is sent as one value, its members separated by commas (`tags = ["a", "b"]` is
# `tags: "a,b"`).
#
# + get - Path template of a `get` call, e.g. "/v1/orders/{id}"
# + post - Path template of a `post` call
# + put - Path template of a `put` call
# + patch - Path template of a `patch` call
# + delete - Path template of a `delete` call
# + path - Matchers for path parameters by name
# + query - Query parameters, matched partially by the text they are sent in
# + headers - Request headers, matched partially (lower-case names)
# + payload - Request payload, matched partially
# + status - Response status; 200 when left out
# + body - Response body
# + responseHeaders - Response headers
# + failure - A transport failure instead of a response
# + replies - One response per call, the last repeating (instead of status, body and failure)
public type HttpRule record {|
    string get?;
    string post?;
    string put?;
    string patch?;
    string delete?;
    map<any> path?;
    map<any> query?;
    map<any> headers?;
    any payload?;
    int status?;
    anydata body?;
    map<string|string[]> responseHeaders?;
    string failure?;
    HttpReply[] replies?;
|};

# Answers HTTP calls of `target` from `rules`, tried in order, for as long as the place it is called in lasts,
# as `test:stub` does. Query values are matched, and read back by `callsTo`, as the text they are sent in.
#
# + target - An `http:Client` the package creates, or the class
# + rules - The rules
public isolated function httpStub(ClientTarget target, HttpRule... rules) = external;

# One call a stubbed client received, in the shape of the rules that match it.
#
# + query - The query parameters; of an HTTP call, as the text they are sent in
# + get - Path of a `get` call
# + post - Path of a `post` call
# + put - Path of a `put` call
# + patch - Path of a `patch` call
# + delete - Path of a `delete` call
# + call - Remote or plain method name
# + headers - Request headers (lower-case names)
# + payload - Request payload
# + args - Positional arguments; values that are not anydata in their string form
public type ClientCall record {|
    map<anydata> query?;
    string get?;
    string post?;
    string put?;
    string patch?;
    string delete?;
    string call?;
    map<anydata> headers?;
    anydata payload?;
    anydata[] args?;
|};

# The calls `target` received during the current test execution (the test function, `before`, `after`,
# `@test:BeforeEach`, `@test:AfterEach`), oldest first, whether or not a stub answered them. Each data row
# and run is an execution of its own.
#
# + target - The client or client class
# + return - The calls
public isolated function callsTo(ClientTarget target) returns ClientCall[] {
    ClientCall[]|error calls = recordedCalls(target).cloneWithType();
    if calls is error {
        panic calls;
    }
    return calls;
}

isolated function recordedCalls(ClientTarget target) returns anydata = external;

# Constructor arguments of `target` (one list per instance, for a class): how the code configured it.
# Instances created at start-up count in every test; those created during a test count in that
# test execution only (in all its executions when created in `beforeAll`), and those created in
# a group or suite hook while the hook's stubs last.
#
# + target - A module-level client variable set by `new`, or a client class
# + return - The arguments of each instance
public isolated function created(ClientTarget target) returns anydata[][] {
    anydata[][]|error args = constructorArgs(target).cloneWithType();
    if args is error {
        panic args;
    }
    return args;
}

isolated function constructorArgs(ClientTarget target) returns anydata = external;
