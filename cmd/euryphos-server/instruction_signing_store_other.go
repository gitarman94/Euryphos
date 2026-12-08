//go:build !linux

package main

import "errors"

func newMasterInstructionSigningKeyReader() (instructionSigningPrivateKeyReader, error) {
	return nil, errors.New("protected instruction signer storage is supported only on Linux")
}
