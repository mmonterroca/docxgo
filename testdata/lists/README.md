Parts of a hand-written `.docx` used by `docx_lists_read_test.go` to check the
list labels `Document.ListItems` computes. It covers what `NewList` never
writes: several `w:num` sharing one `w:abstractNum`, `w:startOverride`,
multi-level text such as `%1.%2.`, `w:isLgl`, Symbol bullets, numbering that
comes from paragraph styles (numbered headings and "List Number"), a paragraph
that sets only `w:ilvl` on top of its style's list, a style that turns
numbering off with `numId` 0, and a cyclic `w:basedOn` chain.

The expected labels match LibreOffice's rendering of the same document, with
the cyclic styles removed (they crash LibreOffice). Microsoft Word for Mac
showed the same labels for every row except two:

- With the heading styles' `w:ilvl` left out, Word put "heading 2" on level 0,
  ignoring the `w:pStyle` link on level 1 that ECMA-376 17.9.23 says should
  win. docxgo follows Word, and the fixture now spells the level out, as Word
  itself writes it.
- Word labels the paragraph whose `numId` (99) has no definition "1.";
  docxgo, like LibreOffice, does not treat it as a list item.
