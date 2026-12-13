package wa

import (
	"context"
	"slices"
	"strings"
	"sync"
	"time"

	"go.mau.fi/whatsmeow/types"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

const (
	wamNamesMaxAge  = 10 * time.Minute // full refresh even without contact events
	wamNamesMinWait = 5 * time.Second  // debounce refreshes after a burst of contact events
)

// wamNames caches the names the linked phone knows: names saved in its address
// book (synced by WhatsApp to linked devices) and, failing that, the person's
// own WhatsApp name. Keyed by phone-number JID; LID entries are mapped.
type wamNames struct {
	mu    sync.Mutex
	saved map[string]string // address-book (or verified business) names
	push  map[string]string // names people chose for themselves
	lids  map[string]string // private ID digits -> phone digits
	at    time.Time
	dirty bool
}

// wamNamesChanged marks the cache stale (contacts synced or a push name changed).
func (c *WamClient) wamNamesChanged() {
	c.names.mu.Lock()
	c.names.dirty = true
	c.names.mu.Unlock()
}

func (c *WamClient) wamNamesLoad(ctx context.Context) (saved, push map[string]string) {
	n := &c.names
	n.mu.Lock()
	defer n.mu.Unlock()
	stale := n.saved == nil || time.Since(n.at) > wamNamesMaxAge || (n.dirty && time.Since(n.at) > wamNamesMinWait)
	if !stale {
		return n.saved, n.push
	}
	saved, push = map[string]string{}, map[string]string{}
	rows, err := c.store.DB.QueryContext(ctx, `
SELECT COALESCE(l.pn || '@s.whatsapp.net', c.their_jid),
	COALESCE(c.full_name, ''), COALESCE(c.first_name, ''), COALESCE(c.business_name, ''), COALESCE(c.push_name, '')
FROM whatsmeow_contacts c LEFT JOIN whatsmeow_lid_map l ON c.their_jid = l.lid || '@lid'`)
	if err != nil {
		c.log.Debug("load phone contacts", "err", err)
		n.saved, n.push, n.at, n.dirty = saved, push, time.Now(), false
		return saved, push
	}
	defer rows.Close()
	for rows.Next() {
		var jid, full, first, biz, pushName string
		if rows.Scan(&jid, &full, &first, &biz, &pushName) != nil {
			continue
		}
		if name := wamFirstNonEmpty(full, first, biz); name != "" {
			saved[jid] = name
		}
		if pushName = strings.TrimSpace(pushName); pushName != "" && pushName != "-" {
			push[jid] = pushName
		}
	}
	lids := map[string]string{}
	if lrows, err := c.store.DB.QueryContext(ctx, `SELECT lid, pn FROM whatsmeow_lid_map`); err == nil {
		for lrows.Next() {
			var lid, pn string
			if lrows.Scan(&lid, &pn) == nil {
				lids[lid] = pn
			}
		}
		lrows.Close()
	}
	n.saved, n.push, n.lids, n.at, n.dirty = saved, push, lids, time.Now(), false
	return saved, push
}

// WamContactName returns how the phone would name a person: their address-book
// name, else "~ " + their own WhatsApp name (as WhatsApp shows unsaved numbers),
// else "". Organisation contacts (the Contacts page) take precedence in the UI.
func (c *WamClient) WamContactName(ctx context.Context, jid string) string {
	if !strings.HasSuffix(jid, "@"+types.DefaultUserServer) && !strings.HasSuffix(jid, "@"+types.HiddenUserServer) {
		return ""
	}
	saved, push := c.wamNamesLoad(ctx)
	if name := saved[jid]; name != "" {
		return name
	}
	if name := push[jid]; name != "" {
		return "~ " + name
	}
	return ""
}

// WamNameChats applies phone contact names to 1:1 chats.
func (c *WamClient) WamNameChats(ctx context.Context, chats []*core.WamChat) {
	for _, ch := range chats {
		ch.LastMsgText = c.wamReplaceMentions(ctx, ch.LastMsgText)
		if ch.LastMsgSender != "" {
			if name := c.WamContactName(ctx, ch.LastMsgSender); name != "" {
				ch.LastMsgSenderName = name
			} else if ch.LastMsgSenderName != "" {
				ch.LastMsgSenderName = "~ " + ch.LastMsgSenderName
			}
		}
		if !ch.IsGroup {
			if name := c.WamContactName(ctx, ch.JID); name != "" {
				ch.Name = name
			}
		}
	}
}

// WamNameMessages applies phone contact names to message senders.
func (c *WamClient) WamNameMessages(ctx context.Context, msgs []*core.WamMessage) {
	c.wamNameReactions(ctx, msgs)
	c.wamNamePolls(ctx, msgs)
	c.wamNameEvents(ctx, msgs)
	for _, m := range msgs {
		if strings.ContainsAny(m.Text+m.QuotedText, "@＠") {
			m.Mentions = c.wamMentionsIn(ctx, m.Text, m.QuotedText)
		}
		if !m.FromMe && m.SenderJID != "" {
			if name := c.WamContactName(ctx, m.SenderJID); name != "" {
				m.SenderName = name
			}
		}
	}
}

func wamFirstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}

// WamPhoneContacts lists the people saved in the linked phone's address book
// (as synced by WhatsApp), sorted by name. People known only by their own
// WhatsApp name are not included.
func (c *WamClient) WamPhoneContacts(ctx context.Context) []core.WamContact {
	saved, _ := c.wamNamesLoad(ctx)
	out := make([]core.WamContact, 0, len(saved))
	for jid, name := range saved {
		user, ok := strings.CutSuffix(jid, "@"+types.DefaultUserServer)
		if !ok || user == "" {
			continue // still known only by a private ID
		}
		out = append(out, core.WamContact{JID: jid, Phone: user, Name: name})
	}
	slices.SortFunc(out, func(a, b core.WamContact) int {
		return strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name))
	})
	return out
}
