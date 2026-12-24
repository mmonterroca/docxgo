// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package xml

import "encoding/xml"

// SectionProperties represents w:sectPr element (section properties).
type SectionProperties struct {
	XMLName     xml.Name     `xml:"w:sectPr"`
	HeaderRef   []HeaderRef  `xml:"w:headerReference,omitempty"`
	FooterRef   []FooterRef  `xml:"w:footerReference,omitempty"`
	Type        *SectionType `xml:"w:type,omitempty"`
	PageSize    *PageSize    `xml:"w:pgSz,omitempty"`
	PageMargins *PageMargins `xml:"w:pgMar,omitempty"`
	LineNumbers *LineNumbers `xml:"w:lnNumType,omitempty"`
	Columns     *Columns     `xml:"w:cols,omitempty"`
}

// PageSize represents w:pgSz element (page size).
type PageSize struct {
	XMLName xml.Name `xml:"w:pgSz"`
	Width   int      `xml:"w:w,attr"`                // Width in twips
	Height  int      `xml:"w:h,attr"`                // Height in twips
	Orient  string   `xml:"w:orient,attr,omitempty"` // portrait or landscape
}

// PageMargins represents w:pgMar element (page margins).
type PageMargins struct {
	XMLName xml.Name `xml:"w:pgMar"`
	Top     int      `xml:"w:top,attr"`
	Right   int      `xml:"w:right,attr"`
	Bottom  int      `xml:"w:bottom,attr"`
	Left    int      `xml:"w:left,attr"`
	Header  int      `xml:"w:header,attr"`
	Footer  int      `xml:"w:footer,attr"`
	Gutter  int      `xml:"w:gutter,attr,omitempty"`
}

// LineNumbers represents w:lnNumType element (line numbering).
type LineNumbers struct {
	XMLName  xml.Name `xml:"w:lnNumType"`
	CountBy  int      `xml:"w:countBy,attr"`
	Start    int      `xml:"w:start,attr,omitempty"`    // One less than the first number shown
	Distance int      `xml:"w:distance,attr,omitempty"` // Distance from text in twips
	Restart  string   `xml:"w:restart,attr"`            // newPage, newSection, continuous
}

// Columns represents w:cols element (column definition).
type Columns struct {
	XMLName xml.Name `xml:"w:cols"`
	Num     int      `xml:"w:num,attr,omitempty"`   // Number of columns
	Space   int      `xml:"w:space,attr,omitempty"` // Space between columns
	Sep     *bool    `xml:"w:sep,attr,omitempty"`   // Draw separator line
}

// HeaderRef represents w:headerReference element.
type HeaderRef struct {
	XMLName xml.Name `xml:"w:headerReference"`
	Type    string   `xml:"w:type,attr"` // default, first, even
	ID      string   `xml:"r:id,attr"`   // Relationship ID
}

// FooterRef represents w:footerReference element.
type FooterRef struct {
	XMLName xml.Name `xml:"w:footerReference"`
	Type    string   `xml:"w:type,attr"` // default, first, even
	ID      string   `xml:"r:id,attr"`   // Relationship ID
}

// SectionType represents w:type element (section type).
type SectionType struct {
	XMLName xml.Name `xml:"w:type"`
	Val     string   `xml:"w:val,attr"` // nextPage, continuous, evenPage, oddPage
}

// NewSectionProperties creates a new section properties element.
func NewSectionProperties() *SectionProperties {
	return &SectionProperties{
		HeaderRef: make([]HeaderRef, 0),
		FooterRef: make([]FooterRef, 0),
	}
}

// SetPageSize sets the page size for the section.
func (sp *SectionProperties) SetPageSize(width, height int, landscape bool) {
	pgWidth, pgHeight := width, height
	if landscape && width < height {
		pgWidth, pgHeight = height, width
	}

	sp.PageSize = &PageSize{
		Width:  pgWidth,
		Height: pgHeight,
	}

	if landscape {
		sp.PageSize.Orient = "landscape"
	}
}

// SetPageMargins sets the page margins for the section.
func (sp *SectionProperties) SetPageMargins(top, right, bottom, left, header, footer int) {
	sp.PageMargins = &PageMargins{
		Top:    top,
		Right:  right,
		Bottom: bottom,
		Left:   left,
		Header: header,
		Footer: footer,
	}
}

// SetColumns sets the number of columns for the section.
func (sp *SectionProperties) SetColumns(num int) {
	sp.Columns = &Columns{
		Num:   num,
		Space: 720,
	}
}

// AddHeaderRef adds a header reference.
func (sp *SectionProperties) AddHeaderRef(headerType, rID string) {
	sp.HeaderRef = append(sp.HeaderRef, HeaderRef{
		Type: headerType,
		ID:   rID,
	})
}

// AddFooterRef adds a footer reference.
func (sp *SectionProperties) AddFooterRef(footerType, rID string) {
	sp.FooterRef = append(sp.FooterRef, FooterRef{
		Type: footerType,
		ID:   rID,
	})
}
