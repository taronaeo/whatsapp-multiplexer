package api

import (
	"context"
	"strings"
	"testing"
)

func TestWamBroadcastLists(t *testing.T) {
	h, _, st := wamSetup(t)
	body := `{"name":"Volunteers","members":["6590000002@s.whatsapp.net","6590000001@s.whatsapp.net","6590000001@s.whatsapp.net"]}`
	if r := wamDo(h, "POST", "/api/lists", "user", body, true); r.Code != 403 {
		t.Fatalf("non-admin create = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/lists", "admin", `{"name":"x","members":["1203@g.us"]}`, true); r.Code != 400 {
		t.Fatalf("group member = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/lists", "admin", body, true); r.Code != 200 {
		t.Fatalf("create = %d %s", r.Code, r.Body)
	}
	if r := wamDo(h, "POST", "/api/lists/1/send", "user", `{"text":"  "}`, true); r.Code != 400 {
		t.Fatalf("empty send = %d", r.Code)
	}
	if r := wamDo(h, "POST", "/api/lists/1/send", "user", `{"text":"See you Sunday"}`, true); r.Code != 200 {
		t.Fatalf("send = %d %s", r.Code, r.Body)
	}
	queued, err := st.WamListScheduled(context.Background(), "")
	if err != nil || len(queued) != 2 {
		t.Fatalf("queued = %d, %v", len(queued), err)
	}
	if queued[0].CreatedBy != "alice@example.com" || queued[0].ChatJID == queued[1].ChatJID || !queued[1].SendAt.After(queued[0].SendAt) {
		t.Fatalf("queued = %+v %+v", queued[0], queued[1])
	}
	// Placeholders: nothing is queued unless every member can be filled in.
	if r := wamDo(h, "POST", "/api/lists/1/send", "user", `{"text":"Hi %FIRST_NAME%"}`, true); r.Code != 400 {
		t.Fatalf("nameless send = %d %s", r.Code, r.Body)
	}
	if r := wamDo(h, "POST", "/api/lists/1/send", "user", `{"text":"Hi %NAME%"}`, true); r.Code != 400 {
		t.Fatalf("unknown placeholder = %d", r.Code)
	}
	for _, c := range []string{`{"phone":"6590000001","name":"Bob Lim"}`, `{"phone":"6590000002","name":"Carol Tan"}`} {
		if r := wamDo(h, "POST", "/api/contacts", "admin", c, true); r.Code != 200 {
			t.Fatalf("contact = %d %s", r.Code, r.Body)
		}
	}
	if r := wamDo(h, "POST", "/api/lists/1/send", "user", `{"text":"Hi %FIRST_NAME% (%FULL_NAME%, %PHONE%), 50% off"}`, true); r.Code != 200 {
		t.Fatalf("personalised send = %d %s", r.Code, r.Body)
	}
	all, _ := st.WamListScheduled(context.Background(), "6590000001@s.whatsapp.net")
	if len(all) != 2 || all[1].Text != "Hi Bob (Bob Lim, +6590000001), 50% off" {
		t.Fatalf("personalised = %+v", all)
	}
	// Import: list names match regardless of case; unknown ones are reported.
	csv := "name,phone,list,notes\nDan,+65 9000 0003,volunteers;Nope,\n"
	r := wamDo(h, "POST", "/api/contacts/import?dry_run=1", "admin", csv, true)
	if r.Code != 200 || !strings.Contains(r.Body.String(), `"list_added":1`) || !strings.Contains(r.Body.String(), `"list_missing":["Nope"]`) {
		t.Fatalf("dry run = %d %s", r.Code, r.Body)
	}
	if l, _ := st.WamGetList(context.Background(), 1); len(l.Members) != 2 {
		t.Fatalf("dry run changed the list: %v", l.Members)
	}
	if r := wamDo(h, "POST", "/api/contacts/import", "admin", csv, true); r.Code != 200 {
		t.Fatalf("import = %d %s", r.Code, r.Body)
	}
	if l, _ := st.WamGetList(context.Background(), 1); len(l.Members) != 3 {
		t.Fatalf("members = %v", l.Members)
	}
	if r := wamDo(h, "DELETE", "/api/lists/1", "admin", "", true); r.Code != 200 {
		t.Fatalf("delete = %d", r.Code)
	}
}
