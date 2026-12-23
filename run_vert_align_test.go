// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"bytes"
	"regexp"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
)

func vertAlignDoc(t *testing.T, aligns ...domain.VertAlign) domain.Document {
	t.Helper()
	doc := NewDocument()
	para, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	for _, align := range aligns {
		run, err := para.AddRun()
		if err != nil {
			t.Fatalf("AddRun: %v", err)
		}
		if err := run.SetText("x"); err != nil {
			t.Fatalf("SetText: %v", err)
		}
		if err := run.SetVertAlign(align); err != nil {
			t.Fatalf("SetVertAlign(%v): %v", align, err)
		}
	}
	return doc
}

var vertAlignRe = regexp.MustCompile(`<w:vertAlign w:val="([a-z]+)"`)

func vertAlignValues(xml string) string {
	var vals []string
	for _, m := range vertAlignRe.FindAllStringSubmatch(xml, -1) {
		vals = append(vals, m[1])
	}
	return strings.Join(vals, ",")
}

func TestRunVertAlign_RoundTripAfterEdit(t *testing.T) {
	aligns := []domain.VertAlign{
		VertAlignInherit, VertAlignBaseline, VertAlignSuperscript, VertAlignSubscript,
	}
	doc := vertAlignDoc(t, aligns...)
	const want = "baseline,superscript,subscript"
	if got := vertAlignValues(documentXML(t, doc)); got != want {
		t.Fatalf("written vertAlign = %q, want %q", got, want)
	}

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	opened, err := OpenDocumentFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	para := opened.Paragraphs()[0]
	runs := para.Runs()
	if len(runs) != len(aligns) {
		t.Fatalf("got %d runs, want %d", len(runs), len(aligns))
	}
	for i, align := range aligns {
		if got := runs[i].VertAlign(); got != align {
			t.Errorf("run %d VertAlign = %v, want %v", i, got, align)
		}
	}

	// Editing the paragraph regenerates it from the model.
	run, err := para.AddRun()
	if err != nil {
		t.Fatalf("AddRun: %v", err)
	}
	if err := run.SetText("added"); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	xml := documentXML(t, opened)
	if !strings.Contains(xml, "added") {
		t.Fatal("edit was not written")
	}
	if got := vertAlignValues(xml); got != want {
		t.Errorf("vertAlign after edit = %q, want %q", got, want)
	}
}

// CT_RPr is a sequence, so its children must come out in schema order.
func TestRunProperties_SchemaOrder(t *testing.T) {
	doc := vertAlignDoc(t, VertAlignSuperscript)
	run := doc.Paragraphs()[0].Runs()[0]
	for name, err := range map[string]error{
		"SetFont":      run.SetFont(domain.Font{Name: "Arial"}),
		"SetBold":      run.SetBold(true),
		"SetItalic":    run.SetItalic(true),
		"SetCaps":      run.SetCaps(true),
		"SetStrike":    run.SetStrike(true),
		"SetColor":     run.SetColor(domain.ColorRed),
		"SetSize":      run.SetSize(40),
		"SetHighlight": run.SetHighlight(domain.HighlightYellow),
		"SetUnderline": run.SetUnderline(domain.UnderlineSingle),
		"SetLanguage":  run.SetLanguage(&domain.Language{Val: "de-DE"}),
	} {
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}

	xml := documentXML(t, doc)
	start, end := strings.Index(xml, "<w:rPr>"), strings.Index(xml, "</w:rPr>")
	if start < 0 || end < start {
		t.Fatalf("no w:rPr in document.xml:\n%s", xml)
	}
	var got []string
	for _, m := range regexp.MustCompile(`<w:([A-Za-z]+)`).FindAllStringSubmatch(xml[start+len("<w:rPr>"):end], -1) {
		got = append(got, m[1])
	}
	const want = "rFonts b i caps strike color sz szCs highlight u vertAlign lang"
	if order := strings.Join(got, " "); order != want {
		t.Errorf("w:rPr children = %q, want %q", order, want)
	}
}

func TestRunVertAlign_Invalid(t *testing.T) {
	run := vertAlignDoc(t, VertAlignSubscript).Paragraphs()[0].Runs()[0]
	for _, align := range []domain.VertAlign{-1, VertAlignSubscript + 1} {
		if err := run.SetVertAlign(align); err == nil {
			t.Errorf("SetVertAlign(%d) succeeded, want an error", align)
		}
	}
	if got := run.VertAlign(); got != VertAlignSubscript {
		t.Errorf("VertAlign after rejected values = %v, want subscript", got)
	}
}

func TestRunVertAlign_Builder(t *testing.T) {
	b := NewDocumentBuilder()
	b.AddParagraph().
		Text("H").Text("2").Subscript().Text("O").
		Text("1").Superscript().
		End()
	doc, err := b.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := vertAlignValues(documentXML(t, doc)); got != "subscript,superscript" {
		t.Errorf("vertAlign = %q, want subscript,superscript", got)
	}

	b = NewDocumentBuilder()
	b.AddParagraph().Superscript().End()
	if _, err := b.Build(); err == nil {
		t.Error("Superscript without a run succeeded, want an error")
	}
}
