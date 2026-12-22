package conformance

import (
	"encoding/binary"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/timzifer/pinax/input"
	"github.com/timzifer/pinax/screen"
)

// ghosttyKeys are the keys of libghostty-vt in the order of their numbers, from
// 1, with the names pinax gives them. Those pinax does not know are not tried.
var ghosttyKeys = strings.Fields(`
Backquote Backslash BracketLeft BracketRight Comma Digit0 Digit1 Digit2 Digit3 Digit4 Digit5 Digit6 Digit7
Digit8 Digit9 Equal IntlBackslash IntlRo IntlYen KeyA KeyB KeyC KeyD KeyE KeyF KeyG KeyH KeyI KeyJ KeyK KeyL
KeyM KeyN KeyO KeyP KeyQ KeyR KeyS KeyT KeyU KeyV KeyW KeyX KeyY KeyZ Minus Period Quote Semicolon Slash AltLeft
AltRight Backspace CapsLock ContextMenu ControlLeft ControlRight Enter MetaLeft MetaRight ShiftLeft ShiftRight
Space Tab Convert KanaMode NonConvert Delete End Help Home Insert PageDown PageUp ArrowDown ArrowLeft ArrowRight
ArrowUp NumLock Numpad0 Numpad1 Numpad2 Numpad3 Numpad4 Numpad5 Numpad6 Numpad7 Numpad8 Numpad9 NumpadAdd
NumpadBackspace NumpadClear NumpadClearEntry NumpadComma NumpadDecimal NumpadDivide NumpadEnter NumpadEqual
NumpadMemoryAdd NumpadMemoryClear NumpadMemoryRecall NumpadMemoryStore NumpadMemorySubtract NumpadMultiply
NumpadParenLeft NumpadParenRight NumpadSubtract NumpadSeparator NumpadUp NumpadDown NumpadRight NumpadLeft
NumpadBegin NumpadHome NumpadEnd NumpadInsert NumpadDelete NumpadPageUp NumpadPageDown Escape F1 F2 F3 F4 F5 F6
F7 F8 F9 F10 F11 F12 F13 F14 F15 F16 F17 F18 F19 F20 F21 F22 F23 F24 F25 Fn FnLock PrintScreen ScrollLock Pause
BrowserBack BrowserFavorites BrowserForward BrowserHome BrowserRefresh BrowserSearch BrowserStop Eject
LaunchApp1 LaunchApp2 LaunchMail MediaPlayPause MediaSelect MediaStop MediaTrackNext MediaTrackPrevious Power
Sleep AudioVolumeDown AudioVolumeMute AudioVolumeUp WakeUp Copy Cut Paste
`)

// What the driver encodes, in place of the rows.
const (
	reqKeys = iota + 1
	reqMouse
	reqPaste
)

// encode has the driver encode events in the state that setup leads to.
func (o *Oracle) encode(kind int, setup string, events []byte) (string, error) {
	req := binary.LittleEndian.AppendUint16(nil, uint16(len(setup)))
	return o.Dump(0, kind, append(append(req, setup...), events...))
}

func state(setup string) input.State {
	s := screen.New(screen.Options{Cols: cols, Rows: rows})
	s.Write([]byte(setup))
	return input.StateOf(s)
}

func pick[T any](r *rand.Rand, v ...T) T { return v[r.IntN(len(v))] }

// ghosttyMods changes the order of the bits.
func ghosttyMods(m input.Mods) uint16 {
	n := uint16(0)
	for i, b := range []input.Mods{input.Shift, input.Ctrl, input.Alt, input.Super, input.CapsLock, input.NumLock} {
		if m&b != 0 {
			n |= 1 << i
		}
	}
	return n
}

func keySetup(r *rand.Rand) string {
	b := ""
	for _, m := range []string{"?1", "?66", "?67", "?1035", "?1036"} {
		if r.IntN(3) == 0 {
			b += "\x1b[" + m + pick(r, "h", "h", "l")
		}
	}
	switch r.IntN(4) {
	case 0:
		b += "\x1b[>4;2m"
	case 1, 2:
		b += fmt.Sprintf("\x1b[>%du", 1+r.IntN(31))
	}
	return b
}

func TestGhosttyKeys(t *testing.T) {
	compareEncoding(t, func(r *rand.Rand) (kind int, setup, desc string, req []byte, want string) {
		setup = keySetup(r)
		st := state(setup)
		for range 40 {
			num := r.IntN(len(ghosttyKeys) + 1)
			e := input.KeyEvent{Action: input.Action(r.IntN(3)), Mods: input.Mods(r.IntN(256)) &^ (input.Hyper | input.Meta), Composing: r.IntN(12) == 0}
			if r.IntN(2) == 0 {
				e.Mods &= input.Mods(r.IntN(256))
			}
			if num > 0 {
				if e.Key = input.KeyByName(ghosttyKeys[num-1]); e.Key == input.NoKey {
					continue
				}
			}
			e.Consumed = e.Mods & input.Mods(r.IntN(256)&r.IntN(256))
			if r.IntN(3) > 0 {
				e.Text = pick(r, "a", "A", "i", "M", "[", "@", "1", "!", " ", "/", "~", "ß", "с", "С", "世", "ab", "\r", "\x7f", "\x1b", "\x01", "é", "e\u0301", "\xff", "a\xff", "👍")
			}
			if r.IntN(3) > 0 {
				e.Rune = pick(r, 'a', 'i', 'm', '[', '2', '1', ' ', 'ß', 'с', '世', 'é', '-')
			}
			switch e.Key {
			case input.ContextMenu, input.MediaPlayPause, input.MediaStop, input.MediaTrackNext, input.MediaTrackPrevious,
				input.AudioVolumeDown, input.AudioVolumeUp, input.AudioVolumeMute, input.NumpadComma:
				if st.Kitty != 0 {
					continue // Ghostty does not send them
				}
			}
			req = binary.LittleEndian.AppendUint16(req, uint16(num))
			req = append(req, []byte{1, 2, 0}[e.Action])
			req = binary.LittleEndian.AppendUint16(req, ghosttyMods(e.Mods))
			req = binary.LittleEndian.AppendUint16(req, ghosttyMods(e.Consumed))
			req = append(req, map[bool]byte{true: 1}[e.Composing])
			req = binary.LittleEndian.AppendUint32(req, uint32(e.Rune))
			req = append(append(req, byte(len(e.Text))), e.Text...)
			desc += fmt.Sprintf("%+v\n", e)
			want += fmt.Sprintf("%x\n", input.AppendKey(nil, e, st))
		}
		return reqKeys, setup, desc, req, want
	})
}

func TestGhosttyMouse(t *testing.T) {
	buttons := []byte{0, 1, 3, 2, 4, 5, 6, 7, 8, 9}
	compareEncoding(t, func(r *rand.Rand) (kind int, setup, desc string, req []byte, want string) {
		for range 1 + r.IntN(3) {
			setup += "\x1b[?" + pick(r, "9", "1000", "1002", "1003", "1003") + pick(r, "h", "h", "h", "l")
		}
		for range r.IntN(3) {
			setup += "\x1b[?" + pick(r, "1005", "1006", "1006", "1015", "1016") + "h"
		}
		st := state(setup)
		var m input.Mouse
		var down []input.Button
		for range 40 {
			e := input.MouseEvent{Mods: input.Mods(r.IntN(8)), Col: r.IntN(cols+2) - 1, Row: r.IntN(rows+2) - 1}
			e.X, e.Y = e.Col*10+5, e.Row*20+10
			b := input.NoButton
			switch r.IntN(6) {
			case 0, 1:
				e.Button = input.Button(1 + r.IntN(len(buttons)-1))
				b = e.Button
				if (b < input.WheelUp || b > input.WheelRight) && !slices.Contains(down, b) {
					down = append(down, b)
				}
			case 2:
				if len(down) == 0 {
					continue
				}
				i := r.IntN(len(down))
				e.Action, e.Button, b = input.Release, down[i], down[i]
				down = slices.Delete(down, i, i+1)
			default:
				e.Action = input.Move
				if len(down) > 0 {
					b = slices.Min(down)
				}
			}
			req = append(req, []byte{0, 0, 1, 2}[e.Action], buttons[b], byte(ghosttyMods(e.Mods)))
			req = binary.LittleEndian.AppendUint16(req, uint16(int16(e.X)))
			req = binary.LittleEndian.AppendUint16(req, uint16(int16(e.Y)))
			req = append(req, map[bool]byte{true: 1}[len(down) > 0])
			desc += fmt.Sprintf("%+v\n", e)
			want += fmt.Sprintf("%x\n", m.Append(nil, e, st))
		}
		return reqMouse, setup, desc, req, want
	})
}

func TestGhosttyPaste(t *testing.T) {
	compareEncoding(t, func(r *rand.Rand) (kind int, setup, desc string, req []byte, want string) {
		if r.IntN(2) == 0 {
			setup = "\x1b[?2004h"
		}
		for range r.IntN(12) {
			desc += pick(r, "a", "\n", "\r\n", "\t", "\x1b[201~", "é世", string(rune(r.IntN(128))))
		}
		return reqPaste, setup, desc, []byte(desc), fmt.Sprintf("%x\n", input.AppendPaste(nil, desc, state(setup)))
	})
}

// compareEncoding compares pinax with Ghostty for what next makes: a request
// to the driver and the result of pinax, a line for each event.
func compareEncoding(t *testing.T, next func(r *rand.Rand) (kind int, setup, desc string, req []byte, want string)) {
	t.Parallel()
	o, err := Start()
	if err != nil {
		t.Skip(err)
	}
	defer o.Close()
	d, seed := settings(t)
	r := rand.New(rand.NewPCG(seed, 7))
	failed := map[string]bool{}
	total := 0
	for end := time.Now().Add(d); time.Now().Before(end) && len(failed) < 12; {
		kind, setup, desc, req, want := next(r)
		got, err := o.encode(kind, setup, req)
		if err != nil {
			t.Fatal(err)
		}
		total++
		if got == want {
			continue
		}
		g, w, events := strings.Split(got, "\n"), strings.Split(want, "\n"), []string{desc}
		if kind != reqPaste {
			events = strings.Split(desc, "\n")
		}
		for i := range events {
			if i < len(g) && i < len(w) && g[i] != w[i] {
				var a, b []byte
				fmt.Sscanf(w[i], "%x", &a)
				fmt.Sscanf(g[i], "%x", &b)
				failed[fmt.Sprintf("%q %q\n  pinax   %q\n  ghostty %q", setup, events[i], a, b)] = true
				break
			}
		}
	}
	t.Logf("%d requests", total)
	for f := range failed {
		t.Error(f)
	}
}
