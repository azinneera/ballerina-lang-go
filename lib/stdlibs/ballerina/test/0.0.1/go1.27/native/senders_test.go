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

package native

import (
	"maps"
	"slices"
	"testing"

	"github.com/ballerina-nutcracker/ballerina/testplan"
)

// TestMessageSendersMatchPlan checks that the message stub answers the calls
// of every sender class the compiler plugin accepts, and of no other.
func TestMessageSendersMatchPlan(t *testing.T) {
	got := slices.Sorted(maps.Keys(messageSenders))
	want := slices.Sorted(maps.Keys(testplan.MessageSenders()))
	if !slices.Equal(got, want) {
		t.Fatalf("message senders %q, the plan's %q", got, want)
	}
}
