package api

import (
	"encoding/base64"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/eternalteach/in-house-camera/server/internal/cameras"
	"github.com/eternalteach/in-house-camera/server/internal/device"
	"github.com/eternalteach/in-house-camera/server/internal/rtc"
	"github.com/eternalteach/in-house-camera/server/internal/store"
)

// previewSeconds is how long the phone shows its picture before the screen
// goes off (design 5.3).
const previewSeconds = 15

func (s *Server) listCameras(w http.ResponseWriter, r *http.Request, _ store.Session) error {
	return writeJSON(w, http.StatusOK, s.opt.Cameras.List())
}

func cameraName(name string) (string, error) {
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 40 {
		return "", errFormat
	}
	return name, nil
}

func (s *Server) addCamera(w http.ResponseWriter, r *http.Request, _ store.Session) error {
	var in struct{ Name, URL string }
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name, err := cameraName(in.Name)
	if err != nil {
		return err
	}
	id, err := s.opt.Cameras.AddRTSP(r.Context(), name, strings.TrimSpace(in.URL))
	if err != nil {
		return err
	}
	slog.Info("camera added", "camera", id)
	return writeJSON(w, http.StatusCreated, map[string]string{"id": id})
}

func (s *Server) deleteCamera(w http.ResponseWriter, r *http.Request, session store.Session) error {
	id := r.PathValue("id")
	if err := s.opt.Cameras.Delete(id); err != nil {
		return err
	}
	slog.Info("camera deleted", "camera", id, "session", session.ID)
	return noContent(w)
}

func (s *Server) switchCamera(on bool) sessionHandler {
	return func(w http.ResponseWriter, r *http.Request, session store.Session) error {
		id := r.PathValue("id")
		if err := s.opt.Cameras.SetEnabled(id, on); err != nil {
			return err
		}
		slog.Info("camera switched", "camera", id, "on", on, "session", session.ID)
		return noContent(w)
	}
}

func (s *Server) watch(w http.ResponseWriter, r *http.Request, session store.Session) error {
	offer, err := readBody(r, "application/sdp")
	if err != nil {
		return err
	}
	camera := r.PathValue("id")
	viewer, sdp, err := s.opt.Cameras.View(rtc.Viewer{Session: session.ID, Camera: camera}, string(offer))
	if err != nil {
		return err
	}
	slog.Info("watching", "camera", camera, "session", session.ID, "viewer", viewer)
	w.Header().Set("Location", "/api/v1/cameras/"+camera+"/live/"+viewer)
	return writeSDP(w, sdp)
}

func writeSDP(w http.ResponseWriter, sdp string) error {
	w.Header().Set("Content-Type", "application/sdp")
	w.WriteHeader(http.StatusCreated)
	_, err := w.Write([]byte(sdp))
	return err
}

func (s *Server) stopWatching(w http.ResponseWriter, r *http.Request, session store.Session) error {
	if !s.opt.Engine.EndViewer(session.ID, r.PathValue("viewer")) {
		return store.ErrNotFound
	}
	return noContent(w)
}

func (s *Server) newPairing(w http.ResponseWriter, r *http.Request, _ store.Session) error {
	var in struct{}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	code, expires := s.pairing.New()
	q := url.Values{"v": {"1"}, "host": {s.opt.DeviceHost}, "pin": {s.opt.Pin}, "code": {code}}
	return writeJSON(w, http.StatusOK, map[string]any{"qr": "ihcam://pair?" + q.Encode(), "expires_at": expires})
}

// The phone side. Every request but the first two is signed.

func (s *Server) pair(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Code      string
		Name      string
		PublicKey []byte `json:"public_key"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	name, err := cameraName(in.Name)
	if err != nil {
		return err
	}
	if !device.ValidKey(in.PublicKey) {
		return errFormat
	}
	if !s.pairing.Use(in.Code) {
		return errWrong
	}
	id, err := s.opt.Cameras.AddPhone(name, in.PublicKey)
	if err != nil {
		return err
	}
	slog.Info("phone paired", "camera", id, "address", clientAddress(r))
	return writeJSON(w, http.StatusCreated, map[string]string{"device_id": id})
}

func (s *Server) challenge(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		DeviceID string `json:"device_id"`
	}
	if err := readJSON(r, &in); err != nil {
		return err
	}
	// An unknown id gets one too, so this does not tell which ids exist.
	return writeJSON(w, http.StatusOK, map[string]string{"nonce": s.challenges.New(in.DeviceID)})
}

// signedBody reads a request and checks who sent it.
func (s *Server) signedBody(r *http.Request, contentType string) (id string, body []byte, err error) {
	if body, err = readBody(r, contentType); err != nil {
		return "", nil, err
	}
	id = r.Header.Get("X-Device")
	signature, err := base64.StdEncoding.DecodeString(r.Header.Get("X-Signature"))
	if err != nil || !s.challenges.Verify(s.opt.Cameras.PhoneKey(id), r.URL.Path, id, r.Header.Get("X-Nonce"), body, signature) {
		return "", nil, errSignature
	}
	return id, body, nil
}

func (s *Server) whip(w http.ResponseWriter, r *http.Request) error {
	id, offer, err := s.signedBody(r, "application/sdp")
	if err != nil {
		return err
	}
	sdp, err := s.opt.Cameras.Publish(id, string(offer))
	if err != nil {
		return err
	}
	slog.Info("phone sends video", "camera", id, "address", clientAddress(r))
	return writeSDP(w, sdp)
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request) error {
	id, body, err := s.signedBody(r, "application/json")
	if err != nil {
		return err
	}
	var h cameras.Health
	if err := unmarshal(body, &h); err != nil {
		return err
	}
	enabled, err := s.opt.Cameras.Report(id, h)
	if err != nil {
		return err
	}
	return writeJSON(w, http.StatusOK, map[string]any{"enabled": enabled, "preview_seconds": previewSeconds})
}
