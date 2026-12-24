package config

import (
	"net/netip"
	"strings"
	"testing"
)

func load(env map[string]string) (Config, error) {
	return Load(func(k string) string { return env[k] })
}

func TestSmallestSettings(t *testing.T) {
	c, err := load(map[string]string{"CAMSERVER_ADMIN_LISTEN": "192.168.0.20", "CAMSERVER_CAMERA_SUBNETS": "192.168.0.0/24"})
	if err != nil {
		t.Fatal(err)
	}
	if c.HTTPSPort != 8443 || c.MediaPort != 8555 || c.DataDir != "/data" || c.IPCDir != "/ipc" ||
		c.Go2rtcURL != "http://127.0.0.1:1984" || c.Go2rtcRTSP != "127.0.0.1:8554" {
		t.Fatalf("%+v", c)
	}
	// Without a separate camera network both sides share one address.
	if len(c.Camera) != 1 || c.Camera[0] != netip.MustParseAddr("192.168.0.20") {
		t.Fatalf("%+v", c.Camera)
	}
}

func TestTwoNetworks(t *testing.T) {
	c, err := load(map[string]string{"CAMSERVER_ADMIN_LISTEN": "192.168.0.20, 10.0.0.2", "CAMSERVER_CAMERA_LISTEN": "192.168.50.2",
		"CAMSERVER_CAMERA_SUBNETS": "192.168.50.0/24,192.168.0.0/24", "CAMSERVER_HTTPS_PORT": "18443", "CAMSERVER_MEDIA_PORT": "18555"})
	if err != nil || len(c.Admin) != 2 || len(c.Camera) != 1 || len(c.Subnets) != 2 || c.HTTPSPort != 18443 || c.MediaPort != 18555 {
		t.Fatalf("%+v %v", c, err)
	}
}

func TestMistakesNameTheSetting(t *testing.T) {
	ok := map[string]string{"CAMSERVER_ADMIN_LISTEN": "192.168.0.20", "CAMSERVER_CAMERA_SUBNETS": "192.168.0.0/24"}
	for _, tc := range []struct{ key, value string }{
		{"CAMSERVER_ADMIN_LISTEN", ""}, {"CAMSERVER_ADMIN_LISTEN", "0.0.0.0"}, {"CAMSERVER_ADMIN_LISTEN", "::"}, {"CAMSERVER_ADMIN_LISTEN", "my-nas"},
		{"CAMSERVER_ADMIN_LISTEN", "8.8.8.8"}, // a public address
		{"CAMSERVER_CAMERA_LISTEN", "0.0.0.0"}, {"CAMSERVER_CAMERA_SUBNETS", ""}, {"CAMSERVER_CAMERA_SUBNETS", "192.168.0.0"},
		{"CAMSERVER_CAMERA_SUBNETS", "0.0.0.0/0"}, {"CAMSERVER_CAMERA_SUBNETS", "8.8.8.0/24"},
		{"CAMSERVER_HTTPS_PORT", "80"}, {"CAMSERVER_HTTPS_PORT", "x"}, {"CAMSERVER_MEDIA_PORT", "70000"},
	} {
		env := map[string]string{}
		for k, v := range ok {
			env[k] = v
		}
		env[tc.key] = tc.value
		if _, err := load(env); err == nil || !strings.Contains(err.Error(), tc.key) {
			t.Errorf("%s=%q: %v", tc.key, tc.value, err)
		}
	}
}
