// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"bytes"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
)

func writeDocx(t *testing.T, doc domain.Document) []byte {
	t.Helper()
	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	return buf.Bytes()
}

func addListItem(t *testing.T, doc domain.Document, ref domain.NumberingReference, text string) {
	t.Helper()
	p, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	if err := p.SetNumbering(ref); err != nil {
		t.Fatalf("SetNumbering: %v", err)
	}
	r, err := p.AddRun()
	if err != nil {
		t.Fatalf("AddRun: %v", err)
	}
	if err := r.SetText(text); err != nil {
		t.Fatalf("SetText: %v", err)
	}
}

// assertNumberingWired checks the three things Word needs to find the
// numbering part: the part, its content type override and the relationship.
func assertNumberingWired(t *testing.T, data []byte) string {
	t.Helper()
	assertNoDuplicateEntries(t, data)
	numbering := string(zipPart(t, data, constants.PathNumbering))

	ct := string(zipPart(t, data, "[Content_Types].xml"))
	if !strings.Contains(ct, `PartName="/word/numbering.xml"`) || !strings.Contains(ct, constants.ContentTypeNumbering) {
		t.Errorf("[Content_Types].xml does not declare numbering.xml: %s", ct)
	}

	count := 0
	for _, rel := range relsOf(t, zipPart(t, data, "word/_rels/document.xml.rels")) {
		if rel.Type == constants.RelTypeNumbering {
			count++
			if rel.Target != "numbering.xml" {
				t.Errorf("numbering relationship target = %q", rel.Target)
			}
		}
	}
	if count != 1 {
		t.Errorf("document.xml.rels has %d numbering relationships, want 1", count)
	}
	return numbering
}

func TestNewList_NewDocument(t *testing.T) {
	doc := NewDocument()
	bullets, err := doc.NewList(ListBullet)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	steps, err := doc.NewList(ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	if bullets.ID == steps.ID {
		t.Fatalf("two lists share numId %d", bullets.ID)
	}
	if bullets.ID < 1 || bullets.Level != 0 {
		t.Fatalf("unexpected reference %+v", bullets)
	}

	addListItem(t, doc, bullets, "fruit")
	addListItem(t, doc, bullets.AtLevel(1), "apples")
	addListItem(t, doc, steps, "first")
	addListItem(t, doc, steps.AtLevel(8), "deepest")

	data := writeDocx(t, doc)
	numbering := assertNumberingWired(t, data)
	if strings.Count(numbering, "<w:abstractNum ") != 2 || strings.Count(numbering, "<w:num ") != 2 {
		t.Errorf("want one abstractNum and one num per list: %s", numbering)
	}

	body := string(zipPart(t, data, constants.PathDocument))
	for _, want := range []string{`<w:ilvl w:val="1"></w:ilvl>`, `<w:ilvl w:val="8"></w:ilvl>`} {
		if !strings.Contains(body, want) && !strings.Contains(body, strings.Replace(want, `"></w:ilvl>`, `"/>`, 1)) {
			t.Errorf("document.xml lacks %s", want)
		}
	}

	// The numbering survives a reopen with the same references.
	opened, err := OpenDocumentFromBytes(data)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	var got []domain.NumberingReference
	for _, p := range opened.Paragraphs() {
		if ref, ok := p.Numbering(); ok {
			got = append(got, ref)
		}
	}
	want := []domain.NumberingReference{bullets, bullets.AtLevel(1), steps, steps.AtLevel(8)}
	if len(got) != len(want) {
		t.Fatalf("reopened numbering = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d: numbering = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestNewList_NoListsNoNumberingPart(t *testing.T) {
	data := writeDocx(t, NewDocument())
	if countZipEntries(t, data, constants.PathNumbering) != 0 {
		t.Error("a document without lists should not get a numbering part")
	}
}

func TestNewList_WriteToTwice(t *testing.T) {
	doc := NewDocument()
	ref, err := doc.NewList(ListBullet)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	addListItem(t, doc, ref, "item")

	first := assertNumberingWired(t, writeDocx(t, doc))
	second := assertNumberingWired(t, writeDocx(t, doc))
	if first != second {
		t.Error("saving twice produced different numbering parts")
	}
}

// A document opened from a file that has no numbering part keeps its
// preserved [Content_Types].xml and document.xml.rels; both must still
// learn about the new part.
func TestNewList_OpenedDocumentWithoutNumbering(t *testing.T) {
	src := NewDocument()
	addTextParagraph(t, src, "before")
	opened := reopen(t, src)

	ref, err := opened.NewList(ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	addListItem(t, opened, ref, "added")

	data := writeDocx(t, opened)
	numbering := assertNumberingWired(t, data)
	if !strings.Contains(numbering, `<w:num w:numId="1">`) {
		t.Errorf("unexpected numbering part: %s", numbering)
	}

	again, err := OpenDocumentFromBytes(data)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	paras := again.Paragraphs()
	if got, ok := paras[len(paras)-1].Numbering(); !ok || got != ref {
		t.Errorf("reopened list item numbering = %+v, %v; want %+v", got, ok, ref)
	}
}

// Existing definitions are kept byte for byte and new ids go above theirs.
func TestNewList_OpenedDocumentWithNumbering(t *testing.T) {
	existing := `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<w:numbering xmlns:w="` + constants.NamespaceMain + `">` +
		`<w:abstractNum w:abstractNumId="4"><w:lvl w:ilvl="0"><w:numFmt w:val="upperRoman"/><w:lvlText w:val="%1)"/></w:lvl></w:abstractNum>` +
		`<w:num w:numId="6"><w:abstractNumId w:val="4"/></w:num>` +
		`<w:numIdMacAtCleanup w:val="2"/>` +
		`</w:numbering>`

	seed := NewDocument()
	seedRef, err := seed.NewList(ListBullet)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	addListItem(t, seed, seedRef, "existing item")
	source := rewriteZipEntry(t, writeDocx(t, seed), constants.PathNumbering, []byte(existing))

	opened, err := OpenDocumentFromBytes(source)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	first, err := opened.NewList(ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	second, err := opened.NewList(ListBullet)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	if first.ID != 7 || second.ID != 8 {
		t.Fatalf("numIds = %d, %d; want 7, 8", first.ID, second.ID)
	}
	addListItem(t, opened, first, "one")
	addListItem(t, opened, second, "two")

	numbering := assertNumberingWired(t, writeDocx(t, opened))
	for _, want := range []string{
		`<w:abstractNum w:abstractNumId="4"><w:lvl w:ilvl="0"><w:numFmt w:val="upperRoman"/><w:lvlText w:val="%1)"/></w:lvl></w:abstractNum>`,
		`<w:abstractNum w:abstractNumId="5">`,
		`<w:abstractNum w:abstractNumId="6">`,
		`<w:num w:numId="6"><w:abstractNumId w:val="4"/></w:num>`,
		`<w:num w:numId="7"><w:abstractNumId w:val="5"/></w:num>`,
		`<w:num w:numId="8"><w:abstractNumId w:val="6"/></w:num>`,
	} {
		if !strings.Contains(numbering, want) {
			t.Errorf("numbering part lacks %s", want)
		}
	}
	// Schema order: abstractNum*, num*, numIdMacAtCleanup.
	lastAbstract := strings.LastIndex(numbering, "</w:abstractNum>")
	firstNum := strings.Index(numbering, "<w:num ")
	lastNum := strings.LastIndex(numbering, "</w:num>")
	cleanup := strings.Index(numbering, "<w:numIdMacAtCleanup")
	if lastAbstract > firstNum || lastNum > cleanup {
		t.Errorf("definitions out of schema order: %s", numbering)
	}
}

func TestNewList_UntouchedNumberingIsByteIdentical(t *testing.T) {
	seed := NewDocument()
	ref, err := seed.NewList(ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	addListItem(t, seed, ref, "item")
	original := writeDocx(t, seed)

	resaved := writeDocx(t, reopenBytes(t, original))
	if !bytes.Equal(zipPart(t, original, constants.PathNumbering), zipPart(t, resaved, constants.PathNumbering)) {
		t.Error("numbering.xml changed on a resave without new lists")
	}
}

func reopenBytes(t *testing.T, data []byte) domain.Document {
	t.Helper()
	doc, err := OpenDocumentFromBytes(data)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	return doc
}

func TestBuilder_ListItem(t *testing.T) {
	builder := NewDocumentBuilder()
	list := builder.NewList(ListDecimal)
	builder.AddParagraph().Text("first").ListItem(list, 0).End()
	builder.AddParagraph().Text("nested").ListItem(list, 2).End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	paras := doc.Paragraphs()
	if got, ok := paras[1].Numbering(); !ok || got != list.AtLevel(2) {
		t.Errorf("nested item numbering = %+v, %v", got, ok)
	}
	assertNumberingWired(t, writeDocx(t, doc))
}

func TestBuilder_ListItemErrors(t *testing.T) {
	builder := NewDocumentBuilder()
	list := builder.NewList(ListBullet)
	builder.AddParagraph().Text("too deep").ListItem(list, 9).End()
	if _, err := builder.Build(); err == nil {
		t.Error("expected an error for level 9")
	}

	builder = NewDocumentBuilder()
	builder.NewList(domain.ListKind(99))
	if _, err := builder.Build(); err == nil {
		t.Error("expected an error for an unknown list kind")
	}
}
