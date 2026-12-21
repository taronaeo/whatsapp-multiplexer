package wa

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"

	wamstore "github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

const (
	wamAvatarTTL      = 24 * time.Hour   // how long a cached photo (or "no photo") is trusted
	wamAvatarRetry    = 10 * time.Minute // back-off after WhatsApp refuses or fails a lookup
	wamAvatarParallel = 3                // WhatsApp rate-limits profile photo queries
)

// wamAvatars de-duplicates and throttles photo lookups.
type wamAvatars struct {
	once     sync.Once
	sem      chan struct{}
	mu       sync.Mutex
	inflight map[string]chan struct{}
	failed   map[string]time.Time
}

func (a *wamAvatars) wamInit() {
	a.once.Do(func() {
		a.sem = make(chan struct{}, wamAvatarParallel)
		a.inflight = map[string]chan struct{}{}
		a.failed = map[string]time.Time{}
	})
}

// WamChatPhoto returns a thumbnail of a chat's profile photo (a person or a
// group). Photos are fetched server-side, cached in the database for a day and
// refreshed only when WhatsApp reports a new picture. WamErrNoPhoto means there
// is none to show.
func (c *WamClient) WamChatPhoto(ctx context.Context, chat string) ([]byte, error) {
	jid, err := types.ParseJID(chat)
	if err != nil || (jid.Server != types.DefaultUserServer && jid.Server != types.HiddenUserServer && jid.Server != types.GroupServer) {
		return nil, WamErrNoPhoto
	}
	a := &c.avatars
	a.wamInit()

	cached, err := c.store.WamGetAvatar(ctx, chat)
	if err != nil && !errors.Is(err, wamstore.WamErrNotFound) {
		return nil, err
	}
	fresh := cached != nil && time.Since(cached.FetchedAt) < wamAvatarTTL
	a.mu.Lock()
	failedAt, failed := a.failed[chat]
	a.mu.Unlock()
	if fresh || c.WamStatus().State != WamStateConnected || (failed && time.Since(failedAt) < wamAvatarRetry) {
		return wamPhotoOf(cached)
	}

	// Only one lookup per chat at a time; others wait for its result.
	a.mu.Lock()
	if ch, ok := a.inflight[chat]; ok {
		a.mu.Unlock()
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		cached, _ = c.store.WamGetAvatar(ctx, chat)
		return wamPhotoOf(cached)
	}
	done := make(chan struct{})
	a.inflight[chat] = done
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		delete(a.inflight, chat)
		a.mu.Unlock()
		close(done)
	}()

	select {
	case a.sem <- struct{}{}:
		defer func() { <-a.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}

	fail := func(err error) ([]byte, error) {
		c.log.Debug("chat photo lookup failed", "chat", chat, "err", err)
		a.mu.Lock()
		a.failed[chat] = time.Now()
		a.mu.Unlock()
		return wamPhotoOf(cached)
	}
	params := &whatsmeow.GetProfilePictureParams{Preview: true}
	if cached != nil {
		params.ExistingID = cached.PictureID
	}
	pic, err := c.wamClient().GetProfilePictureInfo(ctx, jid, params)
	now := time.Now()
	switch {
	case errors.Is(err, whatsmeow.ErrProfilePictureNotSet), errors.Is(err, whatsmeow.ErrProfilePictureUnauthorized):
		_ = c.store.WamPutAvatar(ctx, chat, wamstore.WamAvatar{FetchedAt: now})
		return nil, WamErrNoPhoto
	case err != nil:
		return fail(err)
	case pic == nil: // unchanged since ExistingID
		_ = c.store.WamTouchAvatar(ctx, chat, now)
		return wamPhotoOf(cached)
	}
	photo, err := wamDownloadPhoto(ctx, pic.URL)
	if err != nil {
		return fail(err)
	}
	_ = c.store.WamPutAvatar(ctx, chat, wamstore.WamAvatar{PictureID: pic.ID, Photo: photo, FetchedAt: now})
	return photo, nil
}

// WamChatPhotoFull returns the full-size picture for viewing. It is fetched when
// asked for and not kept; if that is not possible, the thumbnail is returned.
func (c *WamClient) WamChatPhotoFull(ctx context.Context, chat string) ([]byte, error) {
	thumb, err := c.WamChatPhoto(ctx, chat) // also checks the JID
	if err != nil || c.WamStatus().State != WamStateConnected {
		return thumb, err
	}
	jid, err := types.ParseJID(chat)
	if err != nil {
		return nil, WamErrNoPhoto
	}
	select {
	case c.avatars.sem <- struct{}{}:
		defer func() { <-c.avatars.sem }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	pic, err := c.wamClient().GetProfilePictureInfo(ctx, jid, &whatsmeow.GetProfilePictureParams{})
	if err != nil || pic == nil {
		return thumb, nil
	}
	if full, err := wamDownloadPhoto(ctx, pic.URL); err == nil {
		return full, nil
	}
	return thumb, nil
}

func wamPhotoOf(a *wamstore.WamAvatar) ([]byte, error) {
	if a == nil || len(a.Photo) == 0 {
		return nil, WamErrNoPhoto
	}
	return a.Photo, nil
}
