package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/taronaeo/whatsapp-multiplexer/internal/auth"
	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
	"github.com/taronaeo/whatsapp-multiplexer/internal/wa"
)

// ---- broadcast lists ----

const (
	wamListMaxMembers = 256             // WhatsApp's own broadcast list limit
	wamListSpacing    = 3 * time.Second // between recipients, so it isn't one burst
)

var wamPersonJID = regexp.MustCompile(`^[0-9]{5,20}@s\.whatsapp\.net$`)

func (s *WamServer) wamListLists(w http.ResponseWriter, r *http.Request, _ *auth.WamUser) {
	lists, err := s.store.WamLists(r.Context())
	if err != nil {
		wamError(w, http.StatusInternalServerError, "listing broadcast lists failed")
		return
	}
	wamJSON(w, http.StatusOK, lists)
}

// wamSaveList creates a list, or replaces the one named in the path.
func (s *WamServer) wamSaveList(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var l core.WamList
	if err := wamDecode(r, &l); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	l.ID = 0
	if v := r.PathValue("id"); v != "" {
		id, err := strconv.ParseInt(v, 10, 64)
		if err != nil || id <= 0 {
			wamError(w, http.StatusNotFound, "list not found")
			return
		}
		l.ID = id
	}
	l.Name = strings.TrimSpace(l.Name)
	slices.Sort(l.Members)
	l.Members = slices.Compact(l.Members)
	switch {
	case l.Name == "" || len(l.Name) > 100:
		wamError(w, http.StatusBadRequest, "give the list a name (up to 100 characters)")
		return
	case len(l.Members) == 0 || len(l.Members) > wamListMaxMembers:
		wamError(w, http.StatusBadRequest, fmt.Sprintf("choose 1 to %d contacts", wamListMaxMembers))
		return
	case slices.ContainsFunc(l.Members, func(j string) bool { return !wamPersonJID.MatchString(j) }):
		wamError(w, http.StatusBadRequest, "lists can only contain people")
		return
	}
	if err := s.store.WamSaveList(r.Context(), &l, u.WamActor().WamString()); errors.Is(err, store.WamErrNotFound) {
		wamError(w, http.StatusNotFound, "list not found")
		return
	} else if err != nil {
		wamError(w, http.StatusInternalServerError, "saving the list failed")
		return
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "list.saved", strconv.FormatInt(l.ID, 10), map[string]any{"name": l.Name, "members": l.Members})
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtListsUpdated})
	wamJSON(w, http.StatusOK, l)
}

func (s *WamServer) wamDeleteList(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err := s.store.WamDeleteList(r.Context(), id); errors.Is(err, store.WamErrNotFound) {
		wamError(w, http.StatusNotFound, "list not found")
		return
	} else if err != nil {
		wamError(w, http.StatusInternalServerError, "deleting the list failed")
		return
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "list.deleted", r.PathValue("id"), nil)
	s.hub.WamPublish(core.WamEvent{Type: core.WamEvtListsUpdated})
	wamJSON(w, http.StatusOK, map[string]any{})
}

// wamImportedLists is what an import does to broadcast lists.
type wamImportedLists struct {
	changed []*core.WamList
	Added   int      `json:"list_added"`   // memberships added
	Missing []string `json:"list_missing"` // names with no such list
	Full    []string `json:"list_full"`    // lists that cannot take everyone
}

// wamPlanLists works out which imported contacts join which existing lists.
// Names match regardless of case; importing never removes anyone.
func (s *WamServer) wamPlanLists(ctx context.Context, rows []core.WamContact) (wamImportedLists, error) {
	out := wamImportedLists{Missing: []string{}, Full: []string{}}
	lists, err := s.store.WamLists(ctx)
	if err != nil {
		return out, err
	}
	for _, c := range rows {
		for _, name := range c.Lists {
			found := false
			for _, l := range lists {
				if !strings.EqualFold(l.Name, name) {
					continue
				}
				found = true
				switch {
				case slices.Contains(l.Members, c.JID):
				case len(l.Members) >= wamListMaxMembers:
					if !slices.Contains(out.Full, l.Name) {
						out.Full = append(out.Full, l.Name)
					}
				default:
					l.Members = append(l.Members, c.JID)
					out.Added++
					if !slices.Contains(out.changed, l) {
						out.changed = append(out.changed, l)
					}
				}
				break
			}
			if !found && !slices.ContainsFunc(out.Missing, func(m string) bool { return strings.EqualFold(m, name) }) {
				out.Missing = append(out.Missing, name)
			}
		}
	}
	return out, nil
}

var wamPlaceholder = regexp.MustCompile(`%[A-Z_]+%`)

// wamPersonalise fills a list message's placeholders for each member. It fails
// before anything is queued if a placeholder is unknown, or a name is needed
// for someone who has none, so nobody receives a broken greeting.
func (s *WamServer) wamPersonalise(ctx context.Context, text string, members []string) ([]string, error) {
	out := make([]string, len(members))
	needName := false
	for _, p := range wamPlaceholder.FindAllString(text, -1) {
		switch p {
		case "%FULL_NAME%", "%FIRST_NAME%":
			needName = true
		case "%PHONE%":
		default:
			return nil, fmt.Errorf("unknown placeholder %s", p)
		}
	}
	names := map[string]string{}
	if needName {
		for _, c := range s.wa.WamPhoneContacts(ctx) {
			names[c.JID] = c.Name
		}
		org, err := s.store.WamListContacts(ctx)
		if err != nil {
			return nil, errors.New("reading contacts failed")
		}
		for _, c := range org { // the organisation's name for someone wins
			names[c.JID] = c.Name
		}
	}
	var nameless []string
	for i, jid := range members {
		phone, _, _ := strings.Cut(jid, "@")
		full := strings.TrimSpace(names[jid])
		first := ""
		if f := strings.Fields(full); len(f) > 0 {
			first = f[0]
		} else if needName {
			nameless = append(nameless, "+"+phone)
		}
		out[i] = strings.NewReplacer("%FULL_NAME%", full, "%FIRST_NAME%", first, "%PHONE%", "+"+phone).Replace(text)
	}
	if len(nameless) > 0 {
		return nil, fmt.Errorf("%d on this list have no saved name (%s); add them to contacts first", len(nameless), strings.Join(nameless[:min(len(nameless), 3)], ", "))
	}
	return out, nil
}

// wamSendList queues one private message to each member of a list. It goes
// through the scheduler, which paces, retries after disconnects, attributes and
// audits each one like any other scheduled message.
func (s *WamServer) wamSendList(w http.ResponseWriter, r *http.Request, u *auth.WamUser) {
	var body struct {
		Text string `json:"text"`
	}
	if err := wamDecode(r, &body); err != nil {
		wamError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	text := strings.TrimRight(body.Text, " \t\r\n")
	if strings.TrimSpace(text) == "" || len(text) > wa.WamMaxTextLen {
		wamError(w, http.StatusBadRequest, "write a message first")
		return
	}
	id, _ := strconv.ParseInt(r.PathValue("id"), 10, 64)
	l, err := s.store.WamGetList(r.Context(), id)
	if err != nil {
		wamError(w, http.StatusNotFound, "list not found")
		return
	}
	texts, err := s.wamPersonalise(r.Context(), text, l.Members)
	if err != nil {
		wamError(w, http.StatusBadRequest, err.Error())
		return
	}
	now := time.Now()
	queued := 0
	for i, jid := range l.Members {
		_, err := s.store.WamAddScheduled(r.Context(), &core.WamScheduled{
			ChatJID: jid, Text: texts[i], SendAt: now.Add(time.Duration(i) * wamListSpacing), CreatedBy: u.Email, CreatedSub: u.WamActor().Sub}, nil)
		if err != nil {
			break
		}
		queued++
		s.hub.WamPublish(core.WamEvent{Type: core.WamEvtScheduled, Data: map[string]any{"chat_jid": jid}})
	}
	_ = s.auditor.WamWrite(r.Context(), u.WamActor(), "list.message_queued", strconv.FormatInt(l.ID, 10),
		map[string]any{"name": l.Name, "queued": queued, "members": len(l.Members), "text": text})
	if queued < len(l.Members) {
		wamError(w, http.StatusInternalServerError, fmt.Sprintf("only %d of %d messages were queued", queued, len(l.Members)))
		return
	}
	wamJSON(w, http.StatusOK, map[string]any{"queued": queued})
}
