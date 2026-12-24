// Package cameras ties a saved camera to its connection, its stream and its
// viewers.
package cameras

import (
	"context"
	"crypto/rand"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/eternalteach/in-house-camera/server/internal/go2rtc"
	"github.com/eternalteach/in-house-camera/server/internal/media"
	"github.com/eternalteach/in-house-camera/server/internal/rtc"
	"github.com/eternalteach/in-house-camera/server/internal/rtspsource"
	"github.com/eternalteach/in-house-camera/server/internal/store"
)

var ErrDisabled = errors.New("the camera is switched off")

type Status string

const (
	Online     Status = "online"
	Connecting Status = "connecting"
	Offline    Status = "offline"
	Disabled   Status = "disabled"
)

// onlineFor is how long after the last picture a camera still counts as online.
const onlineFor = 5 * time.Second

type Options struct {
	Store  *store.Store
	Engine *rtc.Engine
	Go2rtc *go2rtc.Client
	Check  func(ctx context.Context, rawURL string) (string, error)
	Now    func() time.Time
}

type Manager struct {
	opt Options

	mu    sync.Mutex
	order []string
	byID  map[string]*camera
}

type camera struct {
	store.Camera
	stream *media.Stream
	source *rtspsource.Source // rtsp and switched on
	health Health
}

// Health is what a phone reports about itself.
type Health struct {
	Battery     int       `json:"battery"`
	Charging    bool      `json:"charging"`
	Temperature float64   `json:"temperature"`
	At          time.Time `json:"at"`
}

type Info struct {
	ID      string  `json:"id"`
	Kind    string  `json:"kind"`
	Name    string  `json:"name"`
	Status  Status  `json:"status"`
	Reason  string  `json:"reason,omitempty"`
	Video   string  `json:"video,omitempty"`
	Audio   string  `json:"audio,omitempty"`
	Viewers int     `json:"viewers"`
	Health  *Health `json:"health,omitempty"`
}

func New(opt Options) *Manager { return &Manager{opt: opt, byID: map[string]*camera{}} }

// Load starts the saved cameras. Cameras that were off stay off.
func (m *Manager) Load() error {
	saved, err := m.opt.Store.Cameras()
	if err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, c := range saved {
		m.start(c)
	}
	return nil
}

func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	var wg sync.WaitGroup
	for _, c := range m.byID {
		if c.source != nil {
			wg.Go(c.source.Stop)
		}
		c.source = nil
	}
	wg.Wait()
}

func (m *Manager) start(saved store.Camera) {
	c := &camera{Camera: saved, stream: media.NewStream(m.opt.Now)}
	m.byID[c.ID] = c
	m.order = append(m.order, c.ID)
	m.connect(c)
}

func (m *Manager) connect(c *camera) {
	if c.Kind != store.KindRTSP || !c.Enabled {
		return
	}
	url := c.URL
	c.source = rtspsource.Start(rtspsource.Options{
		Go2rtc:  m.opt.Go2rtc,
		Name:    "cam_" + c.ID,
		Stream:  c.stream,
		Address: func(ctx context.Context) (string, error) { return m.opt.Check(ctx, url) },
	})
}

func (m *Manager) AddRTSP(ctx context.Context, name, url string) (string, error) {
	if _, err := m.opt.Check(ctx, url); err != nil {
		return "", err
	}
	return m.add(store.Camera{Kind: store.KindRTSP, Name: name, URL: url})
}

func (m *Manager) AddPhone(name string, publicKey []byte) (string, error) {
	return m.add(store.Camera{Kind: store.KindPhone, Name: name, PublicKey: publicKey})
}

func (m *Manager) add(c store.Camera) (string, error) {
	c.ID, c.Enabled = strings.ToLower(rand.Text()), true
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.opt.Store.AddCamera(c); err != nil {
		return "", err
	}
	m.start(c)
	return c.ID, nil
}

// SetEnabled switches a camera on or off. The choice survives a restart.
func (m *Manager) SetEnabled(id string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.opt.Store.SetCameraEnabled(id, on); err != nil {
		return err
	}
	c := m.byID[id]
	if c == nil {
		return store.ErrNotFound
	}
	if c.Enabled == on {
		return nil
	}
	c.Enabled = on
	if on {
		m.connect(c)
	} else {
		m.cut(c)
	}
	return nil
}

func (m *Manager) Delete(id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if err := m.opt.Store.DeleteCamera(id); err != nil {
		return err
	}
	c := m.byID[id]
	if c == nil {
		return nil
	}
	c.Enabled = false
	delete(m.byID, id)
	for i, other := range m.order {
		if other == id {
			m.order = append(m.order[:i:i], m.order[i+1:]...)
			break
		}
	}
	m.cut(c)
	return nil
}

// cut ends the viewers first, so the picture is gone at once even when the
// camera takes a moment to disconnect.
func (m *Manager) cut(c *camera) {
	c.stream.Stop()
	m.opt.Engine.EndCamera(c.ID)
	m.opt.Engine.EndPhone(c.ID)
	if src := c.source; src != nil {
		c.source = nil
		src.Stop()
	}
	c.stream.Stop()
}

func (m *Manager) List() []Info {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Info, 0, len(m.order))
	for _, id := range m.order {
		c := m.byID[id]
		f := c.stream.Format()
		info := Info{ID: c.ID, Kind: c.Kind, Name: c.Name, Video: string(f.Video), Audio: string(f.Audio), Viewers: m.opt.Engine.Viewers(id)}
		info.Status, info.Reason = m.status(c)
		if !c.health.At.IsZero() {
			h := c.health
			info.Health = &h
		}
		out = append(out, info)
	}
	return out
}

func (m *Manager) status(c *camera) (Status, string) {
	if !c.Enabled {
		return Disabled, ""
	}
	if last := c.stream.LastFrame(); !last.IsZero() && m.opt.Now().Sub(last) < onlineFor {
		return Online, ""
	}
	if c.source != nil {
		if err := c.source.Err(); err != nil {
			return Offline, reason(err)
		}
		return Connecting, ""
	}
	return Offline, ""
}

// reason is a short code for the web page. The error text itself stays in the
// log because it can name addresses.
func reason(err error) string {
	if errors.Is(err, go2rtc.ErrTooOld) {
		return "go2rtc_too_old"
	}
	if errors.Is(err, go2rtc.ErrUnreachable) {
		return "go2rtc_unreachable"
	}
	return "camera_unreachable"
}

func (m *Manager) View(v rtc.Viewer, offer string) (id, answer string, err error) {
	m.mu.Lock()
	c := m.byID[v.Camera]
	m.mu.Unlock()
	if c == nil {
		return "", "", store.ErrNotFound
	}
	return m.opt.Engine.View(v, c.stream, offer)
}

func (m *Manager) PhoneKey(id string) []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	if c := m.byID[id]; c != nil && c.Kind == store.KindPhone {
		return c.PublicKey
	}
	return nil
}

// Publish takes the video of a phone. It holds the lock, so a phone cannot
// slip in while it is being switched off or deleted.
func (m *Manager) Publish(id, offer string) (string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.byID[id]
	if c == nil || c.Kind != store.KindPhone {
		return "", store.ErrNotFound
	}
	if !c.Enabled {
		return "", ErrDisabled
	}
	return m.opt.Engine.Publish(id, c.stream, offer)
}

// Report keeps what a phone says about itself and tells it whether to film.
func (m *Manager) Report(id string, h Health) (enabled bool, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.byID[id]
	if c == nil {
		return false, store.ErrNotFound
	}
	h.At = m.opt.Now()
	if h.Battery <= 20 && !h.Charging && (c.health.At.IsZero() || c.health.Battery > 20) {
		slog.Warn("phone battery is low", "camera", id, "battery", h.Battery)
	}
	c.health = h
	return c.Enabled, nil
}
