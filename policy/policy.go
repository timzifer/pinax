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
	// Link is an OSC 8 hyperlink to a web page or a mail address (http, https,
	// mailto).
	Link
	// Notification is OSC 9 or OSC 777.
	Notification
	// Directory is OSC 7, the working directory.
	Directory
	// OtherLink is a hyperlink with any other scheme. What it does depends on
	// the programs of the user: file runs programs on some systems, and others
	// have passed options to ssh or a viewer.
	OtherLink
	// Image is a command of the kitty graphics protocol. Ask counts as Drop, as
	// the size of an image decides where the text after it goes. If images are
	// dropped, the program gets no answer, as in a terminal without them.
	Image
	// ImageFile is an image from a file that the program names, for which Image has
	// to be allowed too. Ask counts as Drop here as well. The program can come from
	// anywhere, or run on another machine: a host should read only what is meant
	// for this, and know that the content becomes part of a recording.
	ImageFile

	numClasses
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
type Table [numClasses]Decision

// Decide implements Policy.
func (t *Table) Decide(r Request) Decision {
	if int(r.Class) < len(t) {
		return t[r.Class]
	}
	return Drop
}

// Default returns the strict default. Queries are answered, because programs
// wait for replies. Titles and screen contents are never reported, the clipboard
// is never read, and writing to it needs the host's consent. Links lead only to
// web pages and mail addresses. There are no images.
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
