//go:build linux

package main

import (
	"context"
	"database/sql"

	"github.com/gitarman94/euryphos/internal/signing"
)

// signActiveInstructionExpiry reads the signing key through the same fixed
// root-owned, euryphos-group protected PKI store used by the Master TLS identity.
func signActiveInstructionExpiry(ctx context.Context, db *sql.DB, manifest signing.InstructionExpiryManifest) (signedInstructionExpiry, error) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return signedInstructionExpiry{}, err
	}
	return signActiveInstructionExpiryWithStore(ctx, db, store, manifest)
}

func signActiveInstructionExpiryWithTx(ctx context.Context, tx *sql.Tx, manifest signing.InstructionExpiryManifest) (signedInstructionExpiry, error) {
	store, err := newProtectedServicePKIStore()
	if err != nil {
		return signedInstructionExpiry{}, err
	}
	return signActiveInstructionExpiryWithStore(ctx, tx, store, manifest)
}
