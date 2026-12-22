// Command gen writes tables.go from the Unicode Character Database.
package main

import (
	"bytes"
	"fmt"
	"go/format"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"
)

const version = "18.0.0"

// eachLine calls f for every line of a UCD file, without comments.
func eachLine(file string, f func(line string)) {
	data, ok := files[file]
	if !ok {
		resp, err := http.Get("https://www.unicode.org/Public/" + version + "/ucd/" + file)
		if err != nil {
			log.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			log.Fatalf("%s: %s", file, resp.Status)
		}
		if data, err = io.ReadAll(resp.Body); err != nil {
			log.Fatal(err)
		}
		files[file] = data
	}
	for line := range strings.Lines(string(data)) {
		if line, _, _ = strings.Cut(line, "#"); strings.TrimSpace(line) != "" {
			f(line)
		}
	}
}

var files = map[string][]byte{}

// each calls f for every code point range in a UCD file.
func each(file string, f func(lo, hi int, fields []string)) {
	eachLine(file, func(line string) {
		fields := strings.Split(line, ";")
		if len(fields) < 2 {
			return
		}
		for i := range fields {
			fields[i] = strings.TrimSpace(fields[i])
		}
		from, to, ok := strings.Cut(fields[0], "..")
		if !ok {
			to = from
		}
		lo, err1 := strconv.ParseInt(from, 16, 32)
		hi, err2 := strconv.ParseInt(to, 16, 32)
		if err1 != nil || err2 != nil {
			log.Fatalf("%s: bad line %q", file, line)
		}
		f(int(lo), int(hi), fields[1:])
	})
}

// The classes of uni/cluster.go, in the same order.
const (
	other = iota
	prepend
	spacingMark
	hangulL
	hangulV
	hangulT
	hangulLV
	hangulLVT
	regional
	pictographic
	modifierBase
	modifier
	extend
	linkerExtend
	linkerOther
	consonant
	zwnj
	zwj

	zeroBit = 1 << 5
	baseBit = 1 << 6
)

// clusterProps returns the class of each code point with zeroBit and baseBit.
func clusterProps() []byte {
	p := make([]byte, 0x110000)
	put := func(class map[string]byte) func(lo, hi int, f []string) {
		return func(lo, hi int, f []string) {
			if v, ok := class[strings.Join(f, ";")]; ok {
				for c := lo; c <= hi; c++ {
					p[c] = p[c]&^31 | v
				}
			}
		}
	}
	or := func(bit byte, names ...string) func(lo, hi int, f []string) {
		return func(lo, hi int, f []string) {
			if slices.Contains(names, strings.Join(f, ";")) {
				for c := lo; c <= hi; c++ {
					p[c] |= bit
				}
			}
		}
	}
	each("auxiliary/GraphemeBreakProperty.txt", put(map[string]byte{
		"Prepend": prepend, "SpacingMark": spacingMark, "L": hangulL, "V": hangulV, "T": hangulT, "LV": hangulLV,
		"LVT": hangulLVT, "Regional_Indicator": regional, "Extend": extend, "ZWJ": zwj,
	}))
	each("auxiliary/GraphemeBreakProperty.txt", or(zeroBit, "V", "T", "Prepend"))
	each("DerivedCoreProperties.txt", func(lo, hi int, f []string) {
		for c := lo; c <= hi; c++ {
			switch strings.Join(f, ";") {
			case "InCB;Linker":
				if p[c]&31 == extend {
					p[c] = p[c]&^31 | linkerExtend
				} else {
					p[c] = p[c]&^31 | linkerOther
				}
			case "InCB;Consonant":
				p[c] = p[c]&^31 | consonant
			case "Default_Ignorable_Code_Point":
				p[c] |= zeroBit
			}
		}
	})
	each("emoji/emoji-data.txt", put(map[string]byte{"Extended_Pictographic": pictographic}))
	each("emoji/emoji-data.txt", put(map[string]byte{"Emoji_Modifier_Base": modifierBase}))
	each("emoji/emoji-data.txt", put(map[string]byte{"Emoji_Modifier": modifier}))
	each("emoji/emoji-data.txt", or(zeroBit, "Emoji_Modifier"))
	each("extracted/DerivedGeneralCategory.txt", or(zeroBit, "Mn", "Me", "Zl", "Zp", "Cc", "Cs"))
	eachLine("emoji/emoji-variation-sequences.txt", func(line string) {
		if seq, _, ok := strings.Cut(line, ";"); ok {
			c, err := strconv.ParseInt(strings.Fields(seq)[0], 16, 32)
			if err != nil {
				log.Fatal(err)
			}
			p[c] |= baseBit
		}
	})
	p[0xAD] &^= zeroBit
	p[0x200C] = p[0x200C]&^31 | zwnj
	return p
}

func writeProps(out *bytes.Buffer, props []byte) {
	var blocks []string
	fmt.Fprintf(out, "\nvar propIndex = [%d]uint8{", len(props)/256)
	for i := range len(props) / 256 {
		b := string(props[i*256 : i*256+256])
		n := slices.Index(blocks, b)
		if n < 0 {
			n = len(blocks)
			blocks = append(blocks, b)
		}
		if i%32 == 0 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(out, "%d,", n)
	}
	if len(blocks) > 256 {
		log.Fatal("too many blocks")
	}
	fmt.Fprintf(out, "\n}\n\nvar propBlocks = [%d][256]uint8{\n", len(blocks))
	for _, b := range blocks {
		out.WriteString("{")
		for _, v := range []byte(b) {
			fmt.Fprintf(out, "%d,", v)
		}
		out.WriteString("},\n")
	}
	out.WriteString("}\n")
}

// saveBreakTest keeps the official test cases for uni_test.go.
func saveBreakTest() {
	var out bytes.Buffer
	fmt.Fprintf(&out, "# auxiliary/GraphemeBreakTest.txt of UCD %s without comments, © Unicode, Inc., see https://www.unicode.org/license.txt\n", version)
	eachLine("auxiliary/GraphemeBreakTest.txt", func(line string) { out.WriteString(strings.TrimSpace(line) + "\n") })
	if err := os.MkdirAll("testdata", 0o755); err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("testdata/GraphemeBreakTest.txt", out.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
}

func main() {
	width := make([]byte, 0x110000)
	for i := range width {
		width[i] = 1
	}
	set := func(lo, hi int, w byte) {
		for c := lo; c <= hi; c++ {
			width[c] = w
		}
	}
	each("EastAsianWidth.txt", func(lo, hi int, f []string) {
		if f[0] == "W" || f[0] == "F" {
			set(lo, hi, 2)
		}
	})
	each("extracted/DerivedGeneralCategory.txt", func(lo, hi int, f []string) {
		switch f[0] {
		case "Mn", "Me", "Zl", "Zp":
			set(lo, hi, 0)
		}
	})
	each("DerivedCoreProperties.txt", func(lo, hi int, f []string) {
		if f[0] == "Default_Ignorable_Code_Point" {
			set(lo, hi, 0)
		}
	})
	each("auxiliary/GraphemeBreakProperty.txt", func(lo, hi int, f []string) {
		if f[0] == "V" || f[0] == "T" {
			set(lo, hi, 0)
		}
	})
	set(0xAD, 0xAD, 1)       // terminals show a soft hyphen
	set(0x1F1E6, 0x1F1FF, 2) // half a flag is drawn as a wide letter
	set(0x2E3A, 0x2E3B, 2)   // two-em and three-em dash

	props := clusterProps()
	saveBreakTest()

	// Two stages: blocks of 256 code points, four to a byte.
	var index []int
	var blocks [][]byte
	seen := map[string]int{}
	for lo := 0; lo < len(width); lo += 256 {
		b := make([]byte, 64)
		for i := range 256 {
			b[i/4] |= width[lo+i] << (i % 4 * 2)
		}
		n, ok := seen[string(b)]
		if !ok {
			n = len(blocks)
			seen[string(b)] = n
			blocks = append(blocks, b)
		}
		index = append(index, n)
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "// Code generated by uni/gen from UCD %s. DO NOT EDIT.\n\npackage uni\n\n", version)
	fmt.Fprintf(&out, "// Version is the version of Unicode the tables are made from.\nconst Version = %q\n\n", version)
	fmt.Fprintf(&out, "var widthIndex = [%d]uint8{", len(index))
	for i, n := range index {
		if i%32 == 0 {
			out.WriteByte('\n')
		}
		fmt.Fprintf(&out, "%d,", n)
	}
	fmt.Fprintf(&out, "\n}\n\nvar widthBlocks = [%d][64]uint8{\n", len(blocks))
	for _, b := range blocks {
		out.WriteString("{")
		for _, v := range b {
			fmt.Fprintf(&out, "%d,", v)
		}
		out.WriteString("},\n")
	}
	out.WriteString("}\n")
	writeProps(&out, props)
	src, err := format.Source(out.Bytes())
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("tables.go", src, 0o644); err != nil {
		log.Fatal(err)
	}
}
