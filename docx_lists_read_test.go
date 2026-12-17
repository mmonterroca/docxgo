// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
)

// listFixture zips testdata/lists into a .docx. replace swaps the contents of
// a part (by archive name) before zipping.
func listFixture(t *testing.T, replace map[string]string) []byte {
	t.Helper()
	parts := map[string]string{
		"[Content_Types].xml": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Default Extension="xml" ContentType="application/xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
			`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>` +
			`</Types>`,
		"_rels/.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/>` +
			`</Relationships>`,
		"word/_rels/document.xml.rels": `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` +
			`<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
			`<Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/>` +
			`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/numbering" Target="numbering.xml"/>` +
			`</Relationships>`,
	}
	for _, name := range []string{"document.xml", "styles.xml", "numbering.xml"} {
		data, err := os.ReadFile(filepath.Join("testdata", "lists", name))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		parts["word/"+name] = string(data)
	}
	for name, data := range replace {
		parts[name] = data
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, data := range parts {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip.Create(%s): %v", name, err)
		}
		if _, err := w.Write([]byte(data)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}
	return buf.Bytes()
}

type listRow struct {
	text, label string
	numID, lvl  int
	fromStyle   bool
}

func listRows(doc domain.Document) []listRow {
	var rows []listRow
	for _, item := range doc.ListItems() {
		rows = append(rows, listRow{
			text:      item.Paragraph.Text(),
			label:     item.Label,
			numID:     item.Numbering.ID,
			lvl:       item.Numbering.Level,
			fromStyle: item.FromStyle,
		})
	}
	return rows
}

func assertListRows(t *testing.T, got, want []listRow) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("got %d list items, want %d:\n%+v", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("item %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

// fixtureRows are the list items of testdata/lists, in document order; see
// testdata/lists/README.md for how the labels were checked.
var fixtureRows = []listRow{
	{"Heading one", "I.", 4, 0, true},
	{"Section one one", "1.1", 4, 1, true},
	{"Section one two", "1.2", 4, 1, true},
	{"Alpha", "1.", 1, 0, false},
	{"Alpha sub one", "1.a.", 1, 1, false},
	{"Alpha sub two", "1.b.", 1, 1, false},
	{"Beta via second instance", "2.", 5, 0, false},
	{"Beta sub", "2.a.", 1, 1, false},
	{"Gamma in table", "3.", 1, 0, false},
	{"Restarted", "1.", 2, 0, false},
	{"Continues shared sequence", "2.", 1, 0, false},
	{"Styled item", "5)", 3, 0, true},
	{"Styled item two", "6)", 3, 0, true},
	{"Styled item, level set on the paragraph", "a.", 3, 1, true},
	{"Styled item three", "7)", 3, 0, true},
	{"Bullet", "•", 6, 0, false},
	{"Sub bullet", "o", 6, 1, false},
	{"Heading two", "II.", 4, 0, true},
}

func TestListItems_WordFeatures(t *testing.T) {
	doc, err := OpenDocumentFromBytes(listFixture(t, nil))
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	assertListRows(t, listRows(doc), fixtureRows)

	items := doc.ListItems()
	if !items[15].Level.IsBullet() || items[15].Level.Text != "\uF0B7" {
		t.Errorf("bullet level = %+v", items[15].Level)
	}
	if items[0].Level != (domain.ListLevel{Format: "upperRoman", Text: "%1.", Start: 1}) {
		t.Errorf("heading level = %+v", items[0].Level)
	}
}

func TestListItems_StrictNamespace(t *testing.T) {
	strict := func(name string) string {
		data, err := os.ReadFile(filepath.Join("testdata", "lists", name))
		if err != nil {
			t.Fatalf("read fixture: %v", err)
		}
		return strings.ReplaceAll(string(data), constants.NamespaceMain, constants.NamespaceMainStrict)
	}
	doc, err := OpenDocumentFromBytes(listFixture(t, map[string]string{
		"word/document.xml":  strict("document.xml"),
		"word/styles.xml":    strict("styles.xml"),
		"word/numbering.xml": strict("numbering.xml"),
	}))
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	assertListRows(t, listRows(doc), fixtureRows)
}

func TestListLevel_ReadFromFile(t *testing.T) {
	doc, err := OpenDocumentFromBytes(listFixture(t, nil))
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	cases := []struct {
		ref  domain.NumberingReference
		want domain.ListLevel
		ok   bool
	}{
		{domain.NumberingReference{ID: 1, Level: 1}, domain.ListLevel{Format: "lowerLetter", Text: "%1.%2.", Start: 1}, true},
		{domain.NumberingReference{ID: 3, Level: 0}, domain.ListLevel{Format: "decimal", Text: "%1)", Start: 5}, true},
		{domain.NumberingReference{ID: 6, Level: 1}, domain.ListLevel{Format: "bullet", Text: "o", Start: 1}, true},
		{domain.NumberingReference{ID: 1, Level: 4}, domain.ListLevel{}, false},
		{domain.NumberingReference{ID: 99, Level: 0}, domain.ListLevel{}, false},
	}
	for _, tc := range cases {
		got, ok := doc.ListLevel(tc.ref)
		if ok != tc.ok || got != tc.want {
			t.Errorf("ListLevel(%+v) = %+v, %v; want %+v, %v", tc.ref, got, ok, tc.want, tc.ok)
		}
	}
}

func TestListItems_NewListWithoutSaving(t *testing.T) {
	doc := NewDocument()
	steps, err := doc.NewList(ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	bullets, err := doc.NewList(ListBullet)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	addListItem(t, doc, steps, "one")
	addListItem(t, doc, steps.AtLevel(1), "one a")
	addListItem(t, doc, bullets, "dot")
	addListItem(t, doc, steps, "two")
	plain, _ := doc.AddParagraph()
	run, _ := plain.AddRun()
	run.SetText("plain")

	assertListRows(t, listRows(doc), []listRow{
		{"one", "1.", steps.ID, 0, false},
		{"one a", "a.", steps.ID, 1, false},
		{"dot", "•", bullets.ID, 0, false},
		{"two", "2.", steps.ID, 0, false},
	})
	if lvl, ok := doc.ListLevel(steps.AtLevel(2)); !ok || lvl.Format != "lowerRoman" || lvl.Text != "%3." {
		t.Errorf("ListLevel = %+v, %v", lvl, ok)
	}

	// The labels read back after a save and reopen are the same.
	assertListRows(t, listRows(reopenBytes(t, writeDocx(t, doc))), listRows(doc))
}

func TestListItems_NewListInOpenedDocument(t *testing.T) {
	doc, err := OpenDocumentFromBytes(listFixture(t, nil))
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	ref, err := doc.NewList(ListDecimal)
	if err != nil {
		t.Fatalf("NewList: %v", err)
	}
	if ref.ID != 7 {
		t.Fatalf("NewList numId = %d, want 7", ref.ID)
	}
	addListItem(t, doc, ref, "added")
	addListItem(t, doc, ref, "added two")

	want := append(append([]listRow(nil), fixtureRows...),
		listRow{"added", "1.", 7, 0, false},
		listRow{"added two", "2.", 7, 0, false})
	assertListRows(t, listRows(doc), want)
	assertListRows(t, listRows(reopenBytes(t, writeDocx(t, doc))), want)
}

func TestListItems_MalformedNumberingStillOpens(t *testing.T) {
	broken := `<w:numbering xmlns:w="` + constants.NamespaceMain + `"><w:abstractNum`
	data := listFixture(t, map[string]string{"word/numbering.xml": broken})
	doc, err := OpenDocumentFromBytes(data)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	if items := doc.ListItems(); len(items) != 0 {
		t.Errorf("ListItems = %d items, want none", len(items))
	}
	if got := string(zipPart(t, writeDocx(t, doc), constants.PathNumbering)); got != broken {
		t.Errorf("numbering part not preserved: %q", got)
	}
}

func TestListItems_NumberingCountsAgainstElementLimit(t *testing.T) {
	if _, err := OpenDocumentFromBytes(listFixture(t, nil), WithMaxElements(2000)); err != nil {
		t.Fatalf("fixture should open under 2000 elements: %v", err)
	}
	big := `<w:numbering xmlns:w="` + constants.NamespaceMain + `">` +
		strings.Repeat(`<w:abstractNum w:abstractNumId="1"><w:nsid w:val="1"/></w:abstractNum>`, 1500) +
		`</w:numbering>`
	_, err := OpenDocumentFromBytes(listFixture(t, map[string]string{"word/numbering.xml": big}), WithMaxElements(2000))
	if err == nil {
		t.Fatal("expected numbering.xml to count against the element limit")
	}
}
