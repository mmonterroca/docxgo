# Release Notes - v2.18.0

**Release Date:** December 12, 2026

## Overview

v2.18.0 adds bulleted and numbered lists. Until now a document created from scratch never got a `word/numbering.xml`, so a paragraph marked with `SetNumbering` pointed at a definition that did not exist and Word showed it as plain text. `Document.NewList` now defines the list, and the numbering part is written, or merged into the one an opened document already has, whenever a list was added.

Thanks to [@prr123](https://github.com/prr123) for asking about list support in [#136](https://github.com/mmonterroca/docxgo/issues/136).

## Upgrade

Go:

```bash
go get github.com/mmonterroca/docxgo/v2@v2.18.0
```

Node.js:

```bash
npm install @mmonterroca/docxgo@2.18.0
```

The complete source diff is available in the [v2.17.0...v2.18.0 comparison](https://github.com/mmonterroca/docxgo/compare/v2.17.0...v2.18.0).

## Lists

`Document.NewList(kind)` returns a `NumberingReference` to the first level of a new list. Mark each item with the existing `Paragraph.SetNumbering`, and use `AtLevel(n)` for nested items (levels 0 to 8).

```go
list, err := doc.NewList(docx.ListDecimal)
if err != nil {
	return err
}

p, _ := doc.AddParagraph()
run, _ := p.AddRun()
run.SetText("First step")
p.SetNumbering(list)

sub, _ := doc.AddParagraph()
subRun, _ := sub.AddRun()
subRun.SetText("Detail")
sub.SetNumbering(list.AtLevel(1))
```

With the builder:

```go
b := docx.NewDocumentBuilder()
items := b.NewList(docx.ListBullet)
b.AddParagraph().Text("Apples").ListItem(items, 0).End()
b.AddParagraph().Text("Green").ListItem(items, 1).End()
```

- `ListBullet` cycles •, ◦ and ▪ by level, and `ListDecimal` cycles 1., a. and i.
- Every call to `NewList` starts a separate list, so a numbered list always starts at 1.
- Each level indents by half an inch with a hanging indent for the marker.

### Opened documents

For a document opened from a file, the new definitions are appended to the existing `word/numbering.xml` with ids above the ones already there, and every other byte of that part is kept, so the document's own lists are unchanged. A file that had no numbering part gets one, and its preserved `[Content_Types].xml` and `document.xml.rels` are updated to match. Documents that never call `NewList` are written exactly as before.

### CLI and Node.js

The JSON-RPC protocol accepts a `list` content item in `document.create` and `document.addContent`:

```json
{
  "type": "list",
  "kind": "decimal",
  "items": [
    { "text": "First step" },
    { "text": "Detail", "level": 1 }
  ]
}
```

`kind` is `bullet` (the default) or `decimal`, and each item takes the same fields as a paragraph plus `level`. `system.capabilities` reports `lists: true`. The Node.js wrapper adds `DocumentBuilder.addList(items, kind)`, where an item is a string or an object with `text` and `level`.

See `examples/16_lists` for a complete example, including a list added to a document after reopening it.

### Not included

Custom bullet glyphs or number formats, numbered headings, list styles, continuing a list's numbering across separate lists, reading list definitions back from an opened document, and the list number in `Text()` output are not part of this release. Lists are also not available in header or footer content through the CLI.

## Other changes

- **`docs/IMPLEMENTATION_STATUS.md` no longer lists `ListNumber` and `ListBullet` styles**, which were never defined. Only `ListParagraph` exists.

## Compatibility

- `domain.Document` has a new method, `NewList`. Code that only calls the interface compiles unchanged, but a type of your own that implements `domain.Document` (a mock or wrapper in tests, for example) must add `NewList(domain.ListKind) (domain.NumberingReference, error)`. This is why the release is a minor version.
- CLI binaries older than v2.18.0 reject `{"type": "list"}` as an unknown content type. Check `lists: true` in `system.capabilities` before sending it.
