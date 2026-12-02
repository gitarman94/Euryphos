package pki

import (
	"testing"
)

func TestValidateEndpointDeviceCSRUsesServerAssignedDeviceIdentity(t *testing.T) {
	identity := Identity{Purpose: PurposeEndpointDevice, Service: "agent", NodeID: "device_123-abc"}
	request, err := GenerateServiceCSR(identity)
	if err != nil {
		t.Fatal(err)
	}
	if err := ValidateEndpointDeviceCSR(request.CSRPEM, identity.NodeID); err != nil {
		t.Fatalf("valid endpoint CSR was rejected: %v", err)
	}
	if err := ValidateEndpointDeviceCSR(request.CSRPEM, "different-device"); err == nil {
		t.Fatal("CSR for another device ID was accepted")
	}
	if err := ValidateEndpointDeviceCSR(request.CSRPEM, "../device"); err == nil {
		t.Fatal("invalid server-side device ID was accepted")
	}
	corrupted := append([]byte(nil), request.CSRPEM...)
	corrupted[len(corrupted)/2] ^= 1
	if err := ValidateEndpointDeviceCSR(corrupted, identity.NodeID); err == nil {
		t.Fatal("CSR with an invalid signature was accepted")
	}
}
