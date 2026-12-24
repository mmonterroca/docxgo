// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
)

const wordNS = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"

// A German Word stores the built-in styles under localized IDs.
const germanStyles = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<w:styles xmlns:w="` + wordNS + `"><w:docDefaults/>` +
	`<w:style w:type="paragraph" w:default="1" w:styleId="Standard"><w:name w:val="Normal"/></w:style>` +
	`<w:style w:type="paragraph" w:styleId="berschrift1"><w:name w:val="heading 1"/><w:basedOn w:val="Standard"/></w:style>` +
	`<w:style w:type="table" w:default="1" w:styleId="NormaleTabelle"><w:name w:val="Normal Table"/></w:style>` +
	`<w:style w:type="table" w:styleId="Tabellenraster"><w:name w:val="Table Grid"/></w:style>` +
	`</w:styles>`

func saveBytes(t *testing.T, doc domain.Document) []byte {
	t.Helper()
	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	return buf.Bytes()
}

func addStyled(t *testing.T, doc interface {
	AddParagraph() (domain.Paragraph, error)
}, style, text string) domain.Paragraph {
	t.Helper()
	para, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	if style != "" {
		if err := para.SetStyle(style); err != nil {
			t.Fatalf("SetStyle: %v", err)
		}
	}
	run, err := para.AddRun()
	if err != nil {
		t.Fatalf("AddRun: %v", err)
	}
	if err := run.SetText(text); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	return para
}

// openWithStyles opens a document with one paragraph in sourceStyle whose
// styles.xml is styles.
func openWithStyles(t *testing.T, styles, sourceStyle string) domain.Document {
	t.Helper()
	base := NewDocument()
	addStyled(t, base, sourceStyle, "source")
	return reopenWithStyles(t, base, styles)
}

// reopenWithStyles saves base, replaces its styles.xml and opens the result.
func reopenWithStyles(t *testing.T, base domain.Document, styles string) domain.Document {
	t.Helper()
	data := saveBytes(t, base)
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		if f.Name == "word/styles.xml" {
			content = []byte(styles)
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatalf("create %s: %v", f.Name, err)
		}
		if _, err := w.Write(content); err != nil {
			t.Fatalf("write %s: %v", f.Name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}
	doc, err := OpenDocumentFromBytes(out.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	return doc
}

var (
	pStyleRe   = regexp.MustCompile(`<w:pStyle w:val="([^"]*)"`)
	tblStyleRe = regexp.MustCompile(`<w:tblStyle w:val="([^"]*)"`)
	styleIDRe  = regexp.MustCompile(`w:styleId="([^"]*)"`)
	basedOnRe  = regexp.MustCompile(`<w:basedOn w:val="([^"]*)"`)
)

func matches(re *regexp.Regexp, data []byte) string {
	var vals []string
	for _, m := range re.FindAllSubmatch(data, -1) {
		vals = append(vals, string(m[1]))
	}
	return strings.Join(vals, ",")
}

func TestOpenedDocument_UsesLocalizedStyles(t *testing.T) {
	doc := openWithStyles(t, germanStyles, "")
	addStyled(t, doc, domain.StyleIDHeading1, "chapter")
	tbl, err := doc.AddTable(1, 1)
	if err != nil {
		t.Fatalf("AddTable: %v", err)
	}
	if err := tbl.SetStyle(domain.TableStyle{Name: domain.StyleIDTableGrid}); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	row, err := tbl.Row(0)
	if err != nil {
		t.Fatalf("Row: %v", err)
	}
	cell, err := row.Cell(0)
	if err != nil {
		t.Fatalf("Cell: %v", err)
	}
	addStyled(t, cell, domain.StyleIDNormal, "cell")
	section, err := doc.DefaultSection()
	if err != nil {
		t.Fatalf("DefaultSection: %v", err)
	}
	header, err := section.Header(domain.HeaderDefault)
	if err != nil {
		t.Fatalf("Header: %v", err)
	}
	addStyled(t, header, domain.StyleIDHeading1, "header")

	// The second save must produce the same references as the first.
	for save := 1; save <= 2; save++ {
		data := saveBytes(t, doc)
		if got := matches(pStyleRe, zipPart(t, data, "word/document.xml")); got != "berschrift1,Standard" {
			t.Errorf("save %d: paragraph styles = %q", save, got)
		}
		if got := matches(tblStyleRe, zipPart(t, data, "word/document.xml")); got != "Tabellenraster" {
			t.Errorf("save %d: table styles = %q", save, got)
		}
		if got := matches(pStyleRe, zipPart(t, data, "word/header1.xml")); got != "berschrift1" {
			t.Errorf("save %d: header styles = %q", save, got)
		}
		if got := string(zipPart(t, data, "word/styles.xml")); got != germanStyles {
			t.Errorf("save %d: styles.xml changed:\n%s", save, got)
		}
	}
}

func TestOpenedDocument_AddsMissingStyles(t *testing.T) {
	doc := openWithStyles(t, germanStyles, "")
	addStyled(t, doc, domain.StyleIDHeading2, "one")
	addStyled(t, doc, domain.StyleIDHeading2, "two")
	addStyled(t, doc, "NotAStyle", "three")

	data := saveBytes(t, doc)
	if got := matches(pStyleRe, zipPart(t, data, "word/document.xml")); got != "Heading2,Heading2,NotAStyle" {
		t.Errorf("paragraph styles = %q", got)
	}
	styles := zipPart(t, data, "word/styles.xml")
	if got := matches(styleIDRe, styles); got != "Standard,berschrift1,NormaleTabelle,Tabellenraster,Heading2" {
		t.Errorf("style IDs = %q", got)
	}
	if got := matches(basedOnRe, styles); got != "Standard,Standard" {
		t.Errorf("basedOn = %q", got)
	}
	if !bytes.HasPrefix(styles, []byte(strings.TrimSuffix(germanStyles, "</w:styles>"))) {
		t.Errorf("existing definitions changed:\n%s", styles)
	}
	if _, err := OpenDocumentFromBytes(data); err != nil {
		t.Errorf("reopen: %v", err)
	}
}

func TestOpenedDocument_AddsStylesToOtherRootForms(t *testing.T) {
	strict := "http://purl.oclc.org/ooxml/wordprocessingml/main"
	tests := map[string]struct{ styles, want string }{
		"self-closing":      {`<w:styles xmlns:w="` + wordNS + `"/>`, `w:styleId="Heading1"`},
		"default namespace": {`<styles xmlns="` + wordNS + `" xmlns:x="` + wordNS + `"></styles>`, `styleId="Heading1"`},
		"strict":            {`<w:styles xmlns:w="` + strict + `"></w:styles>`, `w:styleId="Heading1"`},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			doc := openWithStyles(t, tt.styles, "")
			addStyled(t, doc, domain.StyleIDHeading1, "chapter")
			got := string(zipPart(t, saveBytes(t, doc), "word/styles.xml"))
			if !strings.Contains(got, tt.want) {
				t.Errorf("Heading1 not added:\n%s", got)
			}
			if name == "strict" && strings.Contains(got, wordNS) {
				t.Errorf("transitional namespace in a strict part:\n%s", got)
			}
		})
	}
}

func TestOpenedDocument_KeepsSourceStyleReferences(t *testing.T) {
	// Heading1 is dangling in this file; opening and saving must not fix it up.
	doc := openWithStyles(t, germanStyles, domain.StyleIDHeading1)
	addStyled(t, doc, "", "plain")
	data := saveBytes(t, doc)
	if got := matches(pStyleRe, zipPart(t, data, "word/document.xml")); got != "Heading1" {
		t.Errorf("paragraph styles = %q", got)
	}
	if got := string(zipPart(t, data, "word/styles.xml")); got != germanStyles {
		t.Errorf("styles.xml changed:\n%s", got)
	}
}

func TestOpenedDocument_CustomStyleAndRestyledParagraph(t *testing.T) {
	doc := openWithStyles(t, germanStyles, "")
	custom := NewParagraphStyle("Manuscript", "Manuscript")
	if err := custom.SetBasedOn(domain.StyleIDHeading1); err != nil {
		t.Fatalf("SetBasedOn: %v", err)
	}
	if err := doc.StyleManager().AddStyle(custom); err != nil {
		t.Fatalf("AddStyle: %v", err)
	}
	// Restyle the paragraph that was read from the file.
	if err := doc.Paragraphs()[0].SetStyle("Manuscript"); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	addStyled(t, doc, domain.StyleIDTitle, "title")

	data := saveBytes(t, doc)
	if got := matches(pStyleRe, zipPart(t, data, "word/document.xml")); got != "Manuscript,Title" {
		t.Errorf("paragraph styles = %q", got)
	}
	styles := zipPart(t, data, "word/styles.xml")
	if got := matches(styleIDRe, styles); got != "Standard,berschrift1,NormaleTabelle,Tabellenraster,Manuscript,Title" {
		t.Errorf("style IDs = %q", got)
	}
	if got := matches(basedOnRe, styles); got != "Standard,berschrift1,Standard" {
		t.Errorf("basedOn = %q", got)
	}
}

// A file saved by Word: many namespaces on the root, mc:Ignorable and
// latentStyles.
func TestOpenedDocument_AddsStylesToWordFile(t *testing.T) {
	const path = "internal/reader/testdata/word/issue-102-input.docx"
	source, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	before := zipPart(t, source, "word/styles.xml")
	if bytes.Contains(before, []byte(`w:styleId="Caption"`)) {
		t.Fatal("fixture already defines Caption")
	}
	doc, err := OpenDocument(path)
	if err != nil {
		t.Fatalf("OpenDocument: %v", err)
	}
	addStyled(t, doc, domain.StyleIDCaption, "quote")

	data := saveBytes(t, doc)
	after := zipPart(t, data, "word/styles.xml")
	kept := before[:bytes.LastIndex(before, []byte("</w:styles>"))]
	if !bytes.HasPrefix(after, kept) {
		t.Error("existing definitions changed")
	}
	added := string(after[len(kept):])
	if n := strings.Count(added, "<w:style "); n != 1 || !strings.Contains(added, `w:styleId="Caption"`) {
		t.Errorf("added definitions:\n%s", added)
	}
	if strings.Contains(added, "xmlns") {
		t.Errorf("redundant namespace declarations:\n%s", added)
	}
}

// A dangling reference read from the file stays as it is, but assigning the
// same ID again is a request to fix it.
func TestOpenedDocument_ReassigningTheSameStyle(t *testing.T) {
	doc := openWithStyles(t, germanStyles, domain.StyleIDHeading1)
	if err := doc.Paragraphs()[0].SetStyle(domain.StyleIDHeading1); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	if got := matches(pStyleRe, zipPart(t, saveBytes(t, doc), "word/document.xml")); got != "berschrift1" {
		t.Errorf("paragraph styles = %q", got)
	}

	base := NewDocument()
	tbl, err := base.AddTable(1, 1)
	if err != nil {
		t.Fatalf("AddTable: %v", err)
	}
	if err := tbl.SetStyle(domain.TableStyleGrid); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	doc = reopenWithStyles(t, base, germanStyles)
	if err := doc.Tables()[0].SetStyle(domain.TableStyleGrid); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	if got := matches(tblStyleRe, zipPart(t, saveBytes(t, doc), "word/document.xml")); got != "Tabellenraster" {
		t.Errorf("table styles = %q", got)
	}
}

// addedStyle returns the definition of id that saving added to doc's file.
func addedStyle(t *testing.T, doc domain.Document, id string) string {
	t.Helper()
	styles := string(zipPart(t, saveBytes(t, doc), "word/styles.xml"))
	start := strings.Index(styles, `<w:style w:type="paragraph" w:styleId="`+id+`"`)
	if start < 0 {
		t.Fatalf("no definition of %s:\n%s", id, styles)
	}
	return styles[start : start+strings.Index(styles[start:], "</w:style>")]
}

// The file's own defaults are not docxgo's, so a value that was set has to be
// written even when a new document could leave it out.
func TestOpenedDocument_AddedStylesKeepExplicitValues(t *testing.T) {
	doc := openWithStyles(t, germanStyles, "")
	custom := NewParagraphStyle("Manuscript", "Manuscript")
	for _, err := range []error{
		custom.SetFont(domain.Font{Name: "Calibri"}),
		custom.SetSize(22),
		custom.SetColor(domain.ColorBlack),
		custom.SetAlignment(domain.AlignmentLeft),
		custom.SetSpacingAfter(0),
		custom.SetLineSpacing(360),
		doc.StyleManager().AddStyle(custom),
		doc.StyleManager().AddStyle(NewParagraphStyle("Bare", "Bare")),
	} {
		if err != nil {
			t.Fatalf("define styles: %v", err)
		}
	}
	addStyled(t, doc, "Manuscript", "custom")
	addStyled(t, doc, domain.StyleIDNoSpacing, "tight")
	addStyled(t, doc, "Bare", "bare")

	got := addedStyle(t, doc, "Manuscript")
	for _, want := range []string{
		`<w:rFonts w:ascii="Calibri" w:hAnsi="Calibri"`,
		`<w:sz w:val="22"`,
		`<w:color w:val="000000"`,
		`<w:jc w:val="left"`,
		`<w:spacing w:after="0" w:line="360" w:lineRule="auto"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Manuscript lacks %s:\n%s", want, got)
		}
	}
	if got := addedStyle(t, doc, domain.StyleIDNoSpacing); !strings.Contains(got,
		`<w:spacing w:before="0" w:after="0" w:line="240" w:lineRule="auto"`) {
		t.Errorf("NoSpacing does not reset the spacing:\n%s", got)
	}
	// Values nobody set must keep coming from the file.
	if got := addedStyle(t, doc, "Bare"); strings.Contains(got, "<w:pPr") || strings.Contains(got, "<w:rPr") {
		t.Errorf("Bare sets properties:\n%s", got)
	}
}

func TestOpenedDocument_CustomDefaultStyle(t *testing.T) {
	noDefault := `<w:styles xmlns:w="` + wordNS + `"></w:styles>`
	for name, styles := range map[string]string{"file has a default": germanStyles, "file has none": noDefault} {
		t.Run(name, func(t *testing.T) {
			doc := openWithStyles(t, styles, "")
			custom := NewParagraphStyle("Body", "Body")
			for _, err := range []error{
				custom.SetIndentation(domain.Indentation{Left: 720}),
				custom.SetDefault(true),
				doc.StyleManager().AddStyle(custom),
			} {
				if err != nil {
					t.Fatalf("define style: %v", err)
				}
			}
			addStyled(t, doc, "Body", "text")
			if got := matches(pStyleRe, zipPart(t, saveBytes(t, doc), "word/document.xml")); got != "Body" {
				t.Errorf("paragraph styles = %q", got)
			}
			got := addedStyle(t, doc, "Body")
			if !strings.Contains(got, `w:left="720"`) {
				t.Errorf("indentation lost:\n%s", got)
			}
			// Another default would restyle the paragraphs already there.
			if strings.Contains(got, "w:default") {
				t.Errorf("added as the default style:\n%s", got)
			}
		})
	}
}

func TestListItems_StylesAssignedToOpenedDocument(t *testing.T) {
	replace := make(map[string]string)
	for _, name := range []string{"document.xml", "styles.xml"} {
		data, err := os.ReadFile("testdata/lists/" + name)
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		replace["word/"+name] = strings.ReplaceAll(string(data), `"Heading1"`, `"berschrift1"`)
	}
	doc, err := OpenDocumentFromBytes(listFixture(t, replace))
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	custom := NewParagraphStyle("Chapter", "Chapter")
	if err := custom.SetBasedOn(domain.StyleIDHeading1); err != nil {
		t.Fatalf("SetBasedOn: %v", err)
	}
	if err := doc.StyleManager().AddStyle(custom); err != nil {
		t.Fatalf("AddStyle: %v", err)
	}
	addStyled(t, doc, domain.StyleIDHeading1, "Heading three")
	addStyled(t, doc, "Chapter", "Heading four")
	addStyled(t, doc, domain.StyleIDTitle, "Title")
	addStyled(t, doc, "NotAStyle", "Unknown")

	want := append(append([]listRow(nil), fixtureRows...),
		listRow{"Heading three", "III.", 4, 0, true},
		listRow{"Heading four", "IV.", 4, 0, true})
	assertListRows(t, listRows(doc), want)

	reopened, err := OpenDocumentFromBytes(saveBytes(t, doc))
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	assertListRows(t, listRows(reopened), want)
}
