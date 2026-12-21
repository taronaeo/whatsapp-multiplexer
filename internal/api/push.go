package api

import (
	"net/http"

	"github.com/taronaeo/whatsapp-multiplexer/internal/auth"
	"github.com/taronaeo/whatsapp-multiplexer/internal/push"
)

type wamPushRequest struct {
	Endpoint string `json:"endpoint"`
	Keys     struct {
		P256dh string `json:"p256dh"`
		Auth   string `json:"auth"`
	} `json:"keys"`
}

// WamSetPushKey enables notifications with the server's VAPID public key.
func (s *WamServer) WamSetPushKey(public string) { s.pushKey = public }

func (s *WamServer) wamPushInfo(w http.ResponseWriter, _ *http.Request, _ *auth.WamUser) {
	wamJSON(w, http.StatusOK, map[string]string{"key": s.pushKey})
}

func (s *WamServer) wamPushSubscribe(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var req wamPushRequest
	if err := wamDecode(r, &req); err != nil {
		wamError(w, http.StatusBadRequest, "invalid request")
		return
	}
	sub := push.WamSubscription{Endpoint: req.Endpoint, P256dh: req.Keys.P256dh, Auth: req.Keys.Auth}
	if err := push.WamCheck(sub); err != nil {
		wamError(w, http.StatusBadRequest, err.Error())
		return
	}
	cookie, err := r.Cookie(auth.WamSessionCookie)
	if err != nil {
		wamError(w, http.StatusUnauthorized, "not signed in")
		return
	}
	if err := s.store.WamSavePush(r.Context(), cookie.Value, u.Email, sub); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *WamServer) wamPushUnsubscribe(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	var req wamPushRequest
	if err := wamDecode(r, &req); err != nil {
		wamError(w, http.StatusBadRequest, "invalid request")
		return
	}
	if err := s.store.WamDeletePush(r.Context(), req.Endpoint); err != nil {
		s.wamActionError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
