package camaddr

import (
	"context"
	"errors"
	"net/netip"
	"testing"
)

func testPolicy() Policy {
	return Policy{
		Subnets: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/24")},
		Reserved: func() []netip.Addr {
			return []netip.Addr{netip.MustParseAddr("192.168.0.20"), netip.MustParseAddr("192.168.0.1")}
		},
		Resolve: func(_ context.Context, host string) ([]netip.Addr, error) {
			switch host {
			case "cam.lan":
				return []netip.Addr{netip.MustParseAddr("192.168.0.31")}, nil
			case "evil.lan":
				return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
			case "mixed.lan":
				return []netip.Addr{netip.MustParseAddr("192.168.0.31"), netip.MustParseAddr("127.0.0.1")}, nil
			}
			return nil, errors.New("no such host")
		},
	}
}

func TestAcceptsRTSPInsideTheCameraSubnet(t *testing.T) {
	for in, want := range map[string]string{
		"rtsp://admin:p%23w@192.168.0.31:554/stream1?ch=1": "rtsp://admin:p%23w@192.168.0.31:554/stream1?ch=1",
		"rtsps://192.168.0.31/live":                        "rtsps://192.168.0.31/live",
		"rtsp://u:p@cam.lan:8554/x":                        "rtsp://u:p@192.168.0.31:8554/x", // connects to the checked address
	} {
		got, err := testPolicy().Check(context.Background(), in)
		if err != nil || got != want {
			t.Errorf("%s: got %q, %v; want %q", in, got, err, want)
		}
	}
}

func TestRefusesOtherSchemesAndGo2rtcOptions(t *testing.T) {
	for _, in := range []string{
		"", "192.168.0.31", "exec:ffmpeg -i x", "echo:cat /etc/passwd", "file:///etc/passwd",
		"onvif://admin:pw@192.168.0.31", "http://192.168.0.31/", "ffmpeg:rtsp://192.168.0.31/x",
		"rtsp://192.168.0.31/x#video=h264", "rtsp://192.168.0.31/x#", "rtsp:192.168.0.31", "rtsp:///x",
		"rtsp://192.168.0.31/x\nexec:id", "rtsp://192.168.0.31:99999/x", "rtsp://192.168.0.31/${HOME}",
	} {
		if got, err := testPolicy().Check(context.Background(), in); err == nil {
			t.Errorf("%q was accepted as %q", in, got)
		}
	}
}

func TestRefusesAddressesThatAreNotCameras(t *testing.T) {
	p := testPolicy()
	// Even a subnet setting that is far too wide does not open these.
	p.Subnets = append(p.Subnets, netip.MustParsePrefix("0.0.0.0/0"))
	for _, host := range []string{
		"192.168.0.20", "192.168.0.1", "127.0.0.1", "127.9.9.9", "169.254.169.254", "0.0.0.0",
		"255.255.255.255", "224.0.0.1", "[::1]", "[::ffff:127.0.0.1]", "[fe80::1]", "evil.lan", "mixed.lan", "missing.lan", "localhost",
	} {
		if got, err := p.Check(context.Background(), "rtsp://"+host+"/x"); err == nil {
			t.Errorf("%s was accepted as %q", host, got)
		}
	}
	if _, err := testPolicy().Check(context.Background(), "rtsp://192.168.1.31/x"); !errors.Is(err, ErrOutsideSubnets) {
		t.Errorf("address outside the camera subnets: got %v", err)
	}
}

func TestReadsGatewaysFromTheRouteTable(t *testing.T) {
	// Format of /proc/net/route: the gateway is a little-endian hex number.
	table := "Iface\tDestination\tGateway \tFlags\tRefCnt\tUse\tMetric\tMask\t\tMTU\tWindow\tIRTT\n" +
		"eth0\t00000000\t0100A8C0\t0003\t0\t0\t100\t00000000\t0\t0\t0\n" +
		"eth0\t0000A8C0\t00000000\t0001\t0\t0\t100\t00FFFFFF\t0\t0\t0\n"
	got := parseGateways(table)
	if len(got) != 1 || got[0] != netip.MustParseAddr("192.168.0.1") {
		t.Fatalf("got %v", got)
	}
}
