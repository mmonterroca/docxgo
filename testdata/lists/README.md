Parts of a hand-written `.docx` used by `docx_lists_read_test.go` to check the
list labels `Document.ListItems` computes. It covers what `NewList` never
writes: several `w:num` sharing one `w:abstractNum`, `w:startOverride`,
multi-level text such as `%1.%2.`, `w:isLgl`, Symbol bullets, numbering that
comes from paragraph styles (including numbered headings matched through
`w:pStyle`), a style that turns numbering off with `numId` 0, and a cyclic
`w:basedOn` chain. The expected labels were checked against LibreOffice's
rendering of the same document.
