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
	ChatJID    string    `json:"chat_jid"`
	ID         string    `json:"id"`
	SenderJID  string    `json:"sender_jid"`
	SenderName string    `json:"sender_name"`
	FromMe     bool      `json:"from_me"`
	IsGroup    bool      `json:"is_group"`
	Timestamp  time.Time `json:"timestamp"`
	Kind       string    `json:"kind"` // text, image, video, audio, document, sticker, location, contact, other
	Text       string    `json:"text"`
	QuotedID   string    `json:"quoted_id,omitempty"`
	QuotedText string    `json:"quoted_text,omitempty"`
	// Who wrote the quoted message, when it is in our history.
	QuotedSenderJID  string        `json:"quoted_sender_jid,omitempty"`
	QuotedSenderName string        `json:"quoted_sender_name,omitempty"`
	QuotedFromMe     bool          `json:"quoted_from_me,omitempty"`
	Status           string        `json:"status,omitempty"` // for from_me: sent, delivered, read
	Read             bool          `json:"read"`
	EditedAt         *time.Time    `json:"edited_at,omitempty"`
	RevokedAt        *time.Time    `json:"revoked_at,omitempty"`
	RevokedBy        string        `json:"revoked_by,omitempty"` // internal actor that revoked it, if done through us
	SentBy           string        `json:"sent_by,omitempty"`    // internal actor that sent it, if done through us
	HasMedia         bool          `json:"has_media,omitempty"`  // a sticker/photo the server can fetch via /media
	Media            []byte        `json:"-"`                    // serialized WhatsApp media message (download keys)
	Mentions         []WamMention  `json:"mentions,omitempty"`
	Reactions        []WamReaction `json:"reactions,omitempty"` // emoji reactions, grouped by emoji
	Document         *WamDocument  `json:"document,omitempty"`  // for kind "document"
	Audio            *WamAudio     `json:"audio,omitempty"`     // for kind "audio"
	// Summary is an AI's one-sentence description of a document (summary hook).
	Summary string `json:"summary,omitempty"`
	// Translation is the English translation shown in the app (translate hook).
	Translation string   `json:"translation,omitempty"`
	Poll        *WamPoll `json:"poll,omitempty"` // for kind "poll"; Text is the question   // @mentions in Text/QuotedText, resolved for display
	WamExtra             // location, contact cards or event details, by kind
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
	// For groups, who sent the last message (when it wasn't us), so the list
	// can show "Mike: ..." like WhatsApp.
	LastMsgSender string `json:"last_msg_sender,omitempty"`
	// For 1:1 chats, the last message's ID and delivery status when we sent
	// it, so the list can show its ticks.
	LastMsgID         string `json:"last_msg_id,omitempty"`
	LastMsgStatus     string `json:"last_msg_status,omitempty"`
	LastMsgSenderName string `json:"last_msg_sender_name,omitempty"`
	Unread            int    `json:"unread"`
	Pinned            bool   `json:"pinned"` // pinned on the phone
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
	// Lists are the broadcast lists an import row asks to join; not stored here.
	Lists []string `json:"-"`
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
	WamEvtHooksUpdated    = "hooks.updated"
	WamEvtReactions       = "reactions"
	WamEvtTranslation     = "translation.updated"
	WamEvtSummary         = "summary.updated"
	WamEvtScheduled       = "scheduled.updated"
	WamEvtListsUpdated    = "lists.updated"
	WamEvtPoll            = "poll.updated"
	WamEvtEvent           = "event.updated"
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

// WamReaction is one emoji on a message with who reacted with it.
type WamReaction struct {
	Emoji   string   `json:"emoji"`
	Count   int      `json:"count"`
	Mine    bool     `json:"mine,omitempty"` // the shared number reacted with it
	Senders []string `json:"senders"`        // display names
}

// WamAttachment is a file staff attach to a message.
type WamAttachment struct {
	Name string // original file name
	Mime string // content type, e.g. image/jpeg
	Data []byte
}

// WamScheduled is a message waiting to be sent at SendAt.
type WamScheduled struct {
	ID         int64     `json:"id"`
	ChatJID    string    `json:"chat_jid"`
	Text       string    `json:"text"`
	QuotedID   string    `json:"quoted_id,omitempty"`
	SendAt     time.Time `json:"send_at"`
	CreatedBy  string    `json:"created_by"`
	CreatedAt  time.Time `json:"created_at"`
	Status     string    `json:"status"` // pending, sending, sent, failed, cancelled
	Error      string    `json:"error,omitempty"`
	SentMsgID  string    `json:"sent_msg_id,omitempty"`
	FileName   string    `json:"file_name,omitempty"`
	FileMime   string    `json:"file_mime,omitempty"`
	FileSize   int64     `json:"file_size,omitempty"`
	CreatedSub string    `json:"-"`
}

// WamAudio is what an audio message's player shows.
type WamAudio struct {
	Seconds  uint32 `json:"seconds,omitempty"`
	Waveform []int  `json:"waveform,omitempty"` // loudness over time, 0–100
	Voice    bool   `json:"voice,omitempty"`    // recorded as a voice note
}

// WamList is a broadcast list: people who can be sent the same private message.
type WamList struct {
	ID      int64    `json:"id"`
	Name    string   `json:"name"`
	Members []string `json:"members"` // person JIDs
}

// WamDocument is what a document's card shows.
type WamDocument struct {
	Name  string `json:"name,omitempty"`
	Size  uint64 `json:"size,omitempty"`
	Pages uint32 `json:"pages,omitempty"`
	Mime  string `json:"mime,omitempty"`
	Thumb string `json:"thumb,omitempty"` // JPEG data URL of the first page
}

// WamPoll is a poll's options with the current votes.
type WamPoll struct {
	Options    []WamPollOption `json:"options"`
	Selectable int             `json:"selectable"` // 1 = single choice, 0 = any number
	Voters     int             `json:"voters"`     // people who voted
}

// WamPollOption is one answer and who picked it.
type WamPollOption struct {
	Name   string         `json:"name"`
	Count  int            `json:"count"`
	Voters []WamPollVoter `json:"voters"` // latest vote first
	Mine   bool           `json:"mine,omitempty"`
}

// WamPollVoter is someone who picked an option, and when they last voted.
type WamPollVoter struct {
	JID  string    `json:"jid"`
	Name string    `json:"name"`
	At   time.Time `json:"at"`
}

// WamCall is an incoming WhatsApp call, as call hooks see it.
type WamCall struct {
	ID      string    `json:"id"`
	ChatJID string    `json:"chat_jid"` // who's calling (phone-number JID when known), or the group
	From    string    `json:"from"`     // the caller exactly as WhatsApp addressed them (needed to reject)
	Video   bool      `json:"video"`
	Group   bool      `json:"group"`
	At      time.Time `json:"at"`
}

// WamExtra holds the structured content of location, contact and event messages.
type WamExtra struct {
	Location *WamLocation     `json:"location,omitempty"`
	Contacts []WamContactCard `json:"contacts,omitempty"`
	Event    *WamEventInfo    `json:"event,omitempty"`
	// Forwarded is WhatsApp's forwarding score: 0 = not forwarded, 1–4 =
	// "Forwarded", 5+ = "Forwarded many times".
	Forwarded int `json:"forwarded,omitempty"`
}

// WamIsZero reports whether there is nothing to store.
func (e WamExtra) WamIsZero() bool {
	return e.Location == nil && len(e.Contacts) == 0 && e.Event == nil && e.Forwarded == 0
}

// WamLocation is a shared place (or a live location, shown as its last point).
type WamLocation struct {
	Lat     float64 `json:"lat"`
	Lng     float64 `json:"lng"`
	Name    string  `json:"name,omitempty"`
	Address string  `json:"address,omitempty"`
	URL     string  `json:"url,omitempty"`
	Thumb   string  `json:"thumb,omitempty"` // small JPEG map preview from WhatsApp, as a data: URL
	Live    bool    `json:"live,omitempty"`
}

// WamContactCard is a shared contact (vCard).
type WamContactCard struct {
	Name   string            `json:"name"`
	Phones []WamContactPhone `json:"phones"`
}

// WamContactPhone is one number on a contact card.
type WamContactPhone struct {
	Number string `json:"number"`
	JID    string `json:"jid,omitempty"` // when the number is on WhatsApp
	Label  string `json:"label,omitempty"`
}

// WamEventInfo is a WhatsApp event (name is the message Text).
type WamEventInfo struct {
	Description string     `json:"description,omitempty"`
	Location    string     `json:"location,omitempty"`
	JoinLink    string     `json:"join_link,omitempty"`
	Start       time.Time  `json:"start"`
	End         *time.Time `json:"end,omitempty"`
	Canceled    bool       `json:"canceled,omitempty"`
	// Filled when listing: who responded what.
	Going    []WamPollVoter `json:"going,omitempty"`
	Maybe    []WamPollVoter `json:"maybe,omitempty"`
	NotGoing []WamPollVoter `json:"not_going,omitempty"`
	Mine     string         `json:"mine,omitempty"` // going | maybe | not_going
}

// WamChatInfo is what the chat info page shows.
type WamChatInfo struct {
	JID          string           `json:"jid"`
	IsGroup      bool             `json:"is_group"`
	Phone        string           `json:"phone,omitempty"`
	About        string           `json:"about,omitempty"`
	Business     string           `json:"business,omitempty"` // verified business name
	Description  string           `json:"description,omitempty"`
	CreatedAt    *time.Time       `json:"created_at,omitempty"`
	Participants []WamParticipant `json:"participants,omitempty"` // excludes the shared number
	Size         int              `json:"size,omitempty"`         // members including the shared number
	WeAreAdmin   bool             `json:"we_are_admin,omitempty"`
	Live         bool             `json:"live"` // false when WhatsApp isn't connected (details may be missing)
}
