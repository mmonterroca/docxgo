# docxgo CLI Guide

The `docxgo` CLI binary exposes the full docxgo library API as a JSON-RPC service over stdin/stdout, enabling document creation and manipulation from any language.

## Table of Contents

- [Installation](#installation)
- [Execution Modes](#execution-modes)
- [JSON-RPC Protocol](#json-rpc-protocol)
- [Methods Reference](#methods-reference)
  - [system.ping](#systemping)
  - [system.version](#systemversion)
  - [system.capabilities](#systemcapabilities)
  - [system.batch](#systembatch)
  - [document.create](#documentcreate)
  - [document.open](#documentopen)
  - [document.save](#documentsave)
  - [document.validate](#documentvalidate)
  - [document.inspect](#documentinspect)
  - [document.setMetadata](#documentsetmetadata)
  - [document.setBackgroundColor](#documentsetbackgroundcolor)
  - [document.setLanguage](#documentsetlanguage)
  - [document.addContent](#documentaddcontent)
  - [document.addPageBreak](#documentaddpagebreak)
  - [document.applyPatch](#documentapplypatch)
  - [document.replaceText](#documentreplacetext)
  - [paragraph.add](#paragraphadd)
  - [paragraph.list](#paragraphlist)
  - [paragraph.setText](#paragraphsettext)
  - [paragraph.remove](#paragraphremove)
  - [table.add](#tableadd)
  - [table.list](#tablelist)
  - [table.getCell](#tablegetcell)
  - [table.setCell](#tablesetcell)
  - [table.remove](#tableremove)
  - [section.add](#sectionadd)
  - [template.inspect](#templateinspect)
  - [template.render](#templaterender)
  - [document.close](#documentclose)
- [Content Types](#content-types)
  - [Paragraph](#paragraph)
  - [Table](#table)
  - [Section](#section)
  - [Page Break](#page-break)
- [Shell Examples](#shell-examples)
- [Node.js Integration](#nodejs-integration)
- [Error Code Reference](#error-code-reference)

---

## Installation

Build the binary from source:

```bash
go install github.com/mmonterroca/docxgo/v2/cmd/docxgo@latest
```

Or build locally:

```bash
git clone https://github.com/mmonterroca/docxgo.git
cd docxgo
go build -o docxgo ./cmd/docxgo/
```

Verify the installation:

```bash
docxgo version
# 2.20.1
```

---

## Execution Modes

### One-shot mode (`docxgo exec`)

Reads a single JSON-RPC request, executes it, writes the JSON response to stdout, and exits.

```bash
# From stdin:
echo '{"id":1,"method":"document.create","params":{...}}' | docxgo exec

# From flag:
docxgo exec --request '{"id":1,"method":"document.create","params":{...}}'
```

Ideal for: occasional calls via `child_process.execFile`, shell scripts, CI pipelines.

**Exit codes:**
- `0` — success
- `1` — error (the response will contain a JSON error object)

### RPC mode (`docxgo rpc`)

Reads newline-delimited JSON requests from stdin and writes newline-delimited JSON responses to stdout. The process stays alive between requests.

```bash
docxgo rpc
```

Diagnostic logs are written to **stderr** (not stdout), so they don't interfere with JSON responses.

Shutdown triggers:
- EOF on stdin (pipe closed)
- `SIGTERM` or `SIGINT` signal

Ideal for: high-frequency usage, Lambda warm starts, batch processing via `child_process.spawn`.

---

## JSON-RPC Protocol

### Request format

```json
{
  "id": 1,
  "method": "document.create",
  "params": { ... }
}
```

`id` can be any JSON value (number, string, null). It is echoed back in the response.

### Success response

```json
{
  "id": 1,
  "result": { ... }
}
```

### Error response

```json
{
  "id": 1,
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "description of the error",
    "operation": "document.create"
  }
}
```

Some methods return enriched errors with a `data` field containing structured context:

```json
{
  "id": 1,
  "error": {
    "code": "VALIDATION_ERROR",
    "message": "unknown operation \"deleteAll\" at index 2",
    "operation": "document.applyPatch",
    "data": {
      "index": 2,
      "op": "deleteAll"
    }
  }
}
```

| `data` field | Type | Description |
|--------------|------|-------------|
| `index` | Number | Index of the failing operation (in batch/patch) |
| `category` | String | Error category (e.g. `"merge"`) |
| `retryable` | Boolean | Whether the error is retryable |
| `op` | String | The operation that failed |

---

## Methods Reference

### system.ping

Health check — verifies the RPC process is alive and responsive.

**Params:** None (or `{}`).

**Success result:**

```json
{ "status": "ok" }
```

---

### system.version

Returns version, protocol version, and platform information.

**Params:** None (or `{}`).

**Success result:**

```json
{
  "name": "docxgo",
  "version": "2.20.1",
  "protocolVersion": "1.0",
  "goVersion": "go1.23.0",
  "platform": "darwin",
  "arch": "arm64"
}
```

---

### system.capabilities

Returns a map of supported features for the current binary.

**Params:** None (or `{}`).

**Success result:**

```json
{
  "rpc": true,
  "template": true,
  "mailMerge": true,
  "inspect": true,
  "validate": true,
  "batch": true,
  "applyPatch": true,
  "setLanguage": true,
  "replaceText": true,
  "cellEdit": true,
  "removeBlock": true,
  "openLimits": true,
  "lists": true,
  "listRead": true,
  "vertAlign": true,
  "lineNumbering": true,
  "streaming": false,
  "partialUpdate": false
}
```

Use this for feature detection before calling advanced methods.

---

### system.batch

Executes multiple RPC requests in a single roundtrip. Each sub-request is processed sequentially. Nested `system.batch` calls are rejected.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `requests` | Array | Yes | Array of `{ method, params? }` objects |

**Success result:**

```json
{
  "responses": [
    { "result": { "status": "ok" } },
    { "result": { "name": "docxgo", "version": "2.20.1", ... } },
    { "error": { "code": "NOT_FOUND", "message": "..." } }
  ]
}
```

Each entry in `responses` contains either `result` or `error`, matching the order of the input `requests` array.

**Example:**

```json
{
  "id": 1,
  "method": "system.batch",
  "params": {
    "requests": [
      { "method": "system.ping" },
      { "method": "document.create", "params": {
        "content": [{ "type": "paragraph", "runs": [{ "text": "Hello" }] }],
        "output": "buffer"
      }},
      { "method": "document.inspect", "params": { "documentId": "doc-1" } }
    ]
  }
}
```

---

### document.create

Creates a new Word document and returns it as base64 or saves it to a file.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `options` | Object | No | Document configuration (see below) |
| `content` | Array | No | Ordered list of content items |
| `output` | `"buffer"` \| `"file"` | No | Output format (default: `"buffer"`) |
| `filePath` | String | When `output="file"` | Path to write the .docx file |

**options fields:**

| Field | Type | Description |
|-------|------|-------------|
| `title` | String | Document title |
| `author` | String | Document author |
| `subject` | String | Document subject |
| `pageSize` | `"A4"` \| `"Letter"` \| `"Legal"` \| `"A3"` \| `"Tabloid"` \| `{width, height}` | Page dimensions (twips) |
| `margins` | `"normal"` \| `"narrow"` \| `"wide"` \| `{top, bottom, left, right}` | Page margins (twips) |
| `lineNumbering` | Object | Line numbers in the margin of the first section (see [Section](#section)) |
| `theme` | `"Corporate"` \| `"Startup"` \| `"Modern"` \| `"Fintech"` \| `"Academic"` | Apply a preset theme |

**Success result:**

```json
{
  "data": "<base64-encoded .docx>",
  "documentId": "doc-1"
}
```
(when `output="buffer"`)

```json
{
  "filePath": "/path/to/output.docx",
  "documentId": "doc-1"
}
```
(when `output="file"`)

The `documentId` can be used in subsequent RPC calls to modify or re-save the document.

**Example:**

```json
{
  "id": 1,
  "method": "document.create",
  "params": {
    "options": {
      "title": "My Report",
      "author": "Jane Smith",
      "pageSize": "A4",
      "margins": "normal",
      "theme": "Corporate"
    },
    "content": [
      {
        "type": "paragraph",
        "style": "Heading1",
        "runs": [{ "text": "Introduction" }]
      },
      {
        "type": "paragraph",
        "runs": [
          { "text": "This is " },
          { "text": "bold", "bold": true },
          { "text": " text." }
        ]
      }
    ],
    "output": "buffer"
  }
}
```

---

### document.open

Opens an existing .docx document and stores it in the session.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `filePath` | String | One of | Path to a .docx file on disk |
| `base64` | String | One of | Base64-encoded .docx bytes |
| `limits` | Object | No | Overrides for the resource limits below |

**Success result:**

```json
{ "documentId": "doc-2" }
```

Opening fails with `LIMIT_EXCEEDED` when the archive breaks a resource limit. These guard against crafted archives ("zip bombs"). `limits` can override each one; an omitted field keeps its default and a value of `0` or less removes that limit, which should only be done for trusted documents.

| `limits` field | Default | Bounds |
|----------------|---------|--------|
| `maxEntries` | 10,000 | ZIP entries in the archive |
| `maxPartSize` | 67108864 (64 MiB) | Decompressed bytes of a single part |
| `maxTotalSize` | 536870912 (512 MiB) | Decompressed bytes of all parts combined |
| `maxPackageSize` | 536870912 (512 MiB) | Bytes of the compressed .docx |
| `maxElements` | 1,000,000 | XML elements parsed across the document, styles, headers, footers, properties and relationships parts |
| `maxAttributes` | 4,000,000 | XML attributes, namespace declarations included, parsed across the same parts; an element that declares a namespace also counts every declaration in its scope |

The size limits alone do not bound memory: every parsed XML element costs a few KB once loaded, so a small part of repetitive markup can still expand to gigabytes. `maxElements` and `maxAttributes` bound that. Elements may also nest at most 10,000 levels deep; that limit is fixed and `limits` cannot change it.

```json
{ "id": 1, "method": "document.open", "params": { "filePath": "big.docx", "limits": { "maxPartSize": 268435456 } } }
```

`system.capabilities` reports `openLimits: true` on binaries that accept `limits`; older binaries ignore the field and apply no limits at all.

---

### document.save

Saves or re-exports a document that was previously created or opened.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `output` | `"buffer"` \| `"file"` | No | Output format (default: `"buffer"`) |
| `filePath` | String | When `output="file"` | Destination file path |

**Success result:** Same structure as `document.create`.

---

### document.validate

Validates the document structure and returns the result.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |

**Success result:**

```json
{ "valid": true }
```

or

```json
{ "valid": false, "message": "document is empty" }
```

---

### document.inspect

Extracts metadata, text, and structural information from a document.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |

**Success result:**

```json
{
  "paragraphCount": 5,
  "tableCount": 1,
  "text": ["First paragraph text", "Second paragraph text"],
  "metadata": {
    "title": "My Document",
    "subject": "",
    "creator": "Jane Smith",
    "description": "",
    "keywords": null,
    "created": "",
    "modified": ""
  },
  "backgroundColor": "#E0F0FF",
  "language": { "val": "es-MX", "eastAsia": "", "bidi": "" }
}
```

(`metadata` is omitted when not set; `backgroundColor` is omitted when not set; `language` is omitted when the document has no default proofing language set.)

---

### document.setMetadata

Updates the document metadata.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `title` | String | No | Document title |
| `subject` | String | No | Document subject |
| `creator` | String | No | Document author/creator |
| `description` | String | No | Document description |
| `keywords` | Array\<String\> | No | Keywords list |
| `created` | String | No | Creation date (ISO 8601) |
| `modified` | String | No | Modification date (ISO 8601) |

**Success result:** `{ "ok": true }`

---

### document.setBackgroundColor

Sets the page background color for the entire document.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `color` | String | Yes | Hex color string (e.g. `"#E8F0FE"` or `"E8F0FE"`) |

**Success result:** `{ "ok": true }`

---

### document.setLanguage

Sets the document's default proofing language, used by Word for spell-check/grammar. Tags are BCP 47 (e.g. `"es-MX"`, `"en-US"`). At least one of `val`, `eastAsia`, or `bidi` is required.

**Only works on documents created via `document.create`.** A document opened via `document.open` has preserved `styles.xml`/`settings.xml` bytes from round-trip, and `SetLanguage` refuses to touch those (the language change could never actually reach the saved file). `document.inspect` still reports the language of an opened document, since the reader hydrates it separately from `styles.xml` when the document is opened.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `val` | String | At least one of `val`/`eastAsia`/`bidi` | Primary language tag, applied to Latin-script text |
| `eastAsia` | String | At least one of `val`/`eastAsia`/`bidi` | Language tag for East Asian (CJK) script runs |
| `bidi` | String | At least one of `val`/`eastAsia`/`bidi` | Language tag for right-to-left (bidi) script runs |

**Success result:** `{ "ok": true }`

**Example:**

```json
{
  "id": 6,
  "method": "document.setLanguage",
  "params": { "documentId": "doc-1", "val": "es-MX" }
}
```

---

### document.addContent

Appends content to an existing document session. Accepts the same content array format as `document.create`. This is the primary method for mutating documents that were opened via `document.open`.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `content` | Array | Yes | Ordered list of content items (same format as `document.create`) |

**Success result:** `{ "ok": true }`

**Example:**

```json
{
  "id": 5,
  "method": "document.addContent",
  "params": {
    "documentId": "doc-1",
    "content": [
      {
        "type": "paragraph",
        "runs": [{ "text": "Appended paragraph", "bold": true }]
      },
      { "type": "pageBreak" },
      {
        "type": "table",
        "rows": [
          { "cells": [{ "paragraphs": [{ "runs": [{ "text": "A1" }] }] }] }
        ]
      }
    ]
  }
}
```

---

### document.addPageBreak

Adds a page break to an existing document.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |

**Success result:** `{ "ok": true }`

---

### document.applyPatch

Applies a sequence of patch operations to an existing document sequentially. **This is not atomic.** If any operation fails, subsequent operations are **not** applied and the error includes the failing index plus how many operations succeeded (`applied`) before the failure. Operations applied before the failure remain in effect — there is no rollback, so the document can be left partially patched. Use the `applied` count in the error to decide whether to retry the remaining operations or discard the document.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `operations` | Array | Yes | Array of patch operation objects |

**Supported operations:**

| `op` value | Description | Additional fields |
|------------|-------------|-------------------|
| `appendParagraph` | Append a paragraph | Same fields as `paragraph.add` (style, alignment, runs, etc.) |
| `appendTable` | Append a table | Same fields as `table.add` (rows, style, alignment, width) |
| `appendSection` | Append a section break | Same fields as `section.add` (breakType, pageSize, orientation, etc.) |
| `appendPageBreak` | Append a page break | None |
| `setMetadata` | Set document metadata | Same fields as `document.setMetadata` (title, creator, etc.) |
| `setBackgroundColor` | Set background color | `color` (hex string) |
| `setLanguage` | Set proofing language | Same fields as `document.setLanguage` (`val`, `eastAsia`, `bidi`) — fails with the same round-trip guard on documents opened via `document.open` |

**Success result:**

```json
{ "ok": true, "applied": 3 }
```

**Error result (with enriched `data`):**

```json
{
  "code": "VALIDATION_ERROR",
  "message": "unknown operation \"deleteAll\" at index 2",
  "operation": "document.applyPatch",
  "data": { "index": 2, "op": "deleteAll", "applied": 2 }
}
```

**Example:**

```json
{
  "id": 10,
  "method": "document.applyPatch",
  "params": {
    "documentId": "doc-1",
    "operations": [
      {
        "op": "appendParagraph",
        "style": "Heading1",
        "runs": [{ "text": "New Section" }]
      },
      { "op": "appendPageBreak" },
      {
        "op": "appendTable",
        "rows": [
          { "cells": [{ "paragraphs": [{ "runs": [{ "text": "A1" }] }] }] }
        ]
      },
      { "op": "setMetadata", "title": "Updated Title" },
      { "op": "setBackgroundColor", "color": "#F0F8FF" }
    ]
  }
}
```

---

### document.replaceText

Replaces every occurrence of a literal string with another, across body paragraphs, table cells, headers, and footers.

Matching is case-sensitive. Text fragmented across runs with identical formatting is matched as if it were one run; a match spanning runs with *different* formatting is still replaced, taking the formatting of the first run it touches — which flattens that formatting. For example, replacing `": PENDING ("` with `": DONE ("` in `"Status: **PENDING** (review)"` produces `"Status: DONE (review)"` with the bold lost, because the match spans the plain/bold boundary.

Some matches are reported in `skipped` instead of being replaced:

- A match touching a run that carries a **field** (page number, TOC, MERGEFIELD, hyperlink) is always skipped. Word regenerates a field's displayed text when it opens the document, so replacing it would report a change that never appears. This includes a field on a run holding no text of its own — the shape Word uses for a MERGEFIELD, where the field sits in an empty run immediately before the run holding its display text.
- A match spanning **several** runs is also skipped when any run between its ends carries a line/page break or an image, because collapsing those runs would leave that content stranded in the middle of the replacement. A match that fits inside a *single* run carrying a break or image is replaced normally, and the break or image is preserved.
- On a document opened with `document.open`, every match inside a **header or footer** is skipped whenever the document has any preserved header or footer part. Header/footer XML from an opened document is written back byte-for-byte on save (see `document.save`), so an in-memory replacement there would never reach the saved file — reporting it as `replaced` would be a false success. This is a document-wide check, not a per-header/footer one: if any header or footer was preserved, all header/footer matches are skipped, even in a section whose own header/footer wasn't touched.

This reaches top-level tables placed inside a header or footer, but not a table nested inside another table (body or header/footer) — the same traversal limits as `template.render`/`template.inspect`, which share the underlying paragraph walk.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `find` | String | Yes | Literal text to search for; must not be empty |
| `replace` | String | Yes | Replacement text; an empty string deletes each match |

Params are decoded strictly: an unrecognized field is rejected rather than silently ignored.

**Success result:**

```json
{ "replaced": 2, "skipped": 1 }
```

**Example:**

```json
{
  "id": 11,
  "method": "document.replaceText",
  "params": {
    "documentId": "doc-1",
    "find": "{{status}}",
    "replace": "Approved"
  }
}
```

---

### paragraph.add

Adds a single paragraph to an existing document. Supports the same paragraph properties as the content array (style, alignment, spacing, runs, etc.).

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `style` | String | No | Paragraph style name |
| `alignment` | String | No | `left`, `center`, `right`, `justify`, `distribute` |
| `spacingBefore` | Number | No | Spacing before (twips). Omit to leave unset; `0` is honored as an explicit override, including over a style's own spacing |
| `spacingAfter` | Number | No | Spacing after (twips). Omit to leave unset; `0` is honored as an explicit override, including over a style's own spacing |
| `lineSpacing` | Object | No | `{ "rule": "auto", "value": 360 }` |
| `indent` | Object | No | `{ "left", "right", "firstLine", "hanging" }`. Each side is independent: omit a side to leave it unset, or set it to `0` to explicitly override a style's own value on just that side |
| `numbering` | Object | No | `{ "id": 1, "level": 0 }` |
| `borders` | Object | No | Paragraph borders |
| `runs` | Array | No | Text runs (same format as content paragraphs) |

**Success result:**

```json
{ "ok": true, "index": 3 }
```

`index` is the zero-based position of the new paragraph.

**Example:**

```json
{
  "id": 6,
  "method": "paragraph.add",
  "params": {
    "documentId": "doc-1",
    "style": "Heading1",
    "alignment": "center",
    "runs": [
      { "text": "New Section Title", "bold": true, "fontSize": 18 }
    ]
  }
}
```

---

### paragraph.list

Lists all paragraphs in a document with their text and style. A paragraph that Word shows as a list item also carries `list`: the list (`numId`) and `level` it belongs to, the level's number `format` (`bullet`, `decimal`, `lowerLetter`, ...), the `label` Word puts in front of it (`"3."`, `"1.2."`, `"•"`), and `fromStyle`, which is `true` when the numbering comes from the paragraph's style (for example "List Number" or a numbered heading). Labels count list items inside tables too. Binaries that report `listRead: true` in `system.capabilities` include this field.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |

**Success result:**

```json
{
  "count": 3,
  "paragraphs": [
    { "index": 0, "text": "Introduction", "style": "Heading1" },
    { "index": 1, "text": "Some body text." },
    {
      "index": 2,
      "text": "Install the binary",
      "list": { "numId": 3, "level": 0, "format": "decimal", "label": "1.", "fromStyle": false }
    }
  ]
}
```

---

### paragraph.setText

Replaces a body paragraph's content by index (the same index reported by `paragraph.list`). This clears all of the paragraph's existing runs before writing the new content, so it is a full replacement of the paragraph's *content* (text and runs) — not an append.

It is not a full replacement of the paragraph's *properties*. Style, alignment, indentation, and spacing are only touched by the fields you pass; anything omitted keeps whatever the paragraph already had. Fixing a typo with `paragraph.setText({"index": 0, "text": "..."})` on a Heading1, centered paragraph leaves it a Heading1, centered paragraph — it does not reset it to a plain, left-aligned one. To clear a property, set it explicitly to its default (e.g. `"alignment": "left"`).

Accepts the same content fields as `paragraph.add`, but decoded strictly: an unrecognized field or a `null` value is rejected rather than silently treated as absent, since a typo in a request that replaces content must not read as "clear it". Passing only `style` (no `text` and no `runs`) clears the paragraph's runs and writes nothing back — the paragraph is emptied, not left unchanged. This method only addresses paragraphs in the document body; paragraphs inside table cells or headers/footers are not reachable by index here — use `table.setCell` for cell content.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `index` | Number | Yes | Zero-based body paragraph index, as reported by `paragraph.list` |
| `text` \| `runs` \| `style` \| ... | — | No | Same content fields as `paragraph.add` |

**Success result:**

```json
{ "ok": true, "index": 0 }
```

**Example:**

```json
{
  "id": 12,
  "method": "paragraph.setText",
  "params": {
    "documentId": "doc-1",
    "index": 0,
    "runs": [
      { "text": "Completed", "bold": true }
    ]
  }
}
```

---

### paragraph.remove

Removes a body paragraph by index (the same index reported by `paragraph.list`). Internally this resolves to the paragraph's position in the document's top-level block list and removes it there, so it behaves exactly like `Document.RemoveBlock`: for a document opened from a file, the paragraph is omitted on save and the rest of `word/document.xml` is written back byte-for-byte.

Indices shift after each removal, same as `Blocks()` itself: `paragraph.list` reflects the new, denser indexing immediately, so remove several paragraphs starting from the highest index if you are working off indices gathered before any of them were removed. Removing the only paragraph between two tables makes Word render them as one table. This method only addresses paragraphs in the document body; a paragraph inside a table cell or a header/footer is not reachable by index here.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `index` | Number | Yes | Zero-based body paragraph index, as reported by `paragraph.list` |

Params are decoded strictly: an unrecognized field is rejected rather than silently ignored.

**Success result:**

```json
{ "ok": true, "index": 0 }
```

**Example:**

```json
{
  "id": 14,
  "method": "paragraph.remove",
  "params": {
    "documentId": "doc-1",
    "index": 0
  }
}
```

---

### table.add

Adds a table to an existing document. Uses the same table format as the content array.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `rows` | Array | Yes | Table rows (same format as content tables) |
| `style` | String | No | Table style name |
| `alignment` | String | No | Table alignment |
| `width` | Object | No | `{ "type": "dxa", "value": 9000 }` |

`rows` needs at least one row with at least one cell. A request without rows or cells is rejected with a `VALIDATION_ERROR` and adds nothing.

**Success result:**

```json
{ "ok": true, "index": 0 }
```

`index` is the zero-based position of the new table.

**Example:**

```json
{
  "id": 7,
  "method": "table.add",
  "params": {
    "documentId": "doc-1",
    "style": "TableGrid",
    "rows": [
      {
        "cells": [
          { "paragraphs": [{ "runs": [{ "text": "Name", "bold": true }] }] },
          { "paragraphs": [{ "runs": [{ "text": "Value", "bold": true }] }] }
        ]
      },
      {
        "cells": [
          { "paragraphs": [{ "runs": [{ "text": "Score" }] }] },
          { "paragraphs": [{ "runs": [{ "text": "95" }] }] }
        ]
      }
    ]
  }
}
```

---

### table.list

Lists all tables in a document with their dimensions.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `includeText` | Boolean | No | When true, adds each table's cell texts to the listing (default `false`) |

**Success result:**

```json
{
  "count": 2,
  "tables": [
    { "index": 0, "rows": 3, "columns": 2 },
    { "index": 1, "rows": 5, "columns": 4 }
  ]
}
```

With `includeText: true`, each table item also gets a `cells` key: a `[][]string` of one row per table row, and one entry per cell that row actually holds. Each cell's paragraphs are joined with `"\n"`. The `cells` key is entirely absent when `includeText` is omitted or `false`.

Note what this does **not** tell you about merged cells. A document read via `document.open` is reconstructed with every row padded to the full column grid, with the cells covered by a horizontal merge kept as empty placeholders — so a 4-column row made of two 2-column merges lists as `["Overview", "", "Detail", ""]`, not as two entries. Those empty strings are merge continuations, not empty cells, and `table.setCell` rejects writes to them (their content is never serialized). Only tables built in-session via `document.create` with genuinely ragged rows report fewer cells than `columns`.

```json
{
  "count": 1,
  "tables": [
    {
      "index": 0,
      "rows": 2,
      "columns": 2,
      "cells": [
        ["Question", "Answer"],
        ["Do you encrypt data at rest?", "TBD"]
      ]
    }
  ]
}
```

---

### table.getCell

Reads a single cell's content by table, row, and column index.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `tableIndex` | Number | Yes | Zero-based table index, as reported by `table.list` |
| `rowIndex` | Number | Yes | Zero-based row index |
| `columnIndex` | Number | Yes | Zero-based column index |

Params are decoded strictly: an unrecognized field is rejected rather than silently ignored.

**Success result:**

```json
{ "text": "TBD", "paragraphs": ["TBD"], "paragraphCount": 1 }
```

`text` is the cell's paragraphs joined with `"\n"`.

---

### table.setCell

Replaces a single cell's content by table, row, and column index.

Provide exactly one of `text` (a shortcut that writes one plain paragraph) or `paragraphs` (rich paragraph items, same shape as `paragraph.add`). Supplying **both** is rejected, and so is supplying **neither** — this method replaces the cell's content, so a request that names no content at all (a misspelled field, say) is an error rather than a silent wipe. To empty a cell, pass `"paragraphs": []` or `"text": ""`.

As with `paragraph.setText`, this replaces paragraph *content*, not paragraph *properties* — a reused paragraph slot keeps whatever style, alignment, indentation, and spacing it already had unless the corresponding paragraph item field says otherwise.

The whole request is validated before the cell is touched: if any paragraph item is malformed or rejected, the call fails and the cell keeps its original content. Every field — the top-level params and each paragraph item — is decoded strictly: an unrecognized field or a `null` item is rejected rather than silently treated as an empty paragraph, since a typo in a request that replaces content must not read as "clear it".

Writes to a cell covered by a horizontal merge are rejected. Such a cell is never written to the file, so accepting the write would report success and then silently drop the content on save — target the leading cell of the merged region instead.

Writes to a vertical-merge continuation cell are rejected too. Unlike a horizontal-merge continuation, this cell is still written to the file, but Word renders the vertical-merge-restart cell's content in its place, so the write would report success while remaining invisible — target the topmost cell of the merged region instead.

The cell's paragraph count always matches the number of items you provide: fewer items than the cell had removes the trailing paragraphs, more appends new ones. `paragraphCount` in the result always equals the number of items written.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `tableIndex` | Number | Yes | Zero-based table index |
| `rowIndex` | Number | Yes | Zero-based row index |
| `columnIndex` | Number | Yes | Zero-based column index |
| `text` | String | One of the two | Plain-text shortcut; mutually exclusive with `paragraphs`. `""` empties the cell |
| `paragraphs` | Array | One of the two | Rich paragraph items; mutually exclusive with `text`. `[]` empties the cell |

**Success result:**

```json
{ "ok": true, "paragraphCount": 1 }
```

**Example:**

```json
{
  "id": 13,
  "method": "table.setCell",
  "params": {
    "documentId": "doc-1",
    "tableIndex": 0,
    "rowIndex": 1,
    "columnIndex": 1,
    "text": "Yes"
  }
}
```

---

### table.remove

Removes a table by index (the same index reported by `table.list`). Internally this resolves to the table's position in the document's top-level block list and removes it there, so it behaves exactly like `Document.RemoveBlock`: for a document opened from a file, the table is omitted on save and the rest of `word/document.xml` is written back byte-for-byte.

Indices shift after each removal: `table.list` reflects the new, denser indexing immediately, so remove several tables starting from the highest index if you are working off indices gathered before any of them were removed.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `index` | Number | Yes | Zero-based table index, as reported by `table.list` |

Params are decoded strictly: an unrecognized field is rejected rather than silently ignored.

**Success result:**

```json
{ "ok": true, "index": 0 }
```

**Example:**

```json
{
  "id": 15,
  "method": "table.remove",
  "params": {
    "documentId": "doc-1",
    "index": 0
  }
}
```

---

### section.add

Adds a new section to an existing document. Supports page size, margins, orientation, columns, and headers/footers.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `breakType` | String | No | `nextPage` (default), `continuous`, `evenPage`, `oddPage` |
| `pageSize` | String/Object | No | Page size preset or `{width, height}` |
| `margins` | String/Object | No | Margins preset or `{top, bottom, left, right}` |
| `orientation` | String | No | `portrait` or `landscape` |
| `columns` | Number | No | Number of text columns |
| `lineNumbering` | Object | No | Line numbers in the margin (see [Section](#section)) |
| `headers` | Object | No | Headers by type (`default`, `first`, `even`) |
| `footers` | Object | No | Footers by type (`default`, `first`, `even`) |

**Success result:**

```json
{ "ok": true, "index": 1 }
```

`index` is the zero-based position of the new section.

**Example:**

```json
{
  "id": 8,
  "method": "section.add",
  "params": {
    "documentId": "doc-1",
    "breakType": "nextPage",
    "pageSize": "A4",
    "orientation": "landscape",
    "columns": 2
  }
}
```

---

### template.inspect

Scans a document for template placeholders (default: `{{key}}`) and returns detailed information about each occurrence.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `openDelimiter` | String | No | Custom open delimiter (default: `"{{"`) |
| `closeDelimiter` | String | No | Custom close delimiter (default: `"}}"`) |

**Success result:**

```json
{
  "placeholders": ["Name", "Company", "Role"],
  "count": 3,
  "occurrences": 4,
  "details": [
    {
      "name": "Name",
      "fullMatch": "{{Name}}",
      "location": "paragraph",
      "paragraph": 0,
      "run": 0
    },
    {
      "name": "Company",
      "fullMatch": "{{Company}}",
      "location": "tableCell",
      "paragraph": 0,
      "run": 0,
      "table": 0,
      "row": 1,
      "cell": 0
    }
  ]
}
```

| Result field | Type | Description |
|--------------|------|-------------|
| `placeholders` | Array\<String\> | Unique placeholder names (first-seen order) |
| `count` | Number | Number of unique placeholders |
| `occurrences` | Number | Total number of placeholder instances |
| `details` | Array | Per-occurrence location details |

**Location types:** `paragraph`, `tableCell`, `header`, `footer`

**Example:**

```json
{
  "id": 11,
  "method": "template.inspect",
  "params": {
    "documentId": "doc-1"
  }
}
```

---

### template.render

Replaces template placeholders in the document with the provided data values. Optionally validates all placeholders are covered (strict mode).

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |
| `data` | Object | Yes | Key-value map of replacements (`{ "Name": "Alice" }`) |
| `strictMode` | Boolean | No | If `true`, fail on missing keys (default: `false`) |
| `openDelimiter` | String | No | Custom open delimiter (default: `"{{"`) |
| `closeDelimiter` | String | No | Custom close delimiter (default: `"}}"`) |

**Success result:**

```json
{ "ok": true }
```

With validation warnings:

```json
{
  "ok": true,
  "warnings": [
    { "severity": "warning", "key": "OptionalField", "message": "key OptionalField not found in data" }
  ]
}
```

**Error (strict mode, missing key):**

```json
{
  "code": "TEMPLATE_ERROR",
  "message": "template: missing keys: Code",
  "operation": "template.render",
  "data": { "category": "merge", "retryable": false }
}
```

**Example:**

```json
{
  "id": 12,
  "method": "template.render",
  "params": {
    "documentId": "doc-1",
    "data": {
      "Name": "Alice Johnson",
      "Company": "Acme Corp",
      "Date": "2025-01-15"
    },
    "strictMode": true
  }
}
```

---

### document.close

Removes a document from the session, freeing associated memory. Should be called when a document is no longer needed in RPC mode.

**Params:**

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `documentId` | String | Yes | Session document ID |

**Success result:** `{ "ok": true }`

---

## Content Types

Content items are passed as an array in `document.create` and `document.addContent` params. Each item has a `type` field.

### Paragraph

```json
{
  "type": "paragraph",
  "style": "Heading1",
  "alignment": "center",
  "spacingBefore": 240,
  "spacingAfter": 120,
  "lineSpacing": { "rule": "auto", "value": 360 },
  "indent": { "left": 720, "right": 0, "firstLine": 0, "hanging": 0 },
  "numbering": { "id": 1, "level": 0 },
  "borders": {
    "bottom": { "style": "single", "width": 6, "color": "#000000" }
  },
  "runs": [ ... ]
}
```

**Style values:** `Normal`, `Heading1`–`Heading9`, `Title`, `Subtitle`, `Quote`, `IntenseQuote`, `ListParagraph`, `Caption`, `BodyText`, `NoSpacing`, etc.

**Alignment values:** `left`, `center`, `right`, `justify`, `distribute`

**Line spacing rules:** `auto`, `exact`, `atLeast`

**Run fields:**

| Field | Type | Description |
|-------|------|-------------|
| `text` | String | Text content |
| `bold` | Boolean | Bold formatting |
| `italic` | Boolean | Italic formatting |
| `strike` | Boolean | Strikethrough |
| `underline` | `"single"` \| `"double"` \| `"thick"` \| `"dotted"` \| `"dashed"` \| `"wave"` \| `"none"` | Underline style |
| `color` | String | Text color (hex) |
| `fontSize` | Number | Font size in **points** |
| `font` | String | Font name (e.g. `"Arial"`) |
| `highlight` | String | Highlight color (see below) |
| `vertAlign` | `"superscript"` \| `"subscript"` \| `"baseline"` | Superscript or subscript; `baseline` overrides a style that raises or lowers the text. Any other value is an error. Requires `vertAlign: true` in `system.capabilities` |
| `hyperlink` | `{ "url": "...", "displayText": "..." }` | Inline hyperlink |
| `field` | Object | Document field (see below) |
| `image` | Object | Image (see below) |
| `break` | `"page"` \| `"column"` \| `"line"` | Insert a break |

**Highlight colors:** `yellow`, `green`, `cyan`, `magenta`, `blue`, `red`, `darkBlue`, `darkCyan`, `darkGreen`, `darkMagenta`, `darkRed`, `darkYellow`, `darkGray`, `lightGray`, `none`

**Field object:**

```json
{
  "type": "pageNumber"
}
```

Field types: `pageNumber`, `pageCount`, `toc`, `hyperlink`, `styleRef`

TOC field with options:
```json
{
  "type": "toc",
  "options": { "levels": "1-3", "hyperlinks": "true" }
}
```

Hyperlink field:
```json
{
  "type": "hyperlink",
  "url": "https://example.com",
  "display": "Click here"
}
```

Style reference field (for running headers):
```json
{
  "type": "styleRef",
  "style": "Heading 1"
}
```

`url`, `style`, and `options.levels` (the TOC field's heading-range switch) are
rejected if they contain a double quote — they are embedded inside a quoted
argument of the generated field code, and a literal `"` would otherwise break
out of it. The request fails with a validation error rather than producing a
corrupted or exploitable field.

**Image object:**

```json
{
  "path": "/path/to/image.png",
  "widthPx": 400,
  "heightPx": 300
}
```

Or with base64 data:
```json
{
  "base64": "<base64-encoded image data>",
  "format": "png",
  "widthPx": 400,
  "heightPx": 300
}
```

---

### Table

```json
{
  "type": "table",
  "style": "TableGrid",
  "alignment": "left",
  "width": { "type": "dxa", "value": 9000 },
  "rows": [
    {
      "height": 400,
      "cells": [
        {
          "width": 3000,
          "verticalAlignment": "top",
          "shading": "#F0F0F0",
          "gridSpan": 2,
          "borders": {
            "top": { "style": "single", "width": 6, "color": "#000000" }
          },
          "paragraphs": [
            {
              "type": "paragraph",
              "runs": [{ "text": "Cell content", "bold": true }]
            }
          ]
        }
      ]
    }
  ]
}
```

**Table styles:** `TableNormal`, `TableGrid`, `PlainTable1`, `MediumShading1`, `LightShading`, `ColorfulList`

**Width types:** `auto`, `dxa` (twips), `pct` (percent × 50)

**Vertical alignment:** `top`, `center`, `bottom`

**Border styles:** `single`, `dotted`, `dashed`, `double`, `triple`, `thick`, `none`

---

### Section

```json
{
  "type": "section",
  "breakType": "nextPage",
  "pageSize": "A4",
  "margins": { "top": 1440, "bottom": 1440, "left": 1440, "right": 1440 },
  "orientation": "portrait",
  "columns": 2,
  "lineNumbering": { "countBy": 5, "restart": "newPage" },
  "headers": {
    "default": [
      {
        "type": "paragraph",
        "alignment": "right",
        "runs": [{ "text": "My Document" }]
      }
    ]
  },
  "footers": {
    "default": [
      {
        "type": "paragraph",
        "alignment": "center",
        "runs": [{ "field": { "type": "pageNumber" } }]
      }
    ]
  }
}
```

**Break types:** `nextPage` (default), `continuous`, `evenPage`, `oddPage`

**`lineNumbering` fields:** Word numbers the lines after wrapping the text; lines inside tables, headers and footers are not numbered.

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `countBy` | Number | Yes | Show every nth number (1-100): `5` shows 5, 10, 15... |
| `start` | Number | No | Number of the first line (default 1) |
| `distance` | Number | No | Space between the numbers and the text, in twips (default: automatic) |
| `restart` | String | No | `newPage` (default), `newSection` or `continuous` |

**Header/footer keys:** `default`, `first`, `even`

**Header/footer content:** each key's array accepts the same discriminated content items as the top-level document `content` array — `{"type": "paragraph", ...}` (as above) or `{"type": "table", ...}` (see [Table](#table), above). A table item follows a header/footer around like any other block: it does not need a paragraph before or after it.

---

### Page Break

```json
{ "type": "pageBreak" }
```

---

### List

A bulleted or numbered list. Each item becomes a paragraph marked as an item of the list.

```json
{
  "type": "list",
  "kind": "decimal",
  "items": [
    { "text": "Bump the version" },
    { "text": "Rename Unreleased", "level": 1 },
    { "runs": [{ "text": "Tag", "bold": true }, { "text": " the merge commit" }] }
  ]
}
```

| Field | Type | Required | Description |
|-------|------|----------|-------------|
| `kind` | String | No | `bullet` (default) or `decimal`. Bullets cycle •, ◦, ▪ by level; numbers cycle 1., a., i. |
| `items` | Array | Yes | At least one item. Each accepts the [Paragraph](#paragraph) fields except `type` and `numbering`, plus `level` |
| `items[].level` | Number | No | Nesting level, `0` (default) to `8` |

Every `list` item starts a new list, so a `decimal` list starts at 1. An unknown `kind`, an empty `items` array or a level outside 0-8 fails the whole request with a validation error, and nothing from it is added. Lists are not accepted in header/footer content. `system.capabilities` reports `lists: true` on binaries that support this item.

---

## Shell Examples

### Create a simple document

```bash
echo '{
  "id": 1,
  "method": "document.create",
  "params": {
    "options": { "title": "Hello World" },
    "content": [
      {
        "type": "paragraph",
        "runs": [{ "text": "Hello, World!", "bold": true }]
      }
    ],
    "output": "file",
    "filePath": "/tmp/hello.docx"
  }
}' | docxgo exec
```

### Inspect an existing document

```bash
echo '{
  "id": 1,
  "method": "document.open",
  "params": { "filePath": "/path/to/existing.docx" }
}' | docxgo exec
# → {"id":1,"result":{"documentId":"doc-1"}}
```

### Get document info (two-step in exec mode, or one session in RPC)

Use RPC mode for multi-step workflows:

```bash
printf '{"id":1,"method":"document.open","params":{"filePath":"/path/to/doc.docx"}}\n{"id":2,"method":"document.inspect","params":{"documentId":"doc-1"}}\n' \
  | docxgo rpc 2>/dev/null
```

---

## Node.js Integration

### One-shot mode (exec)

```javascript
const { execFile } = require('child_process');
const path = require('path');

function createDocument(params) {
  return new Promise((resolve, reject) => {
    const request = JSON.stringify({ id: 1, method: 'document.create', params });
    execFile('docxgo', ['exec', '--request', request], (err, stdout, stderr) => {
      if (err) return reject(err);
      const response = JSON.parse(stdout);
      if (response.error) return reject(new Error(response.error.message));
      resolve(response.result);
    });
  });
}

// Usage:
createDocument({
  options: { title: 'My Doc', pageSize: 'A4' },
  content: [
    { type: 'paragraph', runs: [{ text: 'Hello!', bold: true }] }
  ],
  output: 'buffer'
}).then(result => {
  const buf = Buffer.from(result.data, 'base64');
  require('fs').writeFileSync('output.docx', buf);
  console.log('Created:', buf.length, 'bytes');
});
```

### RPC mode (spawn)

```javascript
const { spawn } = require('child_process');
const readline = require('readline');

class DocxgoRPC {
  constructor(binaryPath = 'docxgo') {
    this._proc = spawn(binaryPath, ['rpc']);
    this._rl = readline.createInterface({ input: this._proc.stdout });
    this._pending = new Map();
    this._rl.on('line', line => {
      const resp = JSON.parse(line);
      const resolve = this._pending.get(resp.id);
      if (resolve) {
        this._pending.delete(resp.id);
        resolve(resp);
      }
    });
    this._seq = 0;
  }

  call(method, params) {
    return new Promise((resolve, reject) => {
      const id = ++this._seq;
      this._pending.set(id, resp => {
        if (resp.error) reject(new Error(resp.error.message));
        else resolve(resp.result);
      });
      this._proc.stdin.write(JSON.stringify({ id, method, params }) + '\n');
    });
  }

  close() {
    this._proc.stdin.end();
  }
}

// Usage:
async function main() {
  const rpc = new DocxgoRPC();

  const result = await rpc.call('document.create', {
    options: { title: 'Batch Document', pageSize: 'Letter' },
    content: [
      { type: 'paragraph', style: 'Heading1', runs: [{ text: 'Report' }] },
      { type: 'paragraph', runs: [{ text: 'Generated via RPC.' }] }
    ],
    output: 'buffer'
  });

  const buf = Buffer.from(result.data, 'base64');
  require('fs').writeFileSync('report.docx', buf);
  console.log('Saved report.docx:', buf.length, 'bytes');

  rpc.close();
}

main().catch(console.error);
```

---

## Error Code Reference

| Code | Description |
|------|-------------|
| `VALIDATION_ERROR` | Invalid input parameters or document structure |
| `NOT_FOUND` | Referenced document ID does not exist in the session |
| `IO_ERROR` | File read/write failure |
| `LIMIT_EXCEEDED` | Input exceeds a resource limit, such as a `.docx` whose ZIP entries decompress past the reader's limits or whose XML has too many elements |
| `INTERNAL_ERROR` | Unexpected internal error |
| `METHOD_NOT_FOUND` | Unknown RPC method |
| `PARSE_ERROR` | Malformed JSON in the request |
| `TEMPLATE_ERROR` | Template merge/validation failure |
