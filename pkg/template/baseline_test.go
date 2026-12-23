// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package template

import (
	"archive/zip"
	"bytes"
	"testing"

	docx "github.com/mmonterroca/docxgo/v2"
	"github.com/mmonterroca/docxgo/v2/domain"
)

// openWithStyles opens a one-paragraph document in style "S" whose
// placeholder is split between a run without w:vertAlign and one with an
// explicit baseline.
func openWithStyles(t *testing.T, styles, runStyle string) domain.Document {
	t.Helper()
	const (
		w    = `xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`
		rel  = `http://schemas.openxmlformats.org/officeDocument/2006/relationships/`
		rels = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`
		ct   = `application/vnd.openxmlformats-officedocument.wordprocessingml.`
	)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"[Content_Types].xml": `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
			`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
			`<Override PartName="/word/document.xml" ContentType="` + ct + `document.main+xml"/>` +
			`<Override PartName="/word/styles.xml" ContentType="` + ct + `styles+xml"/></Types>`,
		"_rels/.rels":                  rels + `<Relationship Id="rId1" Type="` + rel + `officeDocument" Target="word/document.xml"/></Relationships>`,
		"word/_rels/document.xml.rels": rels + `<Relationship Id="rId1" Type="` + rel + `styles" Target="styles.xml"/></Relationships>`,
		"word/styles.xml":              `<w:styles ` + w + `>` + styles + `</w:styles>`,
		"word/document.xml": `<w:document ` + w + `><w:body><w:p><w:pPr><w:pStyle w:val="S"/></w:pPr>` +
			`<w:r><w:t>{{na</w:t></w:r>` +
			`<w:r><w:rPr>` + runStyle + `<w:vertAlign w:val="baseline"/></w:rPr><w:t>me}}</w:t></w:r></w:p></w:body></w:document>`,
	} {
		f, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip.Create: %v", err)
		}
		if _, err := f.Write([]byte(content)); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip.Close: %v", err)
	}
	doc, err := docx.OpenDocumentFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	return doc
}

func TestMergeTemplate_BaselineInOpenedDocument(t *testing.T) {
	const raised = `<w:rPr><w:vertAlign w:val="superscript"/></w:rPr>`
	plain := `<w:style w:type="paragraph" w:styleId="S"><w:name w:val="S"/></w:style>`
	character := `<w:style w:type="character" w:styleId="C"><w:name w:val="C"/>` + raised + `</w:style>`
	for _, tt := range []struct {
		name, styles, runStyle string
		merged                 bool
	}{
		{"no style shifts text", plain, "", true},
		{"unused character style", plain + character, "", true},
		{"character style on the run", plain + character, `<w:rStyle w:val="C"/>`, false},
		{"paragraph style", `<w:style w:type="paragraph" w:styleId="S"><w:name w:val="S"/>` + raised + `</w:style>`, "", false},
		{"document defaults", `<w:docDefaults><w:rPrDefault>` + raised + `</w:rPrDefault></w:docDefaults>` + plain, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			doc := openWithStyles(t, tt.styles, tt.runStyle)
			if got := doc.Paragraphs()[0].Runs()[1].VertAlign(); got != domain.VertAlignBaseline {
				t.Fatalf("VertAlign = %v, want baseline", got)
			}
			if err := MergeTemplate(doc, MergeData{"name": "Ana"}); err != nil {
				t.Fatalf("MergeTemplate: %v", err)
			}
			want := "{{name}}"
			if tt.merged {
				want = "Ana"
			}
			if got := doc.Paragraphs()[0].Text(); got != want {
				t.Errorf("text = %q, want %q", got, want)
			}
		})
	}
}
