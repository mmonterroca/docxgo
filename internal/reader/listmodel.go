// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"strconv"

	"github.com/mmonterroca/docxgo/v2/internal/listnum"
)

// buildListModel reads the list definitions in numbering.xml and the
// numbering carried by the styles in styles.xml. Definitions with missing or
// malformed ids are skipped rather than failing the whole document.
func buildListModel(numbering, styles *Element) *listnum.Model {
	model := listnum.NewModel()
	if numbering != nil {
		for _, child := range numbering.Children {
			switch {
			case isWordElement(child, "abstractNum"):
				id, ok := wordIntAttr(child, "abstractNumId")
				if !ok {
					continue
				}
				model.Abstracts[id] = readAbstractNum(child)
			case isWordElement(child, "num"):
				id, ok := wordIntAttr(child, "numId")
				if !ok {
					continue
				}
				if num, ok := readNum(child); ok {
					model.Nums[id] = num
				}
			}
		}
	}
	if styles != nil {
		readStyleNumbering(model, styles)
	}
	return model
}

func readAbstractNum(elem *Element) *listnum.Abstract {
	abs := &listnum.Abstract{}
	for _, child := range elem.Children {
		switch {
		case isWordElement(child, "lvl"):
			idx, ok := wordIntAttr(child, "ilvl")
			if !ok || idx < 0 || idx > listnum.MaxLevel || abs.Levels[idx] != nil {
				continue
			}
			abs.Levels[idx] = readLevel(child)
		case isWordElement(child, "numStyleLink"):
			abs.NumStyleLink, _ = getWordAttr(child, "val")
		}
	}
	return abs
}

func readLevel(elem *Element) *listnum.Level {
	lvl := &listnum.Level{Format: "decimal", Start: 1}
	if v, ok := childWordIntVal(elem, "start"); ok {
		lvl.Start = v
	}
	if f := findWordChild(elem, "numFmt"); f != nil {
		if v, ok := getWordAttr(f, "val"); ok {
			lvl.Format = v
		}
	}
	if t := findWordChild(elem, "lvlText"); t != nil {
		lvl.Text, _ = getWordAttr(t, "val")
	}
	if v, ok := childWordIntVal(elem, "lvlRestart"); ok {
		restart := v
		lvl.Restart = &restart
	}
	if legal := findWordChild(elem, "isLgl"); legal != nil {
		lvl.Legal = onOffValue(legal)
	}
	if ps := findWordChild(elem, "pStyle"); ps != nil {
		lvl.PStyle, _ = getWordAttr(ps, "val")
	}
	return lvl
}

func readNum(elem *Element) (*listnum.Num, bool) {
	abstractID, ok := childWordIntVal(elem, "abstractNumId")
	if !ok {
		return nil, false
	}
	num := &listnum.Num{AbstractID: abstractID}
	for _, child := range elem.Children {
		if !isWordElement(child, "lvlOverride") {
			continue
		}
		idx, ok := wordIntAttr(child, "ilvl")
		if !ok || idx < 0 || idx > listnum.MaxLevel {
			continue
		}
		var ov listnum.Override
		if v, ok := childWordIntVal(child, "startOverride"); ok {
			start := v
			ov.Start = &start
		}
		if lvl := findWordChild(child, "lvl"); lvl != nil {
			ov.Level = readLevel(lvl)
		}
		if ov.Start == nil && ov.Level == nil {
			continue
		}
		if num.Overrides == nil {
			num.Overrides = map[int]listnum.Override{}
		}
		num.Overrides[idx] = ov
	}
	return num, true
}

func readStyleNumbering(model *listnum.Model, styles *Element) {
	for _, child := range styles.Children {
		if !isWordElement(child, "style") {
			continue
		}
		id, ok := getWordAttr(child, "styleId")
		if !ok || id == "" {
			continue
		}
		styleType, _ := getWordAttr(child, "type")
		if styleType != "paragraph" && styleType != "numbering" {
			continue
		}
		if _, exists := model.Styles[id]; exists {
			continue
		}
		style := &listnum.Style{}
		if based := findWordChild(child, "basedOn"); based != nil {
			style.BasedOn, _ = getWordAttr(based, "val")
		}
		if numPr := findWordChild(findWordChild(child, "pPr"), "numPr"); numPr != nil {
			if v, ok := childWordIntVal(numPr, "numId"); ok {
				style.NumID, style.HasNum = v, true
			}
			if v, ok := childWordIntVal(numPr, "ilvl"); ok {
				style.Level, style.HasLevel = v, true
			}
		}
		model.Styles[id] = style
		if styleType == "paragraph" && model.DefaultParagraphStyle == "" {
			if def, ok := getWordAttr(child, "default"); ok && isTrueOnOff(def) {
				model.DefaultParagraphStyle = id
			}
		}
	}
}

func wordIntAttr(elem *Element, local string) (int, bool) {
	v, ok := getWordAttr(elem, local)
	if !ok {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		return 0, false
	}
	return n, true
}

// childWordIntVal reads the integer w:val of the named child element.
func childWordIntVal(parent *Element, local string) (int, bool) {
	return wordIntAttr(findWordChild(parent, local), "val")
}

// onOffValue reads an ST_OnOff element: present without w:val means true.
func onOffValue(elem *Element) bool {
	v, ok := getWordAttr(elem, "val")
	return !ok || isTrueOnOff(v)
}

func isTrueOnOff(v string) bool {
	switch v {
	case "1", "true", "on":
		return true
	}
	return false
}
