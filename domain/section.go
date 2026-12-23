// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package domain

// Section represents a section in a document.
// Sections allow different page layouts within the same document.
type Section interface {
	// PageSize returns the page size for this section.
	PageSize() PageSize

	// SetPageSize sets the page size.
	SetPageSize(size PageSize) error

	// Margins returns the page margins.
	Margins() Margins

	// SetMargins sets the page margins.
	SetMargins(margins Margins) error

	// Orientation returns the page orientation.
	Orientation() Orientation

	// SetOrientation sets the page orientation.
	SetOrientation(orient Orientation) error

	// Columns returns the number of columns.
	Columns() int

	// SetColumns sets the number of columns.
	SetColumns(count int) error

	// LineNumbering returns the section's line numbering. The zero value means
	// lines are not numbered.
	LineNumbering() LineNumbering

	// SetLineNumbering numbers the section's lines in the margin. Word counts
	// the lines after wrapping the text. The zero value turns numbering off.
	SetLineNumbering(numbering LineNumbering) error

	// Header returns the header for this section.
	Header(headerType HeaderType) (Header, error)

	// Footer returns the footer for this section.
	Footer(footerType FooterType) (Footer, error)
}

// SectionBreakType represents the type of transition between sections.
type SectionBreakType int

// Section break type constants.
const (
	// SectionBreakTypeNextPage inserts a section break that starts the next section on a new page.
	SectionBreakTypeNextPage SectionBreakType = iota
	// SectionBreakTypeContinuous keeps the next section on the same page (continuous section).
	SectionBreakTypeContinuous
	// SectionBreakTypeEvenPage starts the next section on the next even-numbered page.
	SectionBreakTypeEvenPage
	// SectionBreakTypeOddPage starts the next section on the next odd-numbered page.
	SectionBreakTypeOddPage
)

// SectionBreak describes a section boundary inside the document body.
type SectionBreak struct {
	// Section contains the page settings that apply to the section ending at this break.
	Section Section
	// Type defines how the next section should start when this break is encountered.
	Type SectionBreakType
}

// Block represents a top-level document element in insertion order.
// Exactly one of Paragraph, Table, or SectionBreak will be non-nil.
type Block struct {
	Paragraph    Paragraph
	Table        Table
	SectionBreak *SectionBreak
}

// PageSize represents page dimensions in twips.
type PageSize struct {
	Width  int
	Height int
}

// Common page sizes (in twips: 1440 = 1 inch)
var (
	PageSizeA4      = PageSize{Width: 11906, Height: 16838} // 210mm x 297mm
	PageSizeLetter  = PageSize{Width: 12240, Height: 15840} // 8.5" x 11"
	PageSizeLegal   = PageSize{Width: 12240, Height: 20160} // 8.5" x 14"
	PageSizeA3      = PageSize{Width: 16838, Height: 23811} // 297mm x 420mm
	PageSizeTableid = PageSize{Width: 15840, Height: 24480} // 11" x 17"
)

// Margins represents page margins in twips.
type Margins struct {
	Top    int
	Right  int
	Bottom int
	Left   int
	Header int // Distance from top edge to header
	Footer int // Distance from bottom edge to footer
}

// DefaultMargins provides standard 1-inch margins (1440 twips).
var DefaultMargins = Margins{
	Top:    1440,
	Right:  1440,
	Bottom: 1440,
	Left:   1440,
	Header: 720,
	Footer: 720,
}

// LineNumbering describes the line numbers Word shows next to the text. Lines
// inside tables, headers and footers are not numbered.
type LineNumbering struct {
	// CountBy shows a number on every line whose number is a multiple of it:
	// 1 numbers every line, 5 shows 5, 10, 15 and so on (1-100).
	CountBy int
	// Start is the number of the first line (1-32767). 0 means 1.
	Start int
	// Distance is the space between the numbers and the text, in twips
	// (0-31680). 0 lets Word choose it.
	Distance int
	// Restart sets where the count starts again. The default is every page.
	Restart LineNumberRestart
}

// LineNumberRestart sets where line numbering starts again.
type LineNumberRestart int

// Line number restart constants.
const (
	LineNumberRestartNewPage    LineNumberRestart = iota // Restart on each page
	LineNumberRestartNewSection                          // Restart at the start of the section
	LineNumberRestartContinuous                          // Continue from the previous section
)

// Orientation represents page orientation.
type Orientation int

// Page orientation constants.
const (
	OrientationPortrait  Orientation = iota // Portrait orientation
	OrientationLandscape                    // Landscape orientation
)

// HeaderType represents different header types.
type HeaderType int

// Header type constants for different page scenarios.
const (
	HeaderDefault HeaderType = iota // Default header for all pages
	HeaderFirst                     // Header for first page
	HeaderEven                      // Header for even pages
)

// FooterType represents different footer types.
type FooterType int

// Footer type constants for different page scenarios.
const (
	FooterDefault FooterType = iota // Default footer for all pages
	FooterFirst                     // Footer for first page
	FooterEven                      // Footer for even pages
)

// Header represents a page header.
type Header interface {
	// AddParagraph adds a paragraph to the header.
	AddParagraph() (Paragraph, error)

	// Paragraphs returns all top-level paragraphs in the header, in insertion
	// order. A paragraph inside a table cell is not included here — use
	// Blocks to reach it, the same way Document.Paragraphs excludes cell
	// paragraphs.
	Paragraphs() []Paragraph

	// AddTable adds a table with the given number of rows and columns to the
	// header.
	AddTable(rows, cols int) (Table, error)

	// Tables returns all top-level tables in the header, in insertion order.
	Tables() []Table

	// Blocks returns every top-level element in the header — paragraphs and
	// tables — in insertion order. This is the authoritative ordering view;
	// Paragraphs and Tables are convenience filters over the same content.
	// A Block's SectionBreak field is never set for a header, since w:hdr
	// has no section properties of its own.
	Blocks() []Block
}

// Footer represents a page footer.
type Footer interface {
	// AddParagraph adds a paragraph to the footer.
	AddParagraph() (Paragraph, error)

	// Paragraphs returns all top-level paragraphs in the footer, in insertion
	// order. A paragraph inside a table cell is not included here — use
	// Blocks to reach it, the same way Document.Paragraphs excludes cell
	// paragraphs.
	Paragraphs() []Paragraph

	// AddTable adds a table with the given number of rows and columns to the
	// footer.
	AddTable(rows, cols int) (Table, error)

	// Tables returns all top-level tables in the footer, in insertion order.
	Tables() []Table

	// Blocks returns every top-level element in the footer — paragraphs and
	// tables — in insertion order. This is the authoritative ordering view;
	// Paragraphs and Tables are convenience filters over the same content.
	// A Block's SectionBreak field is never set for a footer, since w:ftr
	// has no section properties of its own.
	Blocks() []Block
}

// Style represents a paragraph or character style.
type Style interface {
	// ID returns the unique style identifier.
	ID() string

	// Name returns the style display name.
	Name() string

	// Type returns the style type (paragraph or character).
	Type() StyleType

	// BasedOn returns the style ID this style is based on.
	BasedOn() string

	// SetBasedOn sets the parent style.
	SetBasedOn(styleID string) error

	// Next returns the style ID to use for the next paragraph.
	Next() string

	// SetNext sets the next paragraph style.
	SetNext(styleID string) error

	// Font returns the font settings for this style.
	Font() Font

	// SetFont sets the font settings.
	SetFont(font Font) error

	// IsDefault returns whether this is a default style.
	IsDefault() bool

	// SetDefault marks this style as default for its type.
	SetDefault(isDefault bool) error

	// IsCustom returns whether this is a custom (user-defined) style.
	IsCustom() bool
}

// StyleType represents the type of style.
type StyleType int

// Style type constants for different document elements.
const (
	StyleTypeParagraph StyleType = iota // Paragraph style
	StyleTypeCharacter                  // Character/run style
	StyleTypeTable                      // Table style
	StyleTypeNumbering                  // Numbering style
)

// Field represents a field in a document (TOC, page number, etc.)
type Field interface {
	// Type returns the field type.
	Type() FieldType

	// Code returns the field code.
	Code() string

	// SetCode sets the field code.
	SetCode(code string) error

	// Result returns the field result (calculated value).
	Result() string

	// Update recalculates the field result.
	Update() error
}
