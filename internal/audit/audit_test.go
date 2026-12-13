package audit

import (
	"context"
	"testing"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
	"github.com/taronaeo/whatsapp-multiplexer/internal/store"
)

func TestWamAuditChain(t *testing.T) {
	ctx := context.Background()
	st, err := store.WamOpen(ctx, ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer st.WamClose()
	a := WamNewAuditor(st.DB, nil)

	for i, act := range []string{"auth.login", "message.send", "moderation.revoked"} {
		if err := a.WamWrite(ctx, core.WamActor{Email: "alice@example.com"}, act, "t", map[string]int{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
	res, err := a.WamVerify(ctx)
	if err != nil || !res.OK || res.Checked != 3 {
		t.Fatalf("verify = %+v, %v", res, err)
	}

	got, _ := a.WamList(ctx, WamFilter{Action: "message."})
	if len(got) != 1 || got[0].Action != "message.send" {
		t.Fatalf("filter by action prefix: %+v", got)
	}
	got, _ = a.WamList(ctx, WamFilter{Action: "%"})
	if len(got) != 0 {
		t.Fatalf("LIKE wildcard must be escaped, got %d rows", len(got))
	}

	// Updates and deletes are blocked by triggers.
	if _, err := st.DB.ExecContext(ctx, `UPDATE wam_audit_log SET actor = 'mallory' WHERE id = 2`); err == nil {
		t.Fatal("update should be blocked")
	}
	if _, err := st.DB.ExecContext(ctx, `DELETE FROM wam_audit_log WHERE id = 2`); err == nil {
		t.Fatal("delete should be blocked")
	}

	// Even with triggers removed, tampering is detected.
	if _, err := st.DB.ExecContext(ctx, `DROP TRIGGER wam_audit_no_update`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB.ExecContext(ctx, `UPDATE wam_audit_log SET actor = 'mallory' WHERE id = 2`); err != nil {
		t.Fatal(err)
	}
	res, _ = a.WamVerify(ctx)
	if res.OK || res.BrokenAt != 2 {
		t.Fatalf("tamper not detected: %+v", res)
	}
}
