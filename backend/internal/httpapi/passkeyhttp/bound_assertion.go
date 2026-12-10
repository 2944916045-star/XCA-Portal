package passkeyhttp

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/go-webauthn/webauthn/protocol"
)

func DecodeBoundAssertion(raw []byte) (*protocol.CredentialAssertionResponse, bool) {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	if !validPasskeyObject(decoder, passkeyAuthenticationVerifyFields["credential"]) {
		return nil, false
	}
	if _, err := decoder.Token(); err != io.EOF {
		return nil, false
	}
	var credential protocol.CredentialAssertionResponse
	if json.Unmarshal(raw, &credential) != nil || !validPasskeyAssertionFields(&credential) {
		return nil, false
	}
	return &credential, true
}
