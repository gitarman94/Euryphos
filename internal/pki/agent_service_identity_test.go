package pki

import "testing"

func TestAgentInternalServiceIdentityIsPurposeBound(t *testing.T) {
	identity := Identity{
		Purpose: PurposeInternalServiceServer, Service: "agent",
		DeploymentID: "deployment-01", NodeID: "api-01",
		DNSNames: []string{"agent.example.test"},
	}
	if err := identity.Validate(); err != nil {
		t.Fatalf("valid Agent API server identity rejected: %v", err)
	}
	if got := identity.uriSAN(); got != "spiffe://euryphos/deployment-01/api-01/agent" {
		t.Fatalf("Agent API identity URI = %q", got)
	}
	client := Identity{Purpose: PurposeInternalServiceClient, Service: "agent", DeploymentID: "deployment-01", NodeID: "api-01"}
	if err := client.Validate(); err != nil {
		t.Fatalf("valid Agent client identity rejected: %v", err)
	}
	invalid := identity
	invalid.Service = "arbitrary"
	if err := invalid.Validate(); err == nil {
		t.Fatal("unapproved internal service identity accepted")
	}
}
