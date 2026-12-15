package main

import (
	"fmt"
	"strings"
	"testing"
)

const validSetupManifestJSON = `{
  "schema_version": 1,
  "deployment_id": "deployment-1",
  "profile": "single-node-sqlite",
  "created_at": "2026-11-30T09:00:00Z",
  "updated_at": "2026-11-30T09:30:00Z",
  "master_node_id": "node-1",
  "nodes": [{
    "id": "node-1",
    "hostname": "euryphos01",
    "fqdn": "euryphos01.example.test",
    "addresses": ["192.0.2.10"],
    "platform": {"family":"debian","distribution":"debian","version":"13","architecture":"amd64"},
    "roles": ["master","database"],
    "management": {
      "transport":"ssh",
      "host":"euryphos01.example.test",
      "port":22,
      "auth_method":"ssh_agent_or_client_config",
      "privilege_escalation":"sudo"
    },
    "components": [
      {"name":"master","state":"installed","version":"0.1.0"},
      {"name":"database","state":"active","engine":"sqlite","placement":"embedded"}
    ],
    "last_observed_at":"2026-11-30T09:30:00Z"
  }]
}`

func setupManifestResponse(payload, owner, mode, size string) string {
	return setupManifestMetaMarker + owner + ":" + mode + ":" + size + "\n" + payload
}

func TestParseSetupManifestOutputValidatesAndReturnsManifest(t *testing.T) {
	payload := validSetupManifestJSON
	// The metadata byte count must exactly match the JSON bytes returned by SSH.
	got, err := parseSetupManifestOutput(setupManifestResponse(payload, "euryphos", "600", fmt.Sprint(len(payload))))
	if err != nil {
		t.Fatalf("parse valid manifest: %v", err)
	}
	if got.DeploymentID != "deployment-1" || got.MasterNodeID != "node-1" || len(got.Nodes) != 1 {
		t.Fatalf("parsed manifest = %+v", got)
	}
	if got.Nodes[0].Platform.Distribution != "debian" {
		t.Fatalf("platform distribution = %q, want debian", got.Nodes[0].Platform.Distribution)
	}
	if got.Nodes[0].Components[1].Engine != "sqlite" {
		t.Fatalf("database component was not parsed: %+v", got.Nodes[0].Components[1])
	}
}

func TestSetupDeploymentManifestAcceptsLegacyPlatformWithoutDistribution(t *testing.T) {
	payload := strings.Replace(validSetupManifestJSON, ",\"distribution\":\"debian\"", "", 1)
	got, err := parseSetupManifestOutput(setupManifestResponse(payload, "euryphos", "600", fmt.Sprint(len(payload))))
	if err != nil {
		t.Fatalf("parse legacy manifest without optional distribution: %v", err)
	}
	if got.Nodes[0].Platform.Family != "debian" || got.Nodes[0].Platform.Distribution != "" {
		t.Fatalf("legacy platform = %+v", got.Nodes[0].Platform)
	}
}

func TestParseSetupManifestOutputRejectsUnsafeMetadata(t *testing.T) {
	payload := validSetupManifestJSON
	tests := []struct {
		name string
		owner string
		mode string
		size string
	}{
		{name:"wrong owner",owner:"root",mode:"600",size:"1"},
		{name:"group readable",owner:"euryphos",mode:"640",size:"1"},
		{name:"invalid size",owner:"euryphos",mode:"600",size:"not-a-number"},
		{name:"oversized",owner:"euryphos",mode:"600",size:"1048577"},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T){
			if _,err:=parseSetupManifestOutput(setupManifestResponse(payload,test.owner,test.mode,test.size));err==nil{
				t.Fatal("expected unsafe metadata to be rejected")
			}
		})
	}
}

func TestSetupDeploymentManifestRejectsInvalidIdentityGraph(t *testing.T) {
	tests := []struct {
		name string
		manifest setupDeploymentManifest
	}{
		{
			name:"master missing",
			manifest:setupDeploymentManifest{SchemaVersion:1,DeploymentID:"d1",MasterNodeID:"missing",Nodes:[]setupDeploymentNode{{ID:"node1"}}},
		},
		{
			name:"duplicate node",
			manifest:setupDeploymentManifest{SchemaVersion:1,DeploymentID:"d1",MasterNodeID:"node1",Nodes:[]setupDeploymentNode{{ID:"node1"},{ID:"node1"}}},
		},
		{
			name:"unsupported schema",
			manifest:setupDeploymentManifest{SchemaVersion:99,DeploymentID:"d1",MasterNodeID:"node1",Nodes:[]setupDeploymentNode{{ID:"node1"}}},
		},
	}
	for _, test := range tests {
		t.Run(test.name,func(t *testing.T){
			if err:=test.manifest.validate();err==nil{
				t.Fatal("expected invalid manifest to be rejected")
			}
		})
	}
}


func TestInspectRemoteDeploymentManifestRejectsOversizedSSHOutput(t *testing.T) {
	fixture := &firstInstallSSHFixture{
		manifestOutput: []byte(strings.Repeat("X", setupRemoteManifestInspectionOutputLimit+1)),
	}
	client := startFirstInstallSSHFixture(t, fixture)
	defer client.Close()

	if _, err := inspectRemoteDeploymentManifest(client, false); err == nil ||
		!strings.Contains(err.Error(), "exceeded its output limit") {
		t.Fatalf("oversized remote manifest error = %v, want output-limit rejection", err)
	}
}

func TestSetupManifestReadCommandUsesOnlyFixedPath(t *testing.T) {
	plain:=setupManifestReadCommand(false)
	privileged:=setupManifestReadCommand(true)
	for _, command:=range []string{plain,privileged}{
		if !strings.Contains(command,setupRemoteManifestPath){
			t.Fatal("manifest command does not target the fixed Master manifest path")
		}
		if strings.Contains(command,"https://")||strings.Contains(command,"curl "){
			t.Fatal("read-only manifest inspection must not depend on Master HTTPS")
		}
	}
	if !strings.HasPrefix(privileged,"sudo -n sh -c "){
		t.Fatalf("sudo manifest command = %q",privileged)
	}
}


func TestSetupManifestReadCommandRequiresProtectedOwnerAndMode(t *testing.T) {
	command := setupManifestReadCommand(true)
	// setupManifestReadCommand wraps its script as one shell-quoted argument;
	// assert semantic markers rather than the escaped representation of quotes.
	for _, required := range []string{
		"%U:%G:%a",
		"euryphos:euryphos:700",
		"stat -c ",
		"%G",
		"group=",
		"$group",
		"exit 48",
		setupRemoteManifestPath,
	} {
		if !strings.Contains(command, required) {
			t.Errorf("manifest read command is missing protected ownership check %q", required)
		}
	}
}

func TestSetupDeploymentManifestRejectsDuplicateRolesAndComponents(t *testing.T) {
	for _, test := range []struct {
		name string
		mutate func(*setupDeploymentManifest)
	}{
		{
			name: "duplicate roles",
			mutate: func(manifest *setupDeploymentManifest) {
				manifest.Nodes[0].Roles = append(manifest.Nodes[0].Roles, "master")
			},
		},
		{
			name: "duplicate components",
			mutate: func(manifest *setupDeploymentManifest) {
				manifest.Nodes[0].Components = append(manifest.Nodes[0].Components, manifest.Nodes[0].Components[0])
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			manifest, err := parseSetupManifestOutput(setupManifestResponse(validSetupManifestJSON, "euryphos", "600", fmt.Sprint(len(validSetupManifestJSON))))
			if err != nil {
				t.Fatalf("parse fixture manifest: %v", err)
			}
			test.mutate(&manifest)
			if err := manifest.validate(); err == nil {
				t.Fatal("expected duplicate manifest records to be rejected")
			}
		})
	}
}
