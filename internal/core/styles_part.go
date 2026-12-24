// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/internal/ooxmlmerge"
	"github.com/mmonterroca/docxgo/v2/internal/serializer"
	xmlstructs "github.com/mmonterroca/docxgo/v2/internal/xml"
)

// eachStyledElement visits every paragraph and table of the body, headers and
// footers, including the ones inside table cells. The order is stable, since
// it decides the order in which missing definitions are written.
func (d *document) eachStyledElement(onParagraph func(*paragraph), onTable func(*table)) {
	var visit func([]domain.Paragraph, []domain.Table)
	visit = func(paras []domain.Paragraph, tables []domain.Table) {
		for _, para := range paras {
			if p, ok := para.(*paragraph); ok {
				onParagraph(p)
			}
		}
		for _, tbl := range tables {
			t, ok := tbl.(*table)
			if !ok {
				continue
			}
			onTable(t)
			for _, row := range t.rows {
				for _, cell := range row.Cells() {
					visit(cell.Paragraphs(), cell.Tables())
				}
			}
		}
	}

	visit(d.paragraphs, d.tables)
	for _, sec := range d.sections {
		s, ok := sec.(*docxSection)
		if !ok {
			continue
		}
		s.mu.RLock()
		for _, kind := range sortedKeys(s.headers) {
			if header := s.headers[kind]; header != nil {
				visit(header.paragraphs, header.tables)
			}
		}
		for _, kind := range sortedKeys(s.footers) {
			if footer := s.footers[kind]; footer != nil {
				visit(footer.paragraphs, footer.tables)
			}
		}
		s.mu.RUnlock()
	}
}

// assignedStyles returns the style references that differ from the ones read
// from the source file.
func (d *document) assignedStyles() []*string {
	var refs []*string
	d.eachStyledElement(
		func(p *paragraph) {
			if p.styleName != "" && p.styleName != p.sourceStyle {
				refs = append(refs, &p.styleName)
			}
		},
		func(t *table) {
			if t.style.Name != "" && t.style.Name != t.sourceStyle {
				refs = append(refs, &t.style.Name)
			}
		},
	)
	return refs
}

// bindStyles makes the styles assigned since the document was opened work with
// the source file's styles.xml. A style the file defines under another ID (Word
// localizes them: "heading 1" is "berschrift1" in German) is referenced by that
// ID, and one it does not define is added from the style manager.
//
// It returns the styles.xml to write and a function that puts the original
// references back in the model, to be called once the document is serialized.
// References read from the file are never changed, even when they are dangling.
func (d *document) bindStyles(ser *serializer.DocumentSerializer) ([]byte, func()) {
	restore := func() {}
	if len(d.preservedStylesPart) == 0 {
		return nil, restore
	}

	assigned := d.assignedStyles()
	if len(assigned) == 0 {
		return d.preservedStylesPart, restore
	}
	part, err := parseStylesPart(d.preservedStylesPart)
	if err != nil || part == nil {
		// Not a part we can extend: write it back as it was read.
		return d.preservedStylesPart, restore
	}

	b := newStyleBinder(part, d.styleManager, ser)
	originals := make([]string, len(assigned))
	targets := make([]string, len(assigned))
	for i, ref := range assigned {
		originals[i] = *ref
		targets[i] = b.bind(*ref)
	}
	styles, err := part.append(b.added)
	if err != nil {
		return d.preservedStylesPart, restore
	}

	for i, ref := range assigned {
		*ref = targets[i]
	}
	return styles, func() {
		for i, ref := range assigned {
			*ref = originals[i]
		}
	}
}

// sourceStyleResolver returns a function that gives the ID, in the source
// file's styles.xml, of the style a paragraph will have once saved. For a
// style that will be added, that is the nearest style it is based on.
func (d *document) sourceStyleResolver() func(domain.Paragraph) string {
	var b *styleBinder
	parsed := false
	return func(para domain.Paragraph) string {
		p, ok := para.(*paragraph)
		if !ok {
			return ""
		}
		if p.styleName == "" || p.styleName == p.sourceStyle || len(d.preservedStylesPart) == 0 {
			return p.styleName
		}
		if !parsed {
			parsed = true
			if part, err := parseStylesPart(d.preservedStylesPart); err == nil && part != nil {
				b = newStyleBinder(part, d.styleManager, serializer.NewDocumentSerializer())
			}
		}
		if b == nil {
			return p.styleName
		}
		return b.sourceStyle(p.styleName)
	}
}

// stylesPart indexes the style definitions of a source styles.xml.
type stylesPart struct {
	data     []byte
	root     *ooxmlmerge.Node
	ids      map[string]bool
	byName   map[string]string // type and lower-cased name -> ID
	defaults map[string]string // type -> ID of the default style
}

func styleNameKey(styleType, name string) string {
	return styleType + "\x00" + strings.ToLower(name)
}

// parseStylesPart returns nil when data is not a styles part.
func parseStylesPart(data []byte) (*stylesPart, error) {
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, err
	}
	if root == nil || root.Name.Local != "styles" || !isWordprocessingNamespace(root.Name.Namespace) {
		return nil, nil
	}
	part := &stylesPart{
		data:     data,
		root:     root,
		ids:      make(map[string]bool),
		byName:   make(map[string]string),
		defaults: make(map[string]string),
	}
	for _, node := range root.Children {
		if node.Name.Local != "style" || !isWordprocessingNamespace(node.Name.Namespace) {
			continue
		}
		id, ok := node.Attr(wordName("styleId"))
		if !ok || id == "" {
			continue
		}
		part.ids[id] = true
		styleType, ok := node.Attr(wordName("type"))
		if !ok {
			styleType = "paragraph"
		}
		for _, child := range node.Children {
			if child.Name.Local != "name" || !isWordprocessingNamespace(child.Name.Namespace) {
				continue
			}
			if name, ok := child.Attr(wordName("val")); ok {
				key := styleNameKey(styleType, name)
				if _, seen := part.byName[key]; !seen {
					part.byName[key] = id
				}
			}
		}
		if value, _ := node.Attr(wordName("default")); value == "1" || value == "true" || value == "on" {
			part.defaults[styleType] = id
		}
	}
	return part, nil
}

// append returns the part with the given definitions after the existing ones.
// Every other byte is left as it was.
func (p *stylesPart) append(styles []*xmlstructs.Style) ([]byte, error) {
	if len(styles) == 0 {
		return p.data, nil
	}
	namespaces := make(map[string]string)
	for _, attr := range p.root.Attributes {
		switch {
		case attr.Name.Prefix == "xmlns":
			namespaces[attr.Name.Local] = attr.Value
		case attr.Name.Prefix == "" && attr.Name.Local == "xmlns":
			namespaces[""] = attr.Value
		}
	}
	var definitions []byte
	for _, style := range styles {
		data, err := marshalXML(style)
		if err != nil {
			return nil, err
		}
		data, err = renderGeneratedFragment(data, namespaces, p.root.Name.Namespace)
		if err != nil {
			return nil, err
		}
		definitions = append(definitions, data...)
	}
	root, err := ooxmlmerge.AppendChild(p.root, definitions)
	if err != nil {
		return nil, err
	}
	return ooxmlmerge.ApplyEdits(p.data, []ooxmlmerge.Edit{{
		Start:       p.root.Start,
		End:         p.root.End,
		Replacement: root,
	}})
}

// styleBinder resolves style IDs against a source part, collecting the
// definitions that have to be added to it.
type styleBinder struct {
	part    *stylesPart
	manager domain.StyleManager
	ser     *serializer.DocumentSerializer
	bound   map[string]string
	added   []*xmlstructs.Style
}

func newStyleBinder(part *stylesPart, styles domain.StyleManager, ser *serializer.DocumentSerializer) *styleBinder {
	return &styleBinder{part: part, manager: styles, ser: ser, bound: make(map[string]string)}
}

// sourceStyle returns the style of the file that id stands for or, if it has
// to be added, the first one it is based on. It returns id when there is none.
func (b *styleBinder) sourceStyle(id string) string {
	current := b.bind(id)
	for range b.added {
		if b.part.ids[current] {
			break
		}
		for _, def := range b.added {
			if def.StyleID == current && def.BasedOn != nil {
				current = def.BasedOn.Val
				break
			}
		}
	}
	if b.part.ids[current] {
		return current
	}
	return id
}

// bind returns the ID to write for id. An ID that neither the file nor the
// style manager knows is returned unchanged.
func (b *styleBinder) bind(id string) string {
	if b.part.ids[id] {
		return id
	}
	if target, ok := b.bound[id]; ok {
		return target
	}
	b.bound[id] = id // also ends a basedOn cycle

	style, err := b.manager.GetStyle(id)
	if err != nil {
		return id
	}
	def := b.ser.SerializeStyle(style)
	if def == nil {
		return id
	}
	if def.Name != nil {
		if target, ok := b.part.byName[styleNameKey(def.Type, def.Name.Val)]; ok {
			b.bound[id] = target
			return target
		}
	}
	if !b.manager.IsBuiltIn(id) {
		// As the default it would restyle the paragraphs already in the file.
		def.Default = nil
	}
	if def.Default != nil {
		if target, ok := b.part.defaults[def.Type]; ok {
			b.bound[id] = target
			return target
		}
	}

	if def.BasedOn != nil {
		def.BasedOn.Val = b.bind(def.BasedOn.Val)
	}
	if def.Next != nil {
		def.Next.Val = b.bind(def.Next.Val)
	}
	if def.Link != nil && !b.part.ids[def.Link.Val] {
		def.Link = nil
	}
	b.added = append(b.added, def)
	return id
}

// SnapshotStyleReferences records the style each paragraph and table was read
// with, so that saving can tell a reference that came from the file from one
// assigned afterwards. Called once, by the reader, after hydration.
func (d *document) SnapshotStyleReferences() {
	if d == nil {
		return
	}
	d.eachStyledElement(
		func(p *paragraph) { p.sourceStyle = p.styleName },
		func(t *table) { t.sourceStyle = t.style.Name },
	)
}
