// Package core holds the domain types shared by every other package, so that
// store, wa, hooks and api never need to import each other just for types.
package core

import (
	"context"
	"time"
)

// WamActor identifies who performed an action: a signed-in staff member or a hook.
// It is recorded in our own database only and is never sent to WhatsApp.
type WamActor struct {
	Email string `json:"email,omitempty"` // staff email (empty for hooks)
	Sub   string `json:"sub,omitempty"`   // OIDC subject (empty for hooks)
	Hook  string `json:"hook,omitempty"`  // hook name (empty for humans)
}

// WamString renders the actor the way it is stored in audit and attribution rows.
func (a WamActor) WamString() string {
	if a.Hook != "" {
		return "hook:" + a.Hook
	}
	if a.Email != "" {
		return a.Email
	}
	return "system"
}

// WamSystemActor is used for actions the server takes on its own (e.g. connection events).
var WamSystemActor = WamActor{}

// WamMessage is our normalised view of a WhatsApp message.
type WamMessage struct {
	ChatJID    string       `json:"chat_jid"`
	ID         string       `json:"id"`
	SenderJID  string       `json:"sender_jid"`
	SenderName string       `json:"sender_name"`
	FromMe     bool         `json:"from_me"`
	IsGroup    bool         `json:"is_group"`
	Timestamp  time.Time    `json:"timestamp"`
	Kind       string       `json:"kind"` // text, image, video, audio, document, sticker, location, contact, other
	Text       string       `json:"text"`
	QuotedID   string       `json:"quoted_id,omitempty"`
	QuotedText string       `json:"quoted_text,omitempty"`
	Status     string       `json:"status,omitempty"` // for from_me: sent, delivered, read
	Read       bool         `json:"read"`
	EditedAt   *time.Time   `json:"edited_at,omitempty"`
	RevokedAt  *time.Time   `json:"revoked_at,omitempty"`
	RevokedBy  string       `json:"revoked_by,omitempty"` // internal actor that revoked it, if done through us
	SentBy     string       `json:"sent_by,omitempty"`    // internal actor that sent it, if done through us
	HasMedia   bool         `json:"has_media,omitempty"`  // a sticker/photo the server can fetch via /media
	Media      []byte       `json:"-"`                    // serialized WhatsApp media message (download keys)
	Mentions   []WamMention `json:"mentions,omitempty"`   // @mentions in Text/QuotedText, resolved for display
}

// WamMention resolves an "@<number>" token in message text to a person.
type WamMention struct {
	Token string `json:"token"`          // the digits after @ in the text (phone number or private ID)
	JID   string `json:"jid"`            // phone-number JID when known
	Name  string `json:"name,omitempty"` // name from the linked phone, if any
}

// WamParticipant is a group member, for the @mention picker.
type WamParticipant struct {
	Token   string `json:"token"`           // digits to put after @ when mentioning them
	JID     string `json:"jid"`             // phone-number JID when known, else their private ID
	Phone   string `json:"phone,omitempty"` // digits, when known
	Name    string `json:"name,omitempty"`
	IsAdmin bool   `json:"is_admin,omitempty"`
}

// WamChat is a conversation in the chat list.
type WamChat struct {
	JID           string    `json:"jid"`
	Name          string    `json:"name"`
	IsGroup       bool      `json:"is_group"`
	LastMsgAt     time.Time `json:"last_msg_at"`
	LastMsgText   string    `json:"last_msg_text"`
	LastMsgFromMe bool      `json:"last_msg_from_me"`
	Unread        int       `json:"unread"`
	// Moderation is the chat's AI moderation switch: nil means the default
	// from moderation.scope in the config.
	Moderation *bool `json:"moderation"`
}

// WamContact is an organisation-maintained address book entry. Its name is
// shown in place of the WhatsApp profile name for the matching chat or sender.
type WamContact struct {
	JID       string    `json:"jid"`   // <phone>@s.whatsapp.net
	Phone     string    `json:"phone"` // digits only, with country code
	Name      string    `json:"name"`
	Notes     string    `json:"notes,omitempty"`
	UpdatedAt time.Time `json:"updated_at"`
	UpdatedBy string    `json:"updated_by,omitempty"`
}

// WamEvent is pushed to connected browsers over the WebSocket.
type WamEvent struct {
	Type      string `json:"type"`
	Data      any    `json:"data,omitempty"`
	AdminOnly bool   `json:"-"`
}

// Event type names.
const (
	WamEvtMessageNew      = "message.new"
	WamEvtMessageEdited   = "message.edited"
	WamEvtMessageRevoked  = "message.revoked"
	WamEvtReceipt         = "receipt"
	WamEvtChatUpdated     = "chat.updated"
	WamEvtChatsResync     = "chats.resync"
	WamEvtWAStatus        = "wa.status"
	WamEvtAlert           = "alert"
	WamEvtContactsUpdated = "contacts.updated"
)

// WamEventSink receives events for broadcasting.
type WamEventSink interface {
	WamPublish(evt WamEvent)
}

// WamEventSinkFunc adapts a function to WamEventSink.
type WamEventSinkFunc func(WamEvent)

func (f WamEventSinkFunc) WamPublish(evt WamEvent) { f(evt) }

// WamAuditor is the minimal audit interface other packages depend on.
type WamAuditor interface {
	WamWrite(ctx context.Context, actor WamActor, action, target string, details any) error
}
