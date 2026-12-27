// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
)

// stableOutputDocument has several of everything docxgo keeps in a map:
// styles, relationships, images, headers and footers.
func stableOutputDocument(t *testing.T) domain.Document {
	t.Helper()
	check := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}

	doc := NewDocument()
	for i := 0; i < 12; i++ {
		para, err := doc.AddParagraph()
		check(err)
		_, err = para.AddHyperlink(fmt.Sprintf("https://example.com/%d", i), "link")
		check(err)

		img := image.NewRGBA(image.Rect(0, 0, 2, 2))
		img.Set(0, 0, color.RGBA{R: uint8(i), A: 255})
		var data bytes.Buffer
		check(png.Encode(&data, img))
		_, err = para.AddImageFromBytes(data.Bytes(), domain.ImageFormatPNG)
		check(err)
	}

	section, err := doc.DefaultSection()
	check(err)
	for _, kind := range []domain.HeaderType{domain.HeaderDefault, domain.HeaderFirst, domain.HeaderEven} {
		header, err := section.Header(kind)
		check(err)
		para, err := header.AddParagraph()
		check(err)
		_, err = para.AddHyperlink("https://example.com/header", "header")
		check(err)
	}
	for _, kind := range []domain.FooterType{domain.FooterDefault, domain.FooterFirst, domain.FooterEven} {
		footer, err := section.Footer(kind)
		check(err)
		_, err = footer.AddParagraph()
		check(err)
	}
	return doc
}

func TestWriteTo_SameBytesEveryTime(t *testing.T) {
	doc := stableOutputDocument(t)
	first := saveBytes(t, doc)

	for i := 0; i < 5; i++ {
		if !bytes.Equal(first, saveBytes(t, doc)) {
			t.Fatal("saving the same document twice gave different bytes")
		}
		if !bytes.Equal(first, saveBytes(t, stableOutputDocument(t))) {
			t.Fatal("building the same document twice gave different bytes")
		}
	}

	opened, err := OpenDocumentFromBytes(first)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes: %v", err)
	}
	para, err := opened.AddParagraph()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := para.AddHyperlink("https://example.com/new", "new"); err != nil {
		t.Fatal(err)
	}
	reopened := saveBytes(t, opened)
	for i := 0; i < 5; i++ {
		if !bytes.Equal(reopened, saveBytes(t, opened)) {
			t.Fatal("saving an opened document twice gave different bytes")
		}
	}
}
