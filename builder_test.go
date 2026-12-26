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
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

// readZipPart builds doc, writes it to a buffer, and returns the content of
// the named part (e.g. "word/styles.xml") from the resulting .docx ZIP.
func readZipPart(t *testing.T, doc domain.Document, part string) string {
	t.Helper()

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}

	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatalf("failed to read ZIP: %v", err)
	}

	for _, f := range zr.File {
		if f.Name != part {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("failed to open %s: %v", part, err)
		}
		defer rc.Close()

		content, err := io.ReadAll(rc)
		if err != nil {
			t.Fatalf("failed to read %s: %v", part, err)
		}
		return string(content)
	}

	t.Fatalf("part %s not found in ZIP", part)
	return ""
}

// docDefaultsFragment extracts the <w:docDefaults>...</w:docDefaults>
// element from a styles.xml string. Individual named styles (Heading8,
// Quote, etc.) carry their own w:rFonts/w:sz, so a plain substring search
// over the whole file would find those instead of docDefaults.
func docDefaultsFragment(t *testing.T, stylesXML string) string {
	t.Helper()
	start := strings.Index(stylesXML, "<w:docDefaults>")
	if start == -1 {
		t.Fatalf("no <w:docDefaults> found in styles.xml: %s", stylesXML)
	}
	end := strings.Index(stylesXML[start:], "</w:docDefaults>")
	if end == -1 {
		t.Fatalf("no closing </w:docDefaults> found in styles.xml: %s", stylesXML)
	}
	return stylesXML[start : start+end+len("</w:docDefaults>")]
}

func TestDocumentBuilder_Build(t *testing.T) {
	t.Run("builds document with paragraph", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if doc == nil {
			t.Fatal("expected document, got nil")
		}
	})

	t.Run("applies options", func(t *testing.T) {
		builder := NewDocumentBuilder(
			WithTitle("Test Doc"),
			WithAuthor("Test Author"),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if doc == nil {
			t.Fatal("expected document, got nil")
		}
	})

	t.Run("accumulates errors", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.errors = append(builder.errors, errors.NewValidationError("test", "field", "value", "test error"))

		doc, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if doc != nil {
			t.Fatal("expected nil document, got non-nil")
		}
	})
}

func TestDocumentBuilder_Sections(t *testing.T) {
	t.Run("configures default section", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.DefaultSection().
			PageSize(domain.PageSizeA4).
			Orientation(domain.OrientationLandscape).
			Margins(domain.Margins{Top: 720, Right: 1440, Bottom: 720, Left: 1440, Header: 360, Footer: 360}).
			Columns(2).
			End()
		builder.AddParagraph().Text("section content").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		sections := doc.Sections()
		if len(sections) != 1 {
			t.Fatalf("expected 1 section, got %d", len(sections))
		}

		sec := sections[0]
		if sec.PageSize() != domain.PageSizeA4 {
			t.Errorf("expected A4 page size, got %+v", sec.PageSize())
		}
		if sec.Orientation() != domain.OrientationLandscape {
			t.Errorf("expected landscape orientation, got %v", sec.Orientation())
		}
		if sec.Columns() != 2 {
			t.Errorf("expected 2 columns, got %d", sec.Columns())
		}
		m := sec.Margins()
		if m.Top != 720 || m.Bottom != 720 || m.Header != 360 || m.Footer != 360 {
			t.Errorf("unexpected margins %+v", m)
		}
	})

	t.Run("adds additional section with break", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().Text("Before section break").End()

		builder.AddSection(domain.SectionBreakTypeEvenPage).
			Columns(3).
			Orientation(domain.OrientationPortrait).
			End()

		builder.AddParagraph().Text("After section break").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		sections := doc.Sections()
		if len(sections) != 2 {
			t.Fatalf("expected 2 sections, got %d", len(sections))
		}
		if sections[1].Columns() != 3 {
			t.Errorf("expected 3 columns on second section, got %d", sections[1].Columns())
		}

		blocks := doc.Blocks()
		foundBreak := false
		for _, block := range blocks {
			if block.SectionBreak != nil {
				foundBreak = true
				if block.SectionBreak.Type != domain.SectionBreakTypeEvenPage {
					t.Errorf("expected even page break, got %v", block.SectionBreak.Type)
				}
			}
		}
		if !foundBreak {
			t.Fatalf("expected section break block in document")
		}
	})

	t.Run("records errors when section configuration fails", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.DefaultSection().Columns(0).End()

		if _, err := builder.Build(); err == nil {
			t.Fatal("expected error due to invalid column count, got nil")
		}
	})

	t.Run("configures header via section builder", func(t *testing.T) {
		builder := NewDocumentBuilder()
		secBuilder := builder.DefaultSection()
		header, err := secBuilder.Header(domain.HeaderDefault)
		if err != nil {
			t.Fatalf("expected header, got error %v", err)
		}

		para, err := header.AddParagraph()
		if err != nil {
			t.Fatalf("expected paragraph in header, got %v", err)
		}
		run, err := para.AddRun()
		if err != nil {
			t.Fatalf("expected run in header paragraph, got %v", err)
		}
		if err := run.SetText("Header text"); err != nil {
			t.Fatalf("expected to set header text, got %v", err)
		}

		secBuilder.End()
		builder.AddParagraph().Text("body content").End()
		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		section := doc.Sections()[0]
		storedHeader, err := section.Header(domain.HeaderDefault)
		if err != nil {
			t.Fatalf("expected header from section, got %v", err)
		}
		if len(storedHeader.Paragraphs()) == 0 {
			t.Fatal("expected header to contain paragraphs")
		}
	})
}

func TestParagraphBuilder_Text(t *testing.T) {
	t.Run("adds single text run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Hello").
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("adds multiple text runs", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Hello ").
			Text("World").
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestParagraphBuilder_Bold(t *testing.T) {
	t.Run("sets bold on current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Bold text").
			Bold().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("returns error when no current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Bold().
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestParagraphBuilder_Italic(t *testing.T) {
	t.Run("sets italic on current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Italic text").
			Italic().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("returns error when no current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Italic().
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestParagraphBuilder_Color(t *testing.T) {
	t.Run("sets color on current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Red text").
			Color(domain.Color{R: 255, G: 0, B: 0}).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("returns error when no current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Color(domain.Color{R: 255, G: 0, B: 0}).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestParagraphBuilder_FontSize(t *testing.T) {
	t.Run("sets font size on current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Large text").
			FontSize(16).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("returns error for invalid font size", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Text").
			FontSize(0).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for invalid font size, got nil")
		}
	})

	t.Run("returns error when no current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			FontSize(12).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestParagraphBuilder_Alignment(t *testing.T) {
	t.Run("sets alignment on paragraph", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Centered").
			Alignment(domain.AlignmentCenter).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("works with empty paragraph", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Alignment(domain.AlignmentRight).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestParagraphBuilder_Underline(t *testing.T) {
	t.Run("sets underline on current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Underlined").
			Underline(domain.UnderlineSingle).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("returns error when no current run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Underline(domain.UnderlineSingle).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestParagraphBuilder_Chaining(t *testing.T) {
	t.Run("chains multiple formatting calls", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Multi-format").
			Bold().
			Italic().
			Color(domain.Color{R: 255, G: 0, B: 0}).
			FontSize(14).
			Underline(domain.UnderlineSingle).
			Alignment(domain.AlignmentCenter).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("chains multiple text runs", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Hello ").
			Text("beautiful ").Bold().
			Text("world").Italic().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestTableBuilder_Basic(t *testing.T) {
	t.Run("creates empty table", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("creates table with width", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Width(domain.WidthDXA, 5000).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("creates table with alignment", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Alignment(domain.AlignmentCenter).
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestTableBuilder_Rows(t *testing.T) {
	t.Run("configures row height", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(2, 2).
			Row(0).
			Height(500).
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("configures multiple rows", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(3, 2).
			Row(0).Height(400).End().
			Row(1).Height(500).End().
			Row(2).Height(600).End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestRowBuilder_Cells(t *testing.T) {
	t.Run("adds text to cell", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 2).
			Row(0).
			Cell(0).Text("Cell 1").End().
			Cell(1).Text("Cell 2").End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("formats cell text", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Text("Bold text").
			Bold().
			End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestCellBuilder_Formatting(t *testing.T) {
	t.Run("sets cell width", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Width(3000).
			Text("Wide cell").
			End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("sets cell vertical alignment", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			VerticalAlignment(domain.VerticalAlignCenter).
			Text("Centered").
			End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("sets cell shading", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Shading(domain.Color{R: 220, G: 220, B: 220}).
			Text("Gray background").
			End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("aligns every existing paragraph", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Text("First").
			Text("Second").
			Alignment(domain.AlignmentCenter).
			End().
			End().
			End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		paragraphs := firstTableCellParagraphs(t, doc)
		if len(paragraphs) != 2 {
			t.Fatalf("expected 2 paragraphs, got %d", len(paragraphs))
		}
		for i, para := range paragraphs {
			if got := para.Alignment(); got != domain.AlignmentCenter {
				t.Errorf("paragraph %d alignment = %v, want center", i, got)
			}
		}
	})

	t.Run("is a no-op before the cell has paragraphs", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Alignment(domain.AlignmentCenter).
			Text("Added later").
			End().
			End().
			End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		paragraphs := firstTableCellParagraphs(t, doc)
		if len(paragraphs) != 1 {
			t.Fatalf("expected 1 paragraph, got %d", len(paragraphs))
		}
		if got := paragraphs[0].Alignment(); got != domain.AlignmentLeft {
			t.Fatalf("later paragraph alignment = %v, want default left", got)
		}
	})

	t.Run("records one error for an invalid alignment", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Text("First").
			Text("Second").
			Alignment(domain.Alignment(999)).
			End().
			End().
			End()

		if _, err := builder.Build(); err == nil {
			t.Fatal("expected invalid alignment error, got nil")
		}
		if got := len(builder.errors); got != 1 {
			t.Fatalf("builder recorded %d errors, want 1", got)
		}
	})
}

func TestCellBuilder_RunFormatting(t *testing.T) {
	t.Run("applies formatting to last run", func(t *testing.T) {
		textColor := domain.Color{R: 255, G: 0, B: 0}
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Text("Formatted").
			Italic().
			Color(textColor).
			FontSize(14).
			Underline(domain.UnderlineSingle).
			End().
			End().
			End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		paragraphs := firstTableCellParagraphs(t, doc)
		if len(paragraphs) != 1 {
			t.Fatalf("expected 1 paragraph, got %d", len(paragraphs))
		}

		runs := paragraphs[len(paragraphs)-1].Runs()
		if len(runs) != 1 {
			t.Fatalf("expected 1 run, got %d", len(runs))
		}

		run := runs[len(runs)-1]
		if !run.Italic() {
			t.Error("expected run to be italic")
		}
		if run.Color() != textColor {
			t.Errorf("expected color %+v, got %+v", textColor, run.Color())
		}
		if run.Size() != 28 {
			t.Errorf("expected font size 28 half-points, got %d", run.Size())
		}
		if run.Underline() != domain.UnderlineSingle {
			t.Errorf("expected underline %v, got %v", domain.UnderlineSingle, run.Underline())
		}
	})

	t.Run("formats only last paragraph run", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Text("Plain").
			Text("Formatted").
			Italic().
			End().
			End().
			End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		paragraphs := firstTableCellParagraphs(t, doc)
		if len(paragraphs) != 2 {
			t.Fatalf("expected 2 paragraphs, got %d", len(paragraphs))
		}

		firstRuns := paragraphs[0].Runs()
		if len(firstRuns) != 1 {
			t.Fatalf("expected first paragraph to have 1 run, got %d", len(firstRuns))
		}
		if firstRuns[0].Italic() {
			t.Error("expected first paragraph run to stay non-italic")
		}

		lastRuns := paragraphs[len(paragraphs)-1].Runs()
		if len(lastRuns) != 1 {
			t.Fatalf("expected last paragraph to have 1 run, got %d", len(lastRuns))
		}
		if !lastRuns[len(lastRuns)-1].Italic() {
			t.Error("expected last paragraph run to be italic")
		}
	})
}

func TestCellBuilder_RunFormattingErrors(t *testing.T) {
	tests := []struct {
		name  string
		apply func(*CellBuilder) *CellBuilder
	}{
		{"italic before text", func(cb *CellBuilder) *CellBuilder { return cb.Italic() }},
		{"color before text", func(cb *CellBuilder) *CellBuilder { return cb.Color(domain.Color{R: 255, G: 0, B: 0}) }},
		{"font size before text", func(cb *CellBuilder) *CellBuilder { return cb.FontSize(14) }},
		{"underline before text", func(cb *CellBuilder) *CellBuilder { return cb.Underline(domain.UnderlineSingle) }},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			builder := NewDocumentBuilder()
			tt.apply(builder.AddTable(1, 1).
				Row(0).
				Cell(0)).
				End().
				End().
				End()

			_, err := builder.Build()
			if err == nil {
				t.Fatal("expected error, got nil")
			}
		})
	}

	t.Run("returns error for invalid font size", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Row(0).
			Cell(0).
			Text("Text").
			FontSize(0).
			End().
			End().
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for invalid font size, got nil")
		}
	})
}

func firstTableCellParagraphs(t *testing.T, doc domain.Document) []domain.Paragraph {
	t.Helper()

	tables := doc.Tables()
	if len(tables) != 1 {
		t.Fatalf("expected 1 table, got %d", len(tables))
	}

	row, err := tables[0].Row(0)
	if err != nil {
		t.Fatalf("expected row 0, got %v", err)
	}

	cell, err := row.Cell(0)
	if err != nil {
		t.Fatalf("expected cell 0, got %v", err)
	}

	return cell.Paragraphs()
}

func TestTableBuilder_ComplexTable(t *testing.T) {
	t.Run("creates table with mixed formatting", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(2, 3).
			Width(domain.WidthDXA, 9000).
			Alignment(domain.AlignmentCenter).
			Row(0).
			Height(400).
			Cell(0).Text("Header 1").Bold().End().
			Cell(1).Text("Header 2").Bold().End().
			Cell(2).Text("Header 3").Bold().End().
			End().
			Row(1).
			Height(300).
			Cell(0).Text("Data 1").End().
			Cell(1).Text("Data 2").End().
			Cell(2).Text("Data 3").End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})

	t.Run("creates table with cell merging", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(2, 2).
			Row(0).
			Cell(0).
			Merge(2, 1).
			Text("Merged cell").
			End().
			End().
			Row(1).
			Cell(0).Text("Cell 1").End().
			Cell(1).Text("Cell 2").End().
			End().
			End()

		_, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
	})
}

func TestBuilder_ErrorAccumulation(t *testing.T) {
	t.Run("accumulates multiple errors", func(t *testing.T) {
		builder := NewDocumentBuilder()
		// Create a paragraph builder with errors
		builder.AddParagraph().
			Text("").                                // Error: empty text
			Bold().                                  // Error: no current run
			FontSize(0).                             // Error: invalid size
			Color(domain.Color{R: 255, G: 0, B: 0}). // Error: no current run
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})

	t.Run("stops on first error and returns it", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			FontSize(0). // Invalid font size
			Text("Valid text").
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error, got nil")
		}
	})
}

func TestOptions_Validation(t *testing.T) {
	t.Run("WithDefaultFont validates font name", func(t *testing.T) {
		// A paragraph must be added: Build() also fails on an empty document,
		// and without content that unrelated error would mask whether the
		// empty font name was actually rejected.
		builder := NewDocumentBuilder(
			WithDefaultFont(""),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for empty font name, got nil")
		}
		if doc != nil {
			t.Fatal("expected nil document, got non-nil")
		}
	})

	t.Run("WithDefaultFontSize validates font size", func(t *testing.T) {
		builder := NewDocumentBuilder(
			WithDefaultFontSize(0),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for invalid font size, got nil")
		}
		if doc != nil {
			t.Fatal("expected nil document, got non-nil")
		}
	})

	t.Run("WithTitle validates title", func(t *testing.T) {
		doc, err := NewDocumentBuilder(
			WithTitle(""),
		).Build()

		if err == nil {
			t.Fatal("expected error for empty title, got nil")
		}
		if doc != nil {
			t.Fatal("expected nil document, got non-nil")
		}
	})

	t.Run("WithAuthor validates author", func(t *testing.T) {
		doc, err := NewDocumentBuilder(
			WithAuthor(""),
		).Build()

		if err == nil {
			t.Fatal("expected error for empty author, got nil")
		}
		if doc != nil {
			t.Fatal("expected nil document, got non-nil")
		}
	})

	t.Run("WithLanguage validates language tag", func(t *testing.T) {
		// A paragraph must be added: Build() also fails on an empty document,
		// and without content that unrelated error would mask whether the
		// empty language tag was actually rejected.
		builder := NewDocumentBuilder(
			WithLanguage(""),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for empty language tag, got nil")
		}
		if doc != nil {
			t.Fatal("expected nil document, got non-nil")
		}
	})
}

func TestDocumentBuilder_Options(t *testing.T) {
	t.Run("WithPageSize sets page size", func(t *testing.T) {
		// The document's actual default page size is A4 (internal/core's
		// NewSection), not Letter — using Legal here means the assertion
		// fails if WithPageSize is a no-op, unlike a size that happens to
		// coincide with either default.
		builder := NewDocumentBuilder(
			WithPageSize(Legal),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		sections := doc.Sections()
		if len(sections) == 0 {
			t.Fatal("expected at least one section")
		}

		got := sections[0].PageSize()
		if got.Width != Legal.Width || got.Height != Legal.Height {
			t.Errorf("expected page size %+v, got %+v", Legal, got)
		}
	})

	t.Run("WithMargins sets margins", func(t *testing.T) {
		// NarrowMargins (720 on all four sides) differs from the section's
		// own default (1440) on every field WithMargins configures, so this
		// fails if the option is a no-op instead of passing by coincidence.
		builder := NewDocumentBuilder(
			WithMargins(NarrowMargins),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		sections := doc.Sections()
		if len(sections) == 0 {
			t.Fatal("expected at least one section")
		}

		got := sections[0].Margins()
		if got.Top != NarrowMargins.Top || got.Bottom != NarrowMargins.Bottom ||
			got.Left != NarrowMargins.Left || got.Right != NarrowMargins.Right {
			t.Errorf("expected top/bottom/left/right %+v, got %+v", NarrowMargins, got)
		}
		// docx.Margins has no Header/Footer fields; domain.Margins does.
		// WithMargins must not zero them out — it should preserve whatever
		// the section already had (the section's own default, 720).
		if got.Header != domain.DefaultMargins.Header || got.Footer != domain.DefaultMargins.Footer {
			t.Errorf("expected header/footer to stay at the section default (720 each), got %+v", got)
		}
	})

	t.Run("WithMetadata sets document metadata", func(t *testing.T) {
		meta := &domain.Metadata{
			Title:   "Test Title",
			Creator: "Test Author",
			Subject: "Test Subject",
		}
		builder := NewDocumentBuilder(
			WithMetadata(meta),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		metadata := doc.Metadata()
		if metadata.Title != "Test Title" {
			t.Errorf("expected title 'Test Title', got %s", metadata.Title)
		}
		if metadata.Creator != "Test Author" {
			t.Errorf("expected author 'Test Author', got %s", metadata.Creator)
		}
		if metadata.Subject != "Test Subject" {
			t.Errorf("expected subject 'Test Subject', got %s", metadata.Subject)
		}
	})

	t.Run("WithSubject sets subject", func(t *testing.T) {
		builder := NewDocumentBuilder(
			WithSubject("Test Subject"),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		metadata := doc.Metadata()
		if metadata.Subject != "Test Subject" {
			t.Errorf("expected subject 'Test Subject', got %s", metadata.Subject)
		}
	})

	t.Run("WithStrictValidation enables strict validation", func(t *testing.T) {
		builder := NewDocumentBuilder(
			WithStrictValidation(),
		)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}
		if doc == nil {
			t.Fatal("expected document, got nil")
		}
	})
}

func TestDocumentBuilder_SetMetadata(t *testing.T) {
	t.Run("sets metadata on builder", func(t *testing.T) {
		builder := NewDocumentBuilder()
		meta := &domain.Metadata{
			Title:   "Title",
			Creator: "Author",
			Subject: "Subject",
		}
		builder.SetMetadata(meta)
		builder.AddParagraph().Text("Test").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		metadata := doc.Metadata()
		if metadata.Title != "Title" {
			t.Errorf("expected title 'Title', got %s", metadata.Title)
		}
		if metadata.Creator != "Author" {
			t.Errorf("expected creator 'Author', got %s", metadata.Creator)
		}
	})
}

func TestDocumentBuilder_Footer(t *testing.T) {
	t.Run("adds footer to section", func(t *testing.T) {
		builder := NewDocumentBuilder()
		secBuilder := builder.DefaultSection()

		footer, err := secBuilder.Footer(domain.FooterDefault)
		if err != nil {
			t.Fatalf("expected footer, got error %v", err)
		}

		para, err := footer.AddParagraph()
		if err != nil {
			t.Fatalf("expected paragraph in footer, got %v", err)
		}

		run, err := para.AddRun()
		if err != nil {
			t.Fatalf("expected run in footer paragraph, got %v", err)
		}

		run.AddText("Footer text")
		secBuilder.End()
		builder.AddParagraph().Text("Content").End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		sections := doc.Sections()
		if len(sections) == 0 {
			t.Fatal("expected at least one section")
		}

		// Footer should be present
		footer2, err := sections[0].Footer(domain.FooterDefault)
		if err != nil || footer2 == nil {
			t.Fatal("expected footer in section")
		}
	})
}

func TestDocumentBuilder_SectionAccess(t *testing.T) {
	t.Run("Section returns current section", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().Text("Test").End()

		secBuilder := builder.DefaultSection()
		section := secBuilder.Section()
		if section == nil {
			t.Fatal("expected section, got nil")
		}

		// Should be able to use the returned section
		secBuilder.Orientation(domain.OrientationLandscape).End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		sections := doc.Sections()
		if len(sections) == 0 {
			t.Fatal("expected at least one section")
		}
	})
}

func TestFieldCreationFunctions(t *testing.T) {
	t.Run("NewField creates field", func(t *testing.T) {
		field := NewField(domain.FieldTypePageNumber)
		if field == nil {
			t.Fatal("expected field, got nil")
		}
		if field.Type() != domain.FieldTypePageNumber {
			t.Errorf("expected FieldTypePageNumber, got %v", field.Type())
		}
	})

	t.Run("NewPageNumberField creates page number field", func(t *testing.T) {
		field := NewPageNumberField()
		if field == nil {
			t.Fatal("expected field, got nil")
		}
		if field.Type() != domain.FieldTypePageNumber {
			t.Errorf("expected FieldTypePageNumber, got %v", field.Type())
		}
	})

	t.Run("NewPageCountField creates page count field", func(t *testing.T) {
		field := NewPageCountField()
		if field == nil {
			t.Fatal("expected field, got nil")
		}
		// FieldTypePageCount is an alias for FieldTypeNumPages
		fieldType := field.Type()
		if fieldType != domain.FieldTypeNumPages && fieldType != domain.FieldTypePageCount {
			t.Errorf("expected FieldTypeNumPages or FieldTypePageCount, got %v", fieldType)
		}
	})

	t.Run("NewTOCField creates TOC field", func(t *testing.T) {
		switches := map[string]string{
			"levels":     "1-3",
			"hyperlinks": "true",
		}
		field := NewTOCField(switches)
		if field == nil {
			t.Fatal("expected field, got nil")
		}
		if field.Type() != domain.FieldTypeTOC {
			t.Errorf("expected FieldTypeTOC, got %v", field.Type())
		}
	})

	t.Run("NewHyperlinkField creates hyperlink field", func(t *testing.T) {
		field := NewHyperlinkField("https://example.com", "Example")
		if field == nil {
			t.Fatal("expected field, got nil")
		}
		if field.Type() != domain.FieldTypeHyperlink {
			t.Errorf("expected FieldTypeHyperlink, got %v", field.Type())
		}
	})

	t.Run("NewStyleRefField creates style ref field", func(t *testing.T) {
		field := NewStyleRefField("Heading 1")
		if field == nil {
			t.Fatal("expected field, got nil")
		}
		if field.Type() != domain.FieldTypeStyleRef {
			t.Errorf("expected FieldTypeStyleRef, got %v", field.Type())
		}
	})
}

// TestTOCFieldSwitches_SingleBackslashInSavedXML is an end-to-end regression
// test: buildTOCCode and getDefaultCode's TOC branch built their switches as
// Go raw string literals (`\\o`), which is two literal backslashes, not one
// escaped backslash. XML chardata escaping never touches a bare backslash,
// so that doubled backslash reached word/document.xml verbatim, and Word
// treats "\\o" as an unrecognized switch — the TOC field code never actually
// applied any of \o, \h, \n, \p, \z, or \u. The saved XML must carry exactly
// one backslash per switch.
func TestTOCFieldSwitches_SingleBackslashInSavedXML(t *testing.T) {
	doc := NewDocument()
	para, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	run, err := para.AddRun()
	if err != nil {
		t.Fatalf("AddRun: %v", err)
	}
	if err := run.AddField(NewTOCField(map[string]string{"hidePageNumbers": "true", "hideTabLeader": "true"})); err != nil {
		t.Fatalf("AddField: %v", err)
	}

	documentXML := readZipPart(t, doc, "word/document.xml")

	if strings.Contains(documentXML, `\\`) {
		t.Errorf("document.xml contains a doubled backslash — TOC switches would be inert in Word: %s", documentXML)
	}
	// XML chardata escaping turns the switch's literal '"' into &#34;, so the
	// quoted levels argument is checked separately from the plain switches.
	if !strings.Contains(documentXML, `\o &#34;1-3&#34;`) {
		t.Errorf("document.xml missing \\o switch with levels: %s", documentXML)
	}
	for _, want := range []string{`\h`, `\n`, `\p`, `\z`, `\u`} {
		if !strings.Contains(documentXML, want) {
			t.Errorf("document.xml missing switch %q: %s", want, documentXML)
		}
	}
}

func TestTableBuilder_Style(t *testing.T) {
	t.Run("sets table style", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddTable(1, 1).
			Style(domain.TableStyleGrid).
			Row(0).Cell(0).Text("Cell 1").End().End().
			End()

		doc, err := builder.Build()
		if err != nil {
			t.Fatalf("expected no error, got %v", err)
		}

		tables := doc.Tables()
		if len(tables) == 0 {
			t.Fatal("expected at least one table")
		}
	})
}

func TestParagraphBuilder_AddImage(t *testing.T) {
	t.Run("AddImage fails with empty path", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Before image").
			AddImage("").
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for empty image path, got nil")
		}
	})

	t.Run("AddImageWithSize fails with empty path", func(t *testing.T) {
		builder := NewDocumentBuilder()
		size := domain.NewImageSize(100, 100)
		builder.AddParagraph().
			Text("Before image").
			AddImageWithSize("", size).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for empty image path, got nil")
		}
	})

	t.Run("AddImageWithPosition fails with empty path", func(t *testing.T) {
		builder := NewDocumentBuilder()
		size := domain.NewImageSize(100, 100)
		pos := domain.DefaultImagePosition()
		builder.AddParagraph().
			Text("Before image").
			AddImageWithPosition("", size, pos).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for empty image path, got nil")
		}
	})

	t.Run("AddImageFromBytes fails with empty data", func(t *testing.T) {
		builder := NewDocumentBuilder()
		builder.AddParagraph().
			Text("Before image").
			AddImageFromBytes(nil, domain.ImageFormatPNG).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for nil image data, got nil")
		}
	})

	t.Run("AddImageFromBytesWithSize fails with empty data", func(t *testing.T) {
		builder := NewDocumentBuilder()
		size := domain.NewImageSize(100, 100)
		builder.AddParagraph().
			Text("Before image").
			AddImageFromBytesWithSize(nil, domain.ImageFormatPNG, size).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for nil image data, got nil")
		}
	})

	t.Run("AddImageFromBytesWithPosition fails with empty data", func(t *testing.T) {
		builder := NewDocumentBuilder()
		size := domain.NewImageSize(100, 100)
		pos := domain.DefaultImagePosition()
		builder.AddParagraph().
			Text("Before image").
			AddImageFromBytesWithPosition(nil, domain.ImageFormatPNG, size, pos).
			End()

		_, err := builder.Build()
		if err == nil {
			t.Fatal("expected error for nil image data, got nil")
		}
	})
}

func TestWithLanguage_WritesLanguageDefaults(t *testing.T) {
	builder := NewDocumentBuilder(
		WithLanguage("es-MX"),
	)
	builder.AddParagraph().Text("Hola").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	if !strings.Contains(styles, `<w:docDefaults>`) {
		t.Error("expected word/styles.xml to contain w:docDefaults")
	}
	if !strings.Contains(styles, `<w:lang w:val="es-MX"`) {
		t.Errorf("expected word/styles.xml to contain w:lang w:val=\"es-MX\", got: %s", styles)
	}
	// CT_Styles requires docDefaults before latentStyles; Word rejects the
	// reverse order. This guards the internal/xml.Styles field order.
	docDefaultsIdx := strings.Index(styles, "w:docDefaults")
	latentStylesIdx := strings.Index(styles, "w:latentStyles")
	if docDefaultsIdx == -1 || latentStylesIdx == -1 || docDefaultsIdx > latentStylesIdx {
		t.Error("expected w:docDefaults to precede w:latentStyles in word/styles.xml")
	}

	settings := readZipPart(t, doc, "word/settings.xml")
	if !strings.Contains(settings, `<w:themeFontLang w:val="es-MX"`) {
		t.Errorf("expected word/settings.xml to contain w:themeFontLang w:val=\"es-MX\", got: %s", settings)
	}
}

func TestWithLanguageEx_WritesEastAsiaAndBidi(t *testing.T) {
	builder := NewDocumentBuilder(
		WithLanguageEx(Language{
			Val:      "en-US",
			EastAsia: "ja-JP",
			Bidi:     "ar-SA",
		}),
	)
	builder.AddParagraph().Text("Test").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	for _, want := range []string{`w:val="en-US"`, `w:eastAsia="ja-JP"`, `w:bidi="ar-SA"`} {
		if !strings.Contains(styles, want) {
			t.Errorf("expected word/styles.xml to contain %s, got: %s", want, styles)
		}
	}

	settings := readZipPart(t, doc, "word/settings.xml")
	for _, want := range []string{`w:val="en-US"`, `w:eastAsia="ja-JP"`, `w:bidi="ar-SA"`} {
		if !strings.Contains(settings, want) {
			t.Errorf("expected word/settings.xml to contain %s, got: %s", want, settings)
		}
	}
}

// TestWithoutLanguage_NoRegression guards against the failure mode this
// feature was built to avoid: language state silently going nowhere. Without
// WithLanguage, no w:lang/themeFontLang should appear anywhere in the output.
//
// w:docDefaults itself is expected regardless of language: it always carries
// the document's default paragraph spacing (w:pPrDefault, 0/0/240) so that a
// paragraph without its own spacing renders the same whether or not a
// language was configured — see the zero-paragraph-spacing fix.
func TestWithoutLanguage_NoRegression(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Test").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	if strings.Contains(styles, "w:lang") {
		t.Errorf("expected no w:lang without WithLanguage, got: %s", styles)
	}

	settings := readZipPart(t, doc, "word/settings.xml")
	if strings.Contains(settings, "themeFontLang") {
		t.Errorf("expected no w:themeFontLang without WithLanguage, got: %s", settings)
	}
}

// TestWithLanguageEx_SingleScriptTag guards against a real bug found in
// code review: SetLanguage used to reject any Language whose Val was empty,
// even when EastAsia or Bidi was set — but <w:lang w:eastAsia="ja-JP"/> with
// no w:val is valid OOXML, and WithLanguageEx is documented for exactly this
// mixed-script case.
func TestWithLanguageEx_SingleScriptTag(t *testing.T) {
	builder := NewDocumentBuilder(
		WithLanguageEx(Language{EastAsia: "ja-JP"}),
	)
	builder.AddParagraph().Text("Test").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error for EastAsia-only language, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	if !strings.Contains(styles, `w:eastAsia="ja-JP"`) {
		t.Errorf("expected word/styles.xml to contain w:eastAsia=\"ja-JP\", got: %s", styles)
	}

	// themeFontLangXML used to gate on Val alone; an EastAsia/Bidi-only
	// language silently dropped w:themeFontLang from settings.xml entirely.
	settings := readZipPart(t, doc, "word/settings.xml")
	if !strings.Contains(settings, `w:eastAsia="ja-JP"`) {
		t.Errorf("expected word/settings.xml to contain w:eastAsia=\"ja-JP\", got: %s", settings)
	}
}

// TestWithLanguageEx_OptionReuseDoesNotAlias guards against a closure bug:
// WithLanguageEx's returned Option used to capture &lang from its own
// parameter, so invoking the same Option value against two Configs left both
// pointing at one shared Language.
func TestWithLanguageEx_OptionReuseDoesNotAlias(t *testing.T) {
	opt := WithLanguageEx(Language{Val: "en-US"})

	c1 := &Config{}
	c2 := &Config{}
	opt(c1)
	opt(c2)

	if c1.Language == c2.Language {
		t.Fatal("expected independent *Language per Config from reusing one Option, got the same pointer")
	}
}

// TestLanguage_ReturnsDefensiveCopy guards against Document.Language()
// handing out its internal pointer: mutating the result must not affect the
// document's actual state, matching the sibling BackgroundColor() convention.
func TestLanguage_ReturnsDefensiveCopy(t *testing.T) {
	builder := NewDocumentBuilder(WithLanguage("es-MX"))
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	got := doc.Language()
	if got == nil {
		t.Fatal("expected non-nil language")
	}
	got.Val = "MUTATED"

	again := doc.Language()
	if again.Val != "es-MX" {
		t.Errorf("expected mutation of returned value not to affect document state, got Val=%q", again.Val)
	}
}

// TestOpenDocument_HydratesLanguage guards against the reader silently
// dropping a language that was actually saved: Document.Language() must
// reflect what styles.xml's docDefaults declares after a round-trip.
func TestOpenDocument_HydratesLanguage(t *testing.T) {
	builder := NewDocumentBuilder(
		WithLanguageEx(Language{Val: "en-US", EastAsia: "ja-JP"}),
	)
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}

	reopened, err := OpenDocumentFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes failed: %v", err)
	}

	lang := reopened.Language()
	if lang == nil {
		t.Fatal("expected Language() to reflect the hydrated language, got nil")
	}
	if lang.Val != "en-US" || lang.EastAsia != "ja-JP" {
		t.Errorf("expected hydrated {Val: en-US, EastAsia: ja-JP}, got %+v", *lang)
	}
}

// TestSetLanguage_RejectsRoundTrippedDocument guards against the silent
// no-op found in code review: SetLanguage returning nil on a document opened
// from an existing .docx, even though styles.xml/settings.xml are written
// verbatim on save and the language could never actually reach the file.
func TestSetLanguage_RejectsRoundTrippedDocument(t *testing.T) {
	builder := NewDocumentBuilder(WithLanguage("en-US"))
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}

	reopened, err := OpenDocumentFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes failed: %v", err)
	}

	if err := reopened.SetLanguage(&domain.Language{Val: "fr-FR"}); err == nil {
		t.Fatal("expected SetLanguage to error on a round-tripped document, got nil")
	}

	// Confirm the rejection is loud, not a silent partial-apply: the
	// original language must survive a save untouched.
	var buf2 bytes.Buffer
	if _, err := reopened.WriteTo(&buf2); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}
	reopened2, err := OpenDocumentFromBytes(buf2.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes failed: %v", err)
	}
	if lang := reopened2.Language(); lang == nil || lang.Val != "en-US" {
		t.Errorf("expected original en-US to survive untouched, got %+v", lang)
	}
}

// TestSetLanguage_RejectsPartiallyPreservedDocument guards against the
// mismatched-gate bug found in code review: styles.xml and settings.xml used
// different preservation checks, so a document with styles.xml preserved but
// no settings.xml part (settings.xml is optional; non-Word producers omit
// it) applied a new language to only one of the two parts. SetLanguage must
// now reject uniformly, regardless of which specific part is preserved.
func TestSetLanguage_RejectsPartiallyPreservedDocument(t *testing.T) {
	builder := NewDocumentBuilder(WithLanguage("en-US"))
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}

	stripped := removeZipEntry(t, buf.Bytes(), "word/settings.xml")

	reopened, err := OpenDocumentFromBytes(stripped)
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes failed: %v", err)
	}

	if err := reopened.SetLanguage(&domain.Language{Val: "fr-FR"}); err == nil {
		t.Fatal("expected SetLanguage to error when styles.xml is preserved even without settings.xml, got nil")
	}
}

// removeZipEntry returns a copy of a ZIP archive's bytes with the named
// entry removed, for constructing a .docx missing an optional part.
func removeZipEntry(t *testing.T, data []byte, name string) []byte {
	t.Helper()

	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("failed to read source ZIP: %v", err)
	}

	var out bytes.Buffer
	zw := zip.NewWriter(&out)
	for _, f := range zr.File {
		if f.Name == name {
			continue
		}
		w, err := zw.Create(f.Name)
		if err != nil {
			t.Fatalf("failed to create entry %s: %v", f.Name, err)
		}
		rc, err := f.Open()
		if err != nil {
			t.Fatalf("failed to open entry %s: %v", f.Name, err)
		}
		if _, err := io.Copy(w, rc); err != nil {
			rc.Close()
			t.Fatalf("failed to copy entry %s: %v", f.Name, err)
		}
		rc.Close()
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("failed to finalize ZIP: %v", err)
	}
	return out.Bytes()
}

// headingParagraphXML returns the <w:p>...</w:p> fragment of the first
// paragraph in document.xml carrying the Heading1 style, for tests that need
// to inspect a specific paragraph's direct formatting rather than the whole
// document.
func headingParagraphXML(t *testing.T, doc domain.Document) string {
	t.Helper()
	docXML := readZipPart(t, doc, "word/document.xml")

	paraPattern := regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`)
	for _, p := range paraPattern.FindAllString(docXML, -1) {
		if strings.Contains(p, `w:val="Heading1"`) {
			return p
		}
	}
	t.Fatal("no Heading1 paragraph found in word/document.xml")
	return ""
}

// TestBuilder_HeadingParagraphNoDirectSpacing guards against the #63
// regression class through the full public pipeline (NewDocumentBuilder ->
// Build -> WriteTo -> real ZIP), not just the internal serializer unit test:
// a Heading1 paragraph that never sets its own spacing must not carry direct
// <w:spacing>, so it inherits the style's own value instead of docDefaults'
// 0/0.
func TestBuilder_HeadingParagraphNoDirectSpacing(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Intro").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	heading, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	if err := heading.SetStyle(domain.StyleIDHeading1); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	if _, err := heading.AddRun(); err != nil {
		t.Fatalf("AddRun: %v", err)
	}

	fragment := headingParagraphXML(t, doc)
	if strings.Contains(fragment, "<w:spacing") {
		t.Errorf("expected no direct w:spacing on a Heading1 paragraph that didn't set its own, got: %s", fragment)
	}
}

// TestBuilder_ExplicitZeroSpacingOnHeadingIsHonored is the positive
// counterpart: once the paragraph explicitly asks for SetSpacingAfter(0), it
// must appear in the generated document.xml, overriding the Heading1 style.
func TestBuilder_ExplicitZeroSpacingOnHeadingIsHonored(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Intro").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	heading, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	if err := heading.SetStyle(domain.StyleIDHeading1); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	if err := heading.SetSpacingAfter(0); err != nil {
		t.Fatalf("SetSpacingAfter: %v", err)
	}
	if _, err := heading.AddRun(); err != nil {
		t.Fatalf("AddRun: %v", err)
	}

	fragment := headingParagraphXML(t, doc)
	if !strings.Contains(fragment, `w:after="0"`) {
		t.Errorf(`expected w:after="0" on a Heading1 paragraph with an explicit SetSpacingAfter(0), got: %s`, fragment)
	}
}

// TestOpenDocument_RoundTripsExplicitZeroSpacing confirms an explicit
// SetSpacingAfter(0) on a styled paragraph survives a full open+resave round
// trip: the reader (internal/reader/reconstruct.go) only calls SetSpacingAfter
// when the source XML actually carries a w:after attribute, so re-opening and
// re-saving must set the tracking flag again rather than losing it.
func TestOpenDocument_RoundTripsExplicitZeroSpacing(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Intro").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	heading, err := doc.AddParagraph()
	if err != nil {
		t.Fatalf("AddParagraph: %v", err)
	}
	if err := heading.SetStyle(domain.StyleIDHeading1); err != nil {
		t.Fatalf("SetStyle: %v", err)
	}
	if err := heading.SetSpacingAfter(0); err != nil {
		t.Fatalf("SetSpacingAfter: %v", err)
	}
	if _, err := heading.AddRun(); err != nil {
		t.Fatalf("AddRun: %v", err)
	}

	var buf bytes.Buffer
	if _, err := doc.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo failed: %v", err)
	}

	reopened, err := OpenDocumentFromBytes(buf.Bytes())
	if err != nil {
		t.Fatalf("OpenDocumentFromBytes failed: %v", err)
	}

	var resaved bytes.Buffer
	if _, err := reopened.WriteTo(&resaved); err != nil {
		t.Fatalf("WriteTo (resave) failed: %v", err)
	}

	docXML := string(zipPart(t, resaved.Bytes(), "word/document.xml"))
	paraPattern := regexp.MustCompile(`(?s)<w:p[ >].*?</w:p>`)
	var fragment string
	for _, p := range paraPattern.FindAllString(docXML, -1) {
		if strings.Contains(p, `w:val="Heading1"`) {
			fragment = p
			break
		}
	}
	if fragment == "" {
		t.Fatal("no Heading1 paragraph found after round trip")
	}
	if !strings.Contains(fragment, `w:after="0"`) {
		t.Errorf(`expected w:after="0" to survive an open+resave round trip, got: %s`, fragment)
	}
}

// TestWithDefaultFont_WritesDocDefaults pins #45: WithDefaultFont used to be
// a silent no-op (the Config field was set but NewDocumentBuilder never read
// it), so the font name never reached the generated document at all.
func TestWithDefaultFont_WritesDocDefaults(t *testing.T) {
	builder := NewDocumentBuilder(
		WithDefaultFont("Georgia"),
	)
	builder.AddParagraph().Text("Test").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	docDefaults := docDefaultsFragment(t, styles)
	if !strings.Contains(docDefaults, `w:ascii="Georgia"`) || !strings.Contains(docDefaults, `w:hAnsi="Georgia"`) {
		t.Errorf("expected docDefaults to reference Georgia, got: %s", docDefaults)
	}
}

// TestWithDefaultFontSize_WritesDocDefaults mirrors
// TestWithDefaultFont_WritesDocDefaults for the size half of the same bug.
func TestWithDefaultFontSize_WritesDocDefaults(t *testing.T) {
	builder := NewDocumentBuilder(
		WithDefaultFontSize(32), // 16pt
	)
	builder.AddParagraph().Text("Test").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	docDefaults := docDefaultsFragment(t, styles)
	if !strings.Contains(docDefaults, `<w:sz w:val="32"`) {
		t.Errorf("expected docDefaults to contain w:sz w:val=\"32\", got: %s", docDefaults)
	}
	if !strings.Contains(docDefaults, `<w:szCs w:val="32"`) {
		t.Errorf("expected docDefaults to contain w:szCs w:val=\"32\", got: %s", docDefaults)
	}
}

// TestWithoutBuilderOptions_NoRegression is the byte-identity guard for #45:
// a builder with none of WithDefaultFont/WithDefaultFontSize/WithPageSize/
// WithMargins set must produce output identical to before those options
// were wired up — no docDefaults rFonts/sz, A4 page size, 1440 margins.
// Unlike the other tests in this file, this one must pass before and after
// the fix; it exists to catch the fix accidentally becoming the new default.
func TestWithoutBuilderOptions_NoRegression(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Test").End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	docDefaults := docDefaultsFragment(t, styles)
	if strings.Contains(docDefaults, "w:rFonts") {
		t.Errorf("expected no docDefaults w:rFonts without WithDefaultFont, got: %s", docDefaults)
	}
	if strings.Contains(docDefaults, "<w:sz ") || strings.Contains(docDefaults, "<w:szCs ") {
		t.Errorf("expected no docDefaults w:sz/w:szCs without WithDefaultFontSize, got: %s", docDefaults)
	}

	sections := doc.Sections()
	if len(sections) == 0 {
		t.Fatal("expected at least one section")
	}
	if got := sections[0].PageSize(); got != domain.PageSizeA4 {
		t.Errorf("expected default page size to stay A4, got %+v", got)
	}
	if got := sections[0].Margins(); got != domain.DefaultMargins {
		t.Errorf("expected default margins to stay %+v, got %+v", domain.DefaultMargins, got)
	}
}

// TableBuilder.Layout sets the table layout, and it reaches document.xml.
func TestTableBuilder_Layout(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddTable(1, 1).
		Layout(domain.TableLayoutFixed).
		Row(0).Cell(0).Text("Celda").End().End().
		End()

	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	if got := doc.Tables()[0].Layout(); got != domain.TableLayoutFixed {
		t.Fatalf("Layout() = %v, want TableLayoutFixed", got)
	}
	if body := readZipPart(t, doc, "word/document.xml"); !strings.Contains(body, `<w:tblLayout w:type="fixed">`) {
		t.Errorf("document.xml has no fixed w:tblLayout:\n%s", body)
	}

	bad := NewDocumentBuilder()
	bad.AddTable(1, 1).Layout(domain.TableLayout(7)).End()
	if _, err := bad.Build(); err == nil {
		t.Error("Layout with an invalid value did not return an error")
	}
}

// buildDeterminismDoc assembles a document that exercises every place where
// output order used to depend on Go's map iteration order: many styles
// (built-in and custom), several relationships (hyperlinks), images, a table,
// and every type of header and footer.
func buildDeterminismDoc(t *testing.T) domain.Document {
	t.Helper()

	builder := NewDocumentBuilder()
	builder.SetMetadata(&domain.Metadata{
		Title:    "Determinism",
		Creator:  "docxgo",
		Created:  "2024-01-02T03:04:05Z",
		Modified: "2024-01-02T03:04:05Z",
	})
	builder.AddParagraph().Text("Intro").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	sm := doc.StyleManager()
	for _, id := range []string{"CustomA", "CustomB", "CustomC", "CustomD", "CustomE"} {
		style := NewParagraphStyle(id, "Style "+id)
		if err := style.SetSpacingAfter(120); err != nil {
			t.Fatalf("SetSpacingAfter: %v", err)
		}
		if err := sm.AddStyle(style); err != nil {
			t.Fatalf("AddStyle(%s): %v", id, err)
		}
	}

	for _, url := range []string{
		"https://example.com/a",
		"https://example.com/b",
		"https://example.com/c",
		"https://example.com/d",
		"https://example.com/e",
		"https://example.com/f",
	} {
		para, err := doc.AddParagraph()
		if err != nil {
			t.Fatalf("AddParagraph: %v", err)
		}
		if _, err := para.AddHyperlink(url, url); err != nil {
			t.Fatalf("AddHyperlink(%s): %v", url, err)
		}
	}

	image := encodeTestPNG(t)
	for i := 0; i < 11; i++ {
		para, err := doc.AddParagraph()
		if err != nil {
			t.Fatalf("AddParagraph: %v", err)
		}
		if _, err := para.AddImageFromBytes(image, domain.ImageFormatPNG); err != nil {
			t.Fatalf("AddImageFromBytes: %v", err)
		}
	}

	section, err := doc.DefaultSection()
	if err != nil {
		t.Fatalf("DefaultSection: %v", err)
	}
	for i := 0; i < 3; i++ {
		header, err := section.Header(domain.HeaderType(i))
		if err != nil {
			t.Fatalf("Header(%d): %v", i, err)
		}
		footer, err := section.Footer(domain.FooterType(i))
		if err != nil {
			t.Fatalf("Footer(%d): %v", i, err)
		}
		for _, part := range []interface {
			AddParagraph() (domain.Paragraph, error)
		}{header, footer} {
			para, err := part.AddParagraph()
			if err != nil {
				t.Fatalf("AddParagraph: %v", err)
			}
			// A hyperlink gives each part a .rels file of its own.
			if _, err := para.AddHyperlink("https://example.com/part", "link"); err != nil {
				t.Fatalf("AddHyperlink: %v", err)
			}
		}
	}

	table, err := doc.AddTable(2, 2)
	if err != nil {
		t.Fatalf("AddTable: %v", err)
	}
	for r := 0; r < 2; r++ {
		row, err := table.Row(r)
		if err != nil {
			t.Fatalf("Row(%d): %v", r, err)
		}
		for c := 0; c < 2; c++ {
			cell, err := row.Cell(c)
			if err != nil {
				t.Fatalf("Cell(%d): %v", c, err)
			}
			para, err := cell.AddParagraph()
			if err != nil {
				t.Fatalf("cell AddParagraph: %v", err)
			}
			run, err := para.AddRun()
			if err != nil {
				t.Fatalf("cell AddRun: %v", err)
			}
			run.SetText("cell")
		}
	}

	return doc
}

// TestWriteTo_IsDeterministic guards against map-iteration order leaking into
// the package: the same document written repeatedly must be byte-identical,
// ZIP container included.
func TestWriteTo_IsDeterministic(t *testing.T) {
	const runs = 50

	var first []byte
	for i := 0; i < runs; i++ {
		var buf bytes.Buffer
		if _, err := buildDeterminismDoc(t).WriteTo(&buf); err != nil {
			t.Fatalf("run %d: WriteTo failed: %v", i, err)
		}
		if i == 0 {
			first = buf.Bytes()
			continue
		}
		if !bytes.Equal(first, buf.Bytes()) {
			t.Fatalf("run %d produced different bytes than run 0 (%d vs %d bytes)", i, buf.Len(), len(first))
		}
	}
}

// Saving an opened document writes back the parts it was read from, which the
// package also keeps in maps.
func TestWriteTo_OpenedDocumentIsDeterministic(t *testing.T) {
	source := saveBytes(t, buildDeterminismDoc(t))

	var first []byte
	for i := 0; i < 50; i++ {
		doc, err := OpenDocumentFromBytes(source)
		if err != nil {
			t.Fatalf("OpenDocumentFromBytes: %v", err)
		}
		got := saveBytes(t, doc)
		if i == 0 {
			first = got
			continue
		}
		if !bytes.Equal(first, got) {
			t.Fatalf("run %d produced different bytes than run 0", i)
		}
	}
}

// Relationships are written in ID order (rId2 before rId10), not in the
// random order of the map that stores them.
func TestWriteTo_RelationshipsAreOrderedByID(t *testing.T) {
	doc := buildDeterminismDoc(t)
	for i := 0; i < 8; i++ {
		para, err := doc.AddParagraph()
		if err != nil {
			t.Fatalf("AddParagraph: %v", err)
		}
		if _, err := para.AddHyperlink("https://example.com/more/"+string(rune('a'+i)), "link"); err != nil {
			t.Fatalf("AddHyperlink: %v", err)
		}
	}

	rels := readZipPart(t, doc, "word/_rels/document.xml.rels")
	ids := regexp.MustCompile(`Id="rId(\d+)"`).FindAllStringSubmatch(rels, -1)
	if len(ids) < 12 {
		t.Fatalf("expected at least 12 relationships to cross the rId9/rId10 boundary, got %d:\n%s", len(ids), rels)
	}

	prev := 0
	for _, m := range ids {
		n, err := strconv.Atoi(m[1])
		if err != nil {
			t.Fatalf("bad relationship id %q: %v", m[0], err)
		}
		if n <= prev {
			t.Fatalf("relationship rId%d written after rId%d; want ascending order:\n%s", n, prev, rels)
		}
		prev = n
	}
}

// styleFragment extracts the <w:style> element with the given style ID from a
// styles.xml string.
func styleFragment(t *testing.T, stylesXML, styleID string) string {
	t.Helper()
	re := regexp.MustCompile(`(?s)<w:style [^>]*w:styleId="` + regexp.QuoteMeta(styleID) + `".*?</w:style>`)
	frag := re.FindString(stylesXML)
	if frag == "" {
		t.Fatalf("style %q not found in styles.xml", styleID)
	}
	return frag
}

// A property that is set explicitly on a style is written even when its value
// equals the library default; otherwise the style would silently inherit the
// value of its base style instead of the one the caller chose.
func TestCustomStyle_ExplicitDefaultValuesAreWritten(t *testing.T) {
	tests := []struct {
		name string
		set  func(domain.ParagraphStyle) error
		want string
	}{
		{"font", func(s domain.ParagraphStyle) error { return s.SetFont(domain.Font{Name: "Calibri"}) }, `w:ascii="Calibri"`},
		{"size", func(s domain.ParagraphStyle) error { return s.SetSize(22) }, `<w:sz w:val="22">`},
		{"color", func(s domain.ParagraphStyle) error { return s.SetColor(domain.ColorBlack) }, `<w:color w:val="000000">`},
		{"bold false", func(s domain.ParagraphStyle) error { return s.SetBold(false) }, `<w:b w:val="false">`},
		{"italic false", func(s domain.ParagraphStyle) error { return s.SetItalic(false) }, `<w:i w:val="false">`},
		{"spacing before 0", func(s domain.ParagraphStyle) error { return s.SetSpacingBefore(0) }, `w:before="0"`},
		{"spacing after 0", func(s domain.ParagraphStyle) error { return s.SetSpacingAfter(0) }, `w:after="0"`},
		{"left alignment", func(s domain.ParagraphStyle) error { return s.SetAlignment(domain.AlignmentLeft) }, `<w:jc w:val="left">`},
		{"single line spacing", func(s domain.ParagraphStyle) error { return s.SetLineSpacing(240) }, `w:line="240"`},
	}

	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	for i, tt := range tests {
		style := NewParagraphStyle("Explicit"+string(rune('A'+i)), tt.name)
		if err := tt.set(style); err != nil {
			t.Fatalf("%s: setter failed: %v", tt.name, err)
		}
		if err := doc.StyleManager().AddStyle(style); err != nil {
			t.Fatalf("%s: AddStyle failed: %v", tt.name, err)
		}
	}
	untouched := NewParagraphStyle("Untouched", "Untouched")
	if err := doc.StyleManager().AddStyle(untouched); err != nil {
		t.Fatalf("AddStyle failed: %v", err)
	}

	styles := readZipPart(t, doc, "word/styles.xml")
	for i, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			frag := styleFragment(t, styles, "Explicit"+string(rune('A'+i)))
			if !strings.Contains(frag, tt.want) {
				t.Errorf("expected style to contain %s, got:\n%s", tt.want, frag)
			}
		})
	}

	t.Run("unset properties stay omitted", func(t *testing.T) {
		frag := styleFragment(t, styles, "Untouched")
		for _, unexpected := range []string{"<w:rPr>", "<w:pPr>", "<w:sz ", "<w:color ", "<w:b "} {
			if strings.Contains(frag, unexpected) {
				t.Errorf("style with nothing set must not contain %s, got:\n%s", unexpected, frag)
			}
		}
	})
}

// Built-in styles hold library defaults, not explicit choices: they are not
// padded with default values until the caller edits them.
func TestBuiltInStyle_DefaultValuesWrittenOnlyAfterEdit(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	before := readZipPart(t, doc, "word/styles.xml")
	if frag := styleFragment(t, before, domain.StyleIDHeading6); strings.Contains(frag, `<w:b `) || strings.Contains(frag, `<w:sz `) {
		t.Errorf("unedited built-in style must not carry default values, got:\n%s", frag)
	}
	if frag := styleFragment(t, before, domain.StyleIDNoSpacing); strings.Contains(frag, "<w:pPr>") || strings.Contains(frag, "<w:rPr>") {
		t.Errorf("unedited NoSpacing style must stay empty, got:\n%s", frag)
	}

	style, err := doc.StyleManager().GetStyle(domain.StyleIDHeading6)
	if err != nil {
		t.Fatalf("GetStyle: %v", err)
	}
	ps, ok := style.(domain.ParagraphStyle)
	if !ok {
		t.Fatalf("Heading6 is %T, want a paragraph style", style)
	}
	if err := ps.SetBold(false); err != nil {
		t.Fatalf("SetBold: %v", err)
	}

	after := readZipPart(t, doc, "word/styles.xml")
	if frag := styleFragment(t, after, domain.StyleIDHeading6); !strings.Contains(frag, `<w:b w:val="false">`) {
		t.Errorf("edited built-in style must write the explicit value, got:\n%s", frag)
	}
}

// w:pgMar always carries w:gutter, as Word writes it, so that a section does
// not depend on how a consumer treats a missing attribute.
func TestWriteTo_SectionMarginsWriteGutter(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("Test").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	body := readZipPart(t, doc, "word/document.xml")
	pgMar := regexp.MustCompile(`<w:pgMar [^>]*>`).FindString(body)
	if pgMar == "" {
		t.Fatalf("document.xml has no w:pgMar:\n%s", body)
	}
	if !strings.Contains(pgMar, `w:gutter="0"`) {
		t.Errorf("w:pgMar has no w:gutter, got: %s", pgMar)
	}
}

// A tab at the edge of a run is content: without xml:space="preserve" Word
// trims it like any other surrounding whitespace.
func TestWriteTo_TabAtTextEdgeIsPreserved(t *testing.T) {
	builder := NewDocumentBuilder()
	builder.AddParagraph().Text("\tindented").End()
	builder.AddParagraph().Text("plain").End()
	doc, err := builder.Build()
	if err != nil {
		t.Fatalf("Build: %v", err)
	}

	body := readZipPart(t, doc, "word/document.xml")
	if !regexp.MustCompile(`<w:t xml:space="preserve">(\t|&#x9;)indented</w:t>`).MatchString(body) {
		t.Errorf("run starting with a tab must be written with xml:space=\"preserve\":\n%s", body)
	}
	if !strings.Contains(body, `<w:t>plain</w:t>`) {
		t.Errorf("plain run must stay without xml:space:\n%s", body)
	}
}
