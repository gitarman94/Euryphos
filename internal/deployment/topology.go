// Package deployment validates installer topology before any host mutation.
package deployment

import (
	"errors"
	"fmt"
	"net"
	"path"
	"strings"
)

const (
	SchemaVersion = 1

	ProfileAllInOne          = "all-in-one"
	ProfileMasterRemoteNATS  = "master-remote-nats"
	ProfileMasterNATSCluster = "master-nats-cluster"
	ProfileDistributed       = "distributed"

	Master  = "master"
	SQLite  = "sqlite"
	NATS    = "nats"
	Ingress = "ingress"

	MasterHTTPS = "master-https"
	AgentWSS    = "agent-wss"
	MasterNATS  = "master-nats"
	NATSRoute   = "nats-route"

	TLSService     = "service"
	TLSPassthrough = "passthrough"
)

var (
	ErrInvalidTopology     = errors.New("invalid deployment topology")
	ErrUnsupportedTopology = errors.New("deployment topology is not currently executable")
)

// Topology is a versioned desired-state graph. Validation is read-only.
type Topology struct {
	SchemaVersion int         `json:"schema_version"`
	DeploymentID  string      `json:"deployment_id"`
	Profile       string      `json:"profile"`
	Nodes         []Node      `json:"nodes"`
	Endpoints     []Endpoint  `json:"endpoints"`
	Dispatcher    *Dispatcher `json:"dispatcher,omitempty"`
	Storage       StorageSpec `json:"storage"`
}

type Node struct {
	ID         string              `json:"id"`
	Hostname   string              `json:"hostname"`
	Management Management          `json:"management"`
	Interfaces []NetworkInterface  `json:"interfaces"`
	Components []string            `json:"components"`
}

type Management struct {
	Address string `json:"address"`
	Port    int    `json:"port"`
	User    string `json:"user"`
	Auth    string `json:"auth"`
}

type NetworkInterface struct {
	Name      string   `json:"name"`
	Addresses []string `json:"addresses"`
	VLAN      int      `json:"vlan,omitempty"`
	Purpose   string   `json:"purpose,omitempty"`
}

type Endpoint struct {
	ID           string `json:"id"`
	Purpose      string `json:"purpose"`
	NodeID       string `json:"node_id"`
	Interface    string `json:"interface"`
	BindAddress  string `json:"bind_address"`
	Port         int    `json:"port"`
	Transport    string `json:"transport"`
	TLS          string `json:"tls"`
	AdvertiseDNS string `json:"advertise_dns,omitempty"`
	Public       bool   `json:"public,omitempty"`
}

// Dispatcher describes a future Layer-4 SNI ingress. It is not executable.
type Dispatcher struct {
	NodeID      string            `json:"node_id"`
	Interface   string            `json:"interface"`
	BindAddress string            `json:"bind_address"`
	Port        int               `json:"port"`
	Routes      map[string]string `json:"routes"`
	TLS         string            `json:"tls"`
}

type StorageSpec struct {
	Engine      string `json:"engine"`
	NodeID      string `json:"node_id"`
	Path        string `json:"path"`
	Filesystem  string `json:"filesystem"`
	Shared      bool   `json:"shared"`
	WriterCount int    `json:"writer_count"`
	RemoteAPI   bool   `json:"remote_api"`
}

func (t Topology) Validate() error {
	if t.SchemaVersion != SchemaVersion || !validID(t.DeploymentID) {
		return invalid("schema version or deployment identity is invalid")
	}
	if len(t.Nodes) == 0 || len(t.Nodes) > 1024 {
		return invalid("node count must be between 1 and 1024")
	}

	switch t.Profile {
	case ProfileAllInOne:
	case ProfileMasterRemoteNATS, ProfileMasterNATSCluster, ProfileDistributed:
		return unsupported("only the all-in-one deployment profile is currently executable")
	default:
		return invalid("unknown deployment profile")
	}
	if len(t.Nodes) != 1 {
		return unsupported("split-node component placement is not currently executable")
	}
	if t.Dispatcher != nil {
		return unsupported("Layer-4 SNI/TLS-passthrough dispatch is not currently executable")
	}

	nodes := make(map[string]Node, len(t.Nodes))
	addresses := make(map[string]map[string]string, len(t.Nodes))
	owners := make(map[string][]string)
	for _, node := range t.Nodes {
		if !validID(node.ID) || !validHostname(node.Hostname) {
			return invalid("invalid node identity or hostname")
		}
		if _, exists := nodes[node.ID]; exists {
			return invalid("duplicate node identity")
		}
		if !validHost(node.Management.Address) || node.Management.Port < 1 || node.Management.Port > 65535 ||
			!validSSHUser(node.Management.User) || (node.Management.Auth != "ssh-agent" && node.Management.Auth != "ssh-key") {
			return invalid("incomplete or invalid node management connection")
		}

		nodes[node.ID] = node
		addresses[node.ID] = make(map[string]string)
		interfaces := make(map[string]struct{}, len(node.Interfaces))
		for _, nic := range node.Interfaces {
			if !validInterfaceName(nic.Name) || len(nic.Addresses) == 0 || nic.VLAN < 0 || nic.VLAN > 4094 {
				return invalid("invalid or duplicate network interface")
			}
			if _, exists := interfaces[nic.Name]; exists {
				return invalid("invalid or duplicate network interface")
			}
			interfaces[nic.Name] = struct{}{}
			for _, address := range nic.Addresses {
				ip := net.ParseIP(address)
				if ip == nil || ip.IsUnspecified() || ip.IsMulticast() {
					return invalid("interface address must be a specific unicast IP")
				}
				canonical := ip.String()
				if _, exists := addresses[node.ID][canonical]; exists {
					return invalid("an IP address cannot be assigned to multiple interfaces on one node")
				}
				addresses[node.ID][canonical] = nic.Name
			}
		}

		seen := make(map[string]struct{}, len(node.Components))
		for _, component := range node.Components {
			switch component {
			case Ingress:
				return unsupported("a separate ingress component is not currently executable")
			case Master, SQLite, NATS:
			default:
				return invalid("unknown component " + component)
			}
			if _, exists := seen[component]; exists {
				return invalid("duplicate component " + component)
			}
			seen[component] = struct{}{}
			owners[component] = append(owners[component], node.ID)
		}
	}

	if len(owners[Master]) != 1 {
		return invalid("exactly one Master is required")
	}
	if len(owners[SQLite]) != 1 {
		return invalid("exactly one SQLite storage owner is required")
	}
	if len(owners[NATS]) != 1 {
		return invalid("exactly one co-located NATS broker is required")
	}
	masterNode := owners[Master][0]
	if owners[SQLite][0] != masterNode || owners[NATS][0] != masterNode || t.Storage.NodeID != masterNode {
		return unsupported("Master, SQLite and NATS must be co-located on the supported profile")
	}
	if t.Storage.Engine != "sqlite" {
		return unsupported("only local SQLite storage is currently executable")
	}
	if t.Storage.RemoteAPI {
		return unsupported("remote SQLite Storage API is not implemented")
	}
	if t.Storage.Shared || t.Storage.WriterCount != 1 {
		return invalid("SQLite must have one local writer and cannot use shared storage")
	}
	if !path.IsAbs(t.Storage.Path) || t.Storage.Path == "/" || path.Clean(t.Storage.Path) != t.Storage.Path {
		return invalid("SQLite path must be a clean absolute file path")
	}
	filesystem := strings.ToLower(strings.TrimSpace(t.Storage.Filesystem))
	if filesystem == "" || isNetworkFilesystem(filesystem) {
		return invalid("SQLite requires a local, non-shared filesystem")
	}

	return t.validateEndpoints(nodes, addresses)
}

func (t Topology) validateEndpoints(nodes map[string]Node, addresses map[string]map[string]string) error {
	type socket struct {
		node    string
		address string
		port    int
	}

	sockets := make([]socket, 0, len(t.Endpoints))
	counts := make(map[string]int)
	endpointIDs := make(map[string]struct{}, len(t.Endpoints))
	for _, endpoint := range t.Endpoints {
		switch endpoint.Purpose {
		case MasterHTTPS, AgentWSS, MasterNATS:
		case NATSRoute:
			return unsupported("NATS cluster routes are not currently executable")
		default:
			return invalid("unknown endpoint purpose")
		}
		if !validID(endpoint.ID) {
			return invalid("endpoint identity is invalid")
		}
		if _, exists := endpointIDs[endpoint.ID]; exists {
			return invalid("duplicate endpoint identity")
		}
		endpointIDs[endpoint.ID] = struct{}{}
		counts[endpoint.Purpose]++

		if _, exists := nodes[endpoint.NodeID]; !exists || endpoint.Port < 1 || endpoint.Port > 65535 || endpoint.Transport != "tcp" {
			return invalid("invalid endpoint node, port or transport")
		}
		if endpoint.TLS == TLSPassthrough {
			return unsupported("TLS-passthrough endpoints are not currently executable")
		}
		if endpoint.TLS != TLSService {
			return invalid("endpoint TLS policy must terminate at the destination service")
		}
		ip := net.ParseIP(endpoint.BindAddress)
		if ip == nil || ip.To4() == nil || ip.IsUnspecified() || ip.IsMulticast() {
			return invalid("endpoint bind must be a specific IPv4 address")
		}
		if addresses[endpoint.NodeID][ip.String()] != endpoint.Interface {
			return invalid("endpoint address is not assigned to the selected interface")
		}

		switch endpoint.Purpose {
		case MasterHTTPS:
			if !hasComponent(nodes[endpoint.NodeID], Master) || !validDNSName(endpoint.AdvertiseDNS) {
				return invalid("Master HTTPS requires a Master node and valid advertised DNS identity")
			}
		case AgentWSS:
			if !hasComponent(nodes[endpoint.NodeID], NATS) || endpoint.Port != 443 || ip.IsLoopback() || !validDNSName(endpoint.AdvertiseDNS) {
				return invalid("Agent WSS must use an assigned non-loopback IPv4 address, DNS identity and TCP 443 on NATS")
			}
		case MasterNATS:
			if !hasComponent(nodes[endpoint.NodeID], Master) || !hasComponent(nodes[endpoint.NodeID], NATS) ||
				endpoint.Interface != "lo" || ip.String() != "127.0.0.1" || endpoint.Port != 4222 ||
				endpoint.AdvertiseDNS != "" || endpoint.Public {
				return invalid("native Master-to-NATS TLS must remain on 127.0.0.1:4222")
			}
		}

		sockets = append(sockets, socket{node: endpoint.NodeID, address: ip.String(), port: endpoint.Port})
	}

	for _, required := range []string{MasterHTTPS, AgentWSS, MasterNATS} {
		if counts[required] != 1 {
			return invalid("exactly one endpoint is required for " + required)
		}
	}
	for i := range sockets {
		for j := i + 1; j < len(sockets); j++ {
			left, right := sockets[i], sockets[j]
			if left.node == right.node && left.address == right.address && left.port == right.port {
				return invalid(fmt.Sprintf("listener collision on node %s at %s:%d", left.node, left.address, left.port))
			}
		}
	}
	return nil
}

func hasComponent(node Node, component string) bool {
	for _, current := range node.Components {
		if current == component {
			return true
		}
	}
	return false
}

func validID(value string) bool {
	if value == "" || value == "." || value == ".." || len(value) > 64 {
		return false
	}
	for _, character := range value {
		if !(character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '-' || character == '_' || character == '.') {
			return false
		}
	}
	return true
}

func validInterfaceName(value string) bool {
	return len(value) <= 15 && validID(value)
}

func validSSHUser(value string) bool {
	if value == "" || len(value) > 128 {
		return false
	}
	first := value[0]
	if !(first >= 'a' && first <= 'z' || first >= 'A' && first <= 'Z' || first == '_') {
		return false
	}
	for _, character := range value[1:] {
		if !(character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '_' || character == '.' || character == '-') {
			return false
		}
	}
	return true
}

func isNetworkFilesystem(filesystem string) bool {
	for _, prefix := range []string{
		"nfs", "smb", "cifs", "9p", "ceph", "glusterfs", "afs",
		"lustre", "davfs", "sshfs", "fuse.sshfs", "fuse.rclone",
		"fuse.s3fs", "fuse.gcsfuse", "fuse.goofys",
	} {
		if strings.HasPrefix(filesystem, prefix) {
			return true
		}
	}
	return false
}

func validHost(value string) bool {
	if ip := net.ParseIP(value); ip != nil {
		return !ip.IsUnspecified() && !ip.IsMulticast()
	}
	return validHostname(value)
}

func validHostname(value string) bool {
	if value == "" || len(value) > 253 || net.ParseIP(value) != nil {
		return false
	}
	for _, label := range strings.Split(value, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return false
		}
		for _, character := range label {
			if !(character >= 'a' && character <= 'z' ||
				character >= 'A' && character <= 'Z' ||
				character >= '0' && character <= '9' ||
				character == '-') {
				return false
			}
		}
	}
	return true
}

func validDNSName(value string) bool {
	return strings.Contains(value, ".") && validHostname(value)
}

func invalid(message string) error {
	return fmt.Errorf("%w: %s", ErrInvalidTopology, message)
}

func unsupported(message string) error {
	return fmt.Errorf("%w: %s", ErrUnsupportedTopology, message)
}
