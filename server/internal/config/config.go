// Package config reads the settings of the container (design 10.5).
package config

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
)

type Config struct {
	Admin      []netip.Addr
	Camera     []netip.Addr
	Subnets    []netip.Prefix
	HTTPSPort  uint16
	MediaPort  uint16
	DataDir    string
	IPCDir     string
	Go2rtcURL  string
	Go2rtcRTSP string
	LogLevel   string
}

// Load checks everything at once, so a person sees all mistakes in one go.
func Load(getenv func(string) string) (Config, error) {
	var errs []error
	get := func(key, fallback string) string {
		if v := strings.TrimSpace(getenv(key)); v != "" {
			return v
		}
		return fallback
	}
	fail := func(key, format string, args ...any) {
		errs = append(errs, fmt.Errorf("%s: %s", key, fmt.Sprintf(format, args...)))
	}
	port := func(key, fallback string) uint16 {
		n, err := strconv.ParseUint(get(key, fallback), 10, 16)
		if err != nil || n < 1024 {
			fail(key, "must be a number from 1024 to 65535")
		}
		return uint16(n)
	}
	addrs := func(key, value string) (out []netip.Addr) {
		for part := range strings.SplitSeq(value, ",") {
			a, err := netip.ParseAddr(strings.TrimSpace(part))
			switch {
			case err != nil || !a.Is4() || a.IsUnspecified():
				fail(key, "needs the IPv4 address of this server on the home network, such as 192.168.0.20 (got %q)", part)
			case !home(a):
				fail(key, "%s is a public address. This server must not be opened to the internet", a)
			default:
				out = append(out, a)
			}
		}
		return out
	}
	c := Config{
		HTTPSPort:  port("CAMSERVER_HTTPS_PORT", "8443"),
		MediaPort:  port("CAMSERVER_MEDIA_PORT", "8555"),
		DataDir:    get("CAMSERVER_DATA_DIR", "/data"),
		IPCDir:     get("CAMSERVER_IPC_DIR", "/ipc"),
		Go2rtcURL:  get("CAMSERVER_GO2RTC_URL", "http://127.0.0.1:1984"),
		Go2rtcRTSP: get("CAMSERVER_GO2RTC_RTSP", "127.0.0.1:8554"),
		LogLevel:   get("CAMSERVER_LOG_LEVEL", "info"),
	}
	c.Admin = addrs("CAMSERVER_ADMIN_LISTEN", get("CAMSERVER_ADMIN_LISTEN", ""))
	c.Camera = c.Admin
	if v := get("CAMSERVER_CAMERA_LISTEN", ""); v != "" {
		c.Camera = addrs("CAMSERVER_CAMERA_LISTEN", v)
	}
	for part := range strings.SplitSeq(get("CAMSERVER_CAMERA_SUBNETS", ""), ",") {
		p, err := netip.ParsePrefix(strings.TrimSpace(part))
		if err != nil || !p.Addr().Is4() || p.Bits() < 8 || !home(p.Addr()) {
			fail("CAMSERVER_CAMERA_SUBNETS", "needs the network of the cameras, such as 192.168.0.0/24 (got %q)", part)
			continue
		}
		c.Subnets = append(c.Subnets, p.Masked())
	}
	return c, errors.Join(errs...)
}

// home reports whether an address belongs to a home network, a carrier
// network or a VPN such as WireGuard, and not to the open internet.
func home(a netip.Addr) bool {
	return a.IsPrivate() || a.IsLoopback() || netip.MustParsePrefix("100.64.0.0/10").Contains(a)
}
