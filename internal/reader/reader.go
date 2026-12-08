// SPDX-License-Identifier: MIT
// Copyright (c) 2024-2026 Misael Monterroca
//
// See LICENSE for the full copyright notice, including predecessor authors,
// and CREDITS.md for the project genealogy.

package reader

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"

	xmlstructs "github.com/mmonterroca/docxgo/v2/internal/xml"
	"github.com/mmonterroca/docxgo/v2/pkg/constants"
	"github.com/mmonterroca/docxgo/v2/pkg/errors"
)

const (
	opLoadFromPath   = "reader.LoadPackageFromPath"
	opLoadFromBytes  = "reader.LoadPackageFromBytes"
	opLoadFromStream = "reader.LoadPackageFromStream"
	opLoadFromZip    = "reader.loadFromZip"
	opLoadPackage    = "reader.LoadPackage"

	// maxPrealloc caps how much of a part's declared size is allocated up
	// front; larger parts grow the buffer as they are read.
	maxPrealloc = 64 << 20
)

// LoadPackageFromPath reads a DOCX archive from disk and returns its raw parts,
// enforcing DefaultLimits.
func LoadPackageFromPath(path string) (*Package, error) {
	return LoadPackageFromPathWithLimits(path, DefaultLimits())
}

// LoadPackageFromPathWithLimits is LoadPackageFromPath with explicit limits.
func LoadPackageFromPathWithLimits(path string, limits Limits) (*Package, error) {
	if path == "" {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opLoadFromPath, "path cannot be empty")
	}

	file, err := os.Open(path)
	if err != nil {
		return nil, errors.WrapWithCode(err, errors.ErrCodeIO, opLoadFromPath)
	}
	defer func() {
		_ = file.Close() // Best effort close
	}()

	info, err := file.Stat()
	if err != nil {
		return nil, errors.WrapWithCode(err, errors.ErrCodeIO, opLoadFromPath)
	}

	pkg, err := LoadPackageWithLimits(file, info.Size(), limits)
	if err != nil {
		return nil, err
	}
	pkg.PackageSize = info.Size()
	return pkg, nil
}

// LoadPackage loads a DOCX archive from an io.ReaderAt / size pair, enforcing
// DefaultLimits.
func LoadPackage(r io.ReaderAt, size int64) (*Package, error) {
	return LoadPackageWithLimits(r, size, DefaultLimits())
}

// LoadPackageWithLimits is LoadPackage with explicit limits.
func LoadPackageWithLimits(r io.ReaderAt, size int64, limits Limits) (*Package, error) {
	if r == nil {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opLoadFromStream, "reader cannot be nil")
	}
	if err := limits.checkPackageSize(opLoadPackage, size); err != nil {
		return nil, err
	}

	zr, err := zip.NewReader(r, size)
	if err != nil {
		return nil, errors.WrapWithCode(err, errors.ErrCodeIO, opLoadFromStream)
	}

	pkg, err := loadFromZip(zr, limits)
	if err != nil {
		return nil, err
	}
	pkg.PackageSize = size
	return pkg, nil
}

// LoadPackageFromBytes reads a DOCX archive from an in-memory byte slice,
// enforcing DefaultLimits.
func LoadPackageFromBytes(data []byte) (*Package, error) {
	return LoadPackageFromBytesWithLimits(data, DefaultLimits())
}

// LoadPackageFromBytesWithLimits is LoadPackageFromBytes with explicit limits.
func LoadPackageFromBytesWithLimits(data []byte, limits Limits) (*Package, error) {
	if len(data) == 0 {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opLoadFromBytes, "data cannot be empty")
	}
	reader := bytes.NewReader(data)
	pkg, err := LoadPackageWithLimits(reader, int64(len(data)), limits)
	if err != nil {
		return nil, err
	}
	pkg.PackageSize = int64(len(data))
	return pkg, nil
}

// LoadPackageFromStream reads a DOCX archive from an io.Reader by buffering its
// content, enforcing DefaultLimits.
func LoadPackageFromStream(r io.Reader) (*Package, error) {
	return LoadPackageFromStreamWithLimits(r, DefaultLimits())
}

// LoadPackageFromStreamWithLimits is LoadPackageFromStream with explicit
// limits. MaxPackageSize also bounds how much of r is buffered.
func LoadPackageFromStreamWithLimits(r io.Reader, limits Limits) (*Package, error) {
	if r == nil {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opLoadFromStream, "reader cannot be nil")
	}
	src := r
	if limits.MaxPackageSize > 0 {
		readMax := limits.MaxPackageSize + 1
		if readMax < 0 { // MaxPackageSize == math.MaxInt64
			readMax = math.MaxInt64
		}
		src = io.LimitReader(r, readMax)
	}
	data, err := io.ReadAll(src)
	if err != nil {
		return nil, errors.WrapWithCode(err, errors.ErrCodeIO, opLoadFromStream)
	}
	if err := limits.checkPackageSize(opLoadFromStream, int64(len(data))); err != nil {
		return nil, err
	}
	return LoadPackageFromBytesWithLimits(data, limits)
}

// shouldLoad reports whether loadFromZip keeps an entry as a part.
func shouldLoad(file *zip.File) bool {
	return file != nil && !file.FileInfo().IsDir() && normalizePartName(file.Name) != ""
}

func loadFromZip(zr *zip.Reader, limits Limits) (*Package, error) {
	if zr == nil {
		return nil, errors.Errorf(errors.ErrCodeInvalidState, opLoadFromZip, "zip reader cannot be nil")
	}
	if err := limits.checkDeclared(zr.File); err != nil {
		return nil, err
	}

	parts := make(map[string][]byte, len(zr.File))
	normalized := make(map[string]string, len(zr.File))
	budget := readBudget{limits: limits}

	for _, file := range zr.File {
		if !shouldLoad(file) {
			continue
		}
		name := normalizePartName(file.Name)

		data, err := readZipFile(file, budget.next())
		if err != nil {
			return nil, errors.WrapWithContext(err, opLoadFromZip, map[string]interface{}{"part": file.Name})
		}
		if err := budget.consume(file.Name, int64(len(data))); err != nil {
			return nil, err
		}

		// Preserve the original name as recorded in the archive for future writes.
		parts[file.Name] = data
		normalized[name] = file.Name
	}

	pkg := &Package{
		RawParts:             parts,
		normalizedPaths:      normalized,
		Headers:              make(map[string][]byte),
		Footers:              make(map[string][]byte),
		HeaderRels:           make(map[string][]byte),
		FooterRels:           make(map[string][]byte),
		Media:                make(map[string]*MediaPart),
		AdditionalParts:      make(map[string][]byte),
		ThemeParts:           make(map[string][]byte),
		contentTypeOverrides: make(map[string]string),
	}

	if err := pkg.populateContentTypes(); err != nil {
		return nil, err
	}

	pkg.extractKnownParts()

	return pkg, nil
}

// readZipFile decompresses file, reading at most limit+1 bytes so the caller
// can detect an overrun without trusting the declared size. A negative limit
// reads the whole entry.
func readZipFile(file *zip.File, limit int64) ([]byte, error) {
	rc, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		_ = rc.Close() // Best effort close
	}()

	if limit < 0 {
		return io.ReadAll(rc)
	}

	// The declared size only sizes the buffer; the LimitReader enforces limit.
	capacity := int64(bytes.MinRead)
	if declared := file.UncompressedSize64; declared <= uint64(limit) && declared <= maxPrealloc {
		capacity += int64(declared)
	}
	readMax := limit + 1
	if readMax < 0 { // limit == math.MaxInt64
		readMax = math.MaxInt64
	}
	buf := bytes.NewBuffer(make([]byte, 0, capacity))
	if _, err := buf.ReadFrom(io.LimitReader(rc, readMax)); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func (p *Package) populateContentTypes() error {
	name, ok := p.lookupPart(constants.PathContentTypes)
	if !ok {
		return errors.Errorf(errors.ErrCodeInvalidState, opLoadFromZip, "%s not found", constants.PathContentTypes)
	}

	data := p.RawParts[name]
	if len(data) == 0 {
		return errors.Errorf(errors.ErrCodeInvalidState, opLoadFromZip, "%s is empty", constants.PathContentTypes)
	}

	var ct xmlstructs.ContentTypes
	if err := xml.Unmarshal(data, &ct); err != nil {
		return errors.WrapWithCode(err, errors.ErrCodeXML, opLoadFromZip)
	}

	p.ContentTypes = &ct

	for _, override := range ct.Overrides {
		if override == nil {
			continue
		}
		path := normalizePartName(strings.TrimPrefix(override.PartName, "/"))
		if path == "" {
			continue
		}
		p.contentTypeOverrides[path] = override.ContentType
	}

	return nil
}

func (p *Package) extractKnownParts() {
	extract := func(path string) []byte {
		name, ok := p.lookupPart(path)
		if !ok {
			return nil
		}
		return p.RawParts[name]
	}

	p.RootRelationships = extract(constants.PathRels)
	p.DocumentRelationships = extract(constants.PathDocRels)
	p.MainDocument = extract(constants.PathDocument)
	p.Styles = extract(constants.PathStyles)
	p.Numbering = extract(constants.PathNumbering)
	p.FontTable = extract(constants.PathFontTable)
	p.Settings = extract(constants.PathSettings)
	p.WebSettings = extract(constants.PathWebSettings)

	// Theme could have multiple parts (theme1.xml, theme2.xml, etc.).
	for key, original := range p.normalizedPaths {
		if !strings.HasPrefix(key, normalizePartName(constants.PathTheme)) {
			continue
		}
		p.ThemeParts[original] = p.RawParts[original]
	}

	p.CoreProperties = extract(constants.PathCoreProps)
	p.AppProperties = extract(constants.PathAppProps)
	p.CustomProperties = extract(constants.PathCustomProps)

	for key, original := range p.normalizedPaths {
		// A header/footer .rels part must be claimed before the header/footer
		// *content* prefixes below, and that order is load-bearing rather
		// than merely tidy: "word/header" is a prefix of "word/headers/", so
		// the relationships file of a header stored in a subdirectory matches
		// the content test too. Preserved as a phantom header it is then
		// written twice -- once under that name, once as the real rels --
		// leaving two entries under one name in the saved package, which
		// archive/zip accepts silently.
		//
		// Matched by shape rather than by a literal prefix for the same
		// reason: a relationship target may name a subdirectory, so a part
		// and the _rels directory beside it can sit anywhere under word/.
		if kind, ok := headerFooterRelsKind(key); ok {
			if kind == relsKindHeader {
				p.HeaderRels[original] = p.RawParts[original]
			} else {
				p.FooterRels[original] = p.RawParts[original]
			}
			continue
		}
		if strings.HasPrefix(key, normalizePartName(constants.PathHeaderPrefix)) {
			p.Headers[original] = p.RawParts[original]
			continue
		}
		if strings.HasPrefix(key, normalizePartName(constants.PathFooterPrefix)) {
			p.Footers[original] = p.RawParts[original]
			continue
		}
		if strings.HasPrefix(key, normalizePartName(constants.PathMediaPrefix)) {
			ct := p.contentTypeFor(original)
			name := filepath.Base(original)
			p.Media[original] = &MediaPart{
				Path:        original,
				Name:        name,
				ContentType: ct,
				Data:        p.RawParts[original],
			}
			continue
		}
	}

	// Record additional parts we have not categorized yet.
	for key, original := range p.normalizedPaths {
		if p.isKnownPart(key) {
			continue
		}
		p.AdditionalParts[original] = p.RawParts[original]
	}
}

func (p *Package) isKnownPart(normalized string) bool {
	switch {
	case normalized == normalizePartName(constants.PathContentTypes):
		return true
	case normalized == normalizePartName(constants.PathRels):
		return true
	case normalized == normalizePartName(constants.PathDocRels):
		return true
	case normalized == normalizePartName(constants.PathDocument):
		return true
	case normalized == normalizePartName(constants.PathStyles):
		return true
	case normalized == normalizePartName(constants.PathNumbering):
		return true
	case normalized == normalizePartName(constants.PathFontTable):
		return true
	case normalized == normalizePartName(constants.PathSettings):
		return true
	case normalized == normalizePartName(constants.PathWebSettings):
		return true
	case strings.HasPrefix(normalized, normalizePartName(constants.PathTheme)):
		return true
	case normalized == normalizePartName(constants.PathCoreProps):
		return true
	case normalized == normalizePartName(constants.PathAppProps):
		return true
	case normalized == normalizePartName(constants.PathCustomProps):
		return true
	case strings.HasPrefix(normalized, normalizePartName(constants.PathHeaderRelsPrefix)):
		return true
	case strings.HasPrefix(normalized, normalizePartName(constants.PathFooterRelsPrefix)):
		return true
	case strings.HasPrefix(normalized, normalizePartName(constants.PathHeaderPrefix)):
		return true
	case strings.HasPrefix(normalized, normalizePartName(constants.PathFooterPrefix)):
		return true
	case strings.HasPrefix(normalized, normalizePartName(constants.PathMediaPrefix)):
		return true
	default:
		return false
	}
}
