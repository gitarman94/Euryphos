package deployment

import (
	"errors"
	"testing"
)

func fixture() Topology {
	return Topology{
		SchemaVersion: SchemaVersion,
		DeploymentID:  "d1",
		Profile:       ProfileAllInOne,
		Nodes: []Node{
			{
				ID:       "n1",
				Hostname: "euryphos",
				Management: Management{
					Address: "192.0.2.10",
					Port:    22,
					User:    "admin",
					Auth:    "ssh-agent",
				},
				Interfaces: []NetworkInterface{
					{Name: "eth0", Addresses: []string{"192.0.2.10"}},
					{Name: "lo", Addresses: []string{"127.0.0.1"}},
				},
				Components: []string{Master, SQLite, NATS},
			},
		},
		Storage: StorageSpec{
			Engine:      "sqlite",
			NodeID:      "n1",
			Path:        "/var/lib/euryphos/db.sqlite",
			Filesystem:  "ext4",
			WriterCount: 1,
		},
		Endpoints: []Endpoint{
			{
				ID:           "https-console",
				Purpose:      MasterHTTPS,
				NodeID:       "n1",
				Interface:    "eth0",
				BindAddress:  "192.0.2.10",
				Port:         8443,
				Transport:    "tcp",
				TLS:          TLSService,
				AdvertiseDNS: "console.example.test",
			},
			{
				ID:           "wss-agents",
				Purpose:      AgentWSS,
				NodeID:       "n1",
				Interface:    "eth0",
				BindAddress:  "192.0.2.10",
				Port:         443,
				Transport:   "tcp",
				TLS:         TLSService,
				AdvertiseDNS: "agents.example.test",
			},
			{
				ID:          "nats-client",
				Purpose:     MasterNATS,
				NodeID:      "n1",
				Interface:   "lo",
				BindAddress: "127.0.0.1",
				Port:        4222,
				Transport:  "tcp",
				TLS:        TLSService,
			},
		},
	}
}

func requireErrorKind(t *testing.T, err, target error) {
	t.Helper()
	if !errors.Is(err, target) {
		t.Fatalf("expected error %v, got %v", target, err)
	}
}

func TestAcceptsSingleNICAllInOneProfile(t *testing.T) {
	if err := fixture().Validate(); err != nil {
		t.Fatalf("single-node all-in-one plan rejected: %v", err)
	}
}

func TestAcceptsDistinctIngressAndConsoleAddressesOnTwoNICs(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Interfaces = append(plan.Nodes[0].Interfaces, NetworkInterface{
		Name:      "eth1",
		Addresses: []string{"198.51.100.10"},
	})
	plan.Endpoints[0].BindAddress = "198.51.100.10"
	plan.Endpoints[0].Interface = "eth1"
	if err := plan.Validate(); err != nil {
		t.Fatalf("two-interface all-in-one plan rejected: %v", err)
	}
}

func TestRejectsListenerCollisionAndWildcard(t *testing.T) {
	plan := fixture()
	plan.Endpoints[0].Port = 443
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	plan = fixture()
	plan.Endpoints[1].BindAddress = "0.0.0.0"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsUnassignedEndpointAddress(t *testing.T) {
	plan := fixture()
	plan.Endpoints[1].BindAddress = "192.0.2.99"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsExposedMasterNATSListener(t *testing.T) {
	plan := fixture()
	plan.Endpoints[2].Interface = "eth0"
	plan.Endpoints[2].BindAddress = "192.0.2.10"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsNonLoopbackMasterNATSPort(t *testing.T) {
	plan := fixture()
	plan.Endpoints[2].Port = 4223
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsSharedOrNetworkFilesystemStorage(t *testing.T) {
	plan := fixture()
	plan.Storage.Shared = true
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	for _, filesystem := range []string{"nfs", "smb", "cifs"} {
		plan = fixture()
		plan.Storage.Filesystem = filesystem
		requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
	}
}

func TestRejectsRemoteSQLiteAPI(t *testing.T) {
	plan := fixture()
	plan.Storage.RemoteAPI = true
	requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)
}

func TestRejectsUnsafeSQLitePaths(t *testing.T) {
	for _, databasePath := range []string{"relative/db.sqlite", "/", "/var/lib/../etc/db.sqlite"} {
		plan := fixture()
		plan.Storage.Path = databasePath
		requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
	}
}

func TestRejectsUnsupportedDeploymentProfiles(t *testing.T) {
	for _, profile := range []string{
		ProfileMasterRemoteNATS,
		ProfileMasterNATSCluster,
		ProfileDistributed,
	} {
		plan := fixture()
		plan.Profile = profile
		requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)
	}
}

func TestRejectsSplitNodePlacement(t *testing.T) {
	plan := fixture()
	plan.Nodes = append(plan.Nodes, Node{
		ID:          "n2",
		Hostname:    "broker-2",
		Management:  Management{Address: "192.0.2.20", Port: 22, User: "admin", Auth: "ssh-key"},
		Interfaces:  []NetworkInterface{{Name: "eth0", Addresses: []string{"192.0.2.20"}}},
		Components:  []string{NATS},
	})
	requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)
}

func TestRejectsRemoteSQLitePlacement(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Components = []string{Master, NATS}
	plan.Nodes = append(plan.Nodes, Node{
		ID:          "db2",
		Hostname:    "database-2",
		Management:  Management{Address: "192.0.2.20", Port: 22, User: "admin", Auth: "ssh-key"},
		Interfaces:  []NetworkInterface{{Name: "eth0", Addresses: []string{"192.0.2.20"}}},
		Components:  []string{SQLite},
	})
	plan.Storage.NodeID = "db2"
	requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)
}

func TestRejectsSeparateIngressAndSNIPaths(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Components = append(plan.Nodes[0].Components, Ingress)
	requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)

	plan = fixture()
	plan.Dispatcher = &Dispatcher{
		NodeID:      "n1",
		Interface:   "eth0",
		BindAddress: "192.0.2.10",
		Port:        443,
		Routes: map[string]string{
			"console.example.test": "https-console",
			"agents.example.test":  "wss-agents",
		},
		TLS: TLSPassthrough,
	}
	requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)
}

func TestRejectsNATSClusterRoute(t *testing.T) {
	plan := fixture()
	plan.Endpoints = append(plan.Endpoints, Endpoint{
		ID:          "nats-route",
		Purpose:     NATSRoute,
		NodeID:      "n1",
		Interface:   "eth0",
		BindAddress: "192.0.2.10",
		Port:        6222,
		Transport:   "tcp",
		TLS:         TLSService,
	})
	requireErrorKind(t, plan.Validate(), ErrUnsupportedTopology)
}

func TestRejectsDuplicateEndpointPurpose(t *testing.T) {
	plan := fixture()
	duplicate := plan.Endpoints[1]
	duplicate.ID = "wss-agents-duplicate"
	plan.Endpoints = append(plan.Endpoints, duplicate)
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsDuplicateInterfaceAddress(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Interfaces = append(plan.Nodes[0].Interfaces, NetworkInterface{
		Name:      "eth1",
		Addresses: []string{"192.0.2.10"},
	})
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsMalformedManagementAndDNSNames(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Management.Address = "bad host"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	for _, dnsName := range []string{
		".example.test",
		"agents..example.test",
		"agents_.example.test",
		"-agents.example.test",
		"agents.example.test.",
	} {
		plan = fixture()
		plan.Endpoints[1].AdvertiseDNS = dnsName
		requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
	}
}

func TestRejectsInvalidInterfaceAndNodeNames(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Interfaces[0].Name = "interface-name-too-long"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	plan = fixture()
	plan.Nodes[0].Hostname = "bad hostname"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsUnknownComponents(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Components = append(plan.Nodes[0].Components, "postgres")
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsIPv6AgentIngress(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Interfaces[0].Addresses = append(plan.Nodes[0].Interfaces[0].Addresses, "2001:db8::10")
	plan.Endpoints[1].BindAddress = "2001:db8::10"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsDuplicateEndpointID(t *testing.T) {
	plan := fixture()
	duplicate := plan.Endpoints[1]
	plan.Endpoints = append(plan.Endpoints, duplicate)
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsInvalidSSHUserAndDeploymentID(t *testing.T) {
	plan := fixture()
	plan.Nodes[0].Management.User = "operator@untrusted-host"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	plan = fixture()
	plan.DeploymentID = " deployment-1 "
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsNetworkFilesystemVariants(t *testing.T) {
	for _, filesystem := range []string{"nfs4", "smb3", "cifs", "fuse.sshfs", "fuse.s3fs", "ceph"} {
		plan := fixture()
		plan.Storage.Filesystem = filesystem
		requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
	}
}
 
func TestRejectsIPLiteralAsDNSIdentity(t *testing.T) {
	plan := fixture()
	plan.Endpoints[1].AdvertiseDNS = "192.0.2.10"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	plan = fixture()
	plan.Endpoints[0].AdvertiseDNS = "198.51.100.10"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)

	plan = fixture()
	plan.Nodes[0].Hostname = "198.51.100.10"
	requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
}

func TestRejectsDotOnlyIdentifiers(t *testing.T) {
	for _, identifier := range []string{".", ".."} {
		plan := fixture()
		plan.DeploymentID = identifier
		requireErrorKind(t, plan.Validate(), ErrInvalidTopology)
	}
}
