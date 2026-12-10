# Release Notes - v2.17.0

**Release Date:** December 10, 2026

## Overview

v2.17.0 is a security release. Every supported version can be made to exhaust memory, exhaust CPU or crash outright by opening a small crafted `.docx`, and some versions also when such a document is edited and saved. If your application opens documents from users or other untrusted sources, upgrade.

Thanks to [@Kn0vv5un](https://github.com/Kn0vv5un) for reporting the unbounded ZIP decompression ([GHSA-vcgx-h3f5-vvxg](https://github.com/mmonterroca/docxgo/security/advisories/GHSA-vcgx-h3f5-vvxg)). Measuring the worst cases the first fix still accepted turned up the other issues fixed here.

## Upgrade

Go:

```bash
go get github.com/mmonterroca/docxgo/v2@v2.17.0
```

Node.js:

```bash
npm install @mmonterroca/docxgo@2.17.0
```

The complete source diff is available in the [v2.16.0...v2.17.0 comparison](https://github.com/mmonterroca/docxgo/compare/v2.16.0...v2.17.0).

## Security fixes

### Opening a document is bounded ([GHSA-vcgx-h3f5-vvxg](https://github.com/mmonterroca/docxgo/security/advisories/GHSA-vcgx-h3f5-vvxg))

Affects all versions up to v2.16.0.

The reader inflated every ZIP entry into memory with no limit, so a `.docx` of about 1 MB declaring a 1 GiB part peaked at 2.6 GiB, and a single 80 KB archive could take down the process. Once decompression was bounded, the parsed XML turned out to be the larger cost: each element takes a few KB in memory, so a 25 KB document of empty paragraphs still grew to 7.5 GB.

Opening now enforces these limits by default:

| Limit | Default | Option | CLI / Node.js `limits` field |
|---|---|---|---|
| ZIP entries | 10,000 | `WithMaxEntries` | `maxEntries` |
| Decompressed size of one part | 64 MiB | `WithMaxPartSize` | `maxPartSize` |
| Decompressed size of all parts | 512 MiB | `WithMaxTotalSize` | `maxTotalSize` |
| Size of the compressed archive | 512 MiB | `WithMaxPackageSize` | `maxPackageSize` |
| XML elements parsed | 1,000,000 | `WithMaxElements` | `maxElements` |
| XML attributes parsed | 4,000,000 | `WithMaxAttributes` | `maxAttributes` |

Sizes are checked against what the archive declares before anything is decompressed, and again against the bytes actually read, so a forged header cannot get around them. The element and attribute limits cover the document, styles, headers, footers, properties and relationships parts together. A value of zero or less removes a limit, and `WithoutOpenLimits()` removes them all; do that only for trusted input.

```go
doc, err := docx.OpenDocument("big.docx", docx.WithMaxPartSize(256<<20))
if stderrors.Is(err, &errors.DocxError{Code: errors.ErrCodeLimitExceeded}) {
	// the document is over a limit
}
```

```ts
await doc.openFromBuffer(buf, { maxPartSize: 256 * 1024 * 1024 });
```

The defaults are generous on purpose: they open documents thousands of pages long, and with them the worst crafted document we could build peaks at about 2.9 GiB to open and about 5 GiB to open, edit and save. A service that opens untrusted documents should lower them to fit its memory budget.

### Opening is linear in the number of paragraphs and tables ([GHSA-4c8g-v3v2-5v7g](https://github.com/mmonterroca/docxgo/security/advisories/GHSA-4c8g-v3v2-5v7g))

Affects v2.14.0 through v2.16.0.

Rebuilding the document body copied the whole block list once per paragraph or table. A 1.2 KB `.docx` with 43,690 empty paragraphs took 43 to 52 seconds to open, and ten times as many paragraphs could keep a CPU busy for over an hour. The same file now opens in under a second.

### The XML parser no longer crashes on deep nesting or slows down on fragmented text ([GHSA-hhwc-8h9m-p72w](https://github.com/mmonterroca/docxgo/security/advisories/GHSA-hhwc-8h9m-p72w))

Affects all versions up to v2.16.0.

The parser recursed once per level of nesting with no limit. A 49 KB document nested 3,000,000 levels deep overflowed the goroutine stack, and Go aborts the whole process when that happens; `recover` cannot catch it. Nesting deeper than 10,000 levels now fails with `ErrCodeLimitExceeded`. This limit is fixed (`docx.MaxXMLDepth`) and `WithoutOpenLimits` does not remove it, because no real document comes close.

The parser also recopied an element's text for every piece of character data, and comments split text into one piece per segment, so a 5.5 KB file whose text was split by 400,000 comments took about 45 seconds to open. It now takes a quarter of a second.

### Saving an edited document no longer multiplies the namespace scope ([GHSA-4c8g-v3v2-5v7g](https://github.com/mmonterroca/docxgo/security/advisories/GHSA-4c8g-v3v2-5v7g))

Affects v2.14.0 through v2.16.0.

When an opened document was edited and saved, `word/document.xml` was reparsed and every namespace binding in scope was copied into each element. A 12 KB document whose root declares 4,000 prefixes over 40,000 paragraphs opened fine and then went past 8 GB when saved after adding one paragraph. Elements now share their parent's bindings unless they declare their own, and an element that does declare one is charged its scope against the attribute limit when the document is opened. Word declares namespaces locally mostly inside drawings, which in the documents we checked costs about 75 attributes per image.

## Other changes

- **`paragraph.remove` and `table.remove` RPC methods** expose `Document.RemoveBlock` through the CLI and the Node.js wrapper, addressing the same indices `paragraph.list` and `table.list` report.
- **`document.open` reports limit failures as `LIMIT_EXCEEDED`**, and `system.capabilities` reports `openLimits: true` on binaries that accept the `limits` parameter.

## Compatibility

- Documents past one of the limits above no longer open. Raise the limit with the matching option or `limits` field if you need to open them.
- `OpenDocument`, `OpenDocumentFromBytes` and `OpenDocumentFromReader` take variadic `OpenOption`s. Existing calls compile unchanged; only code that stores one of these functions in a variable of the old function type must update that type. This is why the release is a minor version.
- RPC clients that switch on error codes should handle `LIMIT_EXCEEDED`. Binaries older than v2.17.0 ignore `limits` and apply no limits at all.
- The fixes do not change how a document that opens is read or written; the existing round-trip tests pass unmodified.
