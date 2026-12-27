// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package xml

import "encoding/xml"

// Run represents a w:r element (run of text with properties).
type Run struct {
	XMLName    xml.Name       `xml:"w:r"`
	Properties *RunProperties `xml:"w:rPr,omitempty"`

	// Content can be text, fields, tabs, breaks, or drawings
	// Using interface{} with custom marshaling for flexibility
	//
	// A note reference goes before the symbols and the text: when the note has
	// a custom mark, what follows is the mark.
	FootnoteReference *NoteReference `xml:"w:footnoteReference,omitempty"`
	EndnoteReference  *NoteReference `xml:"w:endnoteReference,omitempty"`
	Symbols           []*Symbol      `xml:"w:sym,omitempty"`

	Text    *Text     `xml:"w:t,omitempty"`
	Tab     *struct{} `xml:"w:tab,omitempty"`
	Break   *Break    `xml:"w:br,omitempty"`
	Drawing *Drawing  `xml:"w:drawing,omitempty"`

	// Field support - complex fields use multiple runs
	FieldChar *FieldChar `xml:"w:fldChar,omitempty"`
	InstrText *InstrText `xml:"w:instrText,omitempty"`

	// Only inside footnotes.xml
	FootnoteRef           *struct{} `xml:"w:footnoteRef,omitempty"`
	Separator             *struct{} `xml:"w:separator,omitempty"`
	ContinuationSeparator *struct{} `xml:"w:continuationSeparator,omitempty"`
}

// RunProperties represents w:rPr element (run properties). CT_RPr is a
// sequence, so the fields follow the schema order.
type RunProperties struct {
	XMLName   xml.Name   `xml:"w:rPr"`
	Style     *RunStyle  `xml:"w:rStyle,omitempty"`
	Font      *Font      `xml:"w:rFonts,omitempty"`
	Bold      *BoolValue `xml:"w:b,omitempty"`
	Italic    *BoolValue `xml:"w:i,omitempty"`
	Caps      *BoolValue `xml:"w:caps,omitempty"`
	Strike    *BoolValue `xml:"w:strike,omitempty"`
	Color     *Color     `xml:"w:color,omitempty"`
	Size      *HalfPt    `xml:"w:sz,omitempty"`
	SizeCS    *HalfPt    `xml:"w:szCs,omitempty"` // Complex script size
	Highlight *Highlight `xml:"w:highlight,omitempty"`
	Underline *Underline `xml:"w:u,omitempty"`
	VertAlign *VertAlign `xml:"w:vertAlign,omitempty"`
	Lang      *Language  `xml:"w:lang,omitempty"`
}

// Symbol represents w:sym element (a character of a symbol font).
type Symbol struct {
	Font string `xml:"w:font,attr,omitempty"`
	Char string `xml:"w:char,attr,omitempty"`
}

// Text represents w:t element (text content).
type Text struct {
	XMLName xml.Name `xml:"w:t"`
	Space   string   `xml:"xml:space,attr,omitempty"`
	Content string   `xml:",chardata"`
}

// BoolValue represents a boolean property.
type BoolValue struct {
	Val *bool `xml:"w:val,attr,omitempty"`
}

// Underline represents w:u element (underline).
type Underline struct {
	Val string `xml:"w:val,attr"`
}

// Color represents w:color element.
type Color struct {
	Val string `xml:"w:val,attr"`
}

// HalfPt represents font size in half-points.
type HalfPt struct {
	Val int `xml:"w:val,attr"`
}

// Font represents w:rFonts element.
type Font struct {
	ASCII    string `xml:"w:ascii,attr,omitempty"`
	HAnsi    string `xml:"w:hAnsi,attr,omitempty"`
	EastAsia string `xml:"w:eastAsia,attr,omitempty"`
	CS       string `xml:"w:cs,attr,omitempty"`
}

// Language represents w:lang element.
type Language struct {
	Val      string `xml:"w:val,attr,omitempty"`
	EastAsia string `xml:"w:eastAsia,attr,omitempty"`
	Bidi     string `xml:"w:bidi,attr,omitempty"`
}

// Highlight represents w:highlight element.
type Highlight struct {
	Val string `xml:"w:val,attr"`
}

// VertAlign represents w:vertAlign element (superscript/subscript).
type VertAlign struct {
	Val string `xml:"w:val,attr"`
}

// RunStyle represents w:rStyle element (run style reference).
type RunStyle struct {
	Val string `xml:"w:val,attr"`
}

// Break represents w:br element (line break).
type Break struct {
	Type string `xml:"w:type,attr,omitempty"`
}
