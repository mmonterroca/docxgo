// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"github.com/mmonterroca/docxgo/v2/internal/ooxmlmerge"
	xmlstructs "github.com/mmonterroca/docxgo/v2/internal/xml"
)

const (
	xmlHeader = xml.Header

	namespaceMarkupCompatibility = "http://schemas.openxmlformats.org/markup-compatibility/2006"
)

func isWordNode(node *ooxmlmerge.Node, local string) bool {
	return node != nil && node.Name.Local == local && isWordprocessingNamespace(node.Name.Namespace)
}

func wordAttr(node *ooxmlmerge.Node, local string) string {
	value, _ := node.Attr(wordName(local))
	return value
}

func maxNoteID(current int, node *ooxmlmerge.Node, local string) int {
	if isWordNode(node, local) {
		if id, err := strconv.Atoi(strings.TrimSpace(wordAttr(node, "id"))); err == nil && id > current {
			return id
		}
	}
	return current
}

func parseFootnotesPart(data []byte) (*ooxmlmerge.Node, error) {
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse footnotes part: %w", err)
	}
	if !isWordNode(root, "footnotes") {
		return nil, fmt.Errorf("parse footnotes part: unexpected root element %q", root.Name.Local)
	}
	return root, nil
}

// insertFootnotes adds notes to an existing part, each one before the first
// existing note that comes after it in order, the note IDs in document order.
// Then it changes the IDs in newIDs. Every other byte is left as it was.
func insertFootnotes(data []byte, notes []*xmlstructs.Footnote, order []string, newIDs map[string]string) ([]byte, error) {
	if len(notes) == 0 {
		return data, nil
	}
	root, err := parseFootnotesPart(data)
	if err != nil {
		return nil, err
	}
	existing := make(map[string]*ooxmlmerge.Node, len(root.Children))
	for _, child := range root.Children {
		if isWordNode(child, "footnote") {
			existing[wordAttr(child, "id")] = child
		}
	}
	// next[id] is the existing note that follows note id in the document.
	next := make(map[string]*ooxmlmerge.Node, len(order))
	var following *ooxmlmerge.Node
	for i := len(order) - 1; i >= 0; i-- {
		if node, ok := existing[order[i]]; ok {
			following = node
		} else {
			next[order[i]] = following
		}
	}

	namespaces := rootNamespaces(root)
	var edits []ooxmlmerge.Edit
	var last []byte
	for _, note := range notes {
		raw, err := marshalXML(note)
		if err != nil {
			return nil, err
		}
		raw, err = renderGeneratedFragment(raw, namespaces, root.Name.Namespace)
		if err != nil {
			return nil, err
		}
		if node := next[strconv.Itoa(note.ID)]; node != nil {
			edits = append(edits, ooxmlmerge.Edit{Start: node.Start, End: node.Start, Replacement: raw})
		} else {
			last = append(last, raw...)
		}
	}
	switch {
	case len(last) == 0:
	case root.SelfClosing:
		extended, err := ooxmlmerge.AppendChild(root, last)
		if err != nil {
			return nil, err
		}
		edits = append(edits, ooxmlmerge.Edit{Start: root.Start, End: root.End, Replacement: extended})
	default:
		edits = append(edits, ooxmlmerge.Edit{Start: root.ContentEnd, End: root.ContentEnd, Replacement: last})
	}
	out, err := ooxmlmerge.ApplyEdits(data, edits)
	if err != nil {
		return nil, err
	}
	out = ensureRequiredDocumentNamespaces(out)
	if len(newIDs) == 0 {
		return out, nil
	}

	if root, err = parseFootnotesPart(out); err != nil {
		return nil, err
	}
	edits = nil
	for _, child := range root.Children {
		if isWordNode(child, "footnote") {
			edits = appendIDEdit(edits, child, newIDs)
		}
	}
	return ooxmlmerge.ApplyEdits(out, edits)
}

// appendIDEdit adds the edit that changes the w:id of node, if it has to.
func appendIDEdit(edits []ooxmlmerge.Edit, node *ooxmlmerge.Node, newIDs map[string]string) []ooxmlmerge.Edit {
	for _, attr := range node.Attributes {
		if attr.Name.Local != "id" || !isWordprocessingNamespace(attr.Name.Namespace) {
			continue
		}
		if id, ok := newIDs[attr.Value]; ok && id != attr.Value {
			edits = append(edits, ooxmlmerge.Edit{Start: attr.ValueStart, End: attr.ValueEnd, Replacement: []byte(id)})
		}
	}
	return edits
}

// ascendingIDs returns the IDs to change so that they grow in document order,
// or nil when they already do. order holds the notes with a mark; the rest of
// the notes in the source part, which show nowhere, go after them. Separators
// keep theirs.
func ascendingIDs(source *ooxmlmerge.Node, order []string) map[string]string {
	first := 1
	var unmarked []string
	marked := make(map[string]bool, len(order))
	var ids []string
	for _, id := range order {
		if !marked[id] {
			marked[id] = true
			ids = append(ids, id)
		}
	}
	for _, note := range source.Children {
		if !isWordNode(note, "footnote") {
			continue
		}
		id := wordAttr(note, "id")
		if kind := wordAttr(note, "type"); kind != "" && kind != "normal" {
			if n, err := strconv.Atoi(id); err == nil && n >= first {
				first = n + 1
			}
			continue
		}
		if !marked[id] {
			unmarked = append(unmarked, id)
		}
	}

	newIDs := make(map[string]string, len(ids)+len(unmarked))
	last, sorted := first-1, true
	for i, id := range append(ids, unmarked...) {
		n, err := strconv.Atoi(id)
		sorted = sorted && err == nil && n > last
		last = n
		newIDs[id] = strconv.Itoa(first + i)
	}
	if sorted {
		return nil
	}
	return newIDs
}

// rootNamespaces returns the prefixes a part's root element declares.
func rootNamespaces(root *ooxmlmerge.Node) map[string]string {
	namespaces := make(map[string]string)
	for _, attr := range root.Attributes {
		switch {
		case attr.Name.Prefix == "xmlns":
			namespaces[attr.Name.Local] = attr.Value
		case attr.Name.Prefix == "" && attr.Name.Local == "xmlns":
			namespaces[""] = attr.Value
		}
	}
	return namespaces
}

func parseRelationships(data []byte) []*xmlstructs.Relationship {
	var rels xmlstructs.Relationships
	if err := xml.Unmarshal(data, &rels); err != nil {
		return nil
	}
	return rels.Relationships
}

func parseSettings(data []byte) (*ooxmlmerge.Node, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("no settings part")
	}
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, err
	}
	if !isWordNode(root, "settings") {
		return nil, fmt.Errorf("unexpected root element %q", root.Name.Local)
	}
	return root, nil
}

// changesNumbering reports whether a w:settings or w:sectPr sets a footnote
// number format, start or restart other than the default 1, 2, 3... for the
// whole document.
func changesNumbering(parent *ooxmlmerge.Node) bool {
	for _, props := range parent.Children {
		if !isWordNode(props, "footnotePr") {
			continue
		}
		for _, child := range props.Children {
			value := wordAttr(child, "val")
			switch {
			case isWordNode(child, "numFmt") && value != "decimal",
				isWordNode(child, "numStart") && value != "1",
				isWordNode(child, "numRestart") && value != "continuous":
				return true
			}
		}
	}
	return false
}

// settingsAfterFootnotes are the w:settings children CT_Settings puts after
// w:footnotePr. The ones in other namespaces all go after it too.
var settingsAfterFootnotes = map[string]bool{
	"endnotePr": true, "compat": true, "docVars": true, "rsids": true,
	"attachedSchema": true, "themeFontLang": true, "clrSchemeMapping": true,
	"doNotIncludeSubdocsInStats": true, "doNotAutoCompressPictures": true,
	"forceUpgrade": true, "captions": true, "readModeInkLockDown": true,
	"smartTagType": true, "shapeDefaults": true, "doNotEmbedSmartTags": true,
	"decimalSymbol": true, "listSeparator": true,
}

// addFootnoteProperties names the separator notes in a settings part that does
// not have a w:footnotePr. A part it cannot read is returned as it is: Word
// draws the default separators without it.
func addFootnoteProperties(settings []byte) []byte {
	root, err := parseSettings(settings)
	if err != nil {
		return settings
	}
	var next *ooxmlmerge.Node
	for _, child := range root.Children {
		if isWordNode(child, "footnotePr") {
			return settings
		}
		if child.Name.Namespace == namespaceMarkupCompatibility {
			continue
		}
		if next == nil && (!isWordprocessingNamespace(child.Name.Namespace) || settingsAfterFootnotes[child.Name.Local]) {
			next = child
		}
	}
	props, err := renderGeneratedFragment([]byte(xmlstructs.FootnoteProperties), rootNamespaces(root), root.Name.Namespace)
	if err != nil {
		return settings
	}

	edit := ooxmlmerge.Edit{Start: root.Start, End: root.End}
	if next != nil {
		edit = ooxmlmerge.Edit{Start: next.Start, End: next.Start, Replacement: props}
	} else if edit.Replacement, err = ooxmlmerge.AppendChild(root, props); err != nil {
		return settings
	}
	out, err := ooxmlmerge.ApplyEdits(settings, []ooxmlmerge.Edit{edit})
	if err != nil {
		return settings
	}
	return out
}

// noteScan is what a pass over document.xml finds out about its notes.
type noteScan struct {
	maxFootnoteID   int
	customNumbering bool

	order      []string // footnote IDs, in document order
	references []*ooxmlmerge.Node
	fallback   bool // inside mc:Fallback, the same content as the Choice before it

	number    int            // footnotes numbered so far
	bookmarks map[string]int // bookmark name -> number of the footnote it covers
	open      map[string]string
	fields    []*scannedField
	repeats   []*scannedField
}

// scannedField is a field and the text of its result.
type scannedField struct {
	instruction strings.Builder
	inResult    bool
	result      []*ooxmlmerge.Node
}

func scanNotes(data []byte) (*noteScan, error) {
	root, err := ooxmlmerge.Parse(data, nil)
	if err != nil {
		return nil, fmt.Errorf("parse main document: %w", err)
	}
	scan := &noteScan{bookmarks: make(map[string]int), open: make(map[string]string)}
	scan.visit(root)
	return scan, nil
}

func (s *noteScan) visit(node *ooxmlmerge.Node) {
	if node.Name.Namespace == namespaceMarkupCompatibility && node.Name.Local == "Fallback" && !s.fallback {
		s.fallback = true
		s.visitChildren(node)
		s.fallback = false
		return
	}
	if isWordNode(node, "footnoteReference") {
		s.references = append(s.references, node)
	}

	if !s.fallback && isWordprocessingNamespace(node.Name.Namespace) {
		switch node.Name.Local {
		case "footnoteReference":
			s.maxFootnoteID = maxNoteID(s.maxFootnoteID, node, "footnoteReference")
			s.order = append(s.order, wordAttr(node, "id"))
			s.addReference(node)
		case "bookmarkStart":
			s.open[wordAttr(node, "id")] = wordAttr(node, "name")
		case "bookmarkEnd":
			delete(s.open, wordAttr(node, "id"))
		case "sectPr":
			s.customNumbering = s.customNumbering || changesNumbering(node)
		case "fldChar":
			s.fieldChar(wordAttr(node, "fldCharType"))
		case "instrText":
			if n := len(s.fields); n > 0 && !s.fields[n-1].inResult {
				s.fields[n-1].instruction.Write(node.Raw[node.ContentStart:node.ContentEnd])
			}
		case "t":
			if n := len(s.fields); n > 0 && s.fields[n-1].inResult {
				s.fields[n-1].result = append(s.fields[n-1].result, node)
			}
		case "fldSimple":
			field := &scannedField{inResult: true}
			field.instruction.WriteString(wordAttr(node, "instr"))
			s.fields = append(s.fields, field)
			s.visitChildren(node)
			s.fieldChar("end")
			return
		}
	}
	s.visitChildren(node)
}

func (s *noteScan) visitChildren(node *ooxmlmerge.Node) {
	for _, child := range node.Children {
		s.visit(child)
	}
}

func (s *noteScan) addReference(node *ooxmlmerge.Node) {
	switch wordAttr(node, "customMarkFollows") {
	case "1", "true", "on":
		return // shows its own mark and takes no number
	}
	s.number++
	for _, name := range s.open {
		if _, seen := s.bookmarks[name]; !seen {
			s.bookmarks[name] = s.number
		}
	}
}

func (s *noteScan) fieldChar(kind string) {
	switch kind {
	case "begin":
		s.fields = append(s.fields, &scannedField{})
	case "separate":
		if n := len(s.fields); n > 0 {
			s.fields[n-1].inResult = true
		}
	case "end":
		if n := len(s.fields); n > 0 {
			if field := s.fields[n-1]; field.target() != "" {
				s.repeats = append(s.repeats, field)
			}
			s.fields = s.fields[:n-1]
		}
	}
}

// target returns the bookmark of a NOTEREF field, or "" for any other field.
func (f *scannedField) target() string {
	words := strings.Fields(f.instruction.String())
	if len(words) < 2 || !strings.EqualFold(words[0], "NOTEREF") {
		return ""
	}
	return strings.Trim(words[1], `"`)
}

// updateDocument brings the note numbers of a composed document.xml up to
// date. A new note shifts the ones after it, and only here are the notes that
// came with the file and the new ones in one sequence: it updates the results
// of the NOTEREF fields, and the IDs when they no longer follow the order of
// the marks. When the file has its own numbering, only the fields added here
// get a number, and they are marked for the application to work out the final
// one.
func (s *footnoteStore) updateDocument(data []byte) ([]byte, error) {
	if s == nil || len(s.used()) == 0 {
		return data, nil
	}
	scan, err := scanNotes(data)
	if err != nil {
		return nil, err
	}

	var edits []ooxmlmerge.Edit
	s.order, s.newIDs = scan.order, nil
	if s.source != nil {
		source, err := parseFootnotesPart(s.source)
		if err != nil {
			return nil, err
		}
		s.newIDs = ascendingIDs(source, scan.order)
		for _, reference := range scan.references {
			edits = appendIDEdit(edits, reference, s.newIDs)
		}
	}

	added := make(map[string]bool)
	for _, note := range s.used() {
		if note.bookmark != nil {
			added[note.bookmark.Name] = true
		}
	}
	for _, field := range scan.repeats {
		if s.customNumbering && !added[field.target()] {
			continue
		}
		number, ok := scan.bookmarks[field.target()]
		if !ok {
			continue // an endnote, or a bookmark that is gone
		}
		text := strconv.Itoa(number)
		for _, node := range field.result {
			if node.SelfClosing {
				continue
			}
			edits = append(edits, ooxmlmerge.Edit{Start: node.ContentStart, End: node.ContentEnd, Replacement: []byte(text)})
			text = ""
		}
	}
	return ooxmlmerge.ApplyEdits(data, edits)
}
