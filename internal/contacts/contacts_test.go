package contacts

import (
	"strings"
	"testing"
)

func TestWamNormalizePhone(t *testing.T) {
	ok := map[string]string{
		"+65 9123 4567":     "6591234567",
		"0065-9123-4567":    "6591234567",
		"6591234567":        "6591234567",
		"+1 (415) 555-0100": "14155550100",
		" +44 7700 900123 ": "447700900123",
	}
	for in, want := range ok {
		if got, err := WamNormalizePhone(in); err != nil || got != want {
			t.Errorf("%q = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "91234567x", "09123 4567", "91234567", "123", "6.59123E+10", "+65+9123", "1234567890123456"} {
		if got, err := WamNormalizePhone(bad); err == nil {
			t.Errorf("%q should fail, got %q", bad, got)
		}
	}
}

func TestWamParseCSV(t *testing.T) {
	in := "\xef\xbb\xbfFull Name,Mobile Number,Notes,Email\n" +
		"Jane Customer,+65 9123 4567,VIP,ignored@example.com\n" +
		"\n" +
		"No Phone,,,\n" +
		"Jane Again,6591234567,,\n" +
		"Bob,0091 98765 43210,\"multi\nline\",\n" +
		"Local,91234567,,\n" +
		",+6588887777,no name,\n"
	list, skipped, err := WamParseCSV(strings.NewReader(in))
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("contacts = %+v", list)
	}
	j := list[0]
	if j.JID != "6591234567@s.whatsapp.net" || j.Name != "Jane Customer" || j.Notes != "VIP" {
		t.Fatalf("jane = %+v", j)
	}
	if list[1].Phone != "919876543210" || list[1].Notes != "multi line" {
		t.Fatalf("bob = %+v", list[1])
	}
	wantLines := []int{4, 5, 8, 9}
	if len(skipped) != len(wantLines) {
		t.Fatalf("skipped = %+v", skipped)
	}
	for i, l := range wantLines {
		if skipped[i].Line != l {
			t.Errorf("skipped[%d] line = %d, want %d (%s)", i, skipped[i].Line, l, skipped[i].Reason)
		}
	}
	if !strings.Contains(skipped[1].Reason, "line 2") {
		t.Errorf("duplicate reason = %q", skipped[1].Reason)
	}
}

func TestWamParseCSVSemicolonAndSplitNames(t *testing.T) {
	list, skipped, err := WamParseCSV(strings.NewReader("First Name;Last Name;Phone\nAda;Lovelace;+44 7700 900123\n"))
	if err != nil || len(skipped) != 0 || len(list) != 1 || list[0].Name != "Ada Lovelace" {
		t.Fatalf("list=%+v skipped=%+v err=%v", list, skipped, err)
	}
}

func TestWamParseCSVHeaderErrors(t *testing.T) {
	if _, _, err := WamParseCSV(strings.NewReader("")); err != WamErrNoHeader {
		t.Errorf("empty = %v", err)
	}
	if _, _, err := WamParseCSV(strings.NewReader("name,email\nA,a@b.co\n")); err != WamErrNoPhoneCol {
		t.Errorf("no phone = %v", err)
	}
	if _, _, err := WamParseCSV(strings.NewReader("phone,email\n6591234567,a@b.co\n")); err != WamErrNoNameCol {
		t.Errorf("no name = %v", err)
	}
}
