package main

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gitarman94/euryphos/internal/deploymentmanifest"
)

func inspectionTestManifest() deploymentmanifest.Manifest {
	return deploymentmanifest.Manifest{
		SchemaVersion: 1,
		DeploymentID: "deployment-test",
		Profile: "single-node-sqlite",
		CreatedAt: "2026-11-29T00:00:00Z",
		UpdatedAt: "2026-11-29T00:00:00Z",
		MasterNodeID: "node-master",
		Nodes: []deploymentmanifest.Node{{
			ID: "node-master",
			Hostname: "master",
			FQDN: "master.example.test",
			Addresses: []string{"192.0.2.10"},
			Platform: deploymentmanifest.Platform{Family: "debian", Version: "13", Architecture: "amd64"},
			Roles: []string{"master", "database"},
			Management: deploymentmanifest.Management{Transport: "ssh", Host: "master.example.test", Port: 22},
			Components: []deploymentmanifest.Component{
				{Name: "master", State: "installed", Version: "main-0123456789ab"},
				{Name: "database", State: "active", Engine: "sqlite", Placement: "embedded"},
			},
		}},
	}
}

func remoteManifestOutput(t *testing.T, mode string, reportedSize int, data []byte) []byte {
	t.Helper()
	header := fmt.Sprintf(
		"__EURYPHOS_MANIFEST_META__=%d|%s\n"+
			"__EURYPHOS_REMOTE_FQDN__=master.example.test\n"+
			"__EURYPHOS_REMOTE_HOSTNAME__=master\n"+
			"__EURYPHOS_REMOTE_ADDRS__=192.0.2.10 127.0.0.1\n"+
			"__EURYPHOS_SERVICE_STATE__=active\n"+
			"__EURYPHOS_VERSION__=main-0123456789ab\n"+
			"__EURYPHOS_API_LISTEN__=:80\n"+
			"__EURYPHOS_UI_LISTEN__=:8080\n"+
			"__EURYPHOS_MANIFEST_DATA__\n",
		reportedSize, mode,
	)
	return append([]byte(header), data...)
}

func TestBuildDeploymentManifestReadCommandIsReadOnlyAndFixedPath(t *testing.T) {
	command := buildDeploymentManifestReadCommand(false)
	for _, required := range []string{
		remoteDeploymentManifestPath,
		"test -f",
		"test ! -L",
		"stat -c '%s'",
		"stat -c '%a'",
		"head -c 1048577",
		"systemctl is-active euryphos.service",
		"/opt/euryphos/current/VERSION",
		"/etc/euryphos/euryphos.env",
		"EURYPHOS_API_LISTEN",
		"EURYPHOS_LISTEN",
	} {
		if !strings.Contains(command, required) {
			t.Fatalf("read-only manifest command is missing %q", required)
		}
	}
	for _, forbidden := range []string{"rm ", "mv ", "chmod ", "chown ", "systemctl restart", "install.sh"} {
		if strings.Contains(command, forbidden) {
			t.Fatalf("read-only manifest command contains mutation %q", forbidden)
		}
	}
	sudoCommand := buildDeploymentManifestReadCommand(true)
	if !strings.HasPrefix(sudoCommand, "sudo -n sh -c ") ||
		!strings.Contains(sudoCommand, remoteDeploymentManifestPath) ||
		!strings.Contains(sudoCommand, "head -c 1048577") {
		t.Fatalf("privileged read-only command does not use a fixed non-interactive sudo script: %q", sudoCommand)
	}
}

func TestParseRemoteDeploymentManifest(t *testing.T) {
	data, err := json.Marshal(inspectionTestManifest())
	if err != nil {
		t.Fatal(err)
	}
	output := remoteManifestOutput(t, "600", len(data), data)
	manifest, facts, err := parseRemoteDeploymentManifest(output)
	if err != nil {
		t.Fatalf("parse valid remote manifest: %v", err)
	}
	if manifest.DeploymentID != "deployment-test" || manifest.MasterNodeID != "node-master" {
		t.Fatalf("unexpected manifest: %#v", manifest)
	}
	if facts.FQDN != "master.example.test" || facts.Hostname != "master" ||
		facts.ServiceState != "active" || facts.InstalledVersion != "main-0123456789ab" ||
		facts.APIListen != ":80" || facts.UIListen != ":8080" {
		t.Fatalf("remote host facts were not parsed: %#v", facts)
	}
	if len(facts.Addresses) != 2 || facts.Addresses[0] != "192.0.2.10" {
		t.Fatalf("remote addresses were not parsed: %#v", facts.Addresses)
	}
}

func TestParseRemoteDeploymentManifestRejectsUnsafeMetadata(t *testing.T) {
	data, err := json.Marshal(inspectionTestManifest())
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		mode string
		reportedSize int
		data []byte
	}{
		{name: "group-readable mode", mode: "640", reportedSize: len(data), data: data},
		{name: "world-readable mode", mode: "604", reportedSize: len(data), data: data},
		{name: "size mismatch", mode: "600", reportedSize: len(data)+1, data: data},
		{name: "empty file", mode: "600", reportedSize: 0, data: nil},
		{name: "oversized file", mode: "600", reportedSize: deploymentmanifest.MaxSize+1, data: make([]byte, 1)},
		{name: "invalid JSON", mode: "600", reportedSize: 2, data: []byte("{}")},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			output := remoteManifestOutput(t, test.mode, test.reportedSize, test.data)
			if _, _, err := parseRemoteDeploymentManifest(output); err == nil {
				t.Fatal("unsafe or invalid remote manifest metadata was accepted")
			}
		})
	}
	if _, _, err := parseRemoteDeploymentManifest([]byte("missing metadata and data")); err == nil {
		t.Fatal("incomplete remote response was accepted")
	}
}

func TestBuildDeploymentInspectionComparesMasterIdentityAndRuntimeFacts(t *testing.T) {
	manifest := inspectionTestManifest()
	master, _ := manifest.Master()
	target := targetState{Host: "192.0.2.10", OS: "Debian", Version: "13", Architecture: "x86_64"}
	facts := remoteManifestFacts{
		FQDN: "master.example.test", Hostname: "master",
		Addresses: []string{"192.0.2.10"}, ServiceState: "active",
		InstalledVersion: "main-0123456789ab",
	}
	inspection, err := buildDeploymentInspection(manifest, target, facts)
	if err != nil {
		t.Fatal(err)
	}
	if !inspection.TargetMatchesMaster {
		t.Fatalf("manifest Master was not matched against target facts: %+v", inspection)
	}
	if len(inspection.Warnings) != 0 {
		t.Fatalf("matching healthy target produced warnings: %#v", inspection.Warnings)
	}

	target.Host = "198.51.100.25"
	target.Version = "12"
	facts.FQDN = "other.example.test"
	facts.Hostname = "other"
	facts.Addresses = []string{"198.51.100.25"}
	facts.ServiceState = "failed"
	facts.InstalledVersion = "main-deadbeefdead"
	inspection, err = buildDeploymentInspection(manifest, target, facts)
	if err != nil {
		t.Fatal(err)
	}
	if inspection.TargetMatchesMaster {
		t.Fatal("unrelated SSH host was incorrectly accepted as the Master")
	}
	if len(inspection.Warnings) < 4 {
		t.Fatalf("identity, OS version, service and installed-version drift were not surfaced: %#v", inspection.Warnings)
	}
	if master.ID != inspection.Master.ID {
		t.Fatal("inspection returned a different Master node")
	}
}

func TestNormalizeDeploymentArchitecture(t *testing.T) {
	for input, want := range map[string]string{
		"x86_64": "amd64", "AMD64": "amd64", "aarch64": "arm64", "arm64": "arm64",
	} {
		if got := normalizeDeploymentArchitecture(input); got != want {
			t.Errorf("normalizeDeploymentArchitecture(%q) = %q, want %q", input, got, want)
		}
	}
}
