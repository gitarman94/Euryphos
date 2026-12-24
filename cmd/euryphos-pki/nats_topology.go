//go:build linux

package main

import (
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"

	"github.com/gitarman94/euryphos/internal/natsconfig"
	"github.com/gitarman94/euryphos/internal/pki"
)

// validateNATSIngressPlacement confirms that the selected Agent ingress is a
// local interface address and cannot collide with the Master HTTPS listener.
func validateNATSIngressPlacement(identity pki.Identity) (string, error) {
	listenAddress, err := natsconfig.AgentWSSListenAddress(identity)
	if err != nil {
		return "", err
	}
	ingressHost, _, err := net.SplitHostPort(listenAddress)
	if err != nil {
		return "", fmt.Errorf("parse NATS Agent ingress listener: %w", err)
	}
	ingressIP := net.ParseIP(ingressHost)
	if ingressIP == nil {
		return "", errors.New("NATS Agent ingress listener must use a numeric local IP address")
	}
	local, err := localInterfaceHasIP(ingressIP)
	if err != nil {
		return "", fmt.Errorf("inspect local network interfaces: %w", err)
	}
	if !local {
		return "", fmt.Errorf("NATS Agent ingress IP %s is not assigned to a local network interface", ingressIP)
	}

	environment, err := readProtectedMasterEnvironment()
	if err != nil {
		return "", fmt.Errorf("read protected Master listener configuration: %w", err)
	}
	managementAddress, err := masterHTTPSListenAddress(environment)
	if err != nil {
		return "", err
	}
	if err := validateNATSListenerSeparation(listenAddress, managementAddress); err != nil {
		return "", err
	}
	return listenAddress, nil
}

// masterHTTPSListenAddress reads exactly one explicit IP:port from the
// protected EnvironmentFile without sourcing or evaluating shell content.
func masterHTTPSListenAddress(environment []byte) (string, error) {
	value := ""
	count := 0
	for _, line := range strings.Split(string(environment), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.HasPrefix(line, "EURYPHOS_HTTPS_LISTEN=") {
			count++
			value = strings.TrimSpace(strings.TrimPrefix(line, "EURYPHOS_HTTPS_LISTEN="))
		}
	}
	if count != 1 || value == "" {
		return "", errors.New("the protected Master environment must contain exactly one EURYPHOS_HTTPS_LISTEN IP:port setting")
	}
	host, port, err := net.SplitHostPort(value)
	if err != nil || host == "" || port == "" {
		return "", errors.New("EURYPHOS_HTTPS_LISTEN must be an explicit IP:port address")
	}
	ip := net.ParseIP(host)
	if ip == nil || ip.To4() == nil || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) {
		return "", errors.New("EURYPHOS_HTTPS_LISTEN must use a specific unicast IPv4 address; wildcard, IPv6 and DNS binds are not permitted")
	}
	portNumber, err := strconv.Atoi(port)
	if err != nil || portNumber < 1 || portNumber > 65535 || portNumber == 80 {
		return "", errors.New("EURYPHOS_HTTPS_LISTEN must use a valid TCP port from 1 to 65535 other than port 80")
	}
	return net.JoinHostPort(ip.String(), strconv.Itoa(portNumber)), nil
}

// validateNATSListenerSeparation prevents two independent processes from
// claiming the same local destination IP and TCP port.
func validateNATSListenerSeparation(ingressAddress, managementAddress string) error {
	ingressHost, ingressPort, err := net.SplitHostPort(ingressAddress)
	if err != nil {
		return fmt.Errorf("parse NATS Agent ingress listener: %w", err)
	}
	managementHost, managementPort, err := net.SplitHostPort(managementAddress)
	if err != nil {
		return fmt.Errorf("parse Master HTTPS listener: %w", err)
	}
	ingressIP, managementIP := net.ParseIP(ingressHost), net.ParseIP(managementHost)
	if ingressIP == nil || managementIP == nil {
		return errors.New("NATS and Master listeners must both use explicit IP addresses")
	}
	ingressPortNumber, ingressPortErr := strconv.Atoi(ingressPort)
	managementPortNumber, managementPortErr := strconv.Atoi(managementPort)
	if ingressPortErr != nil || managementPortErr != nil ||
		ingressPortNumber < 1 || ingressPortNumber > 65535 ||
		managementPortNumber < 1 || managementPortNumber > 65535 {
		return errors.New("NATS and Master listeners must use valid TCP ports from 1 to 65535")
	}
	if ingressIP.Equal(managementIP) && ingressPortNumber == managementPortNumber {
		return errors.New("Master HTTPS and NATS Agent WSS cannot bind the same IP address and TCP port; select a different ingress IP or move Master HTTPS to another port")
	}
	return nil
}

func localInterfaceHasIP(want net.IP) (bool, error) {
	interfaces, err := net.Interfaces()
	if err != nil {
		return false, err
	}
	for _, iface := range interfaces {
		addresses, err := iface.Addrs()
		if err != nil {
			return false, fmt.Errorf("read addresses for interface %s: %w", iface.Name, err)
		}
		for _, address := range addresses {
			var got net.IP
			switch value := address.(type) {
			case *net.IPNet:
				got = value.IP
			case *net.IPAddr:
				got = value.IP
			}
			if got != nil && got.Equal(want) {
				return true, nil
			}
		}
	}
	return false, nil
}
