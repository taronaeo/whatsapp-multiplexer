package wa

import (
	"encoding/base64"
	"fmt"
	"regexp"
	"strings"
	"time"

	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// wamExtraOf pulls the structured content out of location, contact and event messages.
func wamExtraOf(m *waE2E.Message) core.WamExtra {
	var e core.WamExtra
	switch {
	case m.GetLocationMessage() != nil:
		e.Location = wamLocationOf(m.GetLocationMessage())
	case m.GetLiveLocationMessage() != nil:
		x := m.GetLiveLocationMessage()
		e.Location = &core.WamLocation{Lat: x.GetDegreesLatitude(), Lng: x.GetDegreesLongitude(), Name: x.GetCaption(), Live: true, Thumb: wamJPEGData(x.GetJPEGThumbnail())}
	case m.GetContactMessage() != nil:
		x := m.GetContactMessage()
		e.Contacts = []core.WamContactCard{wamParseVCard(x.GetDisplayName(), x.GetVcard())}
	case m.GetContactsArrayMessage() != nil:
		for _, x := range m.GetContactsArrayMessage().GetContacts() {
			e.Contacts = append(e.Contacts, wamParseVCard(x.GetDisplayName(), x.GetVcard()))
		}
	case m.GetEventMessage() != nil:
		e.Event = wamEventOf(m.GetEventMessage())
	}
	return e
}

func wamLocationOf(x *waE2E.LocationMessage) *core.WamLocation {
	return &core.WamLocation{
		Lat: x.GetDegreesLatitude(), Lng: x.GetDegreesLongitude(),
		Name: x.GetName(), Address: x.GetAddress(), URL: x.GetURL(), Thumb: wamJPEGData(x.GetJPEGThumbnail()),
		Live: x.GetIsLive(),
	}
}

func wamEventOf(x *waE2E.EventMessage) *core.WamEventInfo {
	ev := &core.WamEventInfo{
		Description: x.GetDescription(), JoinLink: x.GetJoinLink(), Canceled: x.GetIsCanceled(),
		Start: time.Unix(x.GetStartTime(), 0).UTC(),
	}
	if l := x.GetLocation(); l != nil {
		ev.Location = strings.TrimSpace(strings.Join(wamNonEmpty(l.GetName(), l.GetAddress()), ", "))
	}
	if x.GetEndTime() > 0 {
		t := time.Unix(x.GetEndTime(), 0).UTC()
		ev.End = &t
	}
	return ev
}

func wamNonEmpty(ss ...string) []string {
	var out []string
	for _, s := range ss {
		if strings.TrimSpace(s) != "" {
			out = append(out, s)
		}
	}
	return out
}

func wamJPEGData(b []byte) string {
	if len(b) == 0 || len(b) > 64<<10 {
		return ""
	}
	return "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(b)
}

var (
	wamVCardTel  = regexp.MustCompile(`(?im)^(?:item\d+\.)?TEL([^:\r\n]*):([^\r\n]+)`)
	wamVCardWAID = regexp.MustCompile(`(?i)waid=(\d+)`)
	wamVCardType = regexp.MustCompile(`(?i)type=([^;:]+)`)
	wamVCardFN   = regexp.MustCompile(`(?im)^FN[^:\r\n]*:([^\r\n]+)`)
)

// wamParseVCard reads the name and phone numbers from a vCard.
func wamParseVCard(display, vcard string) core.WamContactCard {
	card := core.WamContactCard{Name: strings.TrimSpace(display), Phones: []core.WamContactPhone{}}
	if card.Name == "" {
		if m := wamVCardFN.FindStringSubmatch(vcard); m != nil {
			card.Name = strings.TrimSpace(m[1])
		}
	}
	for _, m := range wamVCardTel.FindAllStringSubmatch(vcard, -1) {
		p := core.WamContactPhone{Number: strings.TrimSpace(m[2])}
		if w := wamVCardWAID.FindStringSubmatch(m[1]); w != nil {
			p.JID = types.NewJID(w[1], types.DefaultUserServer).String()
		}
		if t := wamVCardType.FindStringSubmatch(m[1]); t != nil && !strings.EqualFold(t[1], "VOICE") {
			p.Label = strings.ToLower(t[1])
		}
		card.Phones = append(card.Phones, p)
	}
	return card
}

// wamBuildVCard makes the vCard WhatsApp sends for a contact.
func wamBuildVCard(name, digits string) string {
	return fmt.Sprintf("BEGIN:VCARD\nVERSION:3.0\nN:;%s;;;\nFN:%s\nTEL;type=CELL;type=VOICE;waid=%s:+%s\nEND:VCARD", name, name, digits, digits)
}
