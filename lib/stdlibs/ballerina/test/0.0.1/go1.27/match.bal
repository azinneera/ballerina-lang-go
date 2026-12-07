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

// TODO: hold the matcher's condition in a `handle` field instead of the id, which indexes the natives'
// matcher table, once the Go port supports `handle`.

# A value that stands for "any value satisfying a condition" inside an expected literal.
public isolated class Matcher {
    # Human-readable description used in failure messages, e.g. "any string"
    public final string description;
    final int id;

    isolated function init(string description, int id) {
        self.description = description;
        self.id = id;
    }
}

# Matches any string.
public final Matcher anyString = new ("any string", anyStringMatcher());

# Matches any int.
public final Matcher anyInt = new ("any int", anyIntMatcher());

# Matches any string in canonical UUID form.
public final Matcher anyUuid = new ("any UUID", anyUuidMatcher());

// TODO: add `matching(string:RegExp pattern)` once the Go port supports `re` template literals.

# Returns a matcher for lists with at least one member matching `pattern`, wherever it is.
#
# + pattern - A value or matcher for the member, compared as `assertMatches` does
# + return - The matcher
public isolated function contains(any pattern) returns Matcher =>
    new ("a list containing a match", containsMatcher(pattern));

# Returns a matcher for values whose type is a subtype of `t`. A value is not converted to `t`: a record
# value with an `int` field does not match a record type whose field is `decimal`.
#
# + t - The type
# + return - The matcher
public isolated function ofType(typedesc<any> t) returns Matcher =>
    new (string `a value of type ${typeName(t)}`, ofTypeMatcher(t));

# Asserts that `actual` matches `expected` partially and structurally.
# Mappings: every field in `expected` must be present in `actual` and match; extra fields are ignored.
# Lists: same length; members match pairwise. Matchers may appear anywhere a value may.
# Numbers compare numerically across int, float and decimal: `2`, `2.0` and `2d` are equal.
# Errors in `actual` match an `error` value in `expected` by type and message, or a matcher.
# An `http:Response` in `actual` is read as `{status, headers, body}`.
# A failure lists every mismatched path, then the actual value.
#
# + actual - The value to check
# + expected - The expected value, with matchers where a value may vary
# + msg - The first line of the failure message
public isolated function assertMatches(any|error actual, any expected, string msg = "assertion failed") {
    string? failure = matchFailure(actual, expected, msg);
    if failure is string {
        panic createBallerinaError(failure, assertFailureErrorCategory);
    }
}

# Asserts that `actual` is an error of type `errorType` (default: any error), optionally with an exact
# `message` or a message containing `messageContains`.
#
# + actual - The value to check
# + errorType - The error type `actual` must belong to
# + message - The exact message, if given
# + messageContains - Text the message must contain, if given
public isolated function assertError(any|error actual, typedesc<error> errorType = AnyError, string? message = (),
        string? messageContains = ()) {
    string? failure = errorFailure(actual, errorType, message, messageContains);
    if failure is string {
        panic createBallerinaError(failure, assertFailureErrorCategory);
    }
}

// `error` as a default expression would parse as an error constructor, so the type is named.
type AnyError error;

isolated function anyStringMatcher() returns int = external;

isolated function anyIntMatcher() returns int = external;

isolated function anyUuidMatcher() returns int = external;

isolated function containsMatcher(any pattern) returns int = external;

isolated function ofTypeMatcher(typedesc<any> t) returns int = external;

isolated function typeName(typedesc<any> t) returns string = external;

isolated function matchFailure(any|error actual, any expected, string msg) returns string? = external;

isolated function errorFailure(any|error actual, typedesc<error> errorType, string? message,
        string? messageContains) returns string? = external;
