// SPDX-License-Identifier: AGPL-3.0-only

package harness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
)

const jsonServersKey = "mcpServers"

var errNotObject = errors.New("is not a JSON object")

type jsonMember struct {
	key   string
	value json.RawMessage
}

type jsonEntry struct {
	Command string   `json:"command"`
	Args    []string `json:"args"`
}

// setJSONServer gives content with mcpServers.<name> set to server. It keeps the order of the keys and every other
// value, so that the file of the user changes only in the hirerelay entry. Empty content is an empty object.
func setJSONServer(content []byte, name string, server Server) ([]byte, error) {
	root, err := jsonMembers(content)
	if err != nil {
		return nil, err
	}

	servers, err := jsonMembers(memberValue(root, jsonServersKey))
	if err != nil {
		return nil, fmt.Errorf("%s: %w", jsonServersKey, err)
	}

	entry, err := json.Marshal(jsonEntry(server))
	if err != nil {
		return nil, err
	}

	servers = setMember(servers, name, entry)
	root = setMember(root, jsonServersKey, encodeMembers(servers))

	var indented bytes.Buffer
	if err := json.Indent(&indented, encodeMembers(root), "", "  "); err != nil {
		return nil, err
	}

	indented.WriteByte('\n')

	return indented.Bytes(), nil
}

// jsonServer gives the command and the arguments of mcpServers.<name>. The other fields of the entry, such as env, do
// not matter for a comparison, so jsonServer does not read them.
func jsonServer(content []byte, name string) (Server, bool, error) {
	root, err := jsonMembers(content)
	if err != nil {
		return Server{}, false, err
	}

	servers, err := jsonMembers(memberValue(root, jsonServersKey))
	if err != nil {
		return Server{}, false, fmt.Errorf("%s: %w", jsonServersKey, err)
	}

	raw := memberValue(servers, name)
	if raw == nil {
		return Server{}, false, nil
	}

	var entry jsonEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return Server{}, false, fmt.Errorf("%s.%s: %w", jsonServersKey, name, err)
	}

	return Server(entry), true, nil
}

// jsonMembers reads the members of a JSON object in their order. Empty content and null are an empty object.
func jsonMembers(content []byte) ([]jsonMember, error) {
	trimmed := bytes.TrimSpace(content)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}

	decoder := json.NewDecoder(bytes.NewReader(trimmed))

	if start, err := decoder.Token(); err != nil || start != json.Delim('{') {
		return nil, errNotObject
	}

	var members []jsonMember

	for decoder.More() {
		token, err := decoder.Token()
		if err != nil {
			return nil, err
		}

		key, isKey := token.(string)
		if !isKey {
			return nil, errNotObject
		}

		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, fmt.Errorf("%s: %w", key, err)
		}

		members = append(members, jsonMember{key: key, value: value})
	}

	if _, err := decoder.Token(); err != nil {
		return nil, err
	}

	if decoder.More() {
		return nil, errors.New("has data after the JSON object")
	}

	return members, nil
}

func memberValue(members []jsonMember, key string) json.RawMessage {
	for _, member := range members {
		if member.key == key {
			return member.value
		}
	}

	return nil
}

func setMember(members []jsonMember, key string, value json.RawMessage) []jsonMember {
	for i, member := range members {
		if member.key == key {
			members[i].value = value
			return members
		}
	}

	return append(members, jsonMember{key: key, value: value})
}

func encodeMembers(members []jsonMember) json.RawMessage {
	var buffer bytes.Buffer

	buffer.WriteByte('{')

	for i, member := range members {
		if i > 0 {
			buffer.WriteByte(',')
		}

		key, _ := json.Marshal(member.key)
		buffer.Write(key)
		buffer.WriteByte(':')
		buffer.Write(member.value)
	}

	buffer.WriteByte('}')

	return buffer.Bytes()
}
