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
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/ballerina-nutcracker/ballerina/decimal"
	"github.com/ballerina-nutcracker/ballerina/runtime/extern"
	"github.com/ballerina-nutcracker/ballerina/semtypes"
	"github.com/ballerina-nutcracker/ballerina/testplan"
	"github.com/ballerina-nutcracker/ballerina/values"
)

// The message stub knows each sender class by its class key and its methods
// by name. It does not import the connector modules: what a send records and
// what the client returns are the test package's own copy of the client's
// rules, each naming the client function it copies, which the conformance
// test compares with the real client.

// Fields of test:Message.
const (
	messageDestination = "destination"
	messageBody        = "body"
	messageProperties  = "properties"
)

// storeField is the field of a test:MessageStore object that holds its
// messageStore.
const storeField = "$store"

// messageStore is the Go side of a test:MessageStore: the messages a
// message-stubbed client sent, oldest first.
type messageStore struct {
	mu       sync.Mutex
	messages []values.BalValue
	// lastPacketID is the packet id of the last send that needed one.
	lastPacketID int64
}

func (s *messageStore) add(msg *values.Map) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.messages = append(s.messages, msg)
}

// sendFunc reads the message a sending method sends from its arguments and
// returns it with the client's reply. When the client would send nothing,
// sent is nil and reply is the client's error.
type sendFunc func(ctx *extern.Context, store *messageStore, args []values.BalValue) (sent *values.Map, reply values.BalValue)

// replyFunc answers a method of a message-stubbed client that sends
// nothing; the client's stand-in is s.
type replyFunc func(s *standIn) values.BalValue

// messageSender is how test:messageStub answers the calls of one sender
// class: its sending methods, and its other methods.
type messageSender struct {
	sends   map[string]sendFunc
	replies map[string]replyFunc
}

// The mqtt:Client methods the message stub answers.
const (
	mqttPublish     = "publish"
	mqttClose       = "close"
	mqttDisconnect  = "disconnect"
	mqttReconnect   = "reconnect"
	mqttIsConnected = "isConnected"
)

// Limits of MQTT packet ids and topic names.
const (
	mqttMaxPacketID  = 65535
	mqttMaxTopicSize = 65535
)

// Fields of mqtt:Message, mqtt:MessageProperties and mqtt:DeliveryToken.
const (
	mqttPayload         = "payload"
	mqttQoS             = "qos"
	mqttRetained        = "retained"
	mqttProperties      = "properties"
	mqttResponseTopic   = "responseTopic"
	mqttCorrelationData = "correlationData"
	mqttMessageID       = "messageId"
	mqttTopic           = "topic"
	// mqttErrorType is the type name of mqtt:Error.
	mqttErrorType = "Error"
)

// messageSenders are the sender classes test:messageStub supports, by class
// key: those of testplan.MessageSenders.
var messageSenders = map[string]messageSender{
	testplan.MQTTClientClass: {
		sends: map[string]sendFunc{mqttPublish: mqttSend},
		replies: map[string]replyFunc{
			mqttClose:       setConnected(false),
			mqttDisconnect:  setConnected(false),
			mqttReconnect:   setConnected(true),
			mqttIsConnected: isConnected,
		},
	},
}

// setConnected answers a method that leaves the client connected or not,
// returning nil.
func setConnected(connected bool) replyFunc {
	return func(s *standIn) values.BalValue {
		s.disconnected.Store(!connected)
		return nil
	}
}

// isConnected answers whether the client is connected: until a close or
// disconnect, and again after a reconnect.
func isConnected(s *standIn) values.BalValue {
	return !s.disconnected.Load()
}

// mqttSend reads publish(topic, message) as mqtt:Client sends it
// (client.go, clientPublish): the QoS is checked first (options.go,
// parseOutgoingMessage), then the topic (errors.go, validateTopic without
// wildcards). An empty responseTopic or correlationData is not sent. The
// reply is a DeliveryToken whose messageId is the packet id:
// 0 for QoS 0, otherwise the next id from 1 to 65535.
func mqttSend(ctx *extern.Context, store *messageStore, args []values.BalValue) (*values.Map, values.BalValue) {
	topic := args[0].(string)
	message := args[1].(*values.Map)
	qosValue, _ := message.Get(mqttQoS)
	qos := qosValue.(int64)
	if qos < 0 || qos > 2 {
		return nil, mqttError(fmt.Sprintf("Invalid QoS value: %d. Allowed values are 0, 1 and 2", qos))
	}
	if msg, invalid := mqttTopicError(topic); invalid {
		return nil, mqttError(msg)
	}
	retained, _ := message.Get(mqttRetained)
	properties := []values.MapEntry{{Key: mqttQoS, Value: qos}, {Key: mqttRetained, Value: retained}}
	if p, ok := message.Get(mqttProperties); ok {
		props := p.(*values.Map)
		if rt, ok := props.Get(mqttResponseTopic); ok && rt != "" {
			properties = append(properties, values.MapEntry{Key: mqttResponseTopic, Value: rt})
		}
		if cd, ok := props.Get(mqttCorrelationData); ok && cd.(*values.List).Len() > 0 {
			properties = append(properties, values.MapEntry{Key: mqttCorrelationData, Value: toAnydata(ctx, cd)})
		}
	}
	payload, _ := message.Get(mqttPayload)
	sent := newViewMap([]values.MapEntry{
		{Key: messageDestination, Value: topic},
		{Key: messageBody, Value: messageBodyOf(ctx, payload.(*values.List))},
		{Key: messageProperties, Value: newViewMap(properties)},
	})
	var id int64
	if qos > 0 {
		store.mu.Lock()
		store.lastPacketID = store.lastPacketID%mqttMaxPacketID + 1
		id = store.lastPacketID
		store.mu.Unlock()
	}
	token := newViewMap([]values.MapEntry{{Key: mqttMessageID, Value: id}, {Key: mqttTopic, Value: topic}})
	return sent, token
}

// mqttTopicError is the client's error message for a topic name it does not
// publish to (errors.go, validateTopic with wildcards not allowed).
func mqttTopicError(topic string) (string, bool) {
	switch {
	case len(topic) < 1 || len(topic) > mqttMaxTopicSize:
		return "Invalid topic length, should be in range[1, 65535]!", true
	case strings.ContainsAny(topic, "#+"):
		return "The topic name MUST NOT contain any wildcard characters (#+)", true
	}
	return "", false
}

// mqttError is an error as mqtt:Client returns it (utils.bal, createError):
// an mqtt:Error with the message and no cause.
func mqttError(msg string) *values.Error {
	return values.NewError(semtypes.Error, msg, nil, mqttErrorType, nil)
}

// messageBodyOf reads a payload as data: a JSON object or array when the
// payload is one in UTF-8, a string when it is other UTF-8 text, otherwise
// the bytes.
func messageBodyOf(ctx *extern.Context, payload *values.List) values.BalValue {
	data := payload.ToByteSlice()
	if !utf8.Valid(data) {
		return toAnydata(ctx, payload)
	}
	text := string(data)
	if trimmed := strings.TrimSpace(text); strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if v, err := parseJSON(text); err == nil {
			return v
		}
	}
	return text
}

// answerMessage answers call on the stand-in s from the sender's map: a send
// is recorded in store and gets the client's reply, another method the map
// covers gets its reply. known is false when the map does not cover the
// method.
func (m *mocking) answerMessage(ctx *extern.Context, sender messageSender, s *standIn, store *messageStore,
	view callShape, call *extern.Call) (result values.BalValue, handled, known bool) {
	if send, ok := sender.sends[call.Name]; ok {
		sent, reply := send(ctx, store, call.Args)
		if sent != nil {
			store.add(sent)
		}
		result, handled = m.give(ctx, view, call, reply, apiName(fnMessageStub)+" reply")
		return result, handled, true
	}
	if reply, ok := sender.replies[call.Name]; ok {
		result, handled = m.give(ctx, view, call, reply(s), apiName(fnMessageStub)+" reply")
		return result, handled, true
	}
	return nil, false, false
}

// messageStub implements addMessageStub(target, store), which
// test:messageStub calls: from now on, for the scope being run, the target's
// sends are recorded in store. The compiler plugin rejects a target that is
// not a supported sender; a second message stub of the target in the same
// scope fails.
func (m *mocking) messageStub(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	target, err := stubbedTarget(args[0], fnMessageStub)
	if err != nil {
		return nil, err
	}
	store := &messageStore{}
	if err := m.addStub(ctx.TypeCtx(), apiName(fnMessageStub), &stub{target: target, store: store}); err != nil {
		return nil, err
	}
	args[1].(*values.Object).Put(storeField, store)
	return nil, nil
}

// storedMessages implements storedMessages(store), which
// test:MessageStore.messages calls.
func (m *mocking) storedMessages(ctx *extern.Context, args []values.BalValue) (values.BalValue, error) {
	field, _ := args[0].(*values.Object).Get(storeField)
	store, ok := field.(*messageStore)
	if !ok {
		return nil, errors.New("this test:MessageStore was not returned by test:messageStub")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	return newAnyList(ctx, slices.Clone(store.messages)), nil
}

// senderMismatch is the failure of a message stub that covers a stand-in
// whose class is not a supported sender.
func senderMismatch(classKey string) string {
	senders := slices.Sorted(maps.Values(testplan.MessageSenders()))
	return apiName(fnMessageStub) + " cannot answer calls of '" + displayClass(classKey) + "'; it answers " +
		strings.Join(senders, ", ") + " calls only"
}

// parseJSON decodes text as the mime module does (json_parse.go, parseJSON):
// object keys keep their source order, a negative zero becomes float -0.0,
// and any other number with a fraction or exponent becomes a decimal.
func parseJSON(text string) (values.BalValue, error) {
	dec := json.NewDecoder(strings.NewReader(text))
	dec.UseNumber()
	v, err := decodeJSONValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("trailing characters after the JSON value")
	}
	return v, nil
}

func decodeJSONValue(dec *json.Decoder) (values.BalValue, error) {
	tok, err := dec.Token()
	if errors.Is(err, io.EOF) {
		return nil, io.ErrUnexpectedEOF
	}
	if err != nil {
		return nil, err
	}
	switch tok := tok.(type) {
	case json.Delim:
		if tok == '[' {
			return decodeJSONArray(dec)
		}
		return decodeJSONObject(dec)
	case json.Number:
		return jsonNumber(tok)
	default:
		return tok, nil
	}
}

func decodeJSONArray(dec *json.Decoder) (values.BalValue, error) {
	items := make([]values.BalValue, 0)
	for dec.More() {
		item, err := decodeJSONValue(dec)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return newViewList(items), nil
}

func decodeJSONObject(dec *json.Decoder) (values.BalValue, error) {
	var entries []values.MapEntry
	for dec.More() {
		keyTok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		value, err := decodeJSONValue(dec)
		if err != nil {
			return nil, err
		}
		entries = append(entries, values.MapEntry{Key: keyTok.(string), Value: value})
	}
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	return newViewMap(entries), nil
}

// jsonNumber is a JSON number as the mime module reads it (json_parse.go,
// jsonNumberToBal).
func jsonNumber(n json.Number) (values.BalValue, error) {
	s := n.String()
	if strings.HasPrefix(s, "-") {
		if f, err := strconv.ParseFloat(s, 64); err == nil && f == 0 {
			return math.Copysign(0, -1), nil
		}
	}
	if !strings.ContainsAny(s, ".eE") {
		if i, err := strconv.ParseInt(s, 10, 64); err == nil {
			return i, nil
		}
	}
	d, err := decimal.FromLiteral(s)
	if err != nil {
		return nil, fmt.Errorf("number out of range: %s", s)
	}
	return d, nil
}
