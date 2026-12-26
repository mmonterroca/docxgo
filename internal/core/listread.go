// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/internal/listnum"
)

// SetListModel stores the list definitions read from the source file:
// numbering.xml and the numbering carried by paragraph styles.
func (d *document) SetListModel(model *listnum.Model) {
	if d == nil {
		return
	}
	d.listModel = model
}

// effectiveListModel returns the definitions read from the file plus the
// lists added with NewList, which are not in numberingPart until save.
func (d *document) effectiveListModel() *listnum.Model {
	if len(d.lists) == 0 {
		if d.listModel == nil {
			return listnum.NewModel()
		}
		return d.listModel
	}
	abstracts := make(map[int]*listnum.Abstract, len(d.lists))
	nums := make(map[int]*listnum.Num, len(d.lists))
	for _, def := range d.lists {
		abs := &listnum.Abstract{}
		for lvl := domain.NumberingLevelMin; lvl <= domain.NumberingLevelMax; lvl++ {
			numFmt, text := generatedLevel(def.kind, lvl)
			abs.Levels[lvl] = &listnum.Level{Format: numFmt, Text: text, Start: 1}
		}
		abstracts[def.abstractID] = abs
		nums[def.numID] = &listnum.Num{AbstractID: def.abstractID}
	}
	return d.listModel.With(abstracts, nums)
}

// ListLevel returns the definition of one level of a list.
func (d *document) ListLevel(ref domain.NumberingReference) (domain.ListLevel, bool) {
	if d == nil {
		return domain.ListLevel{}, false
	}
	lvl, ok := d.effectiveListModel().LevelOf(ref.ID, ref.Level)
	if !ok {
		return domain.ListLevel{}, false
	}
	return toDomainListLevel(lvl), true
}

// ListItems returns the body paragraphs shown as list items, with labels,
// in one pass over the document.
func (d *document) ListItems() []domain.ListItem {
	if d == nil {
		return nil
	}
	model := d.effectiveListModel()
	counter := listnum.NewCounter(model)
	styleOf := d.sourceStyleResolver()
	var items []domain.ListItem
	visit := func(p domain.Paragraph) {
		if item, ok := listItemFor(p, styleOf, model, counter); ok {
			items = append(items, item)
		}
	}
	for _, block := range d.blocks {
		switch {
		case block.Paragraph != nil:
			visit(block.Paragraph)
		case block.Table != nil:
			visitTableParagraphs(block.Table, visit, 0)
		}
	}
	return items
}

// maxTableNesting bounds the recursion into nested tables.
const maxTableNesting = 64

func visitTableParagraphs(table domain.Table, visit func(domain.Paragraph), depth int) {
	if table == nil || depth > maxTableNesting {
		return
	}
	for _, row := range table.Rows() {
		if row == nil {
			continue
		}
		for _, cell := range row.Cells() {
			if cell == nil {
				continue
			}
			for _, p := range cell.Paragraphs() {
				visit(p)
			}
			for _, nested := range cell.Tables() {
				visitTableParagraphs(nested, visit, depth+1)
			}
		}
	}
}

// listItemFor resolves a paragraph's numbering, its own or its style's, and
// advances the counter when it is a list item. A paragraph's own numId 0
// turns off numbering inherited from its style. styleOf returns the ID of the
// paragraph's style in the source file.
func listItemFor(p domain.Paragraph, styleOf func(domain.Paragraph) string, model *listnum.Model, counter *listnum.Counter) (domain.ListItem, bool) {
	if p == nil {
		return domain.ListItem{}, false
	}
	ref, direct := p.Numbering()
	fromStyle := false
	if !direct {
		numID, level, ok := model.StyleNumbering(styleOf(p))
		if !ok {
			return domain.ListItem{}, false
		}
		if lp, ok := p.(interface{ StyleListLevel() (int, bool) }); ok {
			if own, set := lp.StyleListLevel(); set {
				level = own
			}
		}
		ref = domain.NumberingReference{ID: numID, Level: level}
		fromStyle = true
	}
	if ref.ID == 0 {
		return domain.ListItem{}, false
	}
	label, lvl, ok := counter.Next(ref.ID, ref.Level)
	if !ok {
		return domain.ListItem{}, false
	}
	return domain.ListItem{
		Paragraph: p,
		Numbering: ref,
		FromStyle: fromStyle,
		Level:     toDomainListLevel(lvl),
		Label:     label,
	}, true
}

func toDomainListLevel(lvl listnum.Level) domain.ListLevel {
	return domain.ListLevel{Format: lvl.Format, Text: lvl.Text, Start: lvl.Start}
}
