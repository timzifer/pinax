// Package policy decides what a terminal does with control sequences that
// reach beyond the screen: replies, the clipboard, links, notifications and
// titles.
package policy

// A Class groups sequences with the same kind of risk.
type Class uint8

const (
	// Query is a request for a reply that holds nothing the program has put
	// in: device attributes, cursor position, modes, sizes, colours.
	Query Class = iota
	// TitleReport is a request to send the window title back as input.
	TitleReport
	// ScreenReport is a request that sends the content of the screen back as
	// input, as a checksum (DECRQCRA) or as attributes (XTREPORTSGR).
	ScreenReport
	// Title sets the title or icon name.
	Title
	// ClipboardWrite and ClipboardRead are OSC 52.
	ClipboardWrite
	ClipboardRead
	// Link is an OSC 8 hyperlink.
	Link
	// Notification is OSC 9 or OSC 777.
	Notification
	// Directory is OSC 7, the working directory.
	Directory
)

// A Decision is the answer to a Request.
type Decision uint8

const (
	// Drop ignores the sequence.
	Drop Decision = iota
	// Allow carries it out.
	Allow
	// Ask leaves it to the host. The model reports the request as an effect
	// marked Ask and does not wait.
	Ask
)

// A Request describes one sequence.
type Request struct {
	Class Class
	// Data is the content, such as the title, the address of a link or the
	// decoded clipboard text. It is valid only during the call.
	Data []byte
}

// A Policy decides on requests. For replay to be exact, the answer may depend
// on the request only.
type Policy interface {
	Decide(r Request) Decision
}

// A Table is a policy with one decision for each class. A missing class is
// dropped.
type Table [Directory + 1]Decision

// Decide implements Policy.
func (t *Table) Decide(r Request) Decision {
	if int(r.Class) < len(t) {
		return t[r.Class]
	}
	return Drop
}

// Default returns the strict default. Queries are answered, because programs
// wait for replies. Titles and screen contents are never reported, the clipboard is never read,
// and writing to it needs the host's consent.
func Default() *Table {
	return &Table{
		Query:          Allow,
		Title:          Allow,
		ClipboardWrite: Ask,
		Link:           Allow,
		Notification:   Allow,
		Directory:      Allow,
	}
}
