// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"bytes"
	"encoding/xml"
	stderrors "errors"
	stdpath "path"

	xmlstructs "github.com/mmonterroca/docxgo/v2/internal/xml"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

const (
	opParsePackage = "reader.ParsePackage"
)

// ParsedPackage holds strongly typed OOXML structures extracted from a Package.
type ParsedPackage struct {
	Package *Package

	DocumentTree *Element
	StylesTree   *Element
	// NumberingTree is word/numbering.xml, or nil when the part is missing
	// or is not well-formed XML; the part's bytes are kept either way.
	NumberingTree *Element
	HeaderTrees   map[string]*Element
	FooterTrees   map[string]*Element

	RootRelationships     *xmlstructs.Relationships
	DocumentRelationships *xmlstructs.Relationships

	// PartRelationships holds each header/footer part's own relationships,
	// keyed the same way as HeaderTrees/FooterTrees (e.g. "word/header1.xml").
	// Relationship IDs are scoped per-part in OOXML, so these must not be
	// merged into DocumentRelationships.
	PartRelationships map[string]*xmlstructs.Relationships

	CorePropertiesTree *Element
	AppPropertiesTree  *Element
	CustomProperties   []byte

	ThemeParts  map[string][]byte
	Numbering   []byte
	FontTable   []byte
	Settings    []byte
	WebSettings []byte
}

// ParsePackage converts the raw byte-oriented Package into typed OOXML
// structures, enforcing DefaultLimits.
func ParsePackage(pkg *Package) (*ParsedPackage, error) {
	return ParsePackageWithLimits(pkg, DefaultLimits())
}

// ParsePackageWithLimits is ParsePackage with caller-supplied limits. Only
// MaxElements and MaxAttributes apply here; the size limits apply when the
// package is loaded.
func ParsePackageWithLimits(pkg *Package, limits Limits) (*ParsedPackage, error) {
	if pkg == nil {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opParsePackage, "package cannot be nil")
	}

	parsed := &ParsedPackage{
		Package:          pkg,
		HeaderTrees:      make(map[string]*Element, len(pkg.Headers)),
		FooterTrees:      make(map[string]*Element, len(pkg.Footers)),
		CustomProperties: pkg.CustomProperties,
		ThemeParts:       make(map[string][]byte, len(pkg.ThemeParts)),
		Numbering:        pkg.Numbering,
		FontTable:        pkg.FontTable,
		Settings:         pkg.Settings,
		WebSettings:      pkg.WebSettings,
	}

	if len(pkg.MainDocument) == 0 {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opParsePackage, "%s missing", constants.PathDocument)
	}

	budget := newElementBudget(limits)

	docTree, err := parseXMLTree(pkg.MainDocument, budget)
	if err != nil {
		return nil, xmlPartError(constants.PathDocument, err)
	}
	parsed.DocumentTree = docTree

	if len(pkg.RootRelationships) > 0 {
		var rels xmlstructs.Relationships
		if err := decodeXML(pkg.RootRelationships, &rels, constants.PathRels, budget); err != nil {
			return nil, err
		}
		parsed.RootRelationships = &rels
	}

	if len(pkg.DocumentRelationships) > 0 {
		var rels xmlstructs.Relationships
		if err := decodeXML(pkg.DocumentRelationships, &rels, constants.PathDocRels, budget); err != nil {
			return nil, err
		}
		parsed.DocumentRelationships = &rels
	}

	if len(pkg.Styles) > 0 {
		stylesTree, err := parseXMLTree(pkg.Styles, budget)
		if err != nil {
			return nil, xmlPartError(constants.PathStyles, err)
		}
		parsed.StylesTree = stylesTree
	}

	if len(pkg.Numbering) > 0 {
		// A numbering part that does not parse only costs the list
		// definitions; the document still opens and the bytes are written
		// back unchanged, as before list definitions were read. Limits
		// still apply.
		numberingTree, err := parseXMLTree(pkg.Numbering, budget)
		switch {
		case err == nil:
			parsed.NumberingTree = numberingTree
		case isLimitError(err):
			return nil, xmlPartError(constants.PathNumbering, err)
		}
	}

	if len(pkg.CoreProperties) > 0 {
		coreTree, err := parseXMLTree(pkg.CoreProperties, budget)
		if err != nil {
			return nil, xmlPartError(constants.PathCoreProps, err)
		}
		parsed.CorePropertiesTree = coreTree
	}

	if len(pkg.AppProperties) > 0 {
		appTree, err := parseXMLTree(pkg.AppProperties, budget)
		if err != nil {
			return nil, xmlPartError(constants.PathAppProps, err)
		}
		parsed.AppPropertiesTree = appTree
	}

	for name, data := range pkg.Headers {
		if len(data) == 0 {
			continue
		}
		tree, err := parseXMLTree(data, budget)
		if err != nil {
			return nil, xmlPartError(name, err)
		}
		parsed.HeaderTrees[name] = tree
	}

	for name, data := range pkg.Footers {
		if len(data) == 0 {
			continue
		}
		tree, err := parseXMLTree(data, budget)
		if err != nil {
			return nil, xmlPartError(name, err)
		}
		parsed.FooterTrees[name] = tree
	}

	partRels, err := partRelationships(pkg, budget, pkg.Headers, pkg.Footers)
	if err != nil {
		return nil, err
	}
	parsed.PartRelationships = partRels

	for name, data := range pkg.ThemeParts {
		if len(data) == 0 {
			continue
		}
		parsed.ThemeParts[name] = data
	}

	return parsed, nil
}

// decodeXML unmarshals part into dest after charging its elements and
// attributes to budget.
func decodeXML(data []byte, dest interface{}, part string, budget *elementBudget) error {
	if len(data) == 0 {
		return errors.Errorf(errors.ErrCodeInvalidState, opParsePackage, "%s is empty", part)
	}

	if err := chargeXML(data, budget); err != nil {
		return xmlPartError(part, err)
	}

	if err := xml.Unmarshal(data, dest); err != nil {
		return xmlPartError(part, err)
	}

	return nil
}

// chargeXML charges the elements and attributes of data to budget without
// building anything, so that a struct unmarshal can be bounded before it
// allocates. Malformed XML is left for the unmarshal to report.
func chargeXML(data []byte, budget *elementBudget) error {
	dec := xml.NewDecoder(bytes.NewReader(data))
	depth := 0
	for {
		tok, err := dec.RawToken()
		if err != nil {
			return nil
		}
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			if err := budget.add(depth, len(t.Attr)); err != nil {
				return err
			}
		case xml.EndElement:
			depth--
		}
	}
}

// relsPathFor returns the archive path of a part's relationships file,
// e.g. "word/header1.xml" -> "word/_rels/header1.xml.rels".
func relsPathFor(partPath string) string {
	return stdpath.Join(stdpath.Dir(partPath), "_rels", stdpath.Base(partPath)+".rels")
}

// partRelationships parses the per-part .rels file for each entry in the given
// part sets (header and/or footer bodies keyed by archive path) and returns
// them keyed the same way. Parts without a .rels file — or with one that fails
// to parse — are simply omitted, so hydration falls back to document-wide
// resolution rather than failing the whole document open over a part that was
// previously ignored entirely. Only a resource limit fails the open.
func partRelationships(pkg *Package, budget *elementBudget, partSets ...map[string][]byte) (map[string]*xmlstructs.Relationships, error) {
	out := make(map[string]*xmlstructs.Relationships)
	for _, parts := range partSets {
		for name := range parts {
			relsName, ok := pkg.lookupPart(relsPathFor(name))
			if !ok {
				continue
			}
			data := pkg.RawParts[relsName]
			if len(data) == 0 {
				continue
			}
			var rels xmlstructs.Relationships
			if err := decodeXML(data, &rels, relsName, budget); err != nil {
				if isLimitError(err) {
					return nil, err
				}
				continue
			}
			out[name] = &rels
		}
	}
	return out, nil
}

func xmlPartError(part string, err error) error {
	if err == nil {
		return nil
	}
	code := errors.ErrCodeXML
	if isLimitError(err) {
		code = errors.ErrCodeLimitExceeded
	}
	return &errors.DocxError{
		Code:    code,
		Op:      opParsePackage,
		Err:     err,
		Context: map[string]interface{}{"part": part},
	}
}

func isLimitError(err error) bool {
	return stderrors.Is(err, &errors.DocxError{Code: errors.ErrCodeLimitExceeded})
}
