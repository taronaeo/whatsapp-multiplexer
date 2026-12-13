// Package wa wraps whatsmeow: connection and pairing, mapping WhatsApp events
// into our store, and the outgoing actions (send/edit/revoke/react/read).
// Every outgoing action is attributed to a core.WamActor and audited here, so
// humans (via the API) and hooks go through exactly the same path.
package wa

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/skip2/go-qrcode"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	wamstore "github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

// Connection states reported to the UI.
const (
	WamStateUnpaired     = "unpaired"
	WamStatePairing      = "pairing"
	WamStateConnecting   = "connecting"
	WamStateConnected    = "connected"
	WamStateDisconnected = "disconnected"
)

var (
	WamErrNotConnected  = errors.New("whatsapp is not connected")
	WamErrNotGroupAdmin = errors.New("the shared number is not an admin of this group")
	WamErrCannotRevoke  = errors.New("only your own messages can be deleted in direct chats")
	WamErrNotOwn        = errors.New("only messages sent from this account can be edited")
	WamErrEditWindow    = errors.New("messages can only be edited within 15 minutes of sending")
	WamErrAlreadyPaired = errors.New("already paired; log out first")
	WamErrNotPairing    = errors.New("pairing is not in progress; start pairing first")
)

// WamEditWindow is WhatsApp's limit for editing sent messages.
const WamEditWindow = 15 * time.Minute

// WamStatus describes the WhatsApp connection for the admin UI.
type WamStatus struct {
	State    string `json:"state"`
	JID      string `json:"jid,omitempty"`
	PushName string `json:"push_name,omitempty"`
	QR       string `json:"qr,omitempty"` // PNG data URL while pairing
}

type WamClient struct {
	container *sqlstore.Container
	store     *wamstore.WamStore
	auditor   core.WamAuditor
	sink      core.WamEventSink
	log       *slog.Logger
	waLog     waLog.Logger

	mu         sync.RWMutex
	cli        *whatsmeow.Client
	status     WamStatus
	onIncoming func(*core.WamMessage)
	onCall     func(*core.WamCall)

	adminMu    sync.Mutex
	adminCache map[string]wamAdminEntry

	profile wamProfileCache
	avatars wamAvatars
	names   wamNames
}

type wamAdminEntry struct {
	isAdmin bool
	name    string
	at      time.Time
}

// WamNew sets up the whatsmeow device store in db (shared with our tables) and creates the client.
func WamNew(ctx context.Context, db *sql.DB, st *wamstore.WamStore, auditor core.WamAuditor, sink core.WamEventSink, log *slog.Logger) (*WamClient, error) {
	wl := wamSlogAdapter{log: log.With("component", "whatsmeow")}
	container := sqlstore.NewWithDB(db, "sqlite", wl.Sub("store"))
	if err := container.Upgrade(ctx); err != nil {
		return nil, fmt.Errorf("whatsmeow store upgrade: %w", err)
	}
	device, err := container.GetFirstDevice(ctx)
	if err != nil {
		return nil, fmt.Errorf("load device: %w", err)
	}
	c := &WamClient{
		container: container, store: st, auditor: auditor, sink: sink, log: log, waLog: wl,
		adminCache: map[string]wamAdminEntry{},
		status:     WamStatus{State: WamStateUnpaired},
	}
	c.wamSetClient(device)
	return c, nil
}

func (c *WamClient) wamSetClient(device *store.Device) {
	cli := whatsmeow.NewClient(device, c.waLog.Sub("client"))
	cli.AddEventHandler(c.wamHandleEvent)
	c.mu.Lock()
	c.cli = cli
	c.mu.Unlock()
}

func (c *WamClient) wamClient() *whatsmeow.Client {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cli
}

// WamSetIncomingHandler registers the callback for live (non-history) messages, used for hooks.
func (c *WamClient) WamSetIncomingHandler(fn func(*core.WamMessage)) {
	c.mu.Lock()
	c.onIncoming = fn
	c.mu.Unlock()
}

// WamStart connects if a device is paired. Unpaired deployments wait for an admin to start pairing.
func (c *WamClient) WamStart(ctx context.Context) error {
	cli := c.wamClient()
	if cli.Store.ID == nil {
		c.wamSetStatus(WamStatus{State: WamStateUnpaired})
		c.log.Warn("WhatsApp is not paired: an admin must open the Settings page")
		return nil
	}
	c.wamMergeLIDs() // tidy chats stored before their phone number was known
	c.wamSetStatus(WamStatus{State: WamStateConnecting, JID: cli.Store.ID.ToNonAD().String()})
	return cli.ConnectContext(ctx)
}

// WamStop disconnects.
func (c *WamClient) WamStop() { c.wamClient().Disconnect() }

// WamStatus returns the current connection status.
func (c *WamClient) WamStatus() WamStatus {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.status
}

func (c *WamClient) wamSetStatus(s WamStatus) {
	c.mu.Lock()
	c.status = s
	c.mu.Unlock()
	// The QR code is only for admins; everyone else gets the state without it.
	pub := s
	pub.QR = ""
	c.sink.WamPublish(core.WamEvent{Type: core.WamEvtWAStatus, Data: pub})
	if s.QR != "" {
		c.sink.WamPublish(core.WamEvent{Type: core.WamEvtWAStatus, Data: s, AdminOnly: true})
	}
}

// WamStartPairing begins QR pairing. QR codes are pushed to admins via wa.status events.
func (c *WamClient) WamStartPairing(ctx context.Context, actor core.WamActor) error {
	cli := c.wamClient()
	if cli.Store.ID != nil {
		return WamErrAlreadyPaired
	}
	if cli.IsConnected() {
		cli.Disconnect()
	}
	qrChan, err := cli.GetQRChannel(context.Background())
	if err != nil {
		return err
	}
	if err := cli.ConnectContext(context.Background()); err != nil {
		return err
	}
	_ = c.auditor.WamWrite(ctx, actor, "wa.pairing_started", "", nil)
	c.wamSetStatus(WamStatus{State: WamStatePairing})
	go func() {
		for item := range qrChan {
			switch item.Event {
			case whatsmeow.QRChannelEventCode:
				png, err := qrcode.Encode(item.Code, qrcode.Medium, 320)
				if err != nil {
					c.log.Error("qr encode", "err", err)
					continue
				}
				c.wamSetStatus(WamStatus{State: WamStatePairing, QR: "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)})
			case "success":
				// PairSuccess / Connected events update the status.
			default:
				c.log.Warn("pairing ended", "event", item.Event, "err", item.Error)
				_ = c.auditor.WamWrite(context.Background(), core.WamSystemActor, "wa.pairing_ended", "", map[string]any{"event": item.Event})
				if c.wamClient().Store.ID == nil {
					c.wamClient().Disconnect()
					c.wamSetStatus(WamStatus{State: WamStateUnpaired})
				}
			}
		}
	}()
	return nil
}

// WamPairPhone requests a phone-number pairing code (alternative to scanning the QR).
// Pairing must already be in progress.
func (c *WamClient) WamPairPhone(ctx context.Context, actor core.WamActor, phone string) (string, error) {
	if c.WamStatus().State != WamStatePairing {
		return "", WamErrNotPairing
	}
	code, err := c.wamClient().PairPhone(ctx, phone, true, whatsmeow.PairClientChrome, "Chrome (Linux)")
	if err != nil {
		return "", err
	}
	_ = c.auditor.WamWrite(ctx, actor, "wa.pair_phone_requested", phone, nil)
	return code, nil
}

// WamLogout unlinks this device from the WhatsApp account.
func (c *WamClient) WamLogout(ctx context.Context, actor core.WamActor) error {
	cli := c.wamClient()
	if cli.Store.ID == nil {
		return nil
	}
	jid := cli.Store.ID.ToNonAD().String()
	if err := cli.Logout(ctx); err != nil {
		c.log.Warn("logout returned error; resetting device anyway", "err", err)
		cli.Disconnect()
		_ = cli.Store.Delete(ctx)
	}
	_ = c.auditor.WamWrite(ctx, actor, "wa.logout", jid, nil)
	c.wamResetDevice()
	return nil
}

func (c *WamClient) wamResetDevice() {
	c.wamResetProfile()
	c.wamSetClient(c.container.NewDevice())
	c.wamSetStatus(WamStatus{State: WamStateUnpaired})
}

// wamOwnJID is our own phone-number JID (non-AD).
func (c *WamClient) wamOwnJID() types.JID {
	cli := c.wamClient()
	if cli.Store.ID == nil {
		return types.EmptyJID
	}
	return cli.Store.ID.ToNonAD()
}

// wamSlogAdapter makes whatsmeow log through slog.
type wamSlogAdapter struct{ log *slog.Logger }

func (a wamSlogAdapter) Warnf(msg string, args ...any)  { a.log.Warn(fmt.Sprintf(msg, args...)) }
func (a wamSlogAdapter) Errorf(msg string, args ...any) { a.log.Error(fmt.Sprintf(msg, args...)) }
func (a wamSlogAdapter) Infof(msg string, args ...any)  { a.log.Info(fmt.Sprintf(msg, args...)) }
func (a wamSlogAdapter) Debugf(msg string, args ...any) { a.log.Debug(fmt.Sprintf(msg, args...)) }
func (a wamSlogAdapter) Sub(module string) waLog.Logger {
	return wamSlogAdapter{log: a.log.With("module", module)}
}
