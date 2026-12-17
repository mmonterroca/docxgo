// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

// Package listnum models the list definitions of a document (numbering.xml
// plus the numbering that paragraph styles carry) and computes the label
// Word shows for each list item.
package listnum

// MaxLevel is the deepest list level (levels run from 0 to MaxLevel).
const MaxLevel = 8

// maxLinkDepth bounds numStyleLink and basedOn chains, which a crafted
// document can make cyclic.
const maxLinkDepth = 32

// Level is one level of a list definition.
type Level struct {
	Format string // w:numFmt, e.g. "bullet", "decimal", "lowerLetter"
	Text   string // w:lvlText, e.g. "%1." or a bullet glyph
	Start  int    // w:start (1 when absent)

	// Restart is w:lvlRestart: nil restarts this level whenever a shallower
	// level advances, 0 never restarts it, and k restarts it only when a
	// level shallower than k (1-based) advances.
	Restart *int
	Legal   bool   // w:isLgl: render every referenced level as decimal
	PStyle  string // w:pStyle: the paragraph style tied to this level
}

// Abstract is a w:abstractNum.
type Abstract struct {
	Levels       [MaxLevel + 1]*Level
	NumStyleLink string // the numbering style whose definition this one uses
}

// Override is a w:lvlOverride.
type Override struct {
	Start *int   // w:startOverride
	Level *Level // a w:lvl that replaces the abstract level
}

// Num is a w:num: a list instance pointing at an abstractNum.
type Num struct {
	AbstractID int
	Overrides  map[int]Override
}

// Style is the part of a w:style that matters for numbering.
type Style struct {
	BasedOn  string
	NumID    int
	HasNum   bool // the style's pPr has a numPr with a numId
	Level    int
	HasLevel bool // that numPr has an ilvl
}

// Model holds the list definitions of a document.
type Model struct {
	Abstracts map[int]*Abstract
	Nums      map[int]*Num
	Styles    map[string]*Style

	// DefaultParagraphStyle is the styleId of the w:default paragraph style,
	// used for paragraphs that name no style.
	DefaultParagraphStyle string
}

// NewModel returns an empty model.
func NewModel() *Model {
	return &Model{
		Abstracts: map[int]*Abstract{},
		Nums:      map[int]*Num{},
		Styles:    map[string]*Style{},
	}
}

// With returns a model that has the definitions of m plus extra abstracts and
// nums, which take precedence on id clashes. m is not modified.
func (m *Model) With(abstracts map[int]*Abstract, nums map[int]*Num) *Model {
	out := NewModel()
	if m != nil {
		for k, v := range m.Abstracts {
			out.Abstracts[k] = v
		}
		for k, v := range m.Nums {
			out.Nums[k] = v
		}
		out.Styles = m.Styles
		out.DefaultParagraphStyle = m.DefaultParagraphStyle
	}
	for k, v := range abstracts {
		out.Abstracts[k] = v
	}
	for k, v := range nums {
		out.Nums[k] = v
	}
	return out
}

// abstractFor returns the abstractNum a num uses, following numStyleLink to
// the abstractNum that holds the levels. The returned id keys the counters,
// so every num that ends at the same abstractNum shares one sequence.
func (m *Model) abstractFor(numID int) (int, *Abstract, bool) {
	if m == nil {
		return 0, nil, false
	}
	num, ok := m.Nums[numID]
	if !ok || num == nil {
		return 0, nil, false
	}
	id := num.AbstractID
	for depth := 0; depth < maxLinkDepth; depth++ {
		abs, ok := m.Abstracts[id]
		if !ok || abs == nil {
			return 0, nil, false
		}
		if abs.NumStyleLink == "" {
			return id, abs, true
		}
		style, ok := m.Styles[abs.NumStyleLink]
		if !ok || style == nil || !style.HasNum {
			return id, abs, true
		}
		linked, ok := m.Nums[style.NumID]
		if !ok || linked == nil || linked.AbstractID == id {
			return id, abs, true
		}
		id = linked.AbstractID
	}
	return 0, nil, false
}

// LevelOf returns the effective definition of a level of a num, with the
// num's overrides applied.
func (m *Model) LevelOf(numID, level int) (Level, bool) {
	if level < 0 || level > MaxLevel {
		return Level{}, false
	}
	_, abs, ok := m.abstractFor(numID)
	if !ok {
		return Level{}, false
	}
	var lvl *Level
	ov, hasOverride := m.Nums[numID].Overrides[level]
	if hasOverride && ov.Level != nil {
		lvl = ov.Level
	} else {
		lvl = abs.Levels[level]
	}
	if lvl == nil {
		return Level{}, false
	}
	out := *lvl
	if hasOverride && ov.Start != nil {
		out.Start = *ov.Start
	}
	return out, true
}

// StyleNumbering resolves the numbering a paragraph style carries, following
// basedOn. It reports ok=false when the style is not numbered or turns
// numbering off with numId 0.
func (m *Model) StyleNumbering(styleID string) (numID, level int, ok bool) {
	if m == nil {
		return 0, 0, false
	}
	if styleID == "" {
		styleID = m.DefaultParagraphStyle
	}
	current := styleID
	for depth := 0; depth < maxLinkDepth && current != ""; depth++ {
		style, found := m.Styles[current]
		if !found || style == nil {
			return 0, 0, false
		}
		if style.HasNum {
			if style.NumID == 0 {
				return 0, 0, false
			}
			if lvl, found := m.levelForStyle(style.NumID, styleID); found {
				return style.NumID, lvl, true
			}
			if current != styleID {
				if lvl, found := m.levelForStyle(style.NumID, current); found {
					return style.NumID, lvl, true
				}
			}
			if style.HasLevel {
				return style.NumID, style.Level, true
			}
			return style.NumID, 0, true
		}
		current = style.BasedOn
	}
	return 0, 0, false
}

// levelForStyle finds the level of a num tied to styleID through w:pStyle,
// which is how numbered headings pick their level. ECMA-376 (17.9.23) gives
// that link precedence over the ilvl in the style's numPr.
func (m *Model) levelForStyle(numID int, styleID string) (int, bool) {
	if styleID == "" {
		return 0, false
	}
	for lvl := 0; lvl <= MaxLevel; lvl++ {
		if def, ok := m.LevelOf(numID, lvl); ok && def.PStyle == styleID {
			return lvl, true
		}
	}
	return 0, false
}
