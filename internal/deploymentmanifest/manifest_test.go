package deploymentmanifest

import (
	"encoding/json"
	"strings"
	"testing"
)

func testManifest() Manifest {
	return Manifest{
		SchemaVersion: 1,
		DeploymentID: "deployment-test",
		Profile: "single-node-sqlite",
		CreatedAt: "2026-11-29T00:00:00Z",
		UpdatedAt: "2026-11-29T00:00:00Z",
		MasterNodeID: "node-master",
		Nodes: []Node{{
			ID: "node-master",
			Hostname: "master",
			FQDN: "master.example.test",
			Addresses: []string{"192.0.2.10"},
			Platform: Platform{Family: "debian", Version: "13", Architecture: "amd64"},
			Roles: []string{"master", "database"},
			Management: Management{Transport: "ssh", Host: "master.example.test", Port: 22, AuthMethod: "ssh_agent_or_client_config", PrivilegeEscalation: "sudo"},
			Components: []Component{{Name: "master", State: "installed", Version: "main-0123456789ab"}, {Name: "database", State: "active", Engine: "sqlite", Placement: "embedded"}},
			LastObservedAt: "2026-11-29T00:00:00Z",
		}},
	}
}

func TestDecodeValidManifest(t *testing.T) {
	data, err := json.Marshal(testManifest())
	if err != nil {
		t.Fatal(err)
	}
	got, err := Decode(data)
	if err != nil {
		t.Fatalf("Decode rejected valid manifest: %v", err)
	}
	master, ok := got.Master()
	if !ok || master.ID != got.MasterNodeID {
		t.Fatalf("Master() returned %#v, %v", master, ok)
	}
}

func TestDecodeRejectsUnsupportedAndInvalidManifest(t *testing.T) {
	tests := []struct {
		name string
		edit func(*Manifest)
	}{
		{name: "unsupported schema", edit: func(m *Manifest) { m.SchemaVersion = 99 }},
		{name: "missing deployment identity", edit: func(m *Manifest) { m.DeploymentID = "" }},
		{name: "missing master", edit: func(m *Manifest) { m.MasterNodeID = "missing-node" }},
		{name: "duplicate node", edit: func(m *Manifest) { m.Nodes = append(m.Nodes, m.Nodes[0]) }},
		{name: "oversized node metadata", edit: func(m *Manifest) { m.Nodes[0].Components = make([]Component, 129) }},
		{name: "invalid management port", edit: func(m *Manifest) { m.Nodes[0].Management.Port = 65536 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			manifest := testManifest()
			test.edit(&manifest)
			data, err := json.Marshal(manifest)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Decode(data); err == nil {
				t.Fatal("invalid manifest was accepted")
			}
		})
	}
}

func TestDecodeRejectsEmptyOversizedAndTrailingData(t *testing.T) {
	valid, err := json.Marshal(testManifest())
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		data []byte
	}{
		{name: "empty", data: nil},
		{name: "oversized", data: []byte(strings.Repeat(" ", MaxSize+1))},
		{name: "trailing data", data: append(append([]byte(nil), valid...), []byte(" {}")...)},
		{name: "malformed", data: []byte(`{"schema_version":`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := Decode(test.data); err == nil {
				t.Fatal("invalid manifest input was accepted")
			}
		})
	}
}

func TestDecodeAllowsAdditiveFieldsInSchemaVersion(t *testing.T) {
	data, err := json.Marshal(testManifest())
	if err != nil {
		t.Fatal(err)
	}
	data = append(data[:len(data)-1], []byte(`, "future_optional_field": "ignored"`)...)
	data = append(data, '}')
	if _, err := Decode(data); err != nil {
		t.Fatalf("additive field should remain forward compatible within schema version: %v", err)
	}
}
