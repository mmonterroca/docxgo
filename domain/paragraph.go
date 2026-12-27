// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package domain

// Paragraph represents a paragraph in a document.
// A paragraph contains one or more runs of formatted text.
type Paragraph interface {
	// AddRun adds a new text run to the paragraph.
	AddRun() (Run, error)

	// AddField adds a field to the paragraph (TOC, page number, etc.)
	AddField(fieldType FieldType) (Field, error)

	// AddHyperlink adds a hyperlink to the paragraph.
	AddHyperlink(url, displayText string) (Run, error)

	// AddImage adds an image to the paragraph from a file path.
	// Returns the created Image object.
	AddImage(path string) (Image, error)

	// AddImageWithSize adds an image with custom dimensions.
	// If width or height is 0, maintains aspect ratio.
	AddImageWithSize(path string, size ImageSize) (Image, error)

	// AddImageWithPosition adds an image with custom positioning.
	AddImageWithPosition(path string, size ImageSize, pos ImagePosition) (Image, error)

	// AddImageFromBytes adds an image from raw byte data.
	// The format parameter specifies the image type (e.g., ImageFormatPNG).
	AddImageFromBytes(data []byte, format ImageFormat) (Image, error)

	// AddImageFromBytesWithSize adds an image from byte data with custom dimensions.
	AddImageFromBytesWithSize(data []byte, format ImageFormat, size ImageSize) (Image, error)

	// AddImageFromBytesWithPosition adds an image from byte data with custom positioning.
	AddImageFromBytesWithPosition(data []byte, format ImageFormat, size ImageSize, pos ImagePosition) (Image, error)

	// Images returns all images in this paragraph.
	Images() []Image

	// Runs returns all runs in this paragraph.
	Runs() []Run

	// Fields returns all fields in this paragraph.
	Fields() []Field

	// Text returns the plain text content of the paragraph.
	Text() string

	// Style returns the style applied to this paragraph.
	Style() Style

	// SetStyle applies a style by ID, such as StyleIDHeading1. In a document
	// opened from a file, saving uses the file's own version of the style, even
	// under a localized ID, and adds the definition if the file has none.
	SetStyle(styleName string) error

	// Alignment returns the paragraph's horizontal alignment.
	Alignment() Alignment

	// SetAlignment sets the paragraph's horizontal alignment.
	SetAlignment(align Alignment) error

	// Indent returns the paragraph's indentation settings.
	Indent() Indentation

	// SetIndent sets the paragraph's indentation. All four sides are set
	// together, so a side left at its zero value is indistinguishable from
	// one the caller didn't intend to touch — to set one side explicitly
	// (including to zero, overriding a style's own value on just that side)
	// without affecting the others, use SetIndentLeft/Right/FirstLine/Hanging.
	SetIndent(indent Indentation) error

	// SetIndentLeft sets only the left indentation, leaving the other three
	// sides untouched — unlike SetIndent, an explicit 0 here is distinguishable
	// from a side that was never set.
	SetIndentLeft(twips int) error

	// SetIndentRight is SetIndentLeft's counterpart for the right side.
	SetIndentRight(twips int) error

	// SetIndentFirstLine is SetIndentLeft's counterpart for the first-line
	// indent. It does not clear an existing hanging indent; SetIndent's
	// mutual-exclusivity check does not apply here, so a caller using both
	// this and SetIndentHanging is responsible for not setting both.
	SetIndentFirstLine(twips int) error

	// SetIndentHanging is SetIndentLeft's counterpart for the hanging indent.
	SetIndentHanging(twips int) error

	// SpacingBefore returns spacing before the paragraph (in twips).
	SpacingBefore() int

	// SetSpacingBefore sets spacing before the paragraph.
	SetSpacingBefore(twips int) error

	// SpacingAfter returns spacing after the paragraph (in twips).
	SpacingAfter() int

	// SetSpacingAfter sets spacing after the paragraph.
	SetSpacingAfter(twips int) error

	// LineSpacing returns the line spacing setting.
	LineSpacing() LineSpacing

	// SetLineSpacing sets the line spacing.
	SetLineSpacing(spacing LineSpacing) error

	// Numbering returns the numbering reference applied to this paragraph, if any.
	Numbering() (NumberingReference, bool)

	// SetNumbering applies a numbering reference (list id + level) to the paragraph.
	SetNumbering(ref NumberingReference) error

	// ClearNumbering removes any numbering reference from the paragraph.
	ClearNumbering()

	// Borders returns the paragraph borders.
	Borders() ParagraphBorders

	// SetBorders sets all paragraph borders at once.
	SetBorders(borders ParagraphBorders) error

	// SetBorderTop sets the top border.
	SetBorderTop(border BorderStyle) error

	// SetBorderBottom sets the bottom border.
	SetBorderBottom(border BorderStyle) error

	// SetBorderLeft sets the left border.
	SetBorderLeft(border BorderStyle) error

	// SetBorderRight sets the right border.
	SetBorderRight(border BorderStyle) error

	// Shading returns the paragraph's background fill and whether one was
	// set. The bool is what tells "no shading" apart from a black fill:
	// Color's zero value is black, so the colour alone can't.
	Shading() (Color, bool)

	// SetShading paints the paragraph's background with a flat fill, written
	// as <w:shd w:val="clear" w:fill="RRGGBB"/> in w:pPr. The fill covers the
	// paragraph's text area between its indents; consecutive paragraphs with
	// the same fill and no spacing between them render as one band.
	SetShading(fill Color) error

	// ClearShading removes any background set by SetShading (or read from a
	// source document), so the paragraph inherits its style's shading again.
	ClearShading()

	// KeepNext reports whether the paragraph is kept on the same page as the
	// next one (w:keepNext).
	KeepNext() bool

	// SetKeepNext keeps the paragraph on the same page as the next one, e.g.
	// an image and its caption. Once called, the value is always written,
	// so SetKeepNext(false) also overrides a style that turns keepNext on.
	SetKeepNext(keep bool) error

	// KeepLines reports whether all lines of the paragraph are kept on the
	// same page (w:keepLines).
	KeepLines() bool

	// SetKeepLines keeps all lines of the paragraph on one page. Like
	// SetKeepNext, an explicit false is written too.
	SetKeepLines(keep bool) error

	// AddFootnote adds a footnote mark at the end of the paragraph and returns
	// the note it points to, empty. Marks are numbered in document order, not
	// in the order they are created. It works in the body and in table cells;
	// Word does not allow footnotes in headers, footers or other footnotes,
	// and there it returns an error.
	//
	// The mark is a run: it shows up in Runs with empty text, RemoveRun takes
	// it out, and a note whose marks have all been removed is not saved.
	AddFootnote() (Footnote, error)

	// AddFootnoteReference adds another mark for a note that already has one,
	// with the same number. The note must come from the same document.
	AddFootnoteReference(note Footnote) error

	// ClearRuns removes all runs from the paragraph.
	ClearRuns()

	// RemoveRun removes the run at the given index.
	RemoveRun(index int) error

	// InsertRunAt inserts a new empty run at the given index and returns it.
	// Index must be in [0, len(Runs())].
	InsertRunAt(index int) (Run, error)
}

// ParagraphBorders represents borders for a paragraph.
type ParagraphBorders struct {
	Top    BorderStyle
	Bottom BorderStyle
	Left   BorderStyle
	Right  BorderStyle
}

// Alignment represents horizontal alignment options for paragraphs.
type Alignment int

// Paragraph alignment constants.
const (
	AlignmentLeft       Alignment = iota // Left-aligned (default)
	AlignmentCenter                      // Center-aligned
	AlignmentRight                       // Right-aligned
	AlignmentJustify                     // Justified (both left and right)
	AlignmentDistribute                  // Distributed evenly
)

// Indentation represents paragraph indentation settings.
type Indentation struct {
	Left      int // Left indent in twips
	Right     int // Right indent in twips
	FirstLine int // First line indent in twips (positive)
	Hanging   int // Hanging indent in twips (positive)
}

// LineSpacing represents line spacing settings.
type LineSpacing struct {
	Rule  LineSpacingRule
	Value int // Meaning depends on Rule
}

// NumberingReference identifies a numbering instance and level for a paragraph.
type NumberingReference struct {
	ID    int // numId value from numbering.xml
	Level int // ilvl value (0-8)
}

// AtLevel returns a copy of the reference pointing at the given level (0-8)
// of the same list, for nested items.
func (r NumberingReference) AtLevel(level int) NumberingReference {
	r.Level = level
	return r
}

// ListKind selects the format of a list created with Document.NewList.
type ListKind int

// List kinds supported by Document.NewList.
const (
	// ListBullet is an unordered list: •, ◦ and ▪, repeating by level.
	ListBullet ListKind = iota
	// ListDecimal is an ordered list: 1., a., i., repeating by level.
	ListDecimal
)

// String returns the lowercase name of the list kind.
func (k ListKind) String() string {
	switch k {
	case ListBullet:
		return "bullet"
	case ListDecimal:
		return "decimal"
	default:
		return "unknown"
	}
}

// ListLevel is one level of a list definition, as read from
// word/numbering.xml or created with Document.NewList.
type ListLevel struct {
	// Format is the level's number format as Word names it (w:numFmt):
	// "bullet", "decimal", "lowerLetter", "upperLetter", "lowerRoman",
	// "upperRoman", "none" and so on.
	Format string
	// Text is the level's text pattern (w:lvlText). In a numbered level,
	// %1 to %9 stand for the current number of levels 0 to 8, as in "%1."
	// or "%1.%2."; in a bulleted level it is the bullet itself.
	Text string
	// Start is the number the level starts at.
	Start int
}

// IsBullet reports whether the level is bulleted rather than numbered.
func (l ListLevel) IsBullet() bool {
	return l.Format == "bullet"
}

// ListItem is a paragraph that Word shows as a list item, with the label
// Word puts in front of it.
type ListItem struct {
	// Paragraph is the list item.
	Paragraph Paragraph
	// Numbering is the list and level the item belongs to. It is the
	// paragraph's own numbering or, when FromStyle is true, the numbering
	// its paragraph style carries.
	Numbering NumberingReference
	// FromStyle reports whether the numbering comes from the paragraph's
	// style (for example "List Number" or a numbered heading) rather than
	// from the paragraph itself.
	FromStyle bool
	// Level is the definition of the item's level.
	Level ListLevel
	// Label is the text Word shows before the item, such as "3.", "b)",
	// "1.2." or "•". Symbol and Wingdings bullets are returned as the
	// characters they display.
	Label string
}

// Numbering level bounds supported by Word numbering definitions.
const (
	NumberingLevelMin = 0
	NumberingLevelMax = 8
)

// LineSpacingRule defines how line spacing is calculated.
type LineSpacingRule int

// Line spacing rule constants.
const (
	LineSpacingAuto    LineSpacingRule = iota // Auto spacing (value = 240 = single spacing)
	LineSpacingExact                          // Exact spacing (value in twips)
	LineSpacingAtLeast                        // At least spacing (value in twips, can expand)
)

// FieldType represents different field types in Word documents.
type FieldType int

// Field type constants for dynamic document fields.
const (
	FieldTypeTOC        FieldType = iota // Table of Contents
	FieldTypePageNumber                  // Current page number
	FieldTypeNumPages                    // Total number of pages
	FieldTypePageCount                   // Alias for NumPages
	FieldTypeDate                        // Current date
	FieldTypeTime                        // Current time
	FieldTypeStyleRef                    // Style reference
	FieldTypeRef                         // Cross-reference
	FieldTypeSeq                         // Sequence number
	FieldTypeHyperlink                   // Hyperlink field
	FieldTypeCustom                      // Custom field with user-defined code
)
