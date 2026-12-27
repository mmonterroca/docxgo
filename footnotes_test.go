// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	docxerrors "github.com/mmonterroca/docxgo/v2/pkg/errors"
	"github.com/mmonterroca/docxgo/v2/pkg/template"
)

const (
	footnotesPart     = "word/footnotes.xml"
	footnotesPartRels = "word/_rels/footnotes.xml.rels"
)

func packageParts(t *testing.T, data []byte) map[string]string {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("zip.NewReader: %v", err)
	}
	parts := make(map[string]string, len(zr.File))
	for _, f := range zr.File {
		if _, dup := parts[f.Name]; dup {
			t.Fatalf("%s is in the package twice", f.Name)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("open %s: %v", f.Name, err)
		}
		content, err := io.ReadAll(rc)
		_ = rc.Close()
		if err != nil {
			t.Fatalf("read %s: %v", f.Name, err)
		}
		parts[f.Name] = string(content)
	}
	return parts
}

func openParts(t *testing.T, parts map[string]string) domain.Document {
	t.Helper()
	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for name, content := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if _, err := io.WriteString(w, content); err != nil {
			t.Fatalf("write %s: %v", name, err)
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

func addText(t *testing.T, para domain.Paragraph, text string) domain.Run {
	t.Helper()
	run, err := para.AddRun()
	if err != nil {
		t.Fatalf("AddRun: %v", err)
	}
	if err := run.SetText(text); err != nil {
		t.Fatalf("SetText: %v", err)
	}
	return run
}

// addNote adds a footnote with one paragraph of text per argument.
func addNote(t *testing.T, para domain.Paragraph, texts ...string) domain.Footnote {
	t.Helper()
	note, err := para.AddFootnote()
	if err != nil {
		t.Fatalf("AddFootnote: %v", err)
	}
	for _, text := range texts {
		notePara, err := note.AddParagraph()
		if err != nil {
			t.Fatalf("Footnote.AddParagraph: %v", err)
		}
		addText(t, notePara, text)
	}
	return note
}

func repeatNote(t *testing.T, para domain.Paragraph, note domain.Footnote) {
	t.Helper()
	if err := para.AddFootnoteReference(note); err != nil {
		t.Fatalf("AddFootnoteReference: %v", err)
	}
}

var (
	betweenTagsRe = regexp.MustCompile(`>\n\s*<`)
	noteRe        = regexp.MustCompile(`(?s)<w:footnote ([^>]*)>(.*?)</w:footnote>`)
	noteIDRe      = regexp.MustCompile(`w:id="([^"]*)"`)
	noteTextRe    = regexp.MustCompile(`<w:t(?: [^>]*)?>([^<]*)</w:t>`)
	markRe        = regexp.MustCompile(`<w:footnoteReference [^>]*w:id="([^"]*)"`)
	repeatRe      = regexp.MustCompile(`(?s)NOTEREF (\S+)[^<]*</w:instrText>.*?<w:t>([^<]*)</w:t>`)
	bookmarkRe    = regexp.MustCompile(`<w:bookmarkStart [^>]*w:id="([^"]*)"`)
)

func compact(xml string) string {
	return betweenTagsRe.ReplaceAllString(xml, "><")
}

// notesByMark lists the text of the notes the way an application shows them:
// for each mark of document.xml, in order, the note with that ID. It fails if
// two notes share an ID, or if pairing them in ID order, as LibreOffice does,
// would give something else.
func notesByMark(t *testing.T, parts map[string]string) []string {
	t.Helper()
	texts := make(map[string]string)
	var ids []string
	for _, m := range noteRe.FindAllStringSubmatch(parts[footnotesPart], -1) {
		if strings.Contains(m[1], "eparator") {
			continue
		}
		id := noteIDRe.FindStringSubmatch(m[1])[1]
		if _, dup := texts[id]; dup {
			t.Fatalf("two footnotes have the ID %s", id)
		}
		var text strings.Builder
		for _, run := range noteTextRe.FindAllStringSubmatch(m[2], -1) {
			text.WriteString(run[1])
		}
		texts[id] = strings.TrimSpace(text.String())
		ids = append(ids, id)
	}

	var shown []string
	for i, m := range markRe.FindAllStringSubmatch(parts["word/document.xml"], -1) {
		text, ok := texts[m[1]]
		if !ok {
			t.Fatalf("mark %d points to footnote %s, which does not exist", i+1, m[1])
		}
		if i >= len(ids) || ids[i] != m[1] {
			t.Errorf("mark %d has the ID %s, but the notes are in the order %v", i+1, m[1], ids)
		}
		shown = append(shown, text)
	}
	return shown
}

// wantBookmarks checks how many bookmarks document.xml has, and that their IDs
// are unique.
func wantBookmarks(t *testing.T, parts map[string]string, want int) {
	t.Helper()
	ids := make(map[string]bool)
	marks := bookmarkRe.FindAllStringSubmatch(parts["word/document.xml"], -1)
	for _, m := range marks {
		if ids[m[1]] {
			t.Errorf("two bookmarks have the ID %s", m[1])
		}
		ids[m[1]] = true
	}
	if len(marks) != want {
		t.Errorf("got %d bookmarks, want %d", len(marks), want)
	}
}

func wantNotes(t *testing.T, parts map[string]string, want ...string) {
	t.Helper()
	if got := notesByMark(t, parts); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("footnotes = %q, want %q", got, want)
	}
}

// wantRepeats checks the numbers shown by the NOTEREF fields, and that each
// points to a bookmark that exists once.
func wantRepeats(t *testing.T, parts map[string]string, want ...string) {
	t.Helper()
	document := parts["word/document.xml"]
	var got []string
	for _, m := range repeatRe.FindAllStringSubmatch(document, -1) {
		if n := strings.Count(document, `w:name="`+m[1]+`"`); n != 1 {
			t.Errorf("bookmark %s appears %d times, want once", m[1], n)
		}
		got = append(got, m[2])
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("repeated marks show %q, want %q", got, want)
	}
}

func TestFootnote_XML(t *testing.T) {
	doc := NewDocument()
	para := addStyled(t, doc, "", "Text")
	note := addNote(t, para, "First")
	addText(t, para, " after")
	second, err := note.AddParagraph()
	if err != nil {
		t.Fatal(err)
	}
	if err := addText(t, second, "bold").SetBold(true); err != nil {
		t.Fatal(err)
	}
	if _, err := second.AddHyperlink("https://example.com/source", "link"); err != nil {
		t.Fatal(err)
	}
	if got := len(note.Paragraphs()); got != 2 {
		t.Errorf("Paragraphs() has %d paragraphs, want 2", got)
	}

	parts := packageParts(t, saveBytes(t, doc))
	const mark = `<w:rPr><w:rStyle w:val="FootnoteReference"></w:rStyle></w:rPr>`
	for _, tt := range []struct{ part, want string }{
		{"word/document.xml", `<w:t>Text</w:t></w:r><w:r>` + mark + `<w:footnoteReference w:id="1"></w:footnoteReference></w:r><w:r><w:rPr></w:rPr><w:t xml:space="preserve"> after</w:t>`},
		{footnotesPart, `<w:footnote w:type="separator" w:id="-1"><w:p><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"></w:spacing></w:pPr><w:r><w:separator></w:separator></w:r></w:p></w:footnote>`},
		{footnotesPart, `<w:footnote w:type="continuationSeparator" w:id="0">`},
		{footnotesPart, `<w:footnote w:id="1"><w:p><w:pPr><w:pStyle w:val="FootnoteText"></w:pStyle></w:pPr><w:r>` + mark +
			`<w:footnoteRef></w:footnoteRef></w:r><w:r><w:t xml:space="preserve"> </w:t></w:r><w:r><w:rPr></w:rPr><w:t>First</w:t></w:r></w:p>` +
			`<w:p><w:pPr><w:pStyle w:val="FootnoteText"></w:pStyle></w:pPr><w:r><w:rPr><w:b w:val="true"></w:b></w:rPr><w:t>bold</w:t></w:r><w:hyperlink r:id="rId1">`},
		{footnotesPartRels, `Target="https://example.com/source" TargetMode="External"`},
		{"word/_rels/document.xml.rels", `Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes" Target="footnotes.xml"`},
		{"[Content_Types].xml", `PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"`},
		{"word/settings.xml", `<w:characterSpacingControl w:val="doNotCompress"/><w:footnotePr><w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr><w:compat>`},
		{"word/styles.xml", `<w:style w:type="character" w:styleId="FootnoteReference"><w:name w:val="footnote reference"></w:name><w:basedOn w:val="DefaultParagraphFont"></w:basedOn><w:rPr><w:vertAlign w:val="superscript"></w:vertAlign></w:rPr></w:style>`},
		{"word/styles.xml", `<w:style w:type="paragraph" w:styleId="FootnoteText"><w:name w:val="footnote text"></w:name><w:basedOn w:val="Normal"></w:basedOn><w:rPr><w:sz w:val="20"></w:sz><w:szCs w:val="20"></w:szCs></w:rPr></w:style>`},
	} {
		if !strings.Contains(compact(parts[tt.part]), tt.want) {
			t.Errorf("%s does not contain\n%s\ngot\n%s", tt.part, tt.want, compact(parts[tt.part]))
		}
	}
	if strings.Contains(parts["word/_rels/document.xml.rels"], "example.com") {
		t.Error("the link of the note is in the relationships of document.xml")
	}
}

func TestFootnote_NoneLeavesNoTrace(t *testing.T) {
	doc := NewDocument()
	addStyled(t, doc, "", "Text")
	parts := packageParts(t, saveBytes(t, doc))
	for name, content := range parts {
		if strings.Contains(name, "footnotes") || strings.Contains(content, "footnotePr") ||
			strings.Contains(content, `styleId="Footnote`) || strings.Contains(content, "footnotes+xml") {
			t.Errorf("%s mentions footnotes in a document without any", name)
		}
	}
}

func TestFootnote_NumbersFollowDocumentOrder(t *testing.T) {
	doc := NewDocument()
	// The headings take bookmarks too: their IDs must not clash.
	first := addStyled(t, doc, domain.StyleIDHeading1, "First")
	second := addStyled(t, doc, domain.StyleIDHeading1, "Second")
	third := addStyled(t, doc, "", "Third")

	b := addNote(t, second, "B")
	c := addNote(t, third, "C")
	repeatNote(t, first, c) // before the note's own mark
	a := addNote(t, first, "A")
	repeatNote(t, third, b)
	repeatNote(t, third, a)
	repeatNote(t, third, b)

	data := saveBytes(t, doc)
	parts := packageParts(t, data)
	wantNotes(t, parts, "A", "B", "C")
	wantRepeats(t, parts, "3", "2", "1", "2")

	wantBookmarks(t, parts, 5) // two headings and three notes
	want := `<w:bookmarkStart w:id="4" w:name="_RefFootnote3"></w:bookmarkStart><w:r><w:rPr><w:rStyle w:val="FootnoteReference"></w:rStyle></w:rPr><w:footnoteReference w:id="3"></w:footnoteReference></w:r><w:bookmarkEnd w:id="4"></w:bookmarkEnd>`
	if !strings.Contains(compact(parts["word/document.xml"]), want) {
		t.Errorf("document.xml does not contain\n%s\ngot\n%s", want, compact(parts["word/document.xml"]))
	}

	if !bytes.Equal(data, saveBytes(t, doc)) {
		t.Error("saving twice gave different bytes")
	}
	wantNotes(t, packageParts(t, saveBytes(t, reopen(t, doc))), "A", "B", "C")
}

func TestFootnote_InTable(t *testing.T) {
	doc := NewDocument()
	addNote(t, addStyled(t, doc, "", "before"), "before")
	tbl, err := doc.AddTable(2, 2)
	if err != nil {
		t.Fatal(err)
	}
	after := addStyled(t, doc, "", "after")
	cellAt := func(tbl domain.Table, row, col int) domain.TableCell {
		r, err := tbl.Row(row)
		if err != nil {
			t.Fatal(err)
		}
		cell, err := r.Cell(col)
		if err != nil {
			t.Fatal(err)
		}
		return cell
	}
	fill := func(cell domain.TableCell, text string) {
		para, err := cell.AddParagraph()
		if err != nil {
			t.Fatal(err)
		}
		addText(t, para, text)
		addNote(t, para, text)
	}

	// Out of order on purpose, with a nested table and a row added later.
	addNote(t, after, "after")
	row, err := tbl.AddRow()
	if err != nil {
		t.Fatal(err)
	}
	cell, err := row.Cell(0)
	if err != nil {
		t.Fatal(err)
	}
	fill(cell, "added row")
	fill(cellAt(tbl, 1, 1), "cell 1,1")
	nested, err := cellAt(tbl, 0, 1).AddTable(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	fill(cellAt(nested, 0, 0), "nested")
	fill(cellAt(tbl, 0, 1), "cell 0,1")

	wantNotes(t, packageParts(t, saveBytes(t, doc)), "before", "cell 0,1", "nested", "cell 1,1", "added row", "after")
}

func TestFootnote_Image(t *testing.T) {
	doc := NewDocument()
	note := addNote(t, addStyled(t, doc, "", "text"), "logo")
	if _, err := note.Paragraphs()[0].AddImageFromBytes(encodeTestPNG(t), domain.ImageFormatPNG); err != nil {
		t.Fatal(err)
	}
	parts := packageParts(t, saveBytes(t, doc))
	m := regexp.MustCompile(`r:embed="([^"]*)"`).FindStringSubmatch(parts[footnotesPart])
	if m == nil {
		t.Fatalf("the note has no image:\n%s", parts[footnotesPart])
	}
	target := regexp.MustCompile(`Id="` + m[1] + `"[^>]*Target="([^"]*)"`).FindStringSubmatch(parts[footnotesPartRels])
	if target == nil || parts["word/"+target[1]] == "" {
		t.Errorf("the image of the note is not in the package:\n%s", parts[footnotesPartRels])
	}
}

func TestFootnote_NotAllowed(t *testing.T) {
	doc := NewDocument()
	note := addNote(t, addStyled(t, doc, "", "body"), "note")
	section, err := doc.DefaultSection()
	if err != nil {
		t.Fatal(err)
	}
	header, err := section.Header(domain.HeaderDefault)
	if err != nil {
		t.Fatal(err)
	}
	footer, err := section.Footer(domain.FooterDefault)
	if err != nil {
		t.Fatal(err)
	}
	headerPara, err := header.AddParagraph()
	if err != nil {
		t.Fatal(err)
	}
	footerTable, err := footer.AddTable(1, 1)
	if err != nil {
		t.Fatal(err)
	}
	row, err := footerTable.Row(0)
	if err != nil {
		t.Fatal(err)
	}
	cell, err := row.Cell(0)
	if err != nil {
		t.Fatal(err)
	}
	footerPara, err := cell.AddParagraph()
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		para domain.Paragraph
		want string
	}{
		{headerPara, "a footnote in a header is not supported"},
		{footerPara, "a footnote in a footer is not supported"},
		{note.Paragraphs()[0], "a footnote in another footnote is not supported"},
	} {
		_, err := tt.para.AddFootnote()
		for _, err := range []error{err, tt.para.AddFootnoteReference(note)} {
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error = %v, want %q", err, tt.want)
			}
			var docxErr *docxerrors.DocxError
			if !errors.As(err, &docxErr) || docxErr.Code != docxerrors.ErrCodeUnsupported {
				t.Errorf("error = %v, want code %v", err, docxerrors.ErrCodeUnsupported)
			}
		}
		for _, run := range tt.para.Runs() {
			if run.Text() == "" {
				t.Error("the paragraph kept a run after the error")
			}
		}
	}
}

func TestFootnoteReference_InvalidNote(t *testing.T) {
	other := addNote(t, addStyled(t, NewDocument(), "", "other"), "other")
	para := addStyled(t, NewDocument(), "", "text")
	for name, note := range map[string]domain.Footnote{
		"nil":              nil,
		"another document": other,
		"another type":     struct{ domain.Footnote }{other},
	} {
		if err := para.AddFootnoteReference(note); err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if got := len(para.Runs()); got != 1 {
		t.Errorf("the paragraph has %d runs, want 1", got)
	}
}

func TestFootnote_MarkRunTakesNoContent(t *testing.T) {
	doc := NewDocument()
	para := addStyled(t, doc, "", "text")
	addNote(t, para, "note")
	mark := para.Runs()[1]
	for name, err := range map[string]error{
		"SetText":  mark.SetText("x"),
		"AddText":  mark.AddText("x"),
		"AddBreak": mark.AddBreak(domain.BreakTypeLine),
		"AddField": mark.AddField(NewPageNumberField()),
	} {
		if err == nil {
			t.Errorf("%s: no error", name)
		}
	}
	if err := mark.SetText(""); err != nil {
		t.Errorf("SetText with nothing to write: %v", err)
	}
	if err := mark.SetBold(true); err != nil {
		t.Errorf("SetBold: %v", err)
	}
	want := `<w:rStyle w:val="FootnoteReference"></w:rStyle><w:b w:val="true"></w:b></w:rPr><w:footnoteReference`
	if got := compact(documentXML(t, doc)); !strings.Contains(got, want) {
		t.Errorf("document.xml does not contain %s\ngot %s", want, got)
	}
}

func TestFootnote_RemovedMarks(t *testing.T) {
	doc := NewDocument()
	first := addStyled(t, doc, "", "first")
	second := addStyled(t, doc, "", "second")
	third := addStyled(t, doc, "", "third")
	a := addNote(t, first, "A")
	addNote(t, second, "B")
	repeatNote(t, third, a)
	repeatNote(t, third, a)

	// Without its first mark, the note moves to the next one.
	if err := first.RemoveRun(1); err != nil {
		t.Fatal(err)
	}
	parts := packageParts(t, saveBytes(t, doc))
	wantNotes(t, parts, "B", "A")
	wantRepeats(t, parts, "2")

	// Without any mark, it is not written.
	third.ClearRuns()
	parts = packageParts(t, saveBytes(t, doc))
	wantNotes(t, parts, "B")
	wantRepeats(t, parts)
	if strings.Contains(parts[footnotesPart], ">A<") {
		t.Error("a note without marks was written")
	}

	// The part stays valid when the last note goes.
	second.ClearRuns()
	parts = packageParts(t, saveBytes(t, doc))
	wantNotes(t, parts)
	if !strings.Contains(parts["word/_rels/document.xml.rels"], "footnotes.xml") || parts[footnotesPart] == "" {
		t.Error("the relationship and the part do not match")
	}
}

func TestFootnote_Empty(t *testing.T) {
	doc := NewDocument()
	addNote(t, addStyled(t, doc, "", "text"))
	want := `<w:footnote w:id="1"><w:p><w:pPr><w:pStyle w:val="FootnoteText"></w:pStyle></w:pPr><w:r><w:rPr><w:rStyle w:val="FootnoteReference"></w:rStyle></w:rPr><w:footnoteRef>`
	if got := compact(packageParts(t, saveBytes(t, doc))[footnotesPart]); !strings.Contains(got, want) {
		t.Errorf("footnotes.xml does not contain %s\ngot %s", want, got)
	}
}

type callerMarkStyle struct{ domain.Style }

func (callerMarkStyle) ID() string   { return domain.StyleIDFootnoteReference }
func (callerMarkStyle) Name() string { return "footnote reference" }

func TestFootnote_KeepsCallerStyle(t *testing.T) {
	doc := NewDocument()
	strong, err := doc.StyleManager().GetStyle(domain.StyleIDStrong)
	if err != nil {
		t.Fatal(err)
	}
	if err := doc.StyleManager().AddStyle(callerMarkStyle{strong}); err != nil {
		t.Fatal(err)
	}
	addNote(t, addStyled(t, doc, "", "text"), "note")
	styles := compact(packageParts(t, saveBytes(t, doc))["word/styles.xml"])
	if strings.Count(styles, `w:styleId="FootnoteReference"`) != 1 || strings.Contains(styles, `<w:vertAlign`) {
		t.Error("the caller's FootnoteReference style was replaced")
	}
}

const (
	wordBody = `<w:p><w:r><w:t>one</w:t></w:r><w:r><w:rPr><w:rStyle w:val="Refdenotaalpie"/></w:rPr><w:footnoteReference w:id="1"/></w:r></w:p>` +
		`<w:p><w:r><w:t>two</w:t></w:r><w:bookmarkStart w:id="7" w:name="_Ref100"/><w:r><w:rPr><w:rStyle w:val="Refdenotaalpie"/></w:rPr><w:footnoteReference w:id="2"/></w:r><w:bookmarkEnd w:id="7"/></w:p>` +
		`<w:p><w:r><w:t xml:space="preserve">see </w:t></w:r><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve"> NOTEREF _Ref100 \f \h </w:instrText></w:r><w:r></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:rPr><w:rStyle w:val="Refdenotaalpie"/></w:rPr><w:t>2</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`

	wordNotes = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<w:footnotes xmlns:w="` + wordNS + `" xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
		`<w:footnote w:type="separator" w:id="-1"><w:p><w:r><w:separator/></w:r></w:p></w:footnote>` +
		`<w:footnote w:type="continuationSeparator" w:id="0"><w:p><w:r><w:continuationSeparator/></w:r></w:p></w:footnote>` +
		`<w:footnote w:id="1"><w:p w14:paraId="1" xmlns:w14="urn:x"><w:r><w:footnoteRef/></w:r><w:r><w:t xml:space="preserve"> N1</w:t></w:r></w:p></w:footnote>` +
		`<w:footnote w:id="2"><w:p><w:r><w:footnoteRef/></w:r><w:hyperlink r:id="rId3"><w:r><w:t>N2</w:t></w:r></w:hyperlink></w:p></w:footnote>` +
		`</w:footnotes>`

	wordNotesRels = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n" +
		`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId3" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" Target="https://example.com/n2" TargetMode="External"/></Relationships>`

	// A Word in Spanish has its own IDs for the two styles.
	wordStyles = `<w:styles xmlns:w="` + wordNS + `"><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/></w:style>` +
		`<w:style w:type="paragraph" w:styleId="Textonotapie"><w:name w:val="footnote text"/></w:style>` +
		`<w:style w:type="character" w:styleId="Refdenotaalpie"><w:name w:val="footnote reference"/><w:rPr><w:vertAlign w:val="superscript"/></w:rPr></w:style></w:styles>`
)

// wordParts returns the parts of a document with two footnotes, laid out the
// way Word writes them.
func wordParts(t *testing.T) map[string]string {
	t.Helper()
	base := NewDocument()
	addStyled(t, base, "", "BODY")
	parts := packageParts(t, saveBytes(t, base))
	parts["word/document.xml"] = `<w:document xmlns:w="` + wordNS + `"><w:body>` + wordBody +
		`<w:sectPr><w:pgSz w:w="12240" w:h="15840"/></w:sectPr></w:body></w:document>`
	parts["word/styles.xml"] = wordStyles
	parts["word/settings.xml"] = `<w:settings xmlns:w="` + wordNS + `"><w:zoom w:percent="100"/><w:footnotePr><w:footnote w:id="-1"/><w:footnote w:id="0"/></w:footnotePr><w:compat/></w:settings>`
	parts[footnotesPart] = wordNotes
	parts[footnotesPartRels] = wordNotesRels
	parts["word/_rels/document.xml.rels"] = strings.Replace(parts["word/_rels/document.xml.rels"], "</Relationships>",
		`<Relationship Id="rId90" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/footnotes" Target="footnotes.xml"/></Relationships>`, 1)
	parts["[Content_Types].xml"] = strings.Replace(parts["[Content_Types].xml"], "</Types>",
		`<Override PartName="/word/footnotes.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.footnotes+xml"/></Types>`, 1)
	return parts
}

func TestOpenedFootnotes_SavedAsTheyWere(t *testing.T) {
	source := wordParts(t)
	doc := openParts(t, source)
	saved := packageParts(t, saveBytes(t, doc))
	for _, name := range []string{"word/document.xml", footnotesPart, footnotesPartRels, "word/settings.xml", "word/styles.xml", "[Content_Types].xml"} {
		if saved[name] != source[name] {
			t.Errorf("%s changed:\n%s", name, saved[name])
		}
	}
}

func TestOpenedFootnotes_EditedParagraphsKeepTheirMarks(t *testing.T) {
	source := wordParts(t)
	doc := openParts(t, source)
	if got := doc.Paragraphs()[2].Text(); got != "see " {
		t.Errorf("Text() = %q: a note mark is not text", got)
	}
	for _, para := range doc.Paragraphs() {
		addText(t, para, "!")
	}
	saved := packageParts(t, saveBytes(t, doc))
	wantNotes(t, saved, "N1", "N2")
	wantRepeats(t, saved, "2")
	if saved[footnotesPart] != wordNotes || saved[footnotesPartRels] != wordNotesRels {
		t.Error("the footnotes part changed")
	}
	document := compact(saved["word/document.xml"])
	for _, want := range []string{
		`<w:t>one</w:t></w:r><w:r><w:rPr><w:rStyle w:val="Refdenotaalpie"></w:rStyle></w:rPr><w:footnoteReference w:id="1"></w:footnoteReference></w:r><w:r><w:rPr></w:rPr><w:t>!</w:t>`,
		`<w:bookmarkStart w:id="7" w:name="_Ref100"></w:bookmarkStart><w:r><w:rPr><w:rStyle w:val="Refdenotaalpie"></w:rStyle></w:rPr><w:footnoteReference w:id="2">`,
		`<w:r><w:rPr><w:rStyle w:val="Refdenotaalpie"></w:rStyle></w:rPr><w:t>2</w:t></w:r><w:r><w:fldChar w:fldCharType="end">`,
	} {
		if !strings.Contains(document, want) {
			t.Errorf("document.xml does not contain\n%s\ngot\n%s", want, document)
		}
	}
}

func TestOpenedFootnotes_AddAfter(t *testing.T) {
	doc := openParts(t, wordParts(t))
	para := addStyled(t, doc, "", "three")
	note := addNote(t, para, "N3")
	repeatNote(t, para, note)
	notePara := note.Paragraphs()[0]
	if _, err := notePara.AddHyperlink("https://example.com/n3", "link"); err != nil {
		t.Fatal(err)
	}

	data := saveBytes(t, doc)
	saved := packageParts(t, data)
	wantNotes(t, saved, "N1", "N2", "N3link")
	wantRepeats(t, saved, "2", "3")
	wantBookmarks(t, saved, 2)
	existing := strings.TrimSuffix(wordNotes, "</w:footnotes>")
	if !strings.HasPrefix(saved[footnotesPart], existing) {
		t.Errorf("the notes that were in the file changed:\n%s", saved[footnotesPart])
	}
	for _, want := range []string{"https://example.com/n2", "https://example.com/n3"} {
		if !strings.Contains(saved[footnotesPartRels], want) {
			t.Errorf("%s is missing from the relationships of the part", want)
		}
	}
	added := saved[footnotesPart][len(existing):]
	if !strings.Contains(added, `w:val="Textonotapie"`) || !strings.Contains(added, `w:val="Refdenotaalpie"`) {
		t.Errorf("the new note does not use the file's styles:\n%s", added)
	}
	if saved["word/styles.xml"] != wordStyles {
		t.Error("styles were added to a file that already had them")
	}
	if n := strings.Count(saved["word/_rels/document.xml.rels"], "/footnotes\""); n != 1 {
		t.Errorf("document.xml has %d relationships to the footnotes, want 1", n)
	}
	if !bytes.Equal(data, saveBytes(t, doc)) {
		t.Error("saving twice gave different bytes")
	}
}

func TestOpenedFootnotes_AddInTable(t *testing.T) {
	// The nested table is kept without being read, and so is its bookmark.
	const table = `<w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid>` +
		`<w:tr><w:tc><w:p><w:r><w:t>cell</w:t></w:r></w:p></w:tc></w:tr>` +
		`<w:tr><w:tc><w:tbl><w:tblPr/><w:tblGrid><w:gridCol w:w="100"/></w:tblGrid><w:tr><w:tc>` +
		`<w:p><w:bookmarkStart w:id="8" w:name="nested"/><w:bookmarkEnd w:id="8"/></w:p></w:tc></w:tr></w:tbl><w:p/></w:tc></w:tr></w:tbl>`
	parts := wordParts(t)
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `</w:p><w:p>`, `</w:p>`+table+`<w:p>`, 1)

	doc := openParts(t, parts)
	row, err := doc.Tables()[0].Row(0)
	if err != nil {
		t.Fatal(err)
	}
	cell, err := row.Cell(0)
	if err != nil {
		t.Fatal(err)
	}
	para := cell.Paragraphs()[0]
	repeatNote(t, para, addNote(t, para, "cell"))

	saved := packageParts(t, saveBytes(t, doc))
	wantNotes(t, saved, "N1", "cell", "N2")
	wantRepeats(t, saved, "2", "3")
	wantBookmarks(t, saved, 3)
}

func TestOpenedFootnotes_AddBefore(t *testing.T) {
	doc := openParts(t, wordParts(t))
	first := doc.Paragraphs()[0]
	// The new mark goes after the one of N1 and before the one of N2.
	addNote(t, first, "new")

	for i := 0; i < 2; i++ {
		saved := packageParts(t, saveBytes(t, doc))
		wantNotes(t, saved, "N1", "new", "N2")
		// The number of the field that was in the file moves with its note.
		wantRepeats(t, saved, "3")
	}

	// And once more on the result, which has the new note as part of the file.
	again := reopen(t, doc)
	addNote(t, again.Paragraphs()[0], "newer")
	wantNotes(t, packageParts(t, saveBytes(t, again)), "N1", "new", "newer", "N2")
}

func TestOpenedFootnotes_UnmarkedAndCustomMarks(t *testing.T) {
	parts := wordParts(t)
	// N1 has a mark of its own, which takes no number, and N0 has no mark.
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"],
		`<w:footnoteReference w:id="1"/>`, `<w:footnoteReference w:customMarkFollows="1" w:id="5"/><w:t>*</w:t>`, 1)
	parts[footnotesPart] = strings.Replace(parts[footnotesPart], `<w:footnote w:id="1">`,
		`<w:footnote w:id="1"><w:p/></w:footnote><w:footnote w:id="5">`, 1)
	doc := openParts(t, parts)
	addNote(t, doc.Paragraphs()[0], "new")

	saved := packageParts(t, saveBytes(t, doc))
	wantRepeats(t, saved, "2")
	if want := `<w:footnoteReference w:customMarkFollows="1" w:id="1"></w:footnoteReference><w:t>*</w:t>`; !strings.Contains(compact(saved["word/document.xml"]), want) {
		t.Errorf("document.xml does not contain %s\ngot %s", want, compact(saved["word/document.xml"]))
	}
	if !strings.Contains(saved[footnotesPart], `<w:footnote w:id="4"><w:p/></w:footnote>`) {
		t.Errorf("the note without a mark is not after the others:\n%s", saved[footnotesPart])
	}
}

func TestOpenedFootnotes_CustomNumbering(t *testing.T) {
	parts := wordParts(t)
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:sectPr>`,
		`<w:sectPr><w:footnotePr><w:numFmt w:val="lowerRoman"/></w:footnotePr>`, 1)
	doc := openParts(t, parts)
	para := addStyled(t, doc, "", "three")
	repeatNote(t, para, addNote(t, para, "N3"))
	document := packageParts(t, saveBytes(t, doc))["word/document.xml"]
	if n := strings.Count(document, `w:dirty="true"`); n != 1 {
		t.Errorf("%d fields are marked to be updated, want the new one", n)
	}
}

func TestOpenedDocument_FirstFootnote(t *testing.T) {
	for name, settings := range map[string]string{
		"before compat":     `<w:settings xmlns:w="` + wordNS + `"><w:zoom w:percent="100"/>%s<w:compat/><w:rsids/></w:settings>`,
		"before extensions": `<w:settings xmlns:w="` + wordNS + `" xmlns:x="urn:x"><w:zoom w:percent="100"/>%s<x:docId/></w:settings>`,
		"at the end":        `<w:settings xmlns:w="` + wordNS + `"><w:zoom w:percent="100"/>%s</w:settings>`,
		"another prefix":    `<settings xmlns="` + wordNS + `"><zoom/>%s<compat/></settings>`,
	} {
		t.Run(name, func(t *testing.T) {
			base := NewDocument()
			addStyled(t, base, "", "text")
			parts := packageParts(t, saveBytes(t, base))
			parts["word/styles.xml"] = strings.Split(wordStyles, `<w:style w:type="paragraph" w:styleId="T`)[0] + `</w:styles>`
			parts["word/settings.xml"] = fmt.Sprintf(settings, "")
			doc := openParts(t, parts)
			addNote(t, doc.Paragraphs()[0], "note")

			saved := packageParts(t, saveBytes(t, doc))
			wantNotes(t, saved, "note")
			at := strings.Index(settings, "%s")
			rest := strings.TrimPrefix(saved["word/settings.xml"], settings[:at])
			if !strings.HasSuffix(rest, settings[at+2:]) || !strings.Contains(strings.TrimSuffix(rest, settings[at+2:]), `footnotePr>`) {
				t.Errorf("w:footnotePr is not where it goes:\n%s", saved["word/settings.xml"])
			}
			for _, want := range []string{`w:styleId="FootnoteText"`, `w:styleId="FootnoteReference"`} {
				if !strings.Contains(saved["word/styles.xml"], want) {
					t.Errorf("styles.xml does not define %s", want)
				}
			}
			if !strings.Contains(saved["[Content_Types].xml"], "/word/footnotes.xml") ||
				!strings.Contains(saved["word/_rels/document.xml.rels"], "footnotes.xml") {
				t.Error("the part is not declared in the package")
			}
		})
	}
}

func TestOpenedFootnotes_UnreadablePart(t *testing.T) {
	parts := wordParts(t)
	parts[footnotesPart] = `<w:footnotes xmlns:w="` + wordNS + `"><w:footnote`
	doc := openParts(t, parts)
	para := doc.Paragraphs()[0]
	runs := len(para.Runs())
	if _, err := para.AddFootnote(); err == nil {
		t.Fatal("AddFootnote on a part that cannot be extended: no error")
	}
	if len(para.Runs()) != runs {
		t.Error("the paragraph kept a run after the error")
	}
	if saved := packageParts(t, saveBytes(t, doc)); saved[footnotesPart] != parts[footnotesPart] {
		t.Error("the part changed")
	}
}

func TestOpenedFootnotes_WordFile(t *testing.T) {
	doc, err := OpenDocument("internal/reader/testdata/word/issue-116-input.docx")
	if err != nil {
		t.Fatal(err)
	}
	addNote(t, addStyled(t, doc, "", "text"), "note")
	saved := packageParts(t, saveBytes(t, doc))
	wantNotes(t, saved, "note")
	wantNotes(t, packageParts(t, saveBytes(t, reopen(t, doc))), "note")
}

func TestOpenedEndnotes_EditedParagraphKeepsItsMark(t *testing.T) {
	parts := wordParts(t)
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:t>one</w:t>`, `<w:t>o</w:t><w:endnoteReference w:id="1"/><w:t>ne</w:t>`, 1)
	doc := openParts(t, parts)
	addText(t, doc.Paragraphs()[0], "!")
	want := `<w:t>o</w:t></w:r><w:r><w:rPr></w:rPr><w:endnoteReference w:id="1"></w:endnoteReference></w:r><w:r><w:rPr></w:rPr><w:t>ne</w:t></w:r>`
	if got := compact(documentXML(t, doc)); !strings.Contains(got, want) {
		t.Errorf("document.xml does not contain %s\ngot %s", want, got)
	}
}

func TestFootnote_TemplateKeepsMarks(t *testing.T) {
	doc := NewDocument()
	para := addStyled(t, doc, "", "Dear {{na")
	addText(t, para, "me}}")
	addNote(t, para, "note")
	addText(t, para, ", total ")
	addText(t, para, "{{total}}")
	if err := template.MergeTemplate(doc, template.MergeData{"name": "Ana", "total": "5"}); err != nil {
		t.Fatal(err)
	}
	if _, err := template.ReplaceText(doc, "total", "sum"); err != nil {
		t.Fatal(err)
	}
	if got := para.Text(); got != "Dear Ana, sum 5" {
		t.Errorf("Text() = %q", got)
	}
	parts := packageParts(t, saveBytes(t, doc))
	wantNotes(t, parts, "note")
	if want := `Dear Ana</w:t></w:r><w:r><w:rPr><w:rStyle w:val="FootnoteReference">`; !strings.Contains(compact(parts["word/document.xml"]), want) {
		t.Errorf("the mark moved:\n%s", compact(parts["word/document.xml"]))
	}
}
