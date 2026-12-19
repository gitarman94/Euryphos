package deployment

import (
 "errors"
 "fmt"
 "net"
 "strings"
)

const (
 SchemaVersion = 1
 ProfileAllInOne = "all-in-one"
 ProfileMasterRemoteNATS = "master-remote-nats"
 ProfileMasterNATSCluster = "master-nats-cluster"
 ProfileDistributed = "distributed"
 Master = "master"
 SQLite = "sqlite"
 NATS = "nats"
 Ingress = "ingress"
 MasterHTTPS = "master-https"
 AgentWSS = "agent-wss"
 MasterNATS = "master-nats"
 NATSRoute = "nats-route"
 TLSService = "service"
 TLSPassthrough = "passthrough"
)

var (
 ErrInvalidTopology = errors.New("invalid deployment topology")
 ErrUnsupportedTopology = errors.New("deployment topology is not currently executable")
)

// Topology is a versioned desired-state graph. Validation is read-only.
type Topology struct {
 SchemaVersion int `json:"schema_version"`
 DeploymentID string `json:"deployment_id"`
 Profile string `json:"profile"`
 Nodes []Node `json:"nodes"`
 Endpoints []Endpoint `json:"endpoints"`
 Dispatcher *Dispatcher `json:"dispatcher,omitempty"`
 Storage StorageSpec `json:"storage"`
}
type Node struct {
 ID string `json:"id"`
 Hostname string `json:"hostname"`
 Management Management `json:"management"`
 Interfaces []NetworkInterface `json:"interfaces"`
 Components []string `json:"components"`
}
type Management struct {
 Address string `json:"address"`
 Port int `json:"port"`
 User string `json:"user"`
 Auth string `json:"auth"`
}
type NetworkInterface struct {
 Name string `json:"name"`
 Addresses []string `json:"addresses"`
 VLAN int `json:"vlan,omitempty"`
 Purpose string `json:"purpose,omitempty"`
}
type Endpoint struct {
 ID string `json:"id"`
 Purpose string `json:"purpose"`
 NodeID string `json:"node_id"`
 Interface string `json:"interface"`
 BindAddress string `json:"bind_address"`
 Port int `json:"port"`
 Transport string `json:"transport"`
 TLS string `json:"tls"`
 AdvertiseDNS string `json:"advertise_dns,omitempty"`
 Public bool `json:"public,omitempty"`
}
type Dispatcher struct {
 NodeID string `json:"node_id"`
 Interface string `json:"interface"`
 BindAddress string `json:"bind_address"`
 Port int `json:"port"`
 Routes map[string]string `json:"routes"`
 TLS string `json:"tls"`
}
type StorageSpec struct {
 Engine string `json:"engine"`
 NodeID string `json:"node_id"`
 Path string `json:"path"`
 Filesystem string `json:"filesystem"`
 Shared bool `json:"shared"`
 WriterCount int `json:"writer_count"`
 RemoteAPI bool `json:"remote_api"`
}

func (t Topology) Validate() error {
 if t.SchemaVersion != SchemaVersion || strings.TrimSpace(t.DeploymentID)=="" { return invalid("schema version or deployment identity is invalid") }
 if len(t.Nodes)==0 || len(t.Nodes)>1024 { return invalid("node count must be between 1 and 1024") }
 if t.Profile!=ProfileAllInOne && t.Profile!=ProfileMasterRemoteNATS && t.Profile!=ProfileMasterNATSCluster && t.Profile!=ProfileDistributed { return invalid("unknown deployment profile") }
 nodes:=map[string]Node{}
 addresses:=map[string]map[string]bool{}
 owners:=map[string][]string{}
 for _,n:=range t.Nodes {
  if !validID(n.ID)||n.Hostname==""||len(n.Hostname)>253 { return invalid("invalid node identity or hostname") }
  if _,ok:=nodes[n.ID];ok{return invalid("duplicate node identity")}
  if n.Management.Port<1||n.Management.Port>65535||n.Management.Address==""||n.Management.User==""||(n.Management.Auth!="ssh-agent"&&n.Management.Auth!="ssh-key"){return invalid("incomplete node management connection")}
  nodes[n.ID]=n; addresses[n.ID]=map[string]bool{}
  nicNames:=map[string]bool{}
  for _,nic:=range n.Interfaces {
   if !validID(nic.Name)||nicNames[nic.Name]||len(nic.Addresses)==0||nic.VLAN<0||nic.VLAN>4094{return invalid("invalid or duplicate network interface")}
   nicNames[nic.Name]=true
   for _,a:=range nic.Addresses { ip:=net.ParseIP(a); if ip==nil||ip.IsUnspecified()||ip.IsMulticast(){return invalid("interface address must be a specific unicast IP")}; addresses[n.ID][nic.Name+"|"+ip.String()]=true }
  }
  seen:=map[string]bool{}
  for _,c:=range n.Components {
   if c!=Master&&c!=SQLite&&c!=NATS&&c!=Ingress{return invalid("unknown component "+c)}
   if seen[c]{return invalid("duplicate component "+c)}
   seen[c]=true; owners[c]=append(owners[c],n.ID)
  }
 }
 if len(owners[Master])!=1{return invalid("exactly one Master is required")}
 if len(owners[SQLite])!=1{return invalid("exactly one SQLite storage owner is required")}
 if len(owners[NATS])==0{return invalid("at least one NATS broker is required")}
 if t.Storage.Engine!="sqlite"||t.Storage.NodeID!=owners[SQLite][0]||t.Storage.WriterCount!=1||t.Storage.Shared||t.Storage.Path=="" {return invalid("SQLite must have one local storage owner and exactly one writer")}
 fs:=strings.ToLower(t.Storage.Filesystem); if fs=="nfs"||fs=="smb"||fs=="cifs"{return invalid("SQLite cannot use shared network filesystems")}
 if t.Storage.NodeID!=owners[Master][0] { if !t.Storage.RemoteAPI{return unsupported("remote SQLite requires a dedicated authenticated hybrid-PQC Storage API")}; return unsupported("remote SQLite Storage API is not implemented") }
 switch t.Profile {
 case ProfileAllInOne:
  if len(t.Nodes)!=1||owners[Master][0]!=owners[SQLite][0]||owners[Master][0]!=owners[NATS][0]{return invalid("all-in-one requires Master, SQLite and NATS on one node")}
 case ProfileMasterRemoteNATS:
  if owners[NATS][0]==owners[Master][0]{return invalid("remote-NATS profile requires NATS on another node")}
 case ProfileMasterNATSCluster:
  if len(owners[NATS])<2{return invalid("NATS cluster profile requires at least two broker nodes")}
 case ProfileDistributed:
  return unsupported("multi-Master distributed orchestration is not implemented")
 }
 return t.validateEndpoints(nodes,addresses)
}

func (t Topology) validateEndpoints(nodes map[string]Node, addresses map[string]map[string]bool) error {
 type socket struct{node,address string;port int}
 sockets:=[]socket{}; purposes:=map[string]bool{}; endpointIDs:=map[string]Endpoint{}
 for _,e:=range t.Endpoints {
  if e.Purpose!=MasterHTTPS&&e.Purpose!=AgentWSS&&e.Purpose!=MasterNATS&&e.Purpose!=NATSRoute&&e.Purpose!="admin"{return invalid("unknown endpoint purpose")}
  if !validID(e.ID) { return invalid("endpoint identity is invalid") }; if _,exists:=endpointIDs[e.ID];exists{return invalid("duplicate endpoint identity")}; endpointIDs[e.ID]=e; purposes[e.Purpose]=true
  if _,ok:=nodes[e.NodeID];!ok||e.Port<1||e.Port>65535||e.Transport!="tcp"||(e.TLS!=TLSService&&e.TLS!=TLSPassthrough){return invalid("invalid endpoint node, port, transport or TLS policy")}
  ip:=net.ParseIP(e.BindAddress);if ip==nil||ip.IsUnspecified()||ip.IsMulticast(){return invalid("endpoint bind must be a specific IP")}
  if !addresses[e.NodeID][e.Interface+"|"+ip.String()]{return invalid("endpoint address is not assigned to selected interface")}
  if e.Purpose==AgentWSS&&(e.Port!=443||e.TLS!=TLSService){return invalid("Agent WSS must terminate TLS at NATS on TCP 443")}
  if (e.Purpose==MasterHTTPS||e.Purpose==AgentWSS)&&!validDNSName(e.AdvertiseDNS){return invalid("public endpoint requires a valid advertised DNS identity")}
  if e.Purpose==NATSRoute&&e.Public{return invalid("NATS cluster routes cannot be public")}
  switch e.Purpose {
  case MasterHTTPS:
   if !hasComponent(nodes[e.NodeID], Master) { return invalid("Master HTTPS endpoint must terminate on a Master node") }
  case AgentWSS, MasterNATS, NATSRoute:
   if !hasComponent(nodes[e.NodeID], NATS) { return invalid("NATS endpoint must be assigned to a NATS node") }
  }
  sockets=append(sockets,socket{e.NodeID,ip.String(),e.Port})
 }
 for _, required := range []string{MasterHTTPS, AgentWSS, MasterNATS} {
  if !purposes[required] { return invalid("required logical endpoint is missing: "+required) }
 }
 if t.Dispatcher!=nil {
  d:=t.Dispatcher; ip:=net.ParseIP(d.BindAddress)
  if _,ok:=nodes[d.NodeID];!ok||ip==nil||ip.IsUnspecified()||d.Port!=443||d.TLS!=TLSPassthrough||!addresses[d.NodeID][d.Interface+"|"+ip.String()]||len(d.Routes)<2{return invalid("dispatcher must be a valid TCP 443 TLS passthrough listener with multiple SNI routes")}
  for name,endpointID:=range d.Routes { endpoint,ok:=endpointIDs[endpointID]; if !validDNSName(name)||!ok||(endpoint.Purpose!=MasterHTTPS&&endpoint.Purpose!=AgentWSS)||endpoint.AdvertiseDNS!=name{return invalid("dispatcher route must map an advertised SNI name to a configured TLS endpoint identity")} }
  if !purposes[MasterHTTPS]||!purposes[AgentWSS]{return invalid("dispatcher requires Master HTTPS and Agent WSS endpoints")}
  sockets=append(sockets,socket{d.NodeID,ip.String(),d.Port})
 }
 for i:=range sockets {for j:=i+1;j<len(sockets);j++ {a,b:=sockets[i],sockets[j];if a.node==b.node&&a.address==b.address&&a.port==b.port{return invalid(fmt.Sprintf("listener collision on node %s at %s:%d",a.node,a.address,a.port))}}}
 return nil
}
func hasComponent(n Node, component string) bool { for _, c := range n.Components { if c == component { return true } }; return false }
func validID(s string)bool{if s==""||len(s)>64{return false};for _,r:=range s{if !(r>='a'&&r<='z'||r>='A'&&r<='Z'||r>='0'&&r<='9'||r=='-'||r=='_'||r=='.'){return false}};return true}
func validDNSName(s string)bool{return len(s)>2&&len(s)<=253&&strings.Contains(s,".")&&!strings.ContainsAny(s," /:"+string(rune(92)))&&net.ParseIP(s)==nil}
func invalid(s string)error{return fmt.Errorf("%w: %s",ErrInvalidTopology,s)}
func unsupported(s string)error{return fmt.Errorf("%w: %s",ErrUnsupportedTopology,s)}
