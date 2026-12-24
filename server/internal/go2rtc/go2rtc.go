// Package go2rtc talks to the go2rtc program, which takes the video of IP
// cameras. Its API can run commands on the server (design 6.2), so it only
// gets addresses that package camaddr has checked.
package go2rtc

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// ErrTooOld: versions before 1.9.12 ignore the limits in SafeConfig.
var ErrTooOld = errors.New("go2rtc is older than 1.9.12")

// ErrUnreachable: the go2rtc container is not running or listens elsewhere.
var ErrUnreachable = errors.New("go2rtc does not answer")

var minVersion = [3]int{1, 9, 12}

// SafeConfig is given on the command line of go2rtc, after the file, so it
// always wins. The %s are the listen addresses of the API and of RTSP.
const SafeConfig = `{app: {modules: [api, rtsp]}, api: {listen: "%s", local_auth: true, allow_paths: [/api, /api/streams]}, rtsp: {listen: "%s"}, webrtc: {listen: ""}}`

type Client struct {
	API      string // http://127.0.0.1:1984
	RTSP     string // 127.0.0.1:8554
	User     string
	Password string
}

var httpClient = &http.Client{Timeout: 15 * time.Second}

// WriteCredentials makes a new password and leaves it in dir for go2rtc. The
// folder is in memory (tmpfs). An existing file is kept: go2rtc may be running
// with it already.
func WriteCredentials(dir string) (user, password string, err error) {
	path := filepath.Join(dir, "go2rtc.yaml")
	if b, err := os.ReadFile(path); err == nil {
		var saved struct {
			API struct{ Username, Password string }
		}
		if err := json.Unmarshal(b, &saved); err != nil || saved.API.Password == "" {
			return "", "", fmt.Errorf("%s is damaged: delete it and start again", path)
		}
		return saved.API.Username, saved.API.Password, nil
	}
	login := map[string]string{"username": "camserver", "password": rand.Text()}
	// JSON is also YAML. go2rtc wants the login once for the API and once for RTSP.
	b, err := json.Marshal(map[string]any{"api": login, "rtsp": login})
	if err != nil {
		return "", "", err
	}
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return "", "", err
	}
	return login["username"], login["password"], os.Rename(path+".tmp", path)
}

func (c *Client) CheckVersion(ctx context.Context) error {
	var info struct{ Version string }
	if err := c.call(ctx, "GET", "/api", nil, &info); err != nil {
		return err
	}
	number, _, _ := strings.Cut(info.Version, "+")
	parts := strings.SplitN(number, ".", 3)
	for i, min := range minVersion {
		n := -1
		if i < len(parts) {
			if v, err := strconv.Atoi(parts[i]); err == nil {
				n = v
			}
		}
		if n > min {
			return nil
		}
		if n < min {
			return fmt.Errorf("%w (found %q)", ErrTooOld, info.Version)
		}
	}
	return nil
}

// Set adds a camera or changes its address. It uses PATCH because PUT would
// also write the address with its password to the config file.
func (c *Client) Set(ctx context.Context, name, src string) error {
	return c.call(ctx, "PATCH", "/api/streams", url.Values{"name": {name}, "src": {src}}, nil)
}

func (c *Client) Has(ctx context.Context, name string) (bool, error) {
	var streams map[string]json.RawMessage
	err := c.call(ctx, "GET", "/api/streams", nil, &streams)
	_, ok := streams[name]
	return ok, err
}

// Delete removes a camera. go2rtc then also tries to change its config file,
// which it cannot, and answers with an error. Only the result counts.
func (c *Client) Delete(ctx context.Context, name string) error {
	callErr := c.call(ctx, "DELETE", "/api/streams", url.Values{"src": {name}}, nil)
	ok, err := c.Has(ctx, name)
	if err != nil {
		return err
	}
	if ok {
		return callErr
	}
	return nil
}

// StreamURL is where camserver takes the video of a camera.
func (c *Client) StreamURL(name string) string {
	u := url.URL{Scheme: "rtsp", Host: c.RTSP, Path: "/" + name, User: url.UserPassword(c.User, c.Password)}
	return u.String()
}

func (c *Client) call(ctx context.Context, method, path string, query url.Values, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.API+path+"?"+query.Encode(), nil)
	if err != nil {
		return errors.New("go2rtc: bad address")
	}
	req.SetBasicAuth(c.User, c.Password)
	res, err := httpClient.Do(req)
	if err != nil {
		var ue *url.Error // its text holds the whole address, with the password
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("%w: %w", ErrUnreachable, err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("go2rtc answered %s to %s %s", res.Status, method, path)
	}
	if out == nil {
		_, err := io.Copy(io.Discard, res.Body)
		return err
	}
	return json.NewDecoder(res.Body).Decode(out)
}
