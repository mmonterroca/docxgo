// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package docx

import (
	"io"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/internal/core"
	"github.com/mmonterroca/docxgo/v2/internal/reader"
	"github.com/mmonterroca/docxgo/v2/pkg/color"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

// NewDocument creates a new empty Word document.
// The document is created with default settings and an empty body.
//
// Example:
//
//	doc := docx.NewDocument()
//	para, _ := doc.AddParagraph()
//	run, _ := para.AddRun()
//	run.AddText("Hello, World!")
//	doc.SaveToFile("hello.docx")
func NewDocument() domain.Document {
	return core.NewDocument()
}

// OpenDocument loads an existing .docx file from disk into a domain.Document.
// The returned document can be inspected or modified using the same APIs as a
// newly created document. Unknown elements are preserved internally so future
// writes keep original content whenever possible.
//
// Opening enforces resource limits (see DefaultMaxPartSize and related
// constants); pass OpenOptions to change them.
func OpenDocument(path string, opts ...OpenOption) (domain.Document, error) {
	const op = "docx.OpenDocument"

	cfg := newOpenConfig(opts)
	pkg, err := reader.LoadPackageFromPathWithLimits(path, cfg.limits)
	if err != nil {
		return nil, errors.Wrap(err, op)
	}

	return reconstructFromPackage(pkg, cfg, op)
}

// OpenDocumentFromBytes loads a .docx archive provided as an in-memory byte
// slice. This is useful when documents are already buffered or retrieved from
// external services. It enforces the same limits as OpenDocument.
func OpenDocumentFromBytes(data []byte, opts ...OpenOption) (domain.Document, error) {
	const op = "docx.OpenDocumentFromBytes"

	cfg := newOpenConfig(opts)
	pkg, err := reader.LoadPackageFromBytesWithLimits(data, cfg.limits)
	if err != nil {
		return nil, errors.Wrap(err, op)
	}

	return reconstructFromPackage(pkg, cfg, op)
}

// OpenDocumentFromReader loads a .docx archive from any io.Reader.
// The stream is buffered in memory to satisfy the random-access requirements
// of the DOCX zip container. It enforces the same limits as OpenDocument;
// WithMaxPackageSize also bounds how much of r is buffered.
func OpenDocumentFromReader(r io.Reader, opts ...OpenOption) (domain.Document, error) {
	const op = "docx.OpenDocumentFromReader"

	cfg := newOpenConfig(opts)
	pkg, err := reader.LoadPackageFromStreamWithLimits(r, cfg.limits)
	if err != nil {
		return nil, errors.Wrap(err, op)
	}

	return reconstructFromPackage(pkg, cfg, op)
}

func reconstructFromPackage(pkg *reader.Package, cfg openConfig, op string) (domain.Document, error) {
	parsed, err := reader.ParsePackageWithLimits(pkg, cfg.limits)
	if err != nil {
		return nil, errors.Wrap(err, op)
	}

	doc, err := reader.ReconstructDocument(parsed)
	if err != nil {
		return nil, errors.Wrap(err, op)
	}

	return doc, nil
}

// Version is the library version.
const Version = "2.19.0"

// Common color constants exported for convenience.
var (
	Black   = color.Black
	White   = color.White
	Red     = color.Red
	Green   = color.Green
	Blue    = color.Blue
	Yellow  = color.Yellow
	Cyan    = color.Cyan
	Magenta = color.Magenta
	Orange  = color.Orange
	Purple  = color.Purple
	Gray    = color.Gray
	Silver  = color.Silver
)

// Common alignment constants exported for convenience.
const (
	AlignmentLeft       = domain.AlignmentLeft
	AlignmentCenter     = domain.AlignmentCenter
	AlignmentRight      = domain.AlignmentRight
	AlignmentJustify    = domain.AlignmentJustify
	AlignmentDistribute = domain.AlignmentDistribute
)

// Common underline constants exported for convenience.
const (
	UnderlineNone   = domain.UnderlineNone
	UnderlineSingle = domain.UnderlineSingle
	UnderlineDouble = domain.UnderlineDouble
	UnderlineThick  = domain.UnderlineThick
	UnderlineDotted = domain.UnderlineDotted
	UnderlineDashed = domain.UnderlineDashed
	UnderlineWave   = domain.UnderlineWave
)

// Superscript and subscript constants for Run.SetVertAlign, exported for
// convenience.
const (
	VertAlignInherit     = domain.VertAlignInherit
	VertAlignBaseline    = domain.VertAlignBaseline
	VertAlignSuperscript = domain.VertAlignSuperscript
	VertAlignSubscript   = domain.VertAlignSubscript
)

// Common break type constants exported for convenience.
const (
	BreakTypePage   = domain.BreakTypePage
	BreakTypeColumn = domain.BreakTypeColumn
	BreakTypeLine   = domain.BreakTypeLine
)

// List kinds for Document.NewList, exported for convenience.
const (
	ListBullet  = domain.ListBullet
	ListDecimal = domain.ListDecimal
)

// Field creation functions

// NewField creates a new field of the specified type.
// Use the specific factory functions (NewPageNumberField, NewTOCField, etc.)
// for most use cases.
func NewField(fieldType domain.FieldType) domain.Field {
	return core.NewField(fieldType)
}

// NewPageNumberField creates a field that displays the current page number.
//
// Example:
//
//	footer, _ := section.Footer(domain.FooterDefault)
//	para, _ := footer.AddParagraph()
//	run, _ := para.AddRun()
//	run.AddField(docx.NewPageNumberField())
func NewPageNumberField() domain.Field {
	return core.NewPageNumberField()
}

// NewPageCountField creates a field that displays the total number of pages.
//
// Example:
//
//	run, _ := para.AddRun()
//	run.AddText("Page ")
//	run2, _ := para.AddRun()
//	run2.AddField(docx.NewPageNumberField())
//	run3, _ := para.AddRun()
//	run3.AddText(" of ")
//	run4, _ := para.AddRun()
//	run4.AddField(docx.NewPageCountField())
func NewPageCountField() domain.Field {
	return core.NewPageCountField()
}

// NewTOCField creates a Table of Contents field.
// The switches map accepts standard Word TOC switches:
//   - "levels": Heading levels to include (e.g., "1-3")
//   - "hyperlinks": Whether to make TOC entries clickable ("true"/"false")
//   - "hidePageNumbers": Whether to hide page numbers ("true"/"false")
//
// Example:
//
//	tocOptions := map[string]string{
//	    "levels":     "1-3",
//	    "hyperlinks": "true",
//	}
//	run.AddField(docx.NewTOCField(tocOptions))
func NewTOCField(switches map[string]string) domain.Field {
	return core.NewTOCField(switches)
}

// NewHyperlinkField creates a clickable hyperlink field.
// The url parameter should be a complete URL (http://, https://, mailto:, etc.)
// The displayText is what the user sees in the document.
//
// Example:
//
//	run, _ := para.AddRun()
//	linkField := docx.NewHyperlinkField(
//	    "https://github.com/mmonterroca/docxgo/v2",
//	    "go-docx Repository",
//	)
//	run.SetColor(0x0000FF) // Blue
//	run.SetUnderline(domain.UnderlineSingle)
//	run.AddField(linkField)
func NewHyperlinkField(url, displayText string) domain.Field {
	return core.NewHyperlinkField(url, displayText)
}

// NewStyleRefField creates a field that references the last paragraph
// of the specified style (useful for running headers showing chapter titles).
//
// Example:
//
//	// In header, show the current chapter (last Heading1)
//	header, _ := section.Header(domain.HeaderDefault)
//	para, _ := header.AddParagraph()
//	run, _ := para.AddRun()
//	run.AddField(docx.NewStyleRefField("Heading 1"))
func NewStyleRefField(styleName string) domain.Field {
	return core.NewStyleRefField(styleName)
}
