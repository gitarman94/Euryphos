//go:build !linux

package main

import (
	"context"
	"database/sql"
	"errors"

	"github.com/gitarman94/euryphos/internal/signing"
)

func signActiveInstructionExpiry(ctx context.Context, db *sql.DB, manifest signing.InstructionExpiryManifest) (signedInstructionExpiry, error) {
	return signedInstructionExpiry{}, errors.New("protected instruction signing key access is currently supported only on Linux Server hosts")
}

func signActiveInstructionExpiryWithTx(ctx context.Context, tx *sql.Tx, manifest signing.InstructionExpiryManifest) (signedInstructionExpiry, error) {
	return signedInstructionExpiry{}, errors.New("protected instruction signing key access is currently supported only on Linux Server hosts")
}
