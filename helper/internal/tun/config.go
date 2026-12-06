// Package tun manages a temporary, authorized Mihomo session on macOS.
package tun

import (
	"fmt"
	"net/netip"
	"slices"

	"gopkg.in/yaml.v3"
)

func configuration(content []byte, token, mode string, selections map[string]string) ([]byte, error) {
	var cfg map[string]interface{}
	if err := yaml.Unmarshal(content, &cfg); err != nil {
		return nil, err
	}
	if cfg == nil {
		return nil, fmt.Errorf("empty configuration")
	}
	cfg["external-controller"] = "127.0.0.1:9090"
	delete(cfg, "external-controller-unix")
	delete(cfg, "external-controller-pipe")
	delete(cfg, "external-controller-tls")
	cfg["secret"], cfg["allow-lan"], cfg["mixed-port"] = token, false, 7890
	if mode != "" {
		cfg["mode"] = mode
	}
	dns, _ := cfg["dns"].(map[string]interface{})
	if dns == nil {
		dns = map[string]interface{}{}
	}
	// Keep synthetic addresses routed through TUN even if a subscription
	// explicitly uses a private range for fake IPs.
	var fake4, fake6 netip.Prefix
	if dns["enhanced-mode"] == "fake-ip" {
		v4, _ := dns["fake-ip-range"].(string)
		v6, _ := dns["fake-ip-range6"].(string)
		fake4, _ = netip.ParsePrefix(v4)
		fake6, _ = netip.ParsePrefix(v6)
	}
	var excluded []string
	for _, subnet := range []string{"10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "224.0.0.0/4", "fe80::/10", "fc00::/7", "ff00::/8"} {
		prefix := netip.MustParsePrefix(subnet)
		if !prefix.Overlaps(fake4) && !prefix.Overlaps(fake6) {
			excluded = append(excluded, subnet)
		}
	}
	cfg["tun"] = map[string]interface{}{
		"enable": true, "stack": "system", "auto-route": true,
		"auto-detect-interface": true, "dns-hijack": []string{"any:53"},
		"route-exclude-address": excluded,
	}
	dns["enable"], dns["listen"] = true, "127.0.0.1:0"
	if dns["nameserver"] == nil {
		dns["nameserver"] = []string{"https://dns.alidns.com/dns-query", "https://doh.pub/dns-query"}
	}
	if dns["default-nameserver"] == nil {
		dns["default-nameserver"] = []string{"223.5.5.5", "119.29.29.29"}
	}
	// home.arpa is served by the local network's DNS. Leave any explicit
	// subscription policy for this suffix in place.
	policy, _ := dns["nameserver-policy"].(map[string]interface{})
	if policy == nil {
		policy = map[string]interface{}{}
	}
	if _, exists := policy["+.home.arpa"]; !exists {
		policy["+.home.arpa"] = "system://"
	}
	dns["nameserver-policy"] = policy
	// Avoid synthesizing an address for mDNS and unicast home-network names.
	// Whitelist mode already defaults to real IPs for unmatched names.
	filters, _ := dns["fake-ip-filter"].([]interface{})
	switch dns["fake-ip-filter-mode"] {
	case "whitelist":
	case "rule":
		dns["fake-ip-filter"] = append([]interface{}{"DOMAIN-SUFFIX,local,real-ip", "DOMAIN-SUFFIX,home.arpa,real-ip"}, filters...)
	default:
		for _, domain := range []string{"+.local", "+.home.arpa"} {
			if !slices.Contains(filters, interface{}(domain)) {
				filters = append(filters, domain)
			}
		}
		dns["fake-ip-filter"] = filters
	}
	cfg["dns"] = dns
	// Preserve live selector choices without sharing a root-owned cache with the user core.
	cfg["profile"] = map[string]interface{}{"store-selected": false}
	groups, _ := cfg["proxy-groups"].([]interface{})
	for _, entry := range groups {
		group, _ := entry.(map[string]interface{})
		name, _ := group["name"].(string)
		if group["type"] != "select" || selections[name] == "" {
			continue
		}
		members, _ := group["proxies"].([]interface{})
		for i, member := range members {
			if member == selections[name] {
				group["proxies"] = append([]interface{}{member}, append(members[:i], members[i+1:]...)...)
				break
			}
		}
	}
	return yaml.Marshal(cfg)
}
