// Package sysproxy provides macOS system proxy control.
package sysproxy

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const proxyChangeTimeout = 15 * time.Second

// Status represents the current system proxy configuration.
type Status struct {
	HTTPEnabled  bool   `json:"httpEnabled"`
	HTTPHost     string `json:"httpHost"`
	HTTPPort     int    `json:"httpPort"`
	HTTPSEnabled bool   `json:"httpsEnabled"`
	HTTPSHost    string `json:"httpsHost"`
	HTTPSPort    int    `json:"httpsPort"`
	SOCKSEnabled bool   `json:"socksEnabled"`
	SOCKSHost    string `json:"socksHost"`
	SOCKSPort    int    `json:"socksPort"`
}

// Enable enables system proxy with the given port.
func Enable(port int) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("system proxy control is only supported on macOS")
	}

	// Cancelling bootstrap must also stop its current networksetup child before
	// the app clears proxy settings during shutdown.
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, proxyChangeTimeout)
	defer cancel()

	services, err := getNetworkServices(ctx, false)
	if err != nil {
		return fmt.Errorf("get network services: %w", err)
	}

	host := "127.0.0.1"
	portStr := strconv.Itoa(port)

	// Prepare exceptions on every service before enabling proxy capture.
	for _, svc := range services {
		if err := ensureLocalBypass(ctx, svc); err != nil {
			return fmt.Errorf("preserve local network access for %s: %w", svc, err)
		}
	}
	for _, svc := range services {
		// Set HTTP proxy
		if err := runNetworksetup(ctx, "-setwebproxy", svc, host, portStr); err != nil {
			return fmt.Errorf("set http proxy for %s: %w", svc, err)
		}
		// Set HTTPS proxy
		if err := runNetworksetup(ctx, "-setsecurewebproxy", svc, host, portStr); err != nil {
			return fmt.Errorf("set https proxy for %s: %w", svc, err)
		}
		// Set SOCKS proxy
		if err := runNetworksetup(ctx, "-setsocksfirewallproxy", svc, host, portStr); err != nil {
			return fmt.Errorf("set socks proxy for %s: %w", svc, err)
		}
	}

	return nil
}

func ensureLocalBypass(ctx context.Context, service string) error {
	output, err := networksetupOutput(ctx, "-getproxybypassdomains", service)
	if err != nil {
		return err
	}
	var domains []string
	if output != "There aren't any bypass domains set on "+service+"." && output != "" {
		domains = strings.Split(output, "\n")
	}
	originalCount := len(domains)
	for _, entry := range []string{"localhost", "127.0.0.0/8", "::1", "*.local", "<local>", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "169.254.0.0/16", "fe80::/10", "fc00::/7"} {
		if !slices.ContainsFunc(domains, func(domain string) bool { return strings.EqualFold(strings.TrimSpace(domain), entry) }) {
			domains = append(domains, entry)
		}
	}
	if len(domains) == originalCount {
		return nil
	}
	return runNetworksetup(ctx, append([]string{"-setproxybypassdomains", service}, domains...)...)
}

// Disable disables system proxy.
func Disable() error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("system proxy control is only supported on macOS")
	}

	ctx, cancel := context.WithTimeout(context.Background(), proxyChangeTimeout)
	defer cancel()
	return disable(ctx)
}

// UsesLocalPort identifies only endpoints that ProxyCat configures itself.
// Do not infer ownership from a port number on a remote host or another port.
func (s *Status) UsesLocalPort(port int) bool {
	return s != nil && ((s.HTTPEnabled && localEndpoint(s.HTTPHost, s.HTTPPort, port)) ||
		(s.HTTPSEnabled && localEndpoint(s.HTTPSHost, s.HTTPSPort, port)) ||
		(s.SOCKSEnabled && localEndpoint(s.SOCKSHost, s.SOCKSPort, port)))
}

func localEndpoint(host string, port, ownedPort int) bool {
	return host == "127.0.0.1" && port == ownedPort
}

// DisableOwned clears only enabled entries still pointing at ProxyCat. Read
// each service immediately before changing it: scutil's active service alone
// cannot establish ownership of every service, or of every proxy protocol.
func DisableOwned(port int) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("system proxy control is only supported on macOS")
	}
	ctx, cancel := context.WithTimeout(context.Background(), proxyChangeTimeout)
	defer cancel()
	return disableOwned(ctx, port)
}

func disableOwned(ctx context.Context, port int) error {
	services, err := getNetworkServices(ctx, true)
	if err != nil {
		return err
	}
	var failures []error
	for _, svc := range services {
		for _, setting := range []struct{ get, set string }{
			{"-getwebproxy", "-setwebproxystate"},
			{"-getsecurewebproxy", "-setsecurewebproxystate"},
			{"-getsocksfirewallproxy", "-setsocksfirewallproxystate"},
		} {
			if err := ctx.Err(); err != nil {
				return errors.Join(append(failures, err)...)
			}
			output, err := exec.CommandContext(ctx, "networksetup", setting.get, svc).CombinedOutput()
			if err != nil || strings.Contains(string(output), "Error:") {
				if err == nil {
					err = errors.New("networksetup reported an error")
				}
				failures = append(failures, fmt.Errorf("read proxy for %s: %s: %w", svc, strings.TrimSpace(string(output)), errors.Join(err, ctx.Err())))
				continue
			}
			fields := map[string]string{}
			for _, line := range strings.Split(string(output), "\n") {
				key, value, ok := strings.Cut(line, ":")
				if ok {
					fields[strings.TrimSpace(key)] = strings.TrimSpace(value)
				}
			}
			configuredPort, _ := strconv.Atoi(fields["Port"])
			if fields["Enabled"] != "Yes" || !localEndpoint(fields["Server"], configuredPort, port) {
				continue
			}
			if err := runNetworksetup(ctx, setting.set, svc, "off"); err != nil {
				failures = append(failures, fmt.Errorf("disable owned proxy for %s: %w", svc, err))
			}
		}
	}
	return errors.Join(failures...)
}

func disable(ctx context.Context) error {
	// Disabled services can still retain proxy settings from an earlier session.
	services, err := getNetworkServices(ctx, true)
	if err != nil {
		return fmt.Errorf("get network services: %w", err)
	}

	var failures []error
	for _, svc := range services {
		for _, setting := range []struct{ flag, name string }{
			{"-setwebproxystate", "http"},
			{"-setsecurewebproxystate", "https"},
			{"-setsocksfirewallproxystate", "socks"},
		} {
			if err := ctx.Err(); err != nil {
				return errors.Join(append(failures, err)...)
			}
			if err := runNetworksetup(ctx, setting.flag, svc, "off"); err != nil {
				// A failure on one service must not leave every other service enabled.
				failures = append(failures, fmt.Errorf("disable %s proxy for %s: %w", setting.name, svc, err))
			}
		}
	}

	return errors.Join(failures...)
}

func runNetworksetup(ctx context.Context, args ...string) error {
	_, err := networksetupOutput(ctx, args...)
	return err
}

func networksetupOutput(ctx context.Context, args ...string) (string, error) {
	output, err := exec.CommandContext(ctx, "networksetup", args...).CombinedOutput()
	message := strings.TrimSpace(string(output))
	if err != nil {
		return "", fmt.Errorf("%w: %s", errors.Join(err, ctx.Err()), message)
	}
	// networksetup can report configuration errors with a zero exit status.
	if strings.Contains(message, "Error:") {
		return "", errors.New(message)
	}
	return message, nil
}

// GetStatus returns the current system proxy status.
func GetStatus() (*Status, error) {
	return GetStatusContext(context.Background())
}

// GetStatusContext only reads settings, with cancellation for diagnostics.
func GetStatusContext(ctx context.Context) (*Status, error) {
	if runtime.GOOS != "darwin" {
		return nil, fmt.Errorf("system proxy control is only supported on macOS")
	}

	output, err := exec.CommandContext(ctx, "scutil", "--proxy").Output()
	if err != nil {
		return nil, fmt.Errorf("get proxy status: %w", err)
	}

	return parseScutilOutput(string(output))
}

// getNetworkServices returns a list of network service names.
func getNetworkServices(ctx context.Context, includeDisabled bool) ([]string, error) {
	output, err := exec.CommandContext(ctx, "networksetup", "-listallnetworkservices").Output()
	if err != nil {
		return nil, fmt.Errorf("list network services: %w", errors.Join(err, ctx.Err()))
	}

	var services []string
	lines := strings.Split(string(output), "\n")
	for i, line := range lines {
		// Skip header line and explanation line
		if i == 0 || strings.HasPrefix(line, "An asterisk") {
			continue
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "*") {
			if !includeDisabled {
				continue
			}
			line = strings.TrimSpace(strings.TrimPrefix(line, "*"))
		}
		if line != "" {
			services = append(services, line)
		}
	}
	return services, nil
}

// parseScutilOutput parses the output of scutil --proxy.
func parseScutilOutput(output string) (*Status, error) {
	if strings.TrimSpace(output) == "" {
		return nil, errors.New("empty scutil output")
	}

	status := &Status{}
	scanner := bufio.NewScanner(strings.NewReader(output))

	for scanner.Scan() {
		line := scanner.Text()
		line = strings.TrimSpace(line)

		parts := strings.SplitN(line, ":", 2)
		if len(parts) != 2 {
			continue
		}
		key := strings.TrimSpace(parts[0])
		value := strings.TrimSpace(parts[1])

		switch key {
		case "HTTPEnable":
			status.HTTPEnabled = value == "1"
		case "HTTPProxy":
			if value != "(null)" {
				status.HTTPHost = value
			}
		case "HTTPPort":
			status.HTTPPort, _ = strconv.Atoi(value)
		case "HTTPSEnable":
			status.HTTPSEnabled = value == "1"
		case "HTTPSProxy":
			if value != "(null)" {
				status.HTTPSHost = value
			}
		case "HTTPSPort":
			status.HTTPSPort, _ = strconv.Atoi(value)
		case "SOCKSEnable":
			status.SOCKSEnabled = value == "1"
		case "SOCKSProxy":
			if value != "(null)" {
				status.SOCKSHost = value
			}
		case "SOCKSPort":
			status.SOCKSPort, _ = strconv.Atoi(value)
		}
	}

	return status, nil
}
