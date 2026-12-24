//go:build windows

package updatemirror

import (
	"net/http"
	"net/url"
	"os"
	"path"
	"strings"

	"golang.org/x/sys/windows/registry"
)

func githubTransport() http.RoundTripper {
	transport, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return http.DefaultTransport
	}
	transport = transport.Clone()
	transport.Proxy = windowsSystemProxy
	return transport
}

func windowsSystemProxy(req *http.Request) (*url.URL, error) {
	proxy, err := http.ProxyFromEnvironment(req)
	// Explicit environment variables take precedence, including NO_PROXY.
	if err != nil || proxy != nil ||
		os.Getenv("HTTPS_PROXY") != "" || os.Getenv("https_proxy") != "" ||
		os.Getenv("HTTP_PROXY") != "" || os.Getenv("http_proxy") != "" {
		return proxy, err
	}
	key, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Internet Settings`, registry.QUERY_VALUE)
	if err != nil {
		return nil, nil
	}
	defer key.Close()
	enabled, _, _ := key.GetIntegerValue("ProxyEnable")
	if enabled == 0 {
		return nil, nil
	}
	server, _, _ := key.GetStringValue("ProxyServer")
	bypass, _, _ := key.GetStringValue("ProxyOverride")
	return manualWindowsProxy(req.URL, server, bypass), nil
}

func manualWindowsProxy(destination *url.URL, server, bypass string) *url.URL {
	host := strings.ToLower(destination.Hostname())
	for _, entry := range strings.Split(bypass, ";") {
		pattern := strings.ToLower(strings.TrimSpace(entry))
		if pattern == "" {
			continue
		}
		matched, _ := path.Match(pattern, host)
		if matched || (pattern == "<local>" && !strings.Contains(host, ".")) {
			return nil
		}
	}
	if strings.Contains(server, "=") {
		var selected, socksFallback string
		for _, entry := range strings.Split(server, ";") {
			protocol, address, ok := strings.Cut(entry, "=")
			if !ok {
				continue
			}
			proto := strings.ToLower(strings.TrimSpace(protocol))
			addr := strings.TrimSpace(address)
			if proto == strings.ToLower(destination.Scheme) {
				selected = addr
				break
			}
			if proto == "socks" && socksFallback == "" && addr != "" {
				socksFallback = "socks5://" + strings.TrimPrefix(strings.TrimPrefix(addr, "socks5://"), "socks://")
			}
		}
		if selected == "" {
			selected = socksFallback
		}
		server = selected
	}
	server = strings.TrimSpace(server)
	if server == "" {
		return nil
	}
	if !strings.Contains(server, "://") {
		server = "http://" + server
	}
	proxy, err := url.Parse(server)
	if err != nil || proxy.Hostname() == "" {
		return nil
	}
	switch proxy.Scheme {
	case "http", "https", "socks5", "socks5h":
		return proxy
	default:
		return nil
	}
}
