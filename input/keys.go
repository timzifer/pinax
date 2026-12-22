package input

// A Key is a place on the keyboard, named as in the browser's
// KeyboardEvent.code. The names are those of a US keyboard: KeyQ is the first
// letter key, whatever it types.
type Key uint8

const (
	// NoKey is an event without a key, such as text from an input method.
	NoKey Key = iota
	KeyA
	KeyB
	KeyC
	KeyD
	KeyE
	KeyF
	KeyG
	KeyH
	KeyI
	KeyJ
	KeyK
	KeyL
	KeyM
	KeyN
	KeyO
	KeyP
	KeyQ
	KeyR
	KeyS
	KeyT
	KeyU
	KeyV
	KeyW
	KeyX
	KeyY
	KeyZ
	Digit0
	Digit1
	Digit2
	Digit3
	Digit4
	Digit5
	Digit6
	Digit7
	Digit8
	Digit9
	Backquote
	Backslash
	BracketLeft
	BracketRight
	Comma
	Equal
	Minus
	Period
	Quote
	Semicolon
	Slash
	Space
	IntlBackslash
	IntlRo
	IntlYen

	Escape
	Enter
	Tab
	Backspace
	Insert
	Delete
	ArrowLeft
	ArrowRight
	ArrowUp
	ArrowDown
	PageUp
	PageDown
	Home
	End
	ScrollLock
	PrintScreen
	Pause
	ContextMenu
	Help
	F1
	F2
	F3
	F4
	F5
	F6
	F7
	F8
	F9
	F10
	F11
	F12
	F13
	F14
	F15
	F16
	F17
	F18
	F19
	F20
	F21
	F22
	F23
	F24
	F25
	Numpad0
	Numpad1
	Numpad2
	Numpad3
	Numpad4
	Numpad5
	Numpad6
	Numpad7
	Numpad8
	Numpad9
	NumpadDecimal
	NumpadDivide
	NumpadMultiply
	NumpadSubtract
	NumpadAdd
	NumpadEnter
	NumpadEqual
	NumpadComma
	NumpadLeft // the keypad without NumLock, from here to NumpadBegin
	NumpadRight
	NumpadUp
	NumpadDown
	NumpadPageUp
	NumpadPageDown
	NumpadHome
	NumpadEnd
	NumpadInsert
	NumpadDelete
	NumpadBegin
	MediaPlayPause
	MediaStop
	MediaTrackNext
	MediaTrackPrevious
	AudioVolumeDown
	AudioVolumeUp
	AudioVolumeMute

	CapsLockKey // "CapsLock", the first of the modifiers
	NumLockKey  // "NumLock"; that name is the modifier
	ShiftLeft
	ControlLeft
	AltLeft
	MetaLeft
	ShiftRight
	ControlRight
	AltRight
	MetaRight

	numKeys
)

// A keyInfo describes a key. code and final are its form in the kitty protocol;
// base is what it types on a US keyboard.
type keyInfo struct {
	name  string
	code  uint16
	final byte
	base  byte
}

var keys = [numKeys]keyInfo{
	KeyA:               {name: "KeyA", base: 'a'},
	KeyB:               {name: "KeyB", base: 'b'},
	KeyC:               {name: "KeyC", base: 'c'},
	KeyD:               {name: "KeyD", base: 'd'},
	KeyE:               {name: "KeyE", base: 'e'},
	KeyF:               {name: "KeyF", base: 'f'},
	KeyG:               {name: "KeyG", base: 'g'},
	KeyH:               {name: "KeyH", base: 'h'},
	KeyI:               {name: "KeyI", base: 'i'},
	KeyJ:               {name: "KeyJ", base: 'j'},
	KeyK:               {name: "KeyK", base: 'k'},
	KeyL:               {name: "KeyL", base: 'l'},
	KeyM:               {name: "KeyM", base: 'm'},
	KeyN:               {name: "KeyN", base: 'n'},
	KeyO:               {name: "KeyO", base: 'o'},
	KeyP:               {name: "KeyP", base: 'p'},
	KeyQ:               {name: "KeyQ", base: 'q'},
	KeyR:               {name: "KeyR", base: 'r'},
	KeyS:               {name: "KeyS", base: 's'},
	KeyT:               {name: "KeyT", base: 't'},
	KeyU:               {name: "KeyU", base: 'u'},
	KeyV:               {name: "KeyV", base: 'v'},
	KeyW:               {name: "KeyW", base: 'w'},
	KeyX:               {name: "KeyX", base: 'x'},
	KeyY:               {name: "KeyY", base: 'y'},
	KeyZ:               {name: "KeyZ", base: 'z'},
	Digit0:             {name: "Digit0", base: '0'},
	Digit1:             {name: "Digit1", base: '1'},
	Digit2:             {name: "Digit2", base: '2'},
	Digit3:             {name: "Digit3", base: '3'},
	Digit4:             {name: "Digit4", base: '4'},
	Digit5:             {name: "Digit5", base: '5'},
	Digit6:             {name: "Digit6", base: '6'},
	Digit7:             {name: "Digit7", base: '7'},
	Digit8:             {name: "Digit8", base: '8'},
	Digit9:             {name: "Digit9", base: '9'},
	Backquote:          {name: "Backquote", base: '`'},
	Backslash:          {name: "Backslash", base: '\\'},
	BracketLeft:        {name: "BracketLeft", base: '['},
	BracketRight:       {name: "BracketRight", base: ']'},
	Comma:              {name: "Comma", base: ','},
	Equal:              {name: "Equal", base: '='},
	Minus:              {name: "Minus", base: '-'},
	Period:             {name: "Period", base: '.'},
	Quote:              {name: "Quote", base: '\''},
	Semicolon:          {name: "Semicolon", base: ';'},
	Slash:              {name: "Slash", base: '/'},
	Space:              {name: "Space", base: ' '},
	IntlBackslash:      {name: "IntlBackslash"},
	IntlRo:             {name: "IntlRo"},
	IntlYen:            {name: "IntlYen"},
	Escape:             {name: "Escape", code: 27, final: 'u'},
	Enter:              {name: "Enter", code: 13, final: 'u'},
	Tab:                {name: "Tab", code: 9, final: 'u', base: '\t'},
	Backspace:          {name: "Backspace", code: 127, final: 'u'},
	Insert:             {name: "Insert", code: 2, final: '~'},
	Delete:             {name: "Delete", code: 3, final: '~'},
	ArrowLeft:          {name: "ArrowLeft", code: 1, final: 'D'},
	ArrowRight:         {name: "ArrowRight", code: 1, final: 'C'},
	ArrowUp:            {name: "ArrowUp", code: 1, final: 'A'},
	ArrowDown:          {name: "ArrowDown", code: 1, final: 'B'},
	PageUp:             {name: "PageUp", code: 5, final: '~'},
	PageDown:           {name: "PageDown", code: 6, final: '~'},
	Home:               {name: "Home", code: 1, final: 'H'},
	End:                {name: "End", code: 1, final: 'F'},
	ScrollLock:         {name: "ScrollLock", code: 57359, final: 'u'},
	PrintScreen:        {name: "PrintScreen", code: 57361, final: 'u'},
	Pause:              {name: "Pause", code: 57362, final: 'u'},
	ContextMenu:        {name: "ContextMenu", code: 57363, final: 'u'},
	Help:               {name: "Help"},
	F1:                 {name: "F1", code: 1, final: 'P'},
	F2:                 {name: "F2", code: 1, final: 'Q'},
	F3:                 {name: "F3", code: 13, final: '~'},
	F4:                 {name: "F4", code: 1, final: 'S'},
	F5:                 {name: "F5", code: 15, final: '~'},
	F6:                 {name: "F6", code: 17, final: '~'},
	F7:                 {name: "F7", code: 18, final: '~'},
	F8:                 {name: "F8", code: 19, final: '~'},
	F9:                 {name: "F9", code: 20, final: '~'},
	F10:                {name: "F10", code: 21, final: '~'},
	F11:                {name: "F11", code: 23, final: '~'},
	F12:                {name: "F12", code: 24, final: '~'},
	F13:                {name: "F13", code: 57376, final: 'u'},
	F14:                {name: "F14", code: 57377, final: 'u'},
	F15:                {name: "F15", code: 57378, final: 'u'},
	F16:                {name: "F16", code: 57379, final: 'u'},
	F17:                {name: "F17", code: 57380, final: 'u'},
	F18:                {name: "F18", code: 57381, final: 'u'},
	F19:                {name: "F19", code: 57382, final: 'u'},
	F20:                {name: "F20", code: 57383, final: 'u'},
	F21:                {name: "F21", code: 57384, final: 'u'},
	F22:                {name: "F22", code: 57385, final: 'u'},
	F23:                {name: "F23", code: 57386, final: 'u'},
	F24:                {name: "F24", code: 57387, final: 'u'},
	F25:                {name: "F25", code: 57388, final: 'u'},
	Numpad0:            {name: "Numpad0", code: 57399, final: 'u', base: '0'},
	Numpad1:            {name: "Numpad1", code: 57400, final: 'u', base: '1'},
	Numpad2:            {name: "Numpad2", code: 57401, final: 'u', base: '2'},
	Numpad3:            {name: "Numpad3", code: 57402, final: 'u', base: '3'},
	Numpad4:            {name: "Numpad4", code: 57403, final: 'u', base: '4'},
	Numpad5:            {name: "Numpad5", code: 57404, final: 'u', base: '5'},
	Numpad6:            {name: "Numpad6", code: 57405, final: 'u', base: '6'},
	Numpad7:            {name: "Numpad7", code: 57406, final: 'u', base: '7'},
	Numpad8:            {name: "Numpad8", code: 57407, final: 'u', base: '8'},
	Numpad9:            {name: "Numpad9", code: 57408, final: 'u', base: '9'},
	NumpadDecimal:      {name: "NumpadDecimal", code: 57409, final: 'u', base: '.'},
	NumpadDivide:       {name: "NumpadDivide", code: 57410, final: 'u', base: '/'},
	NumpadMultiply:     {name: "NumpadMultiply", code: 57411, final: 'u', base: '*'},
	NumpadSubtract:     {name: "NumpadSubtract", code: 57412, final: 'u', base: '-'},
	NumpadAdd:          {name: "NumpadAdd", code: 57413, final: 'u', base: '+'},
	NumpadEnter:        {name: "NumpadEnter", code: 57414, final: 'u'},
	NumpadEqual:        {name: "NumpadEqual", code: 57415, final: 'u', base: '='},
	NumpadComma:        {name: "NumpadComma", code: 57416, final: 'u'},
	NumpadLeft:         {name: "NumpadLeft", code: 57417, final: 'u'},
	NumpadRight:        {name: "NumpadRight", code: 57418, final: 'u'},
	NumpadUp:           {name: "NumpadUp", code: 57419, final: 'u'},
	NumpadDown:         {name: "NumpadDown", code: 57420, final: 'u'},
	NumpadPageUp:       {name: "NumpadPageUp", code: 57421, final: 'u'},
	NumpadPageDown:     {name: "NumpadPageDown", code: 57422, final: 'u'},
	NumpadHome:         {name: "NumpadHome", code: 57423, final: 'u'},
	NumpadEnd:          {name: "NumpadEnd", code: 57424, final: 'u'},
	NumpadInsert:       {name: "NumpadInsert", code: 57425, final: 'u'},
	NumpadDelete:       {name: "NumpadDelete", code: 57426, final: 'u'},
	NumpadBegin:        {name: "NumpadBegin", code: 57427, final: 'u'},
	MediaPlayPause:     {name: "MediaPlayPause", code: 57430, final: 'u'},
	MediaStop:          {name: "MediaStop", code: 57432, final: 'u'},
	MediaTrackNext:     {name: "MediaTrackNext", code: 57435, final: 'u'},
	MediaTrackPrevious: {name: "MediaTrackPrevious", code: 57436, final: 'u'},
	AudioVolumeDown:    {name: "AudioVolumeDown", code: 57438, final: 'u'},
	AudioVolumeUp:      {name: "AudioVolumeUp", code: 57439, final: 'u'},
	AudioVolumeMute:    {name: "AudioVolumeMute", code: 57440, final: 'u'},
	CapsLockKey:        {name: "CapsLock", code: 57358, final: 'u'},
	NumLockKey:         {name: "NumLock", code: 57360, final: 'u'},
	ShiftLeft:          {name: "ShiftLeft", code: 57441, final: 'u'},
	ControlLeft:        {name: "ControlLeft", code: 57442, final: 'u'},
	AltLeft:            {name: "AltLeft", code: 57443, final: 'u'},
	MetaLeft:           {name: "MetaLeft", code: 57444, final: 'u'},
	ShiftRight:         {name: "ShiftRight", code: 57447, final: 'u'},
	ControlRight:       {name: "ControlRight", code: 57448, final: 'u'},
	AltRight:           {name: "AltRight", code: 57449, final: 'u'},
	MetaRight:          {name: "MetaRight", code: 57450, final: 'u'},
}

func (k Key) modifier() bool { return k >= CapsLockKey && k < numKeys }

// String returns the name of the key, as in KeyboardEvent.code.
func (k Key) String() string {
	if k < numKeys {
		return keys[k].name
	}
	return ""
}

// KeyByName returns the key with a name of KeyboardEvent.code, or NoKey.
func KeyByName(name string) Key {
	for k, i := range keys {
		if i.name == name {
			return Key(k)
		}
	}
	return NoKey
}

// Rune returns the character that the key types on a US keyboard without any
// modifier, or 0.
func (k Key) Rune() rune {
	if k < numKeys && keys[k].base >= ' ' {
		return rune(keys[k].base)
	}
	return 0
}
