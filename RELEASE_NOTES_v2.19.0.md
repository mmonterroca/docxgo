# Release Notes - v2.19.0

**Release Date:** December 17, 2026

## Overview

v2.19.0 reads lists back from an opened document. v2.18.0 could write lists, but an opened document only reported each paragraph's list id and level, so there was no way to tell a bulleted list from a numbered one or to know an item's number. `Document.ListItems` now returns every list item with the label Word shows in front of it. The release also adds a fixed table layout, stops writing a hard-coded company name into every generated document, and builds the CLI binaries with a patched Go toolchain.

Thanks again to [@prr123](https://github.com/prr123), whose question in [#136](https://github.com/mmonterroca/docxgo/issues/136) started the list work.

## Upgrade

Go:

```bash
go get github.com/mmonterroca/docxgo/v2@v2.19.0
```

Node.js:

```bash
npm install @mmonterroca/docxgo@2.19.0
```

The complete source diff is available in the [v2.18.0...v2.19.0 comparison](https://github.com/mmonterroca/docxgo/compare/v2.18.0...v2.19.0).

## Reading lists

`Document.ListItems()` returns the paragraphs Word shows as list items, in document order, each with its label (`"3."`, `"b)"`, `"1.2."`, `"•"`), the list and level it belongs to, and the level's definition.

```go
doc, err := docx.OpenDocument("report.docx")
if err != nil {
	return err
}

for _, item := range doc.ListItems() {
	indent := strings.Repeat("  ", item.Numbering.Level)
	fmt.Printf("%s%s %s\n", indent, item.Label, item.Paragraph.Text())
}
```

- `item.Level` carries the level's `Format`, `Text` pattern and `Start` value, and `item.Level.IsBullet()` tells bullets from numbers.
- `item.FromStyle` is true when the numbering comes from the paragraph's style rather than from the paragraph itself.
- `Document.ListLevel(ref)` returns the definition of a single level without walking the document.
- `ListItems` computes every label in one pass, so call it once rather than once per paragraph.

Labels follow what Word does:

- Several lists that share one definition continue the same count, and `startOverride` restarts it.
- Deeper levels restart when a shallower one advances, subject to `lvlRestart`.
- Each `%N` in the level text renders in that level's own format, and `isLgl` renders them as decimals.
- Numbering that comes from a paragraph style, such as "List Number" or a numbered heading, is resolved through `basedOn` and `numStyleLink` at the level the style's `ilvl` gives. A paragraph's own `ilvl` moves it within its style's list, and its own `numId` 0 turns the numbering off.
- Symbol and Wingdings bullets are returned as the characters they display.

Lists added with `NewList` are included before the document is saved. Paragraphs inside tables are counted; headers, footers and footnotes are not. The labels were checked against Microsoft Word and LibreOffice renderings of a test document that covers these cases.

### CLI and Node.js

`paragraph.list` adds a `list` object to each list item:

```json
{
  "index": 3,
  "text": "Detail",
  "list": { "numId": 1, "level": 1, "format": "lowerLetter", "label": "a.", "fromStyle": false }
}
```

`system.capabilities` reports `listRead: true`, and the Node.js wrapper types the object as `ParagraphInfo.list`.

### Not included

The label is not part of `Paragraph.Text()` output. A `numId` with no definition gets no label; Word shows such a paragraph as "1.".

## Fixed table layout

`Table.SetLayout(domain.TableLayoutFixed)` writes `<w:tblLayout w:type="fixed"/>`, and `TableBuilder.Layout` does the same from the builder. With a fixed layout Word uses the column widths as written and wraps what does not fit inside its column. With the default autofit layout a word that cannot be broken, such as a URL, widens its column and can push the table past the right margin. Tables that never call `SetLayout` are written exactly as before, and an opened fixed table stays fixed when saved.

## Other changes

- **Generated documents no longer carry a fixed company name.** `docProps/app.xml` included a `Company` element with a hard-coded value, which Word shows under File > Properties as the organization. The element is no longer written.
- **CI and the release binaries use a patched Go toolchain** (Go 1.27.5 or a newer 1.27 patch), fixing a reachable standard-library vulnerability in `encoding/xml` ([GO-2026-6088](https://pkg.go.dev/vuln/GO-2026-6088)). CI and release tests now run `govulncheck`. The library's minimum Go version remains 1.23; build your applications with a supported, patched Go release.

## Compatibility

- `domain.Document` has two new methods, `ListItems` and `ListLevel`, and `domain.Table` has two, `Layout` and `SetLayout`. Code that only calls these interfaces compiles unchanged, but a type of your own that implements one of them (a test double, for example) must add the new methods. This is why the release is a minor version.
- `word/numbering.xml` is now parsed when a document is opened, and its elements and attributes count against the limits set with `WithMaxElements` and `WithMaxAttributes`. A document that was just under a limit can go over it. A numbering part that is not well-formed XML still opens and is written back unchanged; only its list definitions are not read.
- CLI binaries older than v2.19.0 do not report the `list` field. Check `listRead: true` in `system.capabilities` before relying on it.
