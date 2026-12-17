// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package core

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"hash/fnv"
	"io"
	"strconv"
	"strings"

	"github.com/mmonterroca/docxgo/v2/domain"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

const opNewList = "Document.NewList"

// listDefinition is a list created with NewList. Each list gets its own
// abstractNum, so numbering never continues from another list.
type listDefinition struct {
	kind       domain.ListKind
	abstractID int
	numID      int
}

// NewList defines a new list and returns a reference to its first level.
func (d *document) NewList(kind domain.ListKind) (domain.NumberingReference, error) {
	if d == nil {
		return domain.NumberingReference{}, errors.InvalidState(opNewList, "document is nil")
	}
	if kind != domain.ListBullet && kind != domain.ListDecimal {
		return domain.NumberingReference{}, errors.InvalidArgument(opNewList, "kind", kind,
			"list kind must be ListBullet or ListDecimal")
	}

	if !d.listIDsSeeded {
		nextAbstract, nextNum := 0, 1
		if len(d.numberingPart) > 0 {
			layout, err := scanNumberingPart(d.numberingPart)
			if err != nil {
				return domain.NumberingReference{}, errors.Wrap(err, opNewList)
			}
			nextAbstract = layout.maxAbstractID + 1
			nextNum = layout.maxNumID + 1
		}
		d.nextAbstractID, d.nextNumID = nextAbstract, nextNum
		d.listIDsSeeded = true
	}

	def := listDefinition{kind: kind, abstractID: d.nextAbstractID, numID: d.nextNumID}
	d.nextAbstractID++
	d.nextNumID++
	d.lists = append(d.lists, def)

	return domain.NumberingReference{ID: def.numID, Level: 0}, nil
}

// composeNumberingPart returns the numbering.xml bytes to write: the part read
// from the source file with the new lists spliced in, or a new part when there
// was none. It returns the source bytes unchanged when no list was added.
func (d *document) composeNumberingPart() ([]byte, error) {
	if len(d.lists) == 0 {
		return d.numberingPart, nil
	}
	if len(d.numberingPart) == 0 {
		return buildNumberingPart(d.lists), nil
	}
	return spliceNumberingPart(d.numberingPart, d.lists)
}

// ensureNumberingRelationship registers the document-to-numbering relationship
// when lists were added to a document that had no numbering part. Registering
// it here (rather than only in the writer) is what makes a round-tripped
// document regenerate its preserved word/_rels/document.xml.rels.
func (d *document) ensureNumberingRelationship() {
	if d == nil || d.relManager == nil || len(d.lists) == 0 {
		return
	}
	for _, rel := range d.relManager.All() {
		if rel != nil && rel.Type == constants.RelTypeNumbering {
			return
		}
	}
	if d.numberingTarget == "" {
		d.numberingTarget = normalizeNumberingTarget("")
	}
	_, _ = d.relManager.Add(constants.RelTypeNumbering, d.numberingTarget, "Internal")
}

func buildNumberingPart(lists []listDefinition) []byte {
	var buf bytes.Buffer
	buf.WriteString(xml.Header)
	fmt.Fprintf(&buf, `<w:numbering xmlns:w="%s">`, constants.NamespaceMain)
	for _, def := range lists {
		writeAbstractNum(&buf, def, "", false)
	}
	for _, def := range lists {
		writeNum(&buf, def, "")
	}
	buf.WriteString(`</w:numbering>`)
	return buf.Bytes()
}

var (
	bulletGlyphs   = []string{"•", "◦", "▪"}
	decimalFormats = []string{"decimal", "lowerLetter", "lowerRoman"}
)

// generatedLevel returns the number format and text pattern NewList writes
// for a level, so that writing and reading back agree.
func generatedLevel(kind domain.ListKind, lvl int) (numFmt, text string) {
	if kind == domain.ListDecimal {
		return decimalFormats[lvl%len(decimalFormats)], "%" + strconv.Itoa(lvl+1) + "."
	}
	return "bullet", bulletGlyphs[lvl%len(bulletGlyphs)]
}

// writeAbstractNum writes one abstractNum with all nine levels. nsDecl, when
// non-empty, binds the w prefix on the element itself; strict selects the
// Strict spelling of the indentation attributes.
func writeAbstractNum(buf *bytes.Buffer, def listDefinition, nsDecl string, strict bool) {
	fmt.Fprintf(buf, `<w:abstractNum%s w:abstractNumId="%d">`, nsDecl, def.abstractID)
	fmt.Fprintf(buf, `<w:nsid w:val="%08X"/>`, listNSID(def.abstractID))
	buf.WriteString(`<w:multiLevelType w:val="hybridMultilevel"/>`)

	leftAttr := "left"
	if strict {
		leftAttr = "start"
	}
	for lvl := domain.NumberingLevelMin; lvl <= domain.NumberingLevelMax; lvl++ {
		numFmt, text := generatedLevel(def.kind, lvl)
		fmt.Fprintf(buf, `<w:lvl w:ilvl="%d">`, lvl)
		buf.WriteString(`<w:start w:val="1"/>`)
		fmt.Fprintf(buf, `<w:numFmt w:val="%s"/>`, numFmt)
		fmt.Fprintf(buf, `<w:lvlText w:val="%s"/>`, text)
		buf.WriteString(`<w:lvlJc w:val="left"/>`)
		fmt.Fprintf(buf, `<w:pPr><w:ind w:%s="%d" w:hanging="360"/></w:pPr>`, leftAttr, 720*(lvl+1))
		buf.WriteString(`</w:lvl>`)
	}
	buf.WriteString(`</w:abstractNum>`)
}

func writeNum(buf *bytes.Buffer, def listDefinition, nsDecl string) {
	fmt.Fprintf(buf, `<w:num%s w:numId="%d"><w:abstractNumId w:val="%d"/></w:num>`, nsDecl, def.numID, def.abstractID)
}

// listNSID derives a stable list identifier from the abstractNum id. Word
// uses nsid to tell lists apart, e.g. when pasting between documents.
func listNSID(abstractID int) uint32 {
	h := fnv.New32a()
	_, _ = fmt.Fprintf(h, "docxgo-list-%d", abstractID)
	return h.Sum32()
}

// numberingLayout records where new definitions go in an existing part.
// Offsets are byte positions in the source; -1 means not present.
type numberingLayout struct {
	namespace     string // namespace URI the root element is in
	wBound        bool   // the root binds the w prefix to that namespace
	maxAbstractID int
	maxNumID      int
	firstNum      int // start of the first top-level num
	cleanup       int // start of numIdMacAtCleanup
	rootEnd       int // start of the root end tag
	selfClosing   bool
}

// scanNumberingPart walks the top-level children of a numbering part. It
// matches elements by namespace rather than by the w prefix, since a producer
// may bind the namespace to any prefix, on the root or on the element itself.
func scanNumberingPart(data []byte) (numberingLayout, error) {
	layout := numberingLayout{maxAbstractID: -1, maxNumID: 0, firstNum: -1, cleanup: -1, rootEnd: -1}
	dec := xml.NewDecoder(bytes.NewReader(data))

	// scopes[i] holds the prefix -> namespace bindings in force inside the
	// open element at depth i. An element without declarations shares its
	// parent's map.
	scopes := []map[string]string{{}}

	depth := 0
	rootOpenEnd := -1
	for {
		before := int(dec.InputOffset())
		tok, err := dec.RawToken()
		if err == io.EOF {
			break
		}
		if err != nil {
			return layout, fmt.Errorf("parse numbering part: %w", err)
		}

		switch t := tok.(type) {
		case xml.StartElement:
			scope := elementScope(scopes[len(scopes)-1], t)
			scopes = append(scopes, scope)
			if depth == 0 {
				layout.namespace = scope[t.Name.Space]
				if t.Name.Local != "numbering" ||
					(layout.namespace != constants.NamespaceMain && layout.namespace != constants.NamespaceMainStrict) {
					return layout, fmt.Errorf("parse numbering part: unexpected root element %q", t.Name.Local)
				}
				layout.wBound = scope["w"] == layout.namespace
				rootOpenEnd = int(dec.InputOffset())
			} else if depth == 1 && scope[t.Name.Space] == layout.namespace {
				switch t.Name.Local {
				case "abstractNum":
					if id, ok := wordAttrInt(t, "abstractNumId", scope, layout.namespace); ok && id > layout.maxAbstractID {
						layout.maxAbstractID = id
					}
				case "num":
					if layout.firstNum < 0 {
						layout.firstNum = before
					}
					if id, ok := wordAttrInt(t, "numId", scope, layout.namespace); ok && id > layout.maxNumID {
						layout.maxNumID = id
					}
				case "numIdMacAtCleanup":
					if layout.cleanup < 0 {
						layout.cleanup = before
					}
				}
			}
			depth++
		case xml.EndElement:
			depth--
			if len(scopes) > 1 {
				scopes = scopes[:len(scopes)-1]
			}
			if depth == 0 {
				layout.rootEnd = before
				layout.selfClosing = before == rootOpenEnd && bytes.HasSuffix(data[:before], []byte("/>"))
			}
		}
	}

	if layout.rootEnd < 0 {
		return layout, fmt.Errorf("parse numbering part: missing root element")
	}
	return layout, nil
}

// elementScope returns the bindings in force inside el: parent plus any
// namespace declarations on el itself.
func elementScope(parent map[string]string, el xml.StartElement) map[string]string {
	scope := parent
	copied := false
	for _, attr := range el.Attr {
		prefix, ok := "", false
		switch {
		case attr.Name.Space == "xmlns":
			prefix, ok = attr.Name.Local, true
		case attr.Name.Space == "" && attr.Name.Local == "xmlns":
			ok = true
		}
		if !ok {
			continue
		}
		if !copied {
			scope = make(map[string]string, len(parent)+1)
			for k, v := range parent {
				scope[k] = v
			}
			copied = true
		}
		scope[prefix] = attr.Value
	}
	return scope
}

// wordAttrInt reads an integer attribute in namespace. Unprefixed attributes
// are in no namespace, whatever the default namespace is.
func wordAttrInt(el xml.StartElement, local string, scope map[string]string, namespace string) (int, bool) {
	for _, attr := range el.Attr {
		if attr.Name.Local != local || attr.Name.Space == "" || scope[attr.Name.Space] != namespace {
			continue
		}
		n, err := strconv.Atoi(strings.TrimSpace(attr.Value))
		return n, err == nil
	}
	return 0, false
}

// spliceNumberingPart inserts the new definitions into an existing part and
// leaves every other byte as it was. Schema order is abstractNum*, num*,
// numIdMacAtCleanup?, so abstractNums go before the first num and nums go
// before numIdMacAtCleanup or the root end tag.
func spliceNumberingPart(data []byte, lists []listDefinition) ([]byte, error) {
	layout, err := scanNumberingPart(data)
	if err != nil {
		return nil, err
	}

	nsDecl := ""
	if !layout.wBound {
		nsDecl = fmt.Sprintf(` xmlns:w="%s"`, layout.namespace)
	}
	strict := layout.namespace == constants.NamespaceMainStrict

	var abstracts, nums bytes.Buffer
	for _, def := range lists {
		writeAbstractNum(&abstracts, def, nsDecl, strict)
		writeNum(&nums, def, nsDecl)
	}

	if layout.selfClosing {
		// <w:numbering .../> holds no definitions: reopen it around the new ones.
		openTag := bytes.TrimRight(data[:layout.rootEnd-2], " \t\r\n")
		closeTag := "</numbering>"
		if prefix := rootPrefix(openTag); prefix != "" {
			closeTag = "</" + prefix + ":numbering>"
		}
		var out bytes.Buffer
		out.Write(openTag)
		out.WriteString(">")
		out.Write(abstracts.Bytes())
		out.Write(nums.Bytes())
		out.WriteString(closeTag)
		out.Write(data[layout.rootEnd:])
		return out.Bytes(), nil
	}

	numAt := layout.rootEnd
	if layout.cleanup >= 0 {
		numAt = layout.cleanup
	}
	abstractAt := numAt
	if layout.firstNum >= 0 {
		abstractAt = layout.firstNum
	}

	out := make([]byte, 0, len(data)+abstracts.Len()+nums.Len())
	out = append(out, data[:abstractAt]...)
	out = append(out, abstracts.Bytes()...)
	out = append(out, data[abstractAt:numAt]...)
	out = append(out, nums.Bytes()...)
	out = append(out, data[numAt:]...)
	return out, nil
}

// rootPrefix returns the prefix of the root start tag in openTag, which
// begins somewhere before "<prefix:numbering".
func rootPrefix(openTag []byte) string {
	idx := bytes.LastIndex(openTag, []byte(":numbering"))
	if idx < 0 {
		return ""
	}
	start := bytes.LastIndexByte(openTag[:idx], '<')
	if start < 0 {
		return ""
	}
	return string(openTag[start+1 : idx])
}
