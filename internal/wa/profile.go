package wa

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
)

// WamProfile is the public profile of the linked WhatsApp account, shown on
// the Settings page.
type WamProfile struct {
	State     string `json:"state"`
	JID       string `json:"jid,omitempty"`
	Phone     string `json:"phone,omitempty"`
	Name      string `json:"name,omitempty"`       // push name, or the verified business name
	About     string `json:"about,omitempty"`      // the "about" status text
	PictureID string `json:"picture_id,omitempty"` // empty when there is no profile photo
}

const (
	wamProfileTTL   = 10 * time.Minute
	wamPhotoMaxSize = 2 << 20
)

// wamProfileCache keeps the last profile and photo so the Settings page does
// not query WhatsApp on every view. It is dropped when the link changes.
type wamProfileCache struct {
	mu      sync.Mutex
	jid     string
	at      time.Time
	profile WamProfile
	photo   []byte
}

var WamErrNoPhoto = errors.New("the linked account has no profile photo")

// WamProfile returns the linked account's profile. When WhatsApp is not
// connected it returns what is known locally (state, number, push name).
func (c *WamClient) WamProfile(ctx context.Context) (WamProfile, error) {
	st := c.WamStatus()
	own := c.wamOwnJID()
	p := WamProfile{State: st.State}
	if own.IsEmpty() {
		return p, nil
	}
	p.JID, p.Phone = own.String(), own.User
	cli := c.wamClient()
	p.Name = cli.Store.PushName

	pc := &c.profile
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if pc.jid == p.JID && time.Since(pc.at) < wamProfileTTL {
		cached := pc.profile
		cached.State = st.State
		return cached, nil
	}
	if st.State != WamStateConnected {
		if pc.jid == p.JID { // keep showing the last known about/photo while reconnecting
			p.About, p.PictureID = pc.profile.About, pc.profile.PictureID
		}
		return p, nil
	}

	infos, err := cli.GetUserInfo(ctx, []types.JID{own})
	if err != nil {
		return p, fmt.Errorf("get profile: %w", err)
	}
	if info, ok := infos[own]; ok {
		p.About = info.Status
		if info.VerifiedName != nil && info.VerifiedName.Details.GetVerifiedName() != "" && p.Name == "" {
			p.Name = info.VerifiedName.Details.GetVerifiedName()
		}
	}
	var photo []byte
	pic, err := cli.GetProfilePictureInfo(ctx, own, &whatsmeow.GetProfilePictureParams{})
	switch {
	case err == nil && pic != nil:
		if photo, err = wamDownloadPhoto(ctx, pic.URL); err == nil {
			p.PictureID = pic.ID
		} else {
			c.log.Warn("download profile photo failed", "err", err)
		}
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
	case err != nil:
		c.log.Warn("get profile photo failed", "err", err)
	}
	pc.jid, pc.at, pc.profile, pc.photo = p.JID, time.Now(), p, photo
	return p, nil
}

// WamProfilePhoto returns the cached profile photo (JPEG) of the linked account.
// Call WamProfile first; the photo is fetched with it.
func (c *WamClient) WamProfilePhoto(ctx context.Context) ([]byte, error) {
	if _, err := c.WamProfile(ctx); err != nil {
		return nil, err
	}
	c.profile.mu.Lock()
	defer c.profile.mu.Unlock()
	if len(c.profile.photo) == 0 {
		return nil, WamErrNoPhoto
	}
	return c.profile.photo, nil
}

// wamResetProfile forgets the cached profile (on link, unlink or logout).
func (c *WamClient) wamResetProfile() {
	c.profile.mu.Lock()
	c.profile.jid, c.profile.photo = "", nil
	c.profile.mu.Unlock()
}

// wamDownloadPhoto fetches the photo server-side so staff browsers never
// contact WhatsApp's CDN directly and the expiring URL is not exposed.
func wamDownloadPhoto(ctx context.Context, url string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("status %d", res.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, wamPhotoMaxSize+1))
	if err != nil {
		return nil, err
	}
	if len(b) > wamPhotoMaxSize {
		return nil, errors.New("photo too large")
	}
	return b, nil
}
