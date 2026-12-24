// camserver is the server of in-house-camera.
//
//	camserver              run the server
//	camserver healthcheck  ask the running server whether it answers
//	camserver reset-login  remove the account, so the setup starts again
package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/api"
	"github.com/eternalteach/in-house-camera/server/internal/camaddr"
	"github.com/eternalteach/in-house-camera/server/internal/cameras"
	"github.com/eternalteach/in-house-camera/server/internal/config"
	"github.com/eternalteach/in-house-camera/server/internal/go2rtc"
	"github.com/eternalteach/in-house-camera/server/internal/rtc"
	"github.com/eternalteach/in-house-camera/server/internal/secret"
	"github.com/eternalteach/in-house-camera/server/internal/store"
	"github.com/eternalteach/in-house-camera/server/internal/tlsca"
	"github.com/eternalteach/in-house-camera/server/internal/webui"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, os.Args[1:], os.Getenv, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "camserver:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, getenv func(string) string, out io.Writer) error {
	cfg, err := config.Load(getenv)
	if err != nil {
		return fmt.Errorf("settings:\n%w", err)
	}
	switch command := append(args, "")[0]; command {
	case "":
		return serve(ctx, cfg, out)
	case "healthcheck":
		return healthcheck(ctx, cfg)
	case "reset-login":
		_, st, err := openData(cfg.DataDir)
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.ResetLogin(); err != nil {
			return err
		}
		fmt.Fprintln(out, "The account is removed. A new setup code is in the log of the server.")
		return nil
	default:
		return fmt.Errorf("unknown command %q", command)
	}
}

func openData(dir string) (*secret.Box, *store.Store, error) {
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return nil, nil, fmt.Errorf("the data folder %s is not there. Mount it into the container", dir)
	}
	for name, mode := range map[string]os.FileMode{"db": 0o700, "secrets": 0o700, "public": 0o755} {
		if err := os.MkdirAll(filepath.Join(dir, name), mode); err != nil {
			return nil, nil, notWritable(dir, err)
		}
	}
	probe := filepath.Join(dir, "db", ".write-test")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		return nil, nil, notWritable(dir, err)
	}
	if err := os.Remove(probe); err != nil {
		return nil, nil, notWritable(dir, err)
	}
	box, err := secret.Open(filepath.Join(dir, "secrets"))
	if err != nil {
		return nil, nil, err
	}
	st, err := store.Open(filepath.Join(dir, "db", "camera.db"), box)
	return box, st, err
}

func notWritable(dir string, err error) error {
	return fmt.Errorf("user %d:%d cannot write to the data folder %s. Give this user read and write access to the folder on the server, or change PUID and PGID in .env: %w",
		os.Getuid(), os.Getgid(), dir, err)
}

func serve(ctx context.Context, cfg config.Config, out io.Writer) error {
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.LogLevel)); err != nil {
		return fmt.Errorf("CAMSERVER_LOG_LEVEL: %w", err)
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(out, &slog.HandlerOptions{Level: level})))

	box, st, err := openData(cfg.DataDir)
	if err != nil {
		return err
	}
	defer st.Close()
	addrs := union(cfg.Admin, cfg.Camera)
	certs, err := tlsca.Open(cfg.DataDir, box, addrs, time.Now)
	if err != nil {
		return err
	}
	user, password, err := go2rtc.WriteCredentials(cfg.IPCDir)
	if err != nil {
		return fmt.Errorf("the folder shared with go2rtc: %w", err)
	}
	media, err := rtc.New(withPort(addrs, cfg.MediaPort))
	if err != nil {
		return portError("CAMSERVER_MEDIA_PORT", cfg.MediaPort, "UDP", err)
	}
	defer media.Close()
	policy := camaddr.Policy{Subnets: cfg.Subnets, Reserved: camaddr.HostReserved, Resolve: resolve}
	cams := cameras.New(cameras.Options{Store: st, Engine: media, Now: time.Now, Check: policy.Check,
		Go2rtc: &go2rtc.Client{API: cfg.Go2rtcURL, RTSP: cfg.Go2rtcRTSP, User: user, Password: password}})

	var hosts []string
	for _, a := range withPort(addrs, cfg.HTTPSPort) {
		hosts = append(hosts, a.String())
	}
	srv, err := api.New(api.Options{Store: st, Cameras: cams, Engine: media, Now: time.Now, Hosts: hosts,
		DeviceHost: netip.AddrPortFrom(cfg.Camera[0], cfg.HTTPSPort).String(), Pin: certs.Pin(), Web: webui.Handler()})
	if err != nil {
		return err
	}
	servers, err := listen(cfg, addrs, srv, certs)
	if err != nil {
		return err
	}
	if err := cams.Load(); err != nil {
		return err
	}
	defer cams.Close()

	slog.Info("install this certificate on the devices that watch, before the first visit",
		"file", filepath.Join(cfg.DataDir, "public", "ca.crt"), "ca_sha256", certs.Fingerprint())
	for _, a := range withPort(cfg.Admin, cfg.HTTPSPort) {
		slog.Info("ready. Stop if the browser shows a certificate warning", "open", "https://"+a.String())
	}
	return serveUntil(ctx, servers, srv)
}

type listening struct {
	*http.Server
	l net.Listener
}

func listen(cfg config.Config, addrs []netip.Addr, srv *api.Server, certs *tlsca.Manager) ([]listening, error) {
	var out []listening
	for _, a := range addrs {
		l, err := net.Listen("tcp4", netip.AddrPortFrom(a, cfg.HTTPSPort).String())
		if err != nil {
			for _, s := range out {
				s.l.Close()
			}
			return nil, portError("CAMSERVER_HTTPS_PORT", cfg.HTTPSPort, "TCP", err)
		}
		var h http.Handler
		switch admin, camera := slices.Contains(cfg.Admin, a), slices.Contains(cfg.Camera, a); {
		case admin && camera:
			h = srv.Both()
		case admin:
			h = srv.Admin()
		default:
			h = srv.Device()
		}
		out = append(out, listening{&http.Server{
			Handler:           h,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			WriteTimeout:      60 * time.Second,
			IdleTimeout:       2 * time.Minute,
			MaxHeaderBytes:    32 << 10,
			ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelDebug),
			TLSConfig:         &tls.Config{MinVersion: tls.VersionTLS13, GetCertificate: certs.Certificate},
		}, l})
	}
	return out, nil
}

func serveUntil(ctx context.Context, servers []listening, srv *api.Server) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	failed := make(chan error, len(servers))
	var wg sync.WaitGroup
	wg.Go(func() { srv.Watchdog(ctx) })
	for _, s := range servers {
		wg.Go(func() {
			if err := s.ServeTLS(s.l, "", ""); !errors.Is(err, http.ErrServerClosed) {
				failed <- err
				cancel()
			}
		})
	}
	<-ctx.Done()
	stopCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	for _, s := range servers {
		if err := s.Shutdown(stopCtx); err != nil {
			slog.Warn("stopping", "reason", err)
		}
	}
	wg.Wait()
	select {
	case err := <-failed:
		return err
	default:
		return nil
	}
}

// healthcheck runs inside the container, which has no curl.
func healthcheck(ctx context.Context, cfg config.Config) error {
	ca, err := os.ReadFile(filepath.Join(cfg.DataDir, "public", "ca.crt"))
	if err != nil {
		return err
	}
	pool := x509.NewCertPool()
	pool.AppendCertsFromPEM(ca)
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	client := http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS13}}}
	req, err := http.NewRequestWithContext(ctx, "GET", "https://"+netip.AddrPortFrom(cfg.Admin[0], cfg.HTTPSPort).String()+"/api/v1/setup/status", nil)
	if err != nil {
		return err
	}
	res, err := client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return errors.New(res.Status)
	}
	return nil
}

func portError(setting string, port uint16, protocol string, err error) error {
	if errors.Is(err, syscall.EADDRINUSE) {
		return fmt.Errorf("port %d/%s is used by another program. Choose a free one with %s in .env: %w", port, protocol, setting, err)
	}
	if errors.Is(err, syscall.EADDRNOTAVAIL) {
		return fmt.Errorf("this server does not have the address given in CAMSERVER_ADMIN_LISTEN or CAMSERVER_CAMERA_LISTEN: %w", err)
	}
	return fmt.Errorf("port %s: %w", strconv.Itoa(int(port)), err)
}

func resolve(ctx context.Context, host string) ([]netip.Addr, error) {
	return net.DefaultResolver.LookupNetIP(ctx, "ip4", host)
}

func withPort(addrs []netip.Addr, port uint16) []netip.AddrPort {
	var out []netip.AddrPort
	for _, a := range addrs {
		out = append(out, netip.AddrPortFrom(a, port))
	}
	return out
}

func union(a, b []netip.Addr) []netip.Addr {
	out := slices.Clone(a)
	for _, x := range b {
		if !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out
}
