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

# One recorded call of a replaced function. Arguments and results that are not `anydata` are recorded as
# their string form.
#
# + args - Arguments in declaration order; a rest parameter is one list
# + result - The value the call returned
public type FunctionCall record {|
    anydata[] args;
    anydata|error result;
|};

# Every call to `original` calls `replacement` instead, for as long as the place it is called in lasts, like a
# stub: the test execution (the test function, `before`, `after`, `@test:BeforeEach`, `@test:AfterEach`), all
# executions of a test (`beforeAll`, `afterAll`), a group's tests (`@test:BeforeGroups`) or the whole run
# (`@test:BeforeSuite`). Calls from other modules of the package and through function values are replaced
# too. A replacement set for an execution or a test that is never called fails the test. Calling it during module
# initialisation (from a test-file variable initialiser) stops the run.
#
# The compiler rejects the call unless `original` names a function of this module and the type of
# `replacement` is a subtype of the type of `original`. A replacement that calls `original` is rejected too.
#
# + original - A function of this module
# + replacement - The function called instead
public isolated function replace(function original, function replacement) = external;

# Every call to `original` returns the next of `values` without running `original`: one value per call, the
# last one repeating. It lasts as long as `test:replace` does; when it is set for an execution or a test, a
# value that is never returned fails the test. The compiler checks each constant value against the return type
# of `original`; other values are checked when they are returned. A number is converted to a numeric type of
# the return type; any other value that does not belong to it fails the test.
#
# + original - A function of this module
# + values - Values or errors, one per call; the last repeats
public isolated function replaceReturn(function original, (any|error)... values) = external;

# The calls made to a replaced function during the current test execution, oldest first. Only calls made while
# a replacement is in place are recorded.
#
# + target - A function that a test replaces
# + return - The calls
public isolated function calls(function target) returns FunctionCall[] {
    anydata[][]|error args = functionCallArgs(target).cloneWithType();
    if args is error {
        panic args;
    }
    FunctionCall[] recorded = [];
    foreach int i in 0 ..< args.length() {
        recorded.push({args: args[i], result: functionCallResult(target, i)});
    }
    return recorded;
}

isolated function functionCallArgs(function target) returns anydata = external;

isolated function functionCallResult(function target, int index) returns anydata|error = external;

# Suite-level replacement of a function of this module.
#
# + target - Name of the module-level function being replaced
public type ReplaceConfig record {|
    string target;
|};

# On a test-side function: every call to `target` calls the annotated function instead, for the whole run,
# from module initialisation on. A replacement set by `test:replace` or `test:replaceReturn` is used before it.
# The type of the annotated function must be a subtype of the type of `target`.
public const annotation ReplaceConfig Replace on source function;

// The compiler plugin inserts a call of these two functions at the top of each replaced function in test
// builds: `if internalReplaced(key) { return <R> internalCallReplacement(key, [p1, ..., pn]); }`, where key is
// the function's `org/module:name`, R its return type and p1, ..., pn its parameters.

isolated function internalReplaced(string key) returns boolean = external;

isolated function internalCallReplacement(string key, (any|error)[] args) returns any|error = external;
