// Package camaddr decides which camera addresses the server may connect to
// (design 6.2). A camera address is typed by a person or handed over by a
// device that may be hacked, so it must not lead back into the server.
package camaddr

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
)

var (
	ErrScheme         = errors.New("only rtsp:// and rtsps:// addresses are allowed")
	ErrFormat         = errors.New("the address is not valid")
	ErrResolve        = errors.New("the camera name could not be found")
	ErrForbidden      = errors.New("this address cannot be a camera")
	ErrOutsideSubnets = errors.New("the address is outside the camera subnets")
)

type Policy struct {
	Subnets  []netip.Prefix      // where cameras may be
	Reserved func() []netip.Addr // this server and the routers: never a camera
	Resolve  func(ctx context.Context, host string) ([]netip.Addr, error)
}

// Check returns the address to connect to, with the host name replaced by the
// IP address that was checked.
func (p Policy) Check(ctx context.Context, raw string) (string, error) {
	u, err := parse(raw)
	if err != nil {
		return "", err
	}
	ips := []netip.Addr{}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		ips = append(ips, ip)
	} else if ips, err = p.Resolve(ctx, u.Hostname()); err != nil || len(ips) == 0 {
		return "", ErrResolve
	}
	// All answers must pass: one good and one bad address is a trick.
	for _, ip := range ips {
		if err := p.checkIP(ip.Unmap()); err != nil {
			return "", err
		}
	}
	host := ips[0].Unmap().String()
	if port := u.Port(); port != "" {
		host = net.JoinHostPort(host, port)
	}
	u.Host = host
	return u.String(), nil
}

func parse(raw string) (*url.URL, error) {
	// '#' starts go2rtc options and '${' a variable. In a password they are
	// written %23 and %24.
	if strings.ContainsAny(raw, "#{}") {
		return nil, ErrFormat
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, ErrFormat // the error text would repeat the password
	}
	if u.Scheme != "rtsp" && u.Scheme != "rtsps" {
		return nil, ErrScheme
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return nil, ErrFormat
	}
	if port := u.Port(); port != "" {
		if n, err := strconv.Atoi(port); err != nil || n < 1 || n > 65535 {
			return nil, ErrFormat
		}
	}
	return u, nil
}

func (p Policy) checkIP(ip netip.Addr) error {
	if !ip.Is4() || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() || ip.IsUnspecified() ||
		ip == netip.AddrFrom4([4]byte{255, 255, 255, 255}) || slices.Contains(p.Reserved(), ip) {
		return ErrForbidden
	}
	if !slices.ContainsFunc(p.Subnets, func(s netip.Prefix) bool { return s.Contains(ip) }) {
		return ErrOutsideSubnets
	}
	return nil
}
