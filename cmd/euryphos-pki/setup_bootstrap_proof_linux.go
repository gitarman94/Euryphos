//go:build linux

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"strconv"
	"time"

	"github.com/gitarman94/euryphos/internal/pki"
)

type authorizeInitialSetupCRLRequest struct {
	OperationID string `json:"operation_id"`
	TargetHost string `json:"target_host"`
	HostKeyFingerprint string `json:"host_key_fingerprint"`
	Reauthorize bool `json:"reauthorize,omitempty"``
}

// decodeAuthorizeInitialSetupCRLRequest accepts only the bounded, exact
// operation/target/fingerprint tuple sent by Setup over its verified SSH session.
func decodeAuthorizeInitialSetupCRLRequest(payload []byte) (authorizeInitialSetupCRLRequest, error) {
	var request authorizeInitialSetupCRLRequest
	if len(payload) == 0 || len(payload) > maxRequestBytes {
		return request, errors.New("initial Setup CRL authorization request is empty or oversized")
	}
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&request); err != nil {
		return request, fmt.Errorf("decode initial Setup CRL authorization request: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return request, errors.New("initial Setup CRL authorization request contains trailing JSON")
	}
	return request, nil
}

// runAuthorizeInitialSetupCRL creates a short-lived root-owned proof that a
// privileged Setup command was executed over the already-verified SSH session.
func runAuthorizeInitialSetupCRL(args []string) error {
	if len(args) != 0 {
		return errors.New("usage: euryphos-pki authorize-initial-setup-crl < request.json")
	}
	if os.Geteuid() != 0 {
		return errors.New("initial Setup CRL bootstrap authorization requires the privileged root helper")
	}
	payload, err := io.ReadAll(io.LimitReader(os.Stdin, maxRequestBytes+1))
	if err != nil {
		return fmt.Errorf("read initial Setup CRL authorization request: %w", err)
	}
	if len(payload) == 0 || len(payload) > maxRequestBytes {
		return errors.New("initial Setup CRL authorization request is empty or oversized")
	}
	request, err := decodeAuthorizeInitialSetupCRLRequest(payload)
	if err != nil {
		return err
	}

	group, err := user.LookupGroup("euryphos")
	if err != nil {
		return fmt.Errorf("look up the Euryphos service group for bootstrap proof access: %w", err)
	}
	gid, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil {
		return errors.New("the Euryphos service group has an invalid numeric ID")
	}
	var proof pki.SetupBootstrapProof
	if request.Reauthorize {
		proof, err = pki.ReissueSetupBootstrapProofAt(
			pki.SetupBootstrapProofDirectory, 0, uint32(gid),
			request.OperationID, request.TargetHost, request.HostKeyFingerprint, time.Now().UTC(),
		)
	} else {
		proof, err = pki.CreateSetupBootstrapProofAt(
			pki.SetupBootstrapProofDirectory, 0, uint32(gid),
			request.OperationID, request.TargetHost, request.HostKeyFingerprint, time.Now().UTC(),
		)
	}
	if err != nil {
		return fmt.Errorf("create privileged initial Setup CRL bootstrap proof: %w", err)
	}
	if err := json.NewEncoder(os.Stdout).Encode(proof); err != nil {
		return fmt.Errorf("return initial Setup CRL bootstrap proof over SSH: %w", err)
	}
	return nil
}
