// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package domain

// Table represents a table in a document.
type Table interface {
	// Row returns the row at the specified index.
	Row(index int) (TableRow, error)

	// Rows returns all rows in the table.
	Rows() []TableRow

	// AddRow adds a new row to the end of the table.
	AddRow() (TableRow, error)

	// InsertRow inserts a new row at the specified index.
	InsertRow(index int) (TableRow, error)

	// DeleteRow deletes the row at the specified index.
	DeleteRow(index int) error

	// RowCount returns the number of rows in the table.
	RowCount() int

	// ColumnCount returns the number of columns in the table.
	ColumnCount() int

	// Width returns the table width.
	Width() TableWidth

	// SetWidth sets the table width.
	SetWidth(width TableWidth) error

	// Alignment returns the table alignment.
	Alignment() Alignment

	// SetAlignment sets the table alignment.
	SetAlignment(align Alignment) error

	// Style returns the table style.
	Style() TableStyle

	// SetStyle sets the table style.
	SetStyle(style TableStyle) error

	// Borders returns the table-level borders (w:tblBorders).
	Borders() TableLevelBorders

	// SetBorders sets the table-level borders (w:tblBorders). Unlike
	// TableCell.SetBorders these apply to the table as a whole, and can also
	// describe the interior gridlines (InsideH/InsideV).
	//
	// A side left at BorderNone is omitted rather than written as
	// w:val="none": BorderNone is the zero value, so it cannot be told apart
	// from "explicitly no border", and a border a table style would otherwise
	// supply cannot be suppressed through this API.
	SetBorders(borders TableLevelBorders) error

	// Layout returns how the table's column widths are laid out
	// (w:tblLayout). It reports direct formatting only: a layout supplied
	// by the table's style is not reflected here.
	Layout() TableLayout

	// SetLayout sets how the table's column widths are laid out.
	// TableLayoutFixed writes <w:tblLayout w:type="fixed"/>;
	// TableLayoutAutofit, the default, writes nothing, so it cannot
	// override a table style that defines a fixed layout.
	SetLayout(layout TableLayout) error
}

// TableRow represents a row in a table.
type TableRow interface {
	// Cell returns the cell at the specified column index.
	Cell(col int) (TableCell, error)

	// Cells returns all cells in this row.
	Cells() []TableCell

	// Height returns the row height.
	Height() int

	// SetHeight sets the row height in twips.
	SetHeight(twips int) error

	// RepeatAsHeader reports whether the row repeats at the top of every
	// page the table spans (w:tblHeader).
	RepeatAsHeader() bool

	// SetRepeatAsHeader marks the row as a header row that Word repeats at
	// the top of each page. Word only honours it on a contiguous run of rows
	// starting at the first one.
	SetRepeatAsHeader(repeat bool) error

	// CantSplit reports whether the row is kept whole on one page
	// (w:cantSplit).
	CantSplit() bool

	// SetCantSplit keeps the row from breaking across pages.
	SetCantSplit(cantSplit bool) error
}

// TableCell represents a cell in a table.
type TableCell interface {
	// AddParagraph adds a paragraph to this cell.
	AddParagraph() (Paragraph, error)

	// RemoveParagraph removes the paragraph at the given index.
	RemoveParagraph(index int) error

	// Paragraphs returns all paragraphs in this cell.
	Paragraphs() []Paragraph

	// Width returns the cell width.
	Width() int

	// SetWidth sets the cell width in twips.
	SetWidth(twips int) error

	// VerticalAlignment returns the vertical alignment of content.
	VerticalAlignment() VerticalAlignment

	// SetVerticalAlignment sets the vertical alignment.
	SetVerticalAlignment(align VerticalAlignment) error

	// Borders returns the cell borders.
	Borders() TableBorders

	// SetBorders sets the cell borders.
	SetBorders(borders TableBorders) error

	// Shading returns the cell background color.
	Shading() Color

	// SetShading sets the cell background color.
	SetShading(color Color) error

	// Merge merges this cell with adjacent cells.
	// cols and rows specify how many cells to merge in each direction.
	Merge(cols, rows int) error

	// GridSpan returns the number of columns this cell spans.
	GridSpan() int

	// SetGridSpan sets the number of columns to span (horizontal merge).
	SetGridSpan(span int) error

	// VMerge returns the vertical merge status.
	VMerge() VerticalMergeType

	// SetVMerge sets the vertical merge type.
	SetVMerge(mergeType VerticalMergeType) error

	// AddTable adds a nested table to this cell.
	AddTable(rows, cols int) (Table, error)

	// Tables returns all nested tables in this cell.
	Tables() []Table

	// IsHorizontallyMergedContinuation reports whether this cell is consumed by a
	// horizontal merge and should not be serialized as a standalone cell.
	IsHorizontallyMergedContinuation() bool
}

// TableWidth represents table width settings.
type TableWidth struct {
	Type  WidthType
	Value int
}

// TableLayout is the algorithm Word uses to lay out a table's column widths
// (w:tblLayout, ST_TblLayoutType).
type TableLayout int

// Table layout constants.
const (
	// TableLayoutAutofit is the default: Word treats the tblW, tblGrid and
	// tcW widths as preferences and adjusts them to the content. A word that
	// cannot be broken widens its column, and the table can run past the
	// margin. No w:tblLayout is written.
	TableLayoutAutofit TableLayout = iota
	// TableLayoutFixed uses the widths as written: content does not change
	// the column widths, and whatever does not fit on a line wraps inside
	// its column. Writes <w:tblLayout w:type="fixed"/>.
	TableLayoutFixed
)

// WidthType defines how table/cell width is calculated.
type WidthType int

// Width type constants for tables and cells.
const (
	WidthAuto WidthType = iota // Auto width (determined by content)
	WidthDXA                   // Fixed width in twips (twentieths of a point)
	WidthPct                   // Percentage width (value = percentage * 50)
)

// VerticalAlignment represents vertical alignment of content within a table cell.
type VerticalAlignment int

// Vertical alignment constants for table cells.
const (
	VerticalAlignTop    VerticalAlignment = iota // Align to top of cell
	VerticalAlignCenter                          // Align to center of cell
	VerticalAlignBottom                          // Align to bottom of cell
)

// TableBorders represents borders for a table cell.
type TableBorders struct {
	Top    BorderStyle
	Left   BorderStyle
	Bottom BorderStyle
	Right  BorderStyle
}

// TableLevelBorders represents borders for a table style (includes inside borders).
type TableLevelBorders struct {
	Top     BorderStyle
	Left    BorderStyle
	Bottom  BorderStyle
	Right   BorderStyle
	InsideH BorderStyle
	InsideV BorderStyle
}

// BorderStyle represents a border's appearance.
type BorderStyle struct {
	Style BorderLineStyle
	Width int // Width in eighths of a point
	Color Color
}

// BorderLineStyle represents border line styles.
type BorderLineStyle int

// Border line style constants for table borders.
const (
	BorderNone   BorderLineStyle = iota // No border
	BorderSingle                        // Single line
	BorderDotted                        // Dotted line
	BorderDashed                        // Dashed line
	BorderDouble                        // Double line
	BorderTriple                        // Triple line
	BorderThick                         // Thick line
)

// TableStyle represents table styling options.
type TableStyle struct {
	Name string
	// Could be expanded with more style properties
}

// Predefined table styles (compatible with Word built-in styles)
var (
	TableStyleNormal        = TableStyle{Name: StyleIDTableNormal}
	TableStyleGrid          = TableStyle{Name: StyleIDTableGrid}
	TableStylePlain         = TableStyle{Name: StyleIDTablePlain}
	TableStyleMediumShading = TableStyle{Name: StyleIDTableMediumShading}
	TableStyleLightShading  = TableStyle{Name: StyleIDTableLightShading}
	TableStyleColorful      = TableStyle{Name: StyleIDTableColorful}
	TableStyleAccent1       = TableStyle{Name: StyleIDTableAccent1}
	TableStyleAccent2       = TableStyle{Name: StyleIDTableAccent2}
)

// VerticalMergeType represents the vertical merge state of a table cell.
type VerticalMergeType int

// Vertical merge type constants for table cells.
const (
	VMergeNone     VerticalMergeType = iota // No vertical merge
	VMergeRestart                           // Start of vertical merge
	VMergeContinue                          // Continuation of vertical merge
)

// CellMergeInfo represents cell merge information.
type CellMergeInfo struct {
	GridSpan int               // Horizontal span (number of columns)
	VMerge   VerticalMergeType // Vertical merge type
	RowSpan  int               // Vertical span (number of rows) - calculated
	ColSpan  int               // Horizontal span (number of columns) - same as GridSpan
}
