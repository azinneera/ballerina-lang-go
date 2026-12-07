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

public client class Airline {
    public string url;
    public int retries = 3;

    function init(string url) {
        self.url = url;
    }

    remote function book(string flight) returns string {
        return flight + "@" + self.url;
    }
}

final Airline airline = new ("http://airline.example.com");

final Airline backup = new ("http://backup.example.com");

public final string bookingUrl = airline.url;

public function bookingEndpoint() returns string {
    return airline.url + "/bookings";
}

public class Booker {
    function retries() returns int {
        return airline.retries;
    }
}

public function book(string flight) returns string {
    return airline->book(flight);
}

public function backupEndpoint() returns string {
    return backup.url;
}

public function retarget(string url) {
    airline.url = url;
}
