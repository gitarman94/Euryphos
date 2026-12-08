//go:build linux

package main

import (
	"errors"
	"fmt"
	"os"
	"os/user"
	"strconv"

	"github.com/gitarman94/euryphos/internal/pki"
)

// newMasterInstructionSigningKeyReader configures read-only access using the
// same euryphos group declared by deploy/euryphos.service. It never elevates
// privileges or opens the root-only PKI private directory.
func newMasterInstructionSigningKeyReader() (instructionSigningPrivateKeyReader, error) {
	group, err := user.LookupGroup("euryphos")
	if err != nil {
		return nil, fmt.Errorf("look up the Master service group: %w", err)
	}
	parsedGID, err := strconv.ParseUint(group.Gid, 10, 32)
	if err != nil {
		return nil, errors.New("Master service group has an invalid numeric ID")
	}
	serviceGID := uint32(parsedGID)
	if uint32(os.Getegid()) != serviceGID {
		return nil, fmt.Errorf("Master effective group %d does not match the protected signer group %d", os.Getegid(), serviceGID)
	}
	return pki.NewProtectedStore(pki.SystemPKIRoot, 0, 0, serviceGID)
}
