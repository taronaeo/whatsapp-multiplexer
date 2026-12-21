// Package contacts parses and validates address-book entries, from CSV files
// or single-contact forms, into core.WamContact values.
package contacts

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/taronaeo/whatsapp-multiplexer/internal/core"
)

// WamMaxRows caps a single import.
const WamMaxRows = 20000

// WamRowError explains why one CSV row was skipped. Line is 1-based and
// counts the header, so it matches what a spreadsheet shows.
type WamRowError struct {
	Line   int    `json:"line"`
	Reason string `json:"reason"`
}

var (
	WamErrNoHeader   = errors.New("the file is empty or has no header row")
	WamErrNoPhoneCol = errors.New("no phone column found: name one column phone, mobile, number or whatsapp")
	WamErrNoNameCol  = errors.New("no name column found: name one column name, or use first name and last name columns")
	WamErrTooMany    = fmt.Errorf("too many rows: import at most %d contacts at a time", WamMaxRows)
)

// Header aliases, compared after lowercasing and dropping spaces, _ , - and .
var wamHeaderAliases = map[string]string{
	"phone": "phone", "phonenumber": "phone", "mobile": "phone", "mobilenumber": "phone", "mobilephone": "phone",
	"number": "phone", "whatsapp": "phone", "whatsappnumber": "phone", "tel": "phone", "telephone": "phone",
	"contactnumber": "phone", "msisdn": "phone", "cell": "phone", "cellphone": "phone",
	"name": "name", "fullname": "name", "displayname": "name", "contactname": "name",
	"firstname": "first", "givenname": "first", "lastname": "last", "surname": "last", "familyname": "last",
	"list": "list", "lists": "list", "broadcastlist": "list",
	"notes": "notes", "note": "notes", "remarks": "notes", "comment": "notes", "comments": "notes",
}

var wamHeaderStrip = strings.NewReplacer(" ", "", "_", "", "-", "", ".", "")

// WamParseCSV reads contacts from CSV. The first row must be a header.
// Comma, semicolon and tab delimiters are detected; a UTF-8 BOM is ignored.
// Rows that fail validation are returned as row errors; a duplicate phone
// keeps the first row.
func WamParseCSV(r io.Reader) ([]core.WamContact, []WamRowError, error) {
	br := bufio.NewReader(r)
	if bom, _ := br.Peek(3); bytes.Equal(bom, []byte{0xEF, 0xBB, 0xBF}) {
		br.Discard(3)
	}
	first, _ := br.Peek(4096)
	cr := csv.NewReader(br)
	cr.Comma = wamDetectDelimiter(first)
	cr.FieldsPerRecord = -1
	cr.LazyQuotes = true
	cr.TrimLeadingSpace = true
	cr.ReuseRecord = false

	header, err := cr.Read()
	if err == io.EOF {
		return nil, nil, WamErrNoHeader
	}
	if err != nil {
		return nil, nil, fmt.Errorf("line 1: %w", err)
	}
	cols := map[string]int{}
	for i, h := range header {
		key := wamHeaderAliases[wamHeaderStrip.Replace(strings.ToLower(strings.TrimSpace(h)))]
		if _, dup := cols[key]; key != "" && !dup {
			cols[key] = i
		}
	}
	if _, ok := cols["phone"]; !ok {
		return nil, nil, WamErrNoPhoneCol
	}
	_, hasName := cols["name"]
	_, hasFirst := cols["first"]
	_, hasLast := cols["last"]
	if !hasName && !hasFirst && !hasLast {
		return nil, nil, WamErrNoNameCol
	}

	get := func(rec []string, key string) string {
		if i, ok := cols[key]; ok && i < len(rec) {
			return rec[i]
		}
		return ""
	}

	var out []core.WamContact
	var skipped []WamRowError
	seen := map[string]int{}
	for {
		rec, err := cr.Read()
		if err == io.EOF {
			break
		}
		line, _ := cr.FieldPos(0)
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				skipped = append(skipped, WamRowError{Line: pe.Line, Reason: "unreadable row: " + pe.Err.Error()})
				continue
			}
			return nil, nil, err
		}
		if wamBlank(rec) {
			continue
		}
		if len(out) >= WamMaxRows {
			return nil, nil, WamErrTooMany
		}
		name := get(rec, "name")
		if strings.TrimSpace(name) == "" {
			name = strings.TrimSpace(get(rec, "first") + " " + get(rec, "last"))
		}
		c, err := WamNew(get(rec, "phone"), name, get(rec, "notes"))
		if err != nil {
			skipped = append(skipped, WamRowError{Line: line, Reason: err.Error()})
			continue
		}
		// Several lists go in one cell, separated by ";".
		for _, l := range strings.Split(get(rec, "list"), ";") {
			if l = strings.TrimSpace(l); l != "" {
				c.Lists = append(c.Lists, l)
			}
		}
		if prev, dup := seen[c.JID]; dup {
			// The same person on another row may be there to join another list.
			if len(c.Lists) > 0 {
				i := slices.IndexFunc(out, func(o core.WamContact) bool { return o.JID == c.JID })
				out[i].Lists = append(out[i].Lists, c.Lists...)
				continue
			}
			skipped = append(skipped, WamRowError{Line: line, Reason: fmt.Sprintf("duplicate phone +%s (first seen on line %d)", c.Phone, prev)})
			continue
		}
		seen[c.JID] = line
		out = append(out, c)
	}
	return out, skipped, nil
}

// WamNew validates and normalises one contact.
func WamNew(phone, name, notes string) (core.WamContact, error) {
	p, err := WamNormalizePhone(phone)
	if err != nil {
		return core.WamContact{}, err
	}
	name = wamClean(name, 100)
	if name == "" {
		return core.WamContact{}, errors.New("missing name")
	}
	return core.WamContact{JID: p + "@s.whatsapp.net", Phone: p, Name: name, Notes: wamClean(notes, 1000)}, nil
}

// WamNormalizePhone turns a phone number with its country code into digits,
// e.g. "+65 9123-4567", "0065 91234567" or "6591234567" into "6591234567".
//
// The country code must be present: the number has to start with + or 00, or
// have at least 10 digits and no leading 0. Shorter numbers and numbers with a
// leading 0 (a trunk prefix) are local numbers and are rejected, because
// guessing the country would message the wrong person.
func WamNormalizePhone(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", errors.New("missing phone")
	}
	if strings.ContainsAny(s, "eE") && strings.Contains(s, ".") {
		return "", fmt.Errorf("phone %q looks like a number in scientific notation: format the column as text in your spreadsheet", s)
	}
	intl := strings.HasPrefix(s, "+")
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= '0' && r <= '9':
			b.WriteRune(r)
		case r == '+' && b.Len() == 0, r == ' ', r == '-', r == '(', r == ')', r == '.', r == '/', r == '\u00a0':
		default:
			return "", fmt.Errorf("invalid phone %q", s)
		}
	}
	d := b.String()
	switch {
	case intl:
	case strings.HasPrefix(d, "00"):
		d = d[2:]
	case len(d) >= 10 && !strings.HasPrefix(d, "0"):
	default:
		return "", fmt.Errorf("phone %q has no country code: write it like +65 9123 4567", s)
	}
	if strings.HasPrefix(d, "0") {
		return "", fmt.Errorf("phone %q has no country code: write it like +65 9123 4567", s)
	}
	if len(d) < 8 || len(d) > 15 {
		return "", fmt.Errorf("phone %q should have 8 to 15 digits including the country code", s)
	}
	return d, nil
}

// wamClean trims, drops control characters and caps the length in runes.
func wamClean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) || r == utf8.RuneError {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > max {
		s = string(r[:max])
	}
	return s
}

func wamBlank(rec []string) bool {
	for _, f := range rec {
		if strings.TrimSpace(f) != "" {
			return false
		}
	}
	return true
}

// wamDetectDelimiter picks the most common of , ; and tab in the header line.
func wamDetectDelimiter(sample []byte) rune {
	if i := bytes.IndexByte(sample, '\n'); i >= 0 {
		sample = sample[:i]
	}
	best, n := ',', bytes.Count(sample, []byte{','})
	for _, d := range []rune{';', '\t'} {
		if c := bytes.Count(sample, []byte(string(d))); c > n {
			best, n = d, c
		}
	}
	return best
}
