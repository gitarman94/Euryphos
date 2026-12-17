package main

import (
	"strings"
	"testing"
)

func TestParseTargetInspectionFactsClassifiesDebian13(t *testing.T) {
	output := strings.Join([]string{
		"__EURYPHOS_PLATFORM_ID__=debian",
		"__EURYPHOS_PLATFORM_VERSION__=13",
		"__EURYPHOS_SYSTEMD__=/usr/bin/systemctl",
		"__EURYPHOS_APT__=/usr/bin/apt-get",
		"__EURYPHOS_DNF__=",
	}, "\n")
	facts := parseTargetInspectionFacts(output)
	if facts.Distribution != "debian" || facts.Version != "13" {
		t.Fatalf("parsed Debian 13 identity = distribution %q version %q; marker delimiters must not be retained", facts.Distribution, facts.Version)
	}
	osName, packageManager, err := classifySetupTarget(
		facts.Distribution, facts.Version,
		strings.HasPrefix(facts.SystemdPath, "/"),
		strings.HasPrefix(facts.APTPath, "/"),
		strings.HasPrefix(facts.DNFPath, "/"), "unavailable",
	)
	if err != nil { t.Fatalf("classify parsed Debian 13 target: %v", err) }
	if osName != "Debian" || packageManager != "apt" {
		t.Fatalf("Debian 13 classification = %q/%q, want Debian/apt", osName, packageManager)
	}
}

func TestClassifySetupTargetAllowsOnlyQualifiedLinuxFamilies(t *testing.T) {
	tests := []struct {
		name, id, version string
		systemd, apt, dnf bool
		selinux string
		wantOS, wantManager string
	}{
		{name: "Debian 13", id: "debian", version: "13", systemd: true, apt: true, wantOS: "Debian", wantManager: "apt"},
		{name: "RHEL 9.5", id: "rhel", version: "9.5", systemd: true, dnf: true, selinux: "Enforcing", wantOS: "Red Hat Enterprise Linux", wantManager: "dnf"},
		{name: "RHEL 10", id: "rhel", version: "10.0", systemd: true, dnf: true, selinux: "Permissive", wantOS: "Red Hat Enterprise Linux", wantManager: "dnf"},
		{name: "Rocky 9", id: "rocky", version: "9.6", systemd: true, dnf: true, selinux: "Enforcing", wantOS: "Rocky Linux", wantManager: "dnf"},
		{name: "AlmaLinux 10", id: "almalinux", version: "10.0", systemd: true, dnf: true, selinux: "Enforcing", wantOS: "AlmaLinux", wantManager: "dnf"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			gotOS, gotManager, err := classifySetupTarget(test.id, test.version, test.systemd, test.apt, test.dnf, test.selinux)
			if err != nil {
				t.Fatalf("classify supported target: %v", err)
			}
			if gotOS != test.wantOS || gotManager != test.wantManager {
				t.Fatalf("classification = %q/%q, want %q/%q", gotOS, gotManager, test.wantOS, test.wantManager)
			}
		})
	}
}

func TestClassifySetupTargetRejectsUnsupportedOrUnsafeHosts(t *testing.T) {
	tests := []struct {
		name, id, version, selinux string
		systemd, apt, dnf bool
	}{
		{name: "Debian 12", id: "debian", version: "12", systemd: true, apt: true},
		{name: "Ubuntu", id: "ubuntu", version: "24.04", systemd: true, apt: true},
		{name: "RHEL 8", id: "rhel", version: "8.10", systemd: true, dnf: true, selinux: "Enforcing"},
		{name: "malformed RHEL version", id: "rhel", version: "9beta", systemd: true, dnf: true, selinux: "Enforcing"},
		{name: "Oracle Linux 9", id: "ol", version: "9.5", systemd: true, dnf: true, selinux: "Enforcing"},
		{name: "CentOS Stream 10", id: "centos", version: "10", systemd: true, dnf: true, selinux: "Enforcing"},
		{name: "Fedora", id: "fedora", version: "42", systemd: true, dnf: true, selinux: "Enforcing"},
		{name: "missing systemd", id: "rhel", version: "9.5", dnf: true, selinux: "Enforcing"},
		{name: "missing DNF", id: "rhel", version: "9.5", systemd: true, selinux: "Enforcing"},
		{name: "SELinux disabled", id: "rocky", version: "9.6", systemd: true, dnf: true, selinux: "Disabled"},
		{name: "SELinux status unknown", id: "almalinux", version: "10.0", systemd: true, dnf: true, selinux: "unavailable"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if osName, manager, err := classifySetupTarget(test.id, test.version, test.systemd, test.apt, test.dnf, test.selinux); err == nil {
				t.Fatalf("unsupported target accepted as %q/%q", osName, manager)
			}
		})
	}
}

func TestTargetPreflightChecksOnlyHTTPSListenerPort(t *testing.T) {
	for _, required := range []string{
		"EURYPHOS_HTTPS_LISTEN",
		"__EURYPHOS_HTTPS_PORT__",
		"__EURYPHOS_HTTPS_PORT_STATE__",
		"port_state \"$https_port\"",
	} {
		if !strings.Contains(targetPreflightScript, required) {
			t.Errorf("target preflight is missing HTTPS listener check %q", required)
		}
	}
	for _, forbidden := range []string{
		"__EURYPHOS_PORT_80__",
		"__EURYPHOS_PORT_8080__",
		"port_state 80",
		"port_state 8080",
	} {
		if strings.Contains(targetPreflightScript, forbidden) {
			t.Errorf("target preflight still depends on unused plaintext/UI port %q", forbidden)
		}
	}
}

func TestTargetPreflightChecksPackageRepositoriesWithoutPackageTransactions(t *testing.T) {
	for _, required := range []string{
		"case \"$package_manager\" in",
		"apt-get \\",
		"dnf \\",
		"--setopt=\"cachedir=$dnf_tmp/cache\"",
		"--setopt=\"persistdir=$dnf_tmp/persist\"",
		"--setopt=\"gpgcheck=1\"",
		"makecache --refresh",
		"__EURYPHOS_PACKAGE_MANAGER__",
	} {
		if !strings.Contains(targetPreflightScript, required) {
			t.Errorf("target package preflight is missing %q", required)
		}
	}
	for _, forbidden := range []string{"dnf upgrade", "dnf distro-sync", "apt-get install", "apt-get upgrade", "dnf install"} {
		if strings.Contains(targetPreflightScript, forbidden) {
			t.Errorf("read-only package preflight contains a package transaction: %q", forbidden)
		}
	}
}

func TestInspectTargetParsesPlatformAndPrivilegeMarkersWithoutSeparators(t *testing.T) {
	output := strings.Join([]string{
		targetUIDMarker + "0",
		targetSudoUIDMarker + "0",
		targetPlatformIDMarker + "debian",
		targetPlatformVersionMarker + "13",
		targetSystemdMarker + "/usr/bin/systemctl",
		targetAPTMarker + "/usr/bin/apt-get",
		targetDNFMarker,
		targetSELinuxModeMarker + "unavailable",
		targetExistingMarker + "no",
	}, "\n")

	checks := []struct {
		marker string
		want   string
	}{
		{targetUIDMarker, "0"},
		{targetSudoUIDMarker, "0"},
		{targetPlatformIDMarker, "debian"},
		{targetPlatformVersionMarker, "13"},
		{targetSystemdMarker, "/usr/bin/systemctl"},
		{targetAPTMarker, "/usr/bin/apt-get"},
		{targetDNFMarker, ""},
		{targetSELinuxModeMarker, "unavailable"},
		{targetExistingMarker, "no"},
	}
	for _, check := range checks {
		if got := captureValue(output, check.marker); got != check.want {
			t.Errorf("captureValue(%q) = %q, want %q", check.marker, got, check.want)
		}
	}

	osName, packageManager, err := classifySetupTarget(
		captureValue(output, targetPlatformIDMarker),
		captureValue(output, targetPlatformVersionMarker),
		strings.HasPrefix(captureValue(output, targetSystemdMarker), "/"),
		strings.HasPrefix(captureValue(output, targetAPTMarker), "/"),
		strings.HasPrefix(captureValue(output, targetDNFMarker), "/"),
		captureValue(output, targetSELinuxModeMarker),
	)
	if err != nil {
		t.Fatalf("classify parsed Debian 13 target: %v", err)
	}
	if osName != "Debian" || packageManager != "apt" {
		t.Fatalf("parsed target classified as %q/%q, want %q/%q", osName, packageManager, "Debian", "apt")
	}
}
