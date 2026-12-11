// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
)

const wNS = `xmlns:w="` + constants.NamespaceMain + `"`

func fragments(lists []listDefinition, nsDecl string, strict bool) (string, string) {
	var abstracts, nums bytes.Buffer
	for _, def := range lists {
		writeAbstractNum(&abstracts, def, nsDecl, strict)
		writeNum(&nums, def, nsDecl)
	}
	return abstracts.String(), nums.String()
}

func assertWellFormed(t *testing.T, data []byte) {
	t.Helper()
	dec := xml.NewDecoder(bytes.NewReader(data))
	for {
		_, err := dec.Token()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatalf("not well-formed: %v\n%s", err, data)
		}
	}
}

func TestSpliceNumberingPart(t *testing.T) {
	list := []listDefinition{{kind: domain.ListDecimal, abstractID: 7, numID: 9}}
	abs, nums := fragments(list, "", false)
	absNS, numsNS := fragments(list, " "+wNS, false)

	abstract := `<w:abstractNum w:abstractNumId="6"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/></w:lvl></w:abstractNum>`
	num := `<w:num w:numId="8"><w:abstractNumId w:val="6"/></w:num>`
	head := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"

	tests := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "abstractNums before the first num, nums before the end tag",
			in:   head + `<w:numbering ` + wNS + `>` + abstract + "\n" + num + `</w:numbering>`,
			want: head + `<w:numbering ` + wNS + `>` + abstract + "\n" + abs + num + nums + `</w:numbering>`,
		},
		{
			name: "nums before numIdMacAtCleanup",
			in:   head + `<w:numbering ` + wNS + `>` + abstract + num + `<w:numIdMacAtCleanup w:val="3"/></w:numbering>`,
			want: head + `<w:numbering ` + wNS + `>` + abstract + abs + num + nums + `<w:numIdMacAtCleanup w:val="3"/></w:numbering>`,
		},
		{
			name: "no num elements",
			in:   head + `<w:numbering ` + wNS + `>` + abstract + `</w:numbering>`,
			want: head + `<w:numbering ` + wNS + `>` + abstract + abs + nums + `</w:numbering>`,
		},
		{
			name: "empty root",
			in:   head + `<w:numbering ` + wNS + `></w:numbering>`,
			want: head + `<w:numbering ` + wNS + `>` + abs + nums + `</w:numbering>`,
		},
		{
			name: "self-closing root",
			in:   head + `<w:numbering ` + wNS + ` />`,
			want: head + `<w:numbering ` + wNS + `>` + abs + nums + `</w:numbering>`,
		},
		{
			name: "namespace bound to another prefix",
			in:   head + `<x:numbering xmlns:x="` + constants.NamespaceMain + `"><x:num x:numId="8"><x:abstractNumId x:val="6"/></x:num></x:numbering>`,
			want: head + `<x:numbering xmlns:x="` + constants.NamespaceMain + `">` + absNS + `<x:num x:numId="8"><x:abstractNumId x:val="6"/></x:num>` + numsNS + `</x:numbering>`,
		},
		{
			name: "w prefix not mistaken for elements with similar names",
			in:   head + `<w:numbering ` + wNS + `><w:numPicBullet w:numPicBulletId="0"/>` + abstract + `</w:numbering>`,
			want: head + `<w:numbering ` + wNS + `><w:numPicBullet w:numPicBulletId="0"/>` + abstract + abs + nums + `</w:numbering>`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := spliceNumberingPart([]byte(tt.in), list)
			if err != nil {
				t.Fatalf("spliceNumberingPart: %v", err)
			}
			if string(got) != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
			assertWellFormed(t, got)
		})
	}
}

func TestSpliceNumberingPart_Strict(t *testing.T) {
	in := `<w:numbering xmlns:w="` + constants.NamespaceMainStrict + `"></w:numbering>`
	got, err := spliceNumberingPart([]byte(in), []listDefinition{{kind: domain.ListBullet, abstractID: 0, numID: 1}})
	if err != nil {
		t.Fatalf("spliceNumberingPart: %v", err)
	}
	if !strings.Contains(string(got), `w:start="720"`) || strings.Contains(string(got), `w:left=`) {
		t.Errorf("Strict part should use w:start for indentation: %s", got)
	}
	assertWellFormed(t, got)
}

func TestScanNumberingPart(t *testing.T) {
	in := `<w:numbering ` + wNS + `>` +
		`<w:abstractNum w:abstractNumId="3"/><w:abstractNum w:abstractNumId="11"/>` +
		`<w:num w:numId="4"><w:abstractNumId w:val="3"/></w:num><w:num w:numId="2"><w:abstractNumId w:val="11"/></w:num>` +
		`</w:numbering>`
	layout, err := scanNumberingPart([]byte(in))
	if err != nil {
		t.Fatalf("scanNumberingPart: %v", err)
	}
	if layout.maxAbstractID != 11 || layout.maxNumID != 4 {
		t.Errorf("maxAbstractID, maxNumID = %d, %d; want 11, 4", layout.maxAbstractID, layout.maxNumID)
	}
}

// Prefixes may be declared on the definitions themselves rather than on the
// root; those definitions still count and keep their place in schema order.
func TestScanNumberingPart_PrefixDeclaredOnChildren(t *testing.T) {
	ns := constants.NamespaceMain
	in := `<w:numbering ` + wNS + `>` +
		`<x:abstractNum xmlns:x="` + ns + `" x:abstractNumId="9"/>` +
		`<y:num xmlns:y="` + ns + `" y:numId="5"><y:abstractNumId y:val="9"/></y:num>` +
		`<w:num xmlns:w="urn:not-word" w:numId="40"/>` +
		`</w:numbering>`
	layout, err := scanNumberingPart([]byte(in))
	if err != nil {
		t.Fatalf("scanNumberingPart: %v", err)
	}
	if layout.maxAbstractID != 9 || layout.maxNumID != 5 {
		t.Errorf("maxAbstractID, maxNumID = %d, %d; want 9, 5", layout.maxAbstractID, layout.maxNumID)
	}
	if want := strings.Index(in, "<y:num "); layout.firstNum != want {
		t.Errorf("firstNum = %d, want %d", layout.firstNum, want)
	}

	list := []listDefinition{{kind: domain.ListBullet, abstractID: 10, numID: 6}}
	got, err := spliceNumberingPart([]byte(in), list)
	if err != nil {
		t.Fatalf("spliceNumberingPart: %v", err)
	}
	assertWellFormed(t, got)
	if strings.Index(string(got), `w:abstractNumId="10"`) > strings.Index(string(got), "<y:num ") {
		t.Errorf("new abstractNum placed after an existing num: %s", got)
	}
}

func TestScanNumberingPart_Rejects(t *testing.T) {
	for name, in := range map[string]string{
		"wrong root":      `<w:document ` + wNS + `/>`,
		"wrong namespace": `<w:numbering xmlns:w="urn:other"/>`,
		"malformed":       `<w:numbering ` + wNS + `><w:num>`,
		"empty":           ``,
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := scanNumberingPart([]byte(in)); err == nil {
				t.Errorf("expected an error for %q", in)
			}
		})
	}
}

func TestNewList_IDsAboveExistingDefinitions(t *testing.T) {
	doc := newBareDocument()
	doc.SetNumberingPart([]byte(`<w:numbering `+wNS+`><w:abstractNum w:abstractNumId="5"/><w:num w:numId="12"><w:abstractNumId w:val="5"/></w:num></w:numbering>`), "numbering.xml")

	first, err := doc.NewList(domain.ListBullet)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	second, err := doc.NewList(domain.ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	if first.ID != 13 || second.ID != 14 {
		t.Errorf("numIds = %d, %d; want 13, 14", first.ID, second.ID)
	}
	if doc.lists[0].abstractID != 6 || doc.lists[1].abstractID != 7 {
		t.Errorf("abstractNumIds = %d, %d; want 6, 7", doc.lists[0].abstractID, doc.lists[1].abstractID)
	}
}

func TestNewList_UnreadableNumberingPart(t *testing.T) {
	doc := newBareDocument()
	doc.SetNumberingPart([]byte(`<w:numbering `+wNS+`><w:num>`), "numbering.xml")
	if _, err := doc.NewList(domain.ListBullet); err == nil {
		t.Fatal("expected an error for a numbering part that does not parse")
	}
	if len(doc.lists) != 0 {
		t.Errorf("a failed NewList must not record a list")
	}
}

func TestNewList_InvalidKind(t *testing.T) {
	doc := newBareDocument()
	if _, err := doc.NewList(domain.ListKind(42)); err == nil {
		t.Fatal("expected an error for an unknown list kind")
	}
}

func TestBuildNumberingPart_Levels(t *testing.T) {
	data := buildNumberingPart([]listDefinition{
		{kind: domain.ListBullet, abstractID: 0, numID: 1},
		{kind: domain.ListDecimal, abstractID: 1, numID: 2},
	})
	assertWellFormed(t, data)
	s := string(data)

	for _, want := range []string{
		`<w:abstractNum w:abstractNumId="0">`,
		`<w:abstractNum w:abstractNumId="1">`,
		`<w:num w:numId="1"><w:abstractNumId w:val="0"/></w:num>`,
		`<w:num w:numId="2"><w:abstractNumId w:val="1"/></w:num>`,
		`<w:lvl w:ilvl="8">`,
		`<w:lvlText w:val="%1."/>`,
		`<w:lvlText w:val="%9."/>`,
		`<w:numFmt w:val="lowerRoman"/>`,
		`<w:lvlText w:val="` + "•" + `"/>`,
		`<w:ind w:left="6480" w:hanging="360"/>`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("numbering part lacks %s", want)
		}
	}
	if strings.Index(s, "<w:num ") < strings.LastIndex(s, "</w:abstractNum>") {
		t.Error("every abstractNum must come before the first num")
	}
	if strings.Count(s, "<w:nsid ") != 2 || listNSID(0) == listNSID(1) {
		t.Error("each abstractNum needs its own nsid")
	}
}
