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
	"github.com/mmonterroca/docxgo/v2/themes"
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
		{"word/styles.xml", `<w:style w:type="paragraph" w:styleId="FootnoteText"><w:name w:val="footnote text"></w:name><w:basedOn w:val="Normal"></w:basedOn><w:pPr><w:spacing w:after="0" w:line="240" w:lineRule="auto"></w:spacing></w:pPr><w:rPr><w:sz w:val="20"></w:sz><w:szCs w:val="20"></w:szCs></w:rPr></w:style>`},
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

// The styles are created with the first footnote, and changed through
// GetStyle: AddStyle does not take a built-in ID.
func TestFootnote_ChangeStyles(t *testing.T) {
	doc := NewDocument()
	if err := themes.Corporate.ApplyTo(doc); err != nil {
		t.Fatal(err)
	}
	addNote(t, addStyled(t, doc, "", "text"), "note")
	const text = `w:styleId="FootnoteText"><w:name w:val="footnote text"></w:name><w:basedOn w:val="Normal"></w:basedOn><w:pPr><w:spacing w:after="%s" w:line="240" w:lineRule="auto">`
	styles := compact(packageParts(t, saveBytes(t, doc))["word/styles.xml"])
	if want := fmt.Sprintf(text, "0"); !strings.Contains(styles, want) {
		t.Errorf("the notes take the spacing of Normal; styles.xml does not contain %s", want)
	}

	style, err := doc.StyleManager().GetStyle(domain.StyleIDFootnoteText)
	if err != nil {
		t.Fatal(err)
	}
	if err := style.(domain.ParagraphStyle).SetSpacingAfter(60); err != nil {
		t.Fatal(err)
	}
	if style, err = doc.StyleManager().GetStyle(domain.StyleIDFootnoteReference); err != nil {
		t.Fatal(err)
	}
	if err := style.(domain.CharacterStyle).SetColor(domain.ColorRed); err != nil {
		t.Fatal(err)
	}
	styles = compact(packageParts(t, saveBytes(t, doc))["word/styles.xml"])
	for _, want := range []string{
		fmt.Sprintf(text, "60"),
		`<w:color w:val="FF0000"></w:color><w:vertAlign w:val="superscript">`,
	} {
		if !strings.Contains(styles, want) {
			t.Errorf("styles.xml does not contain %s", want)
		}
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
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `</w:body>`,
		`<w:p><w:r><w:t>symbol</w:t></w:r><w:r><w:footnoteReference w:customMarkFollows="1" w:id="6"/><w:sym w:font="Symbol" w:char="F02A"/></w:r></w:p></w:body>`, 1)
	parts[footnotesPart] = strings.Replace(parts[footnotesPart], `</w:footnotes>`, `<w:footnote w:id="6"><w:p/></w:footnote></w:footnotes>`, 1)
	doc := openParts(t, parts)
	addNote(t, doc.Paragraphs()[0], "new")
	addText(t, doc.Paragraphs()[3], "!")

	saved := packageParts(t, saveBytes(t, doc))
	if want := `<w:footnoteReference w:customMarkFollows="1" w:id="4"></w:footnoteReference><w:sym w:font="Symbol" w:char="F02A"></w:sym></w:r>`; !strings.Contains(compact(saved["word/document.xml"]), want) {
		t.Errorf("document.xml does not contain %s\ngot %s", want, compact(saved["word/document.xml"]))
	}
	wantRepeats(t, saved, "2")
	if want := `<w:footnoteReference w:customMarkFollows="1" w:id="1"></w:footnoteReference><w:t>*</w:t>`; !strings.Contains(compact(saved["word/document.xml"]), want) {
		t.Errorf("document.xml does not contain %s\ngot %s", want, compact(saved["word/document.xml"]))
	}
	if !strings.Contains(saved[footnotesPart], `<w:footnote w:id="5"><w:p/></w:footnote>`) {
		t.Errorf("the note without a mark is not after the others:\n%s", saved[footnotesPart])
	}
}

// NOTEREF fields can point to a mark of its own too.
func TestOpenedFootnotes_BookmarkAroundCustomMark(t *testing.T) {
	for _, mark := range []string{`<w:t>*</w:t>`, `<w:sym w:font="Symbol" w:char="F02A"/>`} {
		parts := wordParts(t)
		parts["word/document.xml"] = strings.NewReplacer(
			`<w:footnoteReference w:id="2"/>`, `<w:footnoteReference w:customMarkFollows="1" w:id="2"/>`+mark,
			`<w:t>2</w:t>`, `<w:t>*</w:t>`,
		).Replace(parts["word/document.xml"])
		doc := openParts(t, parts)
		addNote(t, doc.Paragraphs()[0], "new")
		for _, para := range doc.Paragraphs() {
			addText(t, para, "!")
		}
		saved := packageParts(t, saveBytes(t, doc))
		wantRepeats(t, saved, "*")
		want := regexp.MustCompile(`<w:bookmarkStart w:id="7" w:name="_Ref100"></w:bookmarkStart><w:r>.{0,99}<w:footnoteReference w:customMarkFollows="1" w:id="3"></w:footnoteReference><w:(t|sym)[^/]*</w:(t|sym)></w:r><w:bookmarkEnd w:id="7">`)
		if got := compact(saved["word/document.xml"]); !want.MatchString(got) {
			t.Errorf("the bookmark is not around the mark %s:\n%s", mark, got)
		}
	}
}

func TestOpenedFootnotes_CustomNumbering(t *testing.T) {
	for name, change := range map[string]struct{ part, old, new string }{
		"section":  {"word/document.xml", `<w:sectPr>`, `<w:sectPr><w:footnotePr><w:numFmt w:val="lowerRoman"/></w:footnotePr>`},
		"settings": {"word/settings.xml", `<w:footnotePr>`, `<w:footnotePr><w:numStart w:val="5"/>`},
	} {
		t.Run(name, func(t *testing.T) {
			parts := wordParts(t)
			parts[change.part] = strings.Replace(parts[change.part], change.old, change.new, 1)
			doc := openParts(t, parts)
			para := addStyled(t, doc, "", "three")
			repeatNote(t, para, addNote(t, para, "N3"))
			saved := packageParts(t, saveBytes(t, doc))
			if n := strings.Count(saved["word/document.xml"], `w:dirty="true"`); n != 1 {
				t.Errorf("%d fields are marked to be updated, want the new one", n)
			}
			wantRepeats(t, saved, "2", "3")

			// A note before N2 changes the number of the field of the file,
			// and only the application knows how to write it.
			addNote(t, doc.Paragraphs()[0], "new")
			saved = packageParts(t, saveBytes(t, doc))
			if n := strings.Count(saved["word/document.xml"], `w:dirty="true"`); n != 2 {
				t.Errorf("%d fields are marked to be updated, want both", n)
			}
			wantRepeats(t, saved, "2", "4")
		})
	}
}

// wordField returns a paragraph with a complex field.
func wordField(instruction, result string) string {
	return `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText xml:space="preserve">` + instruction +
		`</w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>` + result +
		`</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r></w:p>`
}

func TestOpenedFootnotes_FieldsOfTheFile(t *testing.T) {
	const dirty = `<w:fldChar w:fldCharType="begin" w:dirty="true"/>`
	for _, tt := range []struct {
		name, instruction, result string
		moved                     string // result once the note goes from 2 to 3
		dirty                     bool
	}{
		{"plain", ` NOTEREF _Ref100 \h `, "2", "3", false},
		{"merge format", ` NOTEREF _Ref100 \h  \* MERGEFORMAT `, "2", "3", false},
		{"quoted", ` NOTEREF "_Ref100" \h `, "2", "3", false},
		{"position", ` NOTEREF _Ref100 \p \h `, "2 above", "2 above", true},
		{"roman", ` NOTEREF _Ref100 \* ROMAN `, "II", "II", true},
		{"stale", ` NOTEREF _Ref100 `, "Error", "Error", true},
		{"unknown bookmark", ` NOTEREF _Gone `, "2", "2", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			parts := wordParts(t)
			field := wordField(tt.instruction, tt.result)
			parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:sectPr>`, field+`<w:sectPr>`, 1)

			// A note after every other changes no number.
			doc := openParts(t, parts)
			addNote(t, addStyled(t, doc, "", "last"), "last")
			if got := documentXML(t, doc); !strings.Contains(got, field) {
				t.Errorf("a field whose number is the same changed:\n%s", got)
			}

			want := strings.Replace(field, `<w:t>`+tt.result+`<`, `<w:t>`+tt.moved+`<`, 1)
			if tt.dirty {
				want = strings.Replace(want, `<w:fldChar w:fldCharType="begin"/>`, dirty, 1)
			}
			addNote(t, doc.Paragraphs()[0], "new")
			if got := documentXML(t, doc); !strings.Contains(got, want) {
				t.Errorf("document.xml does not contain\n%s\ngot\n%s", want, got)
			}

			// Editing the paragraph of the field does not lose any of it.
			addText(t, doc.Paragraphs()[3], "!")
			got := documentXML(t, doc)
			shown := 1
			if tt.moved == "3" {
				shown = 2 // the field in the document of wordParts too
			}
			if strings.Count(got, `<w:t>`+tt.moved+`</w:t>`) != shown {
				t.Errorf("after editing its paragraph the field does not show %q:\n%s", tt.moved, got)
			}
			if strings.Contains(got, `w:dirty="true"`) != tt.dirty {
				t.Errorf("after editing its paragraph, marked to be updated = %v, want %v", !tt.dirty, tt.dirty)
			}

			// The mark stays when the result is opened and edited.
			again := reopen(t, doc)
			addText(t, again.Paragraphs()[3], "!")
			if strings.Contains(documentXML(t, again), `w:dirty="true"`) != tt.dirty {
				t.Errorf("after opening the result again, marked to be updated = %v, want %v", !tt.dirty, tt.dirty)
			}
		})
	}
}

func TestOpenedFootnotes_SimpleFieldMarkedForUpdate(t *testing.T) {
	const field = `<w:p><w:fldSimple w:instr=" NOTEREF _Ref100 \p "%s><w:r><w:t>2 above</w:t></w:r></w:fldSimple></w:p>`
	for before, after := range map[string]string{"": ` w:dirty="true"`, ` w:dirty="0"`: ` w:dirty="true"`} {
		parts := wordParts(t)
		parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:sectPr>`, fmt.Sprintf(field, before)+`<w:sectPr>`, 1)
		doc := openParts(t, parts)
		addNote(t, doc.Paragraphs()[0], "new")
		if got, want := documentXML(t, doc), fmt.Sprintf(field, after); !strings.Contains(got, want) {
			t.Errorf("document.xml does not contain\n%s\ngot\n%s", want, got)
		}
	}
}

// wordPartsWithFields returns the parts of a document that has NOTEREF fields
// to its second note in every part that can hold them.
func wordPartsWithFields(t *testing.T) (parts map[string]string, content string) {
	t.Helper()
	const (
		relType     = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"
		contentType = "application/vnd.openxmlformats-officedocument.wordprocessingml."
	)
	parts = wordParts(t)
	content = wordField(` NOTEREF _Ref100 \h `, "2") + wordField(` NOTEREF _Ref100 \* ROMAN `, "II")
	var rels, types string
	for name, part := range map[string]struct{ kind, root, open, close string }{
		"header1":  {"header", "hdr", "", ""},
		"footer1":  {"footer", "ftr", "", ""},
		"endnotes": {"endnotes", "endnotes", `<w:endnote w:id="1">`, `</w:endnote>`},
		"comments": {"comments", "comments", `<w:comment w:id="0" w:author="A">`, `</w:comment>`},
	} {
		parts["word/"+name+".xml"] = `<w:` + part.root + ` xmlns:w="` + wordNS + `">` + part.open + content + part.close + `</w:` + part.root + `>`
		rels += `<Relationship Id="x` + name + `" Type="` + relType + part.kind + `" Target="` + name + `.xml"/>`
		types += `<Override PartName="/word/` + name + `.xml" ContentType="` + contentType + part.kind + `+xml"/>`
	}
	for name, edit := range map[string][2]string{
		"word/_rels/document.xml.rels": {`</Relationships>`, rels + `</Relationships>`},
		"[Content_Types].xml":          {`</Types>`, types + `</Types>`},
		footnotesPart:                  {`</w:p></w:footnote></w:footnotes>`, `</w:p>` + content + `</w:footnote></w:footnotes>`},
		"word/document.xml": {`<w:sectPr>`, `<w:sectPr xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships">` +
			`<w:headerReference w:type="default" r:id="xheader1"/><w:footerReference w:type="default" r:id="xfooter1"/>`},
	} {
		if strings.Count(parts[name], edit[0]) != 1 {
			t.Fatalf("%s does not have %s once", name, edit[0])
		}
		parts[name] = strings.Replace(parts[name], edit[0], edit[1], 1)
	}
	return parts, content
}

func TestOpenedFootnotes_FieldsInOtherParts(t *testing.T) {
	names := []string{footnotesPart, "word/endnotes.xml", "word/comments.xml", "word/header1.xml", "word/footer1.xml"}
	parts, content := wordPartsWithFields(t)
	doc := openParts(t, parts)

	// A note after every other changes no number.
	addNote(t, addStyled(t, doc, "", "last"), "last")
	saved := packageParts(t, saveBytes(t, doc))
	for _, name := range names {
		if name != footnotesPart && saved[name] != parts[name] {
			t.Errorf("%s changed and its numbers did not:\n%s", name, saved[name])
		}
	}
	if !strings.Contains(saved[footnotesPart], content) {
		t.Errorf("fields whose number is the same changed:\n%s", saved[footnotesPart])
	}

	// Each save starts from the file, not from the save before it.
	for _, number := range []string{"3", "4"} {
		addNote(t, doc.Paragraphs()[0], "new")
		want := wordField(` NOTEREF _Ref100 \h `, number) +
			strings.Replace(wordField(` NOTEREF _Ref100 \* ROMAN `, "II"), `"begin"/>`, `"begin" w:dirty="true"/>`, 1)
		saved = packageParts(t, saveBytes(t, doc))
		for _, name := range names {
			if strings.Count(saved[name], want) != 1 {
				t.Errorf("%s does not contain\n%s\ngot\n%s", name, want, saved[name])
			}
			if name != footnotesPart && strings.Replace(saved[name], want, content, 1) != parts[name] {
				t.Errorf("something else changed in %s:\n%s", name, saved[name])
			}
		}
	}

	// A header or footer that was edited is written from the model.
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
	addStyled(t, header, "", "edited")
	addStyled(t, footer, "", "edited")
	saved = packageParts(t, saveBytes(t, doc))
	for _, name := range names[3:] {
		got := saved[name]
		if !strings.Contains(got, "edited") || !strings.Contains(got, `>4</w:t>`) || !strings.Contains(got, `>II</w:t>`) || strings.Count(got, `w:dirty="true"`) != 1 {
			t.Errorf("%s was edited and its fields are not up to date:\n%s", name, got)
		}
	}
	reopen(t, doc)
}

// When the note that moved the numbers is removed, the fields show what they
// did in the file.
func TestOpenedFootnotes_FieldsAfterRemovingTheNote(t *testing.T) {
	parts, _ := wordPartsWithFields(t)
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:body>`, `<w:body><w:p><w:r><w:t>zero</w:t></w:r></w:p>`, 1)
	doc := openParts(t, parts)
	addNote(t, addStyled(t, doc, "", "last"), "last")
	addNote(t, doc.Paragraphs()[0], "new")
	if saved := packageParts(t, saveBytes(t, doc)); saved["word/header1.xml"] == parts["word/header1.xml"] {
		t.Fatal("the note did not move the numbers")
	}
	if err := doc.Paragraphs()[0].RemoveRun(1); err != nil {
		t.Fatal(err)
	}
	saved := packageParts(t, saveBytes(t, doc))
	for _, name := range []string{"word/endnotes.xml", "word/comments.xml", "word/header1.xml", "word/footer1.xml"} {
		if saved[name] != parts[name] {
			t.Errorf("%s is not as it was:\n%s", name, saved[name])
		}
	}
}

func TestOpenedFootnotes_UnreadableFieldsInOtherParts(t *testing.T) {
	parts, _ := wordPartsWithFields(t)
	parts["word/comments.xml"] = `<w:comments xmlns:w="` + wordNS + `"><w:instrText>`
	doc := openParts(t, parts)
	addNote(t, doc.Paragraphs()[0], "new")
	if saved := packageParts(t, saveBytes(t, doc)); saved["word/comments.xml"] != parts["word/comments.xml"] {
		t.Errorf("comments.xml changed:\n%s", saved["word/comments.xml"])
	}
}

// The mark to be updated belongs to one field, not to the ones after it.
func TestOpenedFootnotes_DirtyStaysInItsField(t *testing.T) {
	inPara := func(field string) string {
		return strings.TrimSuffix(strings.TrimPrefix(field, `<w:p>`), `</w:p>`)
	}
	clean := inPara(wordField(` NOTEREF _Ref100 \h `, "2"))
	dirty := strings.Replace(inPara(wordField(` NOTEREF _Ref100 \p `, "2 above")), `"begin"/>`, `"begin" w:dirty="true"/>`, 1)
	simple := `<w:fldSimple w:instr=" NOTEREF _Ref100 \p " w:dirty="true"><w:r><w:t>2 above</w:t></w:r></w:fldSimple>`
	for name, tt := range map[string]struct {
		fields string
		want   []string
	}{
		"dirty first":  {dirty + clean, []string{"true", ""}},
		"clean first":  {clean + dirty, []string{"", "true"}},
		"simple first": {simple + clean, []string{"true", ""}},
		"in between":   {clean + dirty + clean, []string{"", "true", ""}},
	} {
		parts := wordParts(t)
		parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:sectPr>`, `<w:p>`+tt.fields+`</w:p><w:sectPr>`, 1)
		doc := openParts(t, parts)
		addText(t, doc.Paragraphs()[3], "!")
		document := documentXML(t, doc)
		last := document[strings.LastIndex(document, `<w:p>`):]
		var got []string
		for _, m := range regexp.MustCompile(`w:fldCharType="begin"(?: w:dirty="(true)")?`).FindAllStringSubmatch(last, -1) {
			got = append(got, m[1])
		}
		if fmt.Sprintf("%q", got) != fmt.Sprintf("%q", tt.want) {
			t.Errorf("%s: the fields are marked %q, want %q", name, got, tt.want)
		}
	}
}

// 32767 is the last ID a note can have. Only over it do the others change.
func TestOpenedFootnotes_LastID(t *testing.T) {
	parts := wordParts(t)
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:footnoteReference w:id="2"/>`, `<w:footnoteReference w:id="32766"/>`, 1)
	parts[footnotesPart] = strings.Replace(parts[footnotesPart], `<w:footnote w:id="2">`, `<w:footnote w:id="32766">`, 1)
	doc := openParts(t, parts)
	addNote(t, addStyled(t, doc, "", "three"), "N3")
	saved := packageParts(t, saveBytes(t, doc))
	wantNotes(t, saved, "N1", "N2", "N3")
	for _, id := range []string{"1", "32766", "32767"} {
		if !strings.Contains(saved[footnotesPart], `<w:footnote w:id="`+id+`">`) {
			t.Errorf("there is no note with the ID %s:\n%s", id, saved[footnotesPart])
		}
	}

	addNote(t, addStyled(t, doc, "", "four"), "N4")
	saved = packageParts(t, saveBytes(t, doc))
	wantNotes(t, saved, "N1", "N2", "N3", "N4")
	if strings.Contains(saved[footnotesPart], `w:id="327`) {
		t.Errorf("one more note left IDs at the limit:\n%s", saved[footnotesPart])
	}
}

func TestOpenedFootnotes_IDLimit(t *testing.T) {
	for _, id := range []string{"32767", "2147483647"} {
		parts := wordParts(t)
		for _, name := range []string{"word/document.xml", footnotesPart} {
			parts[name] = strings.Replace(parts[name], `w:id="2"/>`, `w:id="`+id+`"/>`, 1)
			parts[name] = strings.Replace(parts[name], `<w:footnote w:id="2">`, `<w:footnote w:id="`+id+`">`, 1)
		}
		doc := openParts(t, parts)
		addNote(t, addStyled(t, doc, "", "three"), "N3")
		saved := packageParts(t, saveBytes(t, doc))
		wantNotes(t, saved, "N1", "N2", "N3")
		if !strings.Contains(saved[footnotesPart], `<w:footnote w:id="3">`) || strings.Contains(saved[footnotesPart], id) {
			t.Errorf("a note after the ID %s left IDs over the limit", id)
		}
	}
}

// A mark can point to a note that the part does not have. A new note must not
// take its ID.
func TestOpenedFootnotes_IDOnlyInBody(t *testing.T) {
	parts := wordParts(t)
	parts["word/document.xml"] = strings.Replace(parts["word/document.xml"], `<w:sectPr>`,
		`<w:p><w:r><w:footnoteReference w:id="3"/></w:r></w:p><w:sectPr>`, 1)
	doc := openParts(t, parts)
	addNote(t, addStyled(t, doc, "", "text"), "new")
	saved := packageParts(t, saveBytes(t, doc))
	if !strings.Contains(saved[footnotesPart], `<w:footnote w:id="4">`) || !strings.Contains(saved["word/document.xml"], `<w:footnoteReference w:id="4">`) {
		t.Errorf("the new note does not have the ID 4:\n%s", saved[footnotesPart])
	}
}

func imageTarget(t *testing.T, parts map[string]string, part, rels string) string {
	t.Helper()
	embeds := regexp.MustCompile(`r:embed="([^"]*)"`).FindAllStringSubmatch(parts[part], -1)
	if len(embeds) == 0 {
		t.Fatalf("%s has no image:\n%s", part, parts[part])
	}
	id := embeds[len(embeds)-1][1]
	for _, rel := range regexp.MustCompile(`<Relationship [^>]*>`).FindAllString(parts[rels], -1) {
		if strings.Contains(rel, `Id="`+id+`"`) {
			return "word/" + regexp.MustCompile(`Target="([^"]*)"`).FindStringSubmatch(rel)[1]
		}
	}
	t.Fatalf("%s does not define %s", rels, id)
	return ""
}

func TestOpenedFootnotes_ImageInNote(t *testing.T) {
	doc := NewDocument()
	logo, photo := encodeTestPNG(t), append(encodeTestPNG(t), "photo"...)
	addImage := func(para domain.Paragraph, data []byte) {
		t.Helper()
		if _, err := para.AddImageFromBytes(data, domain.ImageFormatPNG); err != nil {
			t.Fatal(err)
		}
	}
	addImage(addNote(t, addStyled(t, doc, "", "text"), "logo").Paragraphs()[0], logo)

	opened := reopen(t, doc)
	saved := packageParts(t, saveBytes(t, opened))
	note := imageTarget(t, saved, footnotesPart, footnotesPartRels)
	if saved[note] != string(logo) {
		t.Fatalf("the image of the note, %s, is gone after opening and saving", note)
	}

	// One more in the body and one more in a new note.
	addImage(addStyled(t, opened, "", "photo"), photo)
	addImage(addNote(t, opened.Paragraphs()[0], "photo").Paragraphs()[0], photo)
	saved = packageParts(t, saveBytes(t, opened))
	if saved[note] != string(logo) {
		t.Error("the image of the note is another one")
	}
	for part, rels := range map[string]string{
		"word/document.xml": "word/_rels/document.xml.rels",
		footnotesPart:       footnotesPartRels,
	} {
		if target := imageTarget(t, saved, part, rels); target == note || saved[target] != string(photo) {
			t.Errorf("the new image of %s is in %s", part, target)
		}
	}
	ids := make(map[string]bool)
	for _, part := range []string{"word/document.xml", footnotesPart} {
		for _, m := range regexp.MustCompile(`<wp:docPr id="([^"]*)"`).FindAllStringSubmatch(saved[part], -1) {
			if ids[m[1]] {
				t.Errorf("two images have the ID %s", m[1])
			}
			ids[m[1]] = true
		}
	}
	if len(ids) != 3 {
		t.Errorf("got %d images, want 3", len(ids))
	}
}

// Images of parts and body content that are kept without being read.
func TestOpenedDocument_KeepsUnreadMedia(t *testing.T) {
	const rels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/image" Target="%s"/></Relationships>`
	parts := wordParts(t)
	for owner, media := range map[string]string{
		"word/_rels/footnotes.xml.rels":         "media/image1.png",
		"word/_rels/endnotes.xml.rels":          "media/image2.png",
		"word/_rels/comments.xml.rels":          "media/Image7.PNG",
		"word/_rels/numbering.xml.rels":         "media/bullet.gif",
		"word/theme/_rels/theme1.xml.rels":      "../media/image4.jpeg",
		"word/charts/_rels/chart1.xml.rels":     "../media/image5.emf",
		"word/glossary/_rels/document.xml.rels": "../media/image6.png",
	} {
		parts[owner] = fmt.Sprintf(rels, media)
		parts["word/"+strings.TrimPrefix(media, "../")] = owner
	}
	doc := openParts(t, parts)
	if _, err := addStyled(t, doc, "", "text").AddImageFromBytes(encodeTestPNG(t), domain.ImageFormatPNG); err != nil {
		t.Fatal(err)
	}
	saved := packageParts(t, saveBytes(t, doc))
	for name, data := range parts {
		if strings.Contains(name, "/media/") && saved[name] != data {
			t.Errorf("%s was lost or replaced", name)
		}
	}
	if target := imageTarget(t, saved, "word/document.xml", "word/_rels/document.xml.rels"); target != "word/media/image8.png" {
		t.Errorf("the new image is in %s", target)
	}
}

// Some programs write entry names in another way.
func TestOpenedDocument_MediaNames(t *testing.T) {
	doc := NewDocument()
	if _, err := addStyled(t, doc, "", "text").AddImageFromBytes(encodeTestPNG(t), domain.ImageFormatPNG); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"word/media/image1.png", `word\media\image1.png`, "/word/media/image1.png", "word/Media/image1.png"} {
		parts := packageParts(t, saveBytes(t, doc))
		image := parts["word/media/image1.png"]
		delete(parts, "word/media/image1.png")
		parts[name] = image

		var got []string
		for saved, data := range packageParts(t, saveBytes(t, openParts(t, parts))) {
			if data == image {
				got = append(got, saved)
			}
		}
		if len(got) != 1 || !strings.EqualFold(got[0], "word/media/image1.png") {
			t.Errorf("the image in %s is saved in %q", name, got)
		}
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
