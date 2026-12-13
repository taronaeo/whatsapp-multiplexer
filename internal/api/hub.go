package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamHub fans events out to connected browsers.
type WamHub struct {
	log     *slog.Logger
	mu      sync.RWMutex
	clients map[*wamWSClient]struct{}
}

type wamWSClient struct {
	email   string
	isAdmin bool
	send    chan []byte
	kick    chan struct{}
}

func WamNewHub(log *slog.Logger) *WamHub {
	return &WamHub{log: log, clients: map[*wamWSClient]struct{}{}}
}

// WamPublish implements core.WamEventSink.
func (h *WamHub) WamPublish(evt core.WamEvent) {
	data, err := json.Marshal(evt)
	if err != nil {
		h.log.Error("marshal event", "err", err)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		if evt.AdminOnly && !c.isAdmin {
			continue
		}
		select {
		case c.send <- data:
		default:
			// Slow client: drop the event; it resyncs on reconnect.
		}
	}
}

// wamDisconnect closes every live socket signed in as email (access revoked).
func (h *WamHub) wamDisconnect(email string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	for c := range h.clients {
		if c.email == email {
			close(c.kick)
			delete(h.clients, c)
		}
	}
}

func (h *WamHub) wamAdd(c *wamWSClient) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
}

func (h *WamHub) wamRemove(c *wamWSClient) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
}

// wamServe pumps events to one socket until it closes.
func (h *WamHub) wamServe(ctx context.Context, conn *websocket.Conn, email string, isAdmin bool, hello []byte) {
	c := &wamWSClient{email: email, isAdmin: isAdmin, send: make(chan []byte, 64), kick: make(chan struct{})}
	h.wamAdd(c)
	defer h.wamRemove(c)

	// We never expect messages from the client; CloseRead handles pings/close frames.
	ctx = conn.CloseRead(ctx)
	if hello != nil {
		if err := conn.Write(ctx, websocket.MessageText, hello); err != nil {
			return
		}
	}
	ping := time.NewTicker(30 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-c.kick:
			conn.Close(websocket.StatusPolicyViolation, "access revoked")
			return
		case data := <-c.send:
			wctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Write(wctx, websocket.MessageText, data)
			cancel()
			if err != nil {
				return
			}
		case <-ping.C:
			pctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			err := conn.Ping(pctx)
			cancel()
			if err != nil {
				return
			}
		}
	}
}
