package service

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"strings"
	"unicode/utf16"

	"github.com/richardlehane/mscfb"
	"golang.org/x/text/encoding/charmap"
)

var errUnreadableWord = errors.New("unreadable Word document")

// extractWord97Text reads the main story of an unprotected Word 97–2003 DOC.
// MS-DOC §2.4.1 locates live text through the piece table. Scanning the raw
// container instead could expose deleted text, metadata or embedded files.
func extractWord97Text(data []byte) (string, error) {
	doc, err := mscfb.New(bytes.NewReader(data))
	if err != nil {
		return "", errUnreadableWord
	}
	stream := func(name string) ([]byte, error) {
		for _, file := range doc.File {
			if file.Name == name && len(file.Path) == 0 && file.Size > 0 && file.Size <= int64(len(data)) {
				body, err := io.ReadAll(io.LimitReader(file, file.Size))
				if err != nil || int64(len(body)) != file.Size {
					return nil, errUnreadableWord
				}
				return body, nil
			}
		}
		return nil, errUnreadableWord
	}
	word, err := stream("WordDocument")
	le := binary.LittleEndian
	// FibBase signature, version and flags. Reject encrypted or obfuscated files.
	if err != nil || len(word) < 426 || le.Uint16(word) != 0xa5ec || le.Uint16(word[2:]) < 0xc1 {
		return "", errUnreadableWord
	}
	flags := le.Uint16(word[10:])
	if flags&0x8100 != 0 {
		return "", errUnreadableWord
	}
	name := "0Table"
	if flags&0x200 != 0 {
		name = "1Table"
	}
	table, err := stream(name)
	chars := le.Uint32(word[76:])                               // FibRgLw97.ccpText excludes footnotes and other stories.
	start, size := le.Uint32(word[418:]), le.Uint32(word[422:]) // fcClx, lcbClx
	if err != nil || chars == 0 || chars > uint32(len(word)) || uint64(start)+uint64(size) > uint64(len(table)) {
		return "", errUnreadableWord
	}
	clx := table[start : start+size]
	// Skip optional formatting records preceding the Pcdt.
	for len(clx) >= 3 && clx[0] == 1 {
		n := 3 + int(le.Uint16(clx[1:]))
		if n > len(clx) {
			return "", errUnreadableWord
		}
		clx = clx[n:]
	}
	if len(clx) < 5 || clx[0] != 2 || le.Uint32(clx[1:]) != uint32(len(clx)-5) {
		return "", errUnreadableWord
	}
	return wordBodyText(word, clx[5:], chars)
}

func wordBodyText(word, pieces []byte, chars uint32) (string, error) {
	// PlcPcd has n+1 four-byte character positions followed by n eight-byte
	// descriptors. Validate offsets and lengths before slicing either stream.
	le := binary.LittleEndian
	if len(pieces) < 16 || (len(pieces)-4)%12 != 0 || le.Uint32(pieces) != 0 {
		return "", errUnreadableWord
	}
	n := (len(pieces) - 4) / 12
	descriptors := pieces[(n+1)*4:]
	var units []uint16
	for i := 0; i < n; i++ {
		from, to := le.Uint32(pieces[4*i:]), le.Uint32(pieces[4*i+4:])
		if to <= from {
			return "", errUnreadableWord
		}
		count := to - from
		if to > chars {
			count = chars - from
		}
		fc := le.Uint32(descriptors[8*i+2:])
		offset := fc & 0x3fffffff
		width := uint32(2)
		if fc&0x40000000 != 0 {
			offset /= 2
			width = 1
		}
		end := offset + count*width
		if end > uint32(len(word)) {
			return "", errUnreadableWord
		}
		for p := offset; p < end; p += width {
			if width == 1 {
				units = append(units, uint16(charmap.Windows1252.DecodeByte(word[p])))
			} else {
				units = append(units, le.Uint16(word[p:]))
			}
		}
		if to >= chars {
			return wordVisibleText(units), nil
		}
	}
	return "", errUnreadableWord
}

// Suppress field instructions, retaining the displayed field result.
func wordVisibleText(units []uint16) string {
	var body strings.Builder
	hidden := 0
	for _, r := range utf16.Decode(units) {
		switch {
		case r == 0x13:
			hidden++
		case r == 0x15 && hidden > 0:
			hidden--
		case r == 0x14 && hidden == 1:
			hidden = 0
		case hidden > 0:
			continue
		case r == '\r' || r == '\v' || r == '\f':
			body.WriteByte('\n')
		case r == '\t' || r == 7:
			body.WriteByte('\t')
		case r >= ' ':
			body.WriteRune(r)
		}
	}
	return body.String()
}
