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
# + args - Arguments in declaration order
# + result - The value the call returned
public type FunctionCall record {|
    anydata[] args;
    anydata|error result;
|};

# For the current test only, every call to `original` calls `replacement` instead.
#
# + original - A function of this module
# + replacement - A function of a compatible type
public isolated function replace(function original, function replacement) = external;

# For the current test only, every call to `original` returns the next of `values` without running it.
#
# + original - A function of this module
# + values - Values or errors, one per call; the last repeats
public isolated function replaceReturn(function original, (any|error)... values) = external;

# The calls made to a replaced function during the current test, oldest first.
#
# + target - The replaced function
# + return - The calls
public isolated function calls(function target) returns FunctionCall[] = external;

# Suite-level replacement of a function of this module.
#
# + target - Name of the module-level function or variable being replaced
public type ReplaceConfig record {|
    string target;
|};

# On a test-side function: every call to `target` calls the annotated function.
public const annotation ReplaceConfig Replace on source function, source var;
