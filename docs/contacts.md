# Contacts

Contacts are the organisation's own address book for the shared number. When a contact matches a chat or a group member, staff see the contact's name instead of the WhatsApp profile name:

- in the chat list and its search
- in the conversation header (with the phone number and notes)
- on group message senders and reply previews

Contacts are stored in the `wam_contacts` table. WhatsApp never sees them, and they are not synced to the phone.

## Who can do what

| | Staff | Admins |
| --- | --- | --- |
| View, search, start a chat from a contact | ✓ | ✓ |
| Import CSV, add, edit, delete | | ✓ |

Every change is audited (`contacts.imported`, `contacts.saved` and `contacts.deleted`; see [audit.md](audit.md)). Each change is also pushed to open browsers as a `contacts.updated` event, so names update without a reload.

Tapping a contact opens a conversation with that number, even if there is no chat yet. Sending the first message creates the chat. The app doesn't check whether the number is on WhatsApp, so a message to a number without WhatsApp fails at send time.

## CSV format

The first row must be a header. Columns can be in any order, and unknown columns are ignored. Header names are matched case-insensitively, ignoring spaces, `_`, `-` and `.`.

| Field | Required | Accepted headers |
| --- | --- | --- |
| phone | yes | phone, phone number, mobile, mobile number, number, whatsapp, whatsapp number, tel, telephone, contact number, msisdn, cell |
| name | yes | name, full name, display name, contact name, or **first name** + **last name** (given name, surname, family name) |
| notes | no | notes, note, remarks, comment, comments |

Comma, semicolon and tab separators are detected automatically. A UTF-8 byte-order mark (as Excel writes it) is ignored. Limits are 5 MB and 20,000 contacts per file.

Example (the importer also offers this as a downloadable template):

```csv
name,phone,notes
Jane Tan,+65 9123 4567,Prefers mornings
```

## Phone numbers

Contacts are keyed by phone number, so importing a file again updates the existing contacts instead of duplicating them. Within one file, a repeated phone keeps the first row and the later ones are reported as skipped.

Spaces, dashes, dots and brackets are ignored. A number is treated as international when it:

- starts with `+` or `00` (`+65 9123 4567`, `0065 9123 4567`), or
- has at least 10 digits and no leading 0 (`6591234567`).

Anything else is a **local number** (`9123 4567`, `07700 900123`) and the row is skipped. Every number in the CSV must include its country code. The app never guesses a country, because a wrong guess would message the wrong person.

If a spreadsheet has turned the numbers into scientific notation (`6.59E+10`), the rows are rejected with a hint to format the column as text.

## Import flow

1. **Contacts → Import CSV**, then choose or drop the file.
2. The server runs a dry run and shows how many contacts are new, updated and skipped, the first few contacts, and the reason for each skipped line.
3. Click **Import**. Only rows that passed validation are written, all in one transaction.
