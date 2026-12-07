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

import pricing.catalog;

# Catalogue price of one item; in production it is read from the price list.
public function basePrice(string sku) returns decimal {
    return sku == "book" ? 12.50d : 1.20d;
}

# Price of `qty` items of `sku`.
public function quote(string sku, int qty) returns decimal {
    return basePrice(sku) * <decimal>qty;
}

# Total of a cart, each item at its catalogue price.
public function cartTotal(string[] skus) returns decimal {
    return catalog:sumOver(skus, basePrice);
}

# Exchange rate to `currency`, from the rates service.
public function fetchRate(string currency) returns decimal|error {
    return error("rates service not reachable for " + currency);
}

# `amount` in `currency`. The rates service is tried twice.
public function convert(decimal amount, string currency) returns decimal|error {
    decimal|error rate = fetchRate(currency);
    if rate is error {
        rate = fetchRate(currency);
    }
    return amount * check rate;
}

# Discount on `amount`: `rate`, plus 5% for each promotion code.
public function discount(decimal amount, decimal rate = 0.1d, string... codes) returns decimal {
    return amount * (rate + 0.05d * <decimal>codes.length());
}

# Price after the Christmas promotion.
public function promoPrice(decimal amount) returns decimal {
    return amount - discount(amount, 0.1d, "XMAS", "VIP");
}

# Shipping cost, from the carrier's rate table.
public function shipping(string country, decimal weightKg, int boxes, boolean express, boolean insured,
        string carrier = "post") returns decimal {
    decimal rate = carrier == "post" ? 4.95d : 7.95d;
    decimal cost = rate * <decimal>boxes + weightKg * (express ? 2d : 1d);
    if insured {
        cost += 1.50d;
    }
    return country == "NL" ? cost : cost + 5d;
}

# Sends the receipt of an order; in production through the mail server.
public function sendReceipt(string email, decimal total) returns error? {
    return error("mail server not reachable: receipt of " + total.toString() + " to " + email);
}

# Checks out an order: members get 20% off, everyone else the standard discount.
public function checkout(string email, string sku, int qty, boolean member) returns decimal|error {
    decimal subtotal = quote(sku, qty);
    decimal off = member ? discount(subtotal, rate = 0.2d) : discount(subtotal);
    decimal total = subtotal - off + shipping("NL", 0.5d * <decimal>qty, 1, express = false, insured = false);
    check sendReceipt(email, total);
    return total;
}
