# Text on screens

The owner's rule for Daal (2026-11-20): "be clean and minimal. do not
confuse user. the goal is this: user should know what to do and what it
is without telling him/her. no learning curve just very intuitive."
On 2026-12-05, after wave 1 filled the publisher sheets with paragraphs:
"I see a lot of text. This is not our convention."

This file is binding for everyone who writes or reviews a sentence that a
person sees: builders, the Persian editor, reviewers.

## The rule

1. **A screen says what is true now and offers the next step. It does not
   explain how Daal works.** No "because", no mechanism (notes, refresh
   addresses, signing, GitHub tags) in the main line.
2. **One line per state.** At most about 12 words in English. A second
   line only for the next step, and a button is better than a sentence.
3. **A confirm sheet** has a title, at most two short lines (what changes
   for people, what it costs) and the buttons. Nothing else is visible.
4. **A result** has one line: what happened. A problem adds one line and
   one button.
5. **Everything else goes behind "Details"** (closed by default): who is
   covered, why, what Daal tried, raw error text. Details may be longer,
   but still plain.
6. **Counts beat prose.** "2 people need a new file" with a button, not a
   paragraph about which files can learn what.
7. **Never two paragraphs in a row** on a phone screen outside Details.
8. **Truth is kept by saying less.** If a short sentence would be false on
   some path, say the smaller thing that is true on every path and put
   the rest in Details. Do not add a clause.
9. Persian follows the same limits and is never longer than the English
   needs. `docs/style/farsi.md` still governs how it reads.

## For reviewers

"This sentence is not true when X" is answered by a shorter sentence or by
moving text into Details, not by a longer sentence. A finding whose fix
adds visible words must say why nothing shorter is true.

## Known debt

Brought up to date on 2026-12-09, at the end of the CALM-TEXT pass
(`docs/backlog-finish.md`, rows CALM-TEXT and CALM-TEXT-RUN). The wave 1
sheets named here before are cut. `tools/check-screen-text.mjs` runs in
the pre-push hook: no visible English string is over 14 words and none in
a fold over 30. Its debt and exception lists in
`tools/screen-text-budget.json` are empty; a few strings over 14 words
are allowed only inside a fold, each named in its fold list.

Still open:

- Whole screens. `tools/screen-words.mjs` counts every harness scenario.
  About 50 English and 60 Persian are still over 60 visible words without
  buttons. Most are a sheet counted with the page behind it, developer
  tools or an opened "Details". The heaviest a person sees are the address
  change and disguise sheets and the relay page with the GitHub row in a
  problem state.
- Persian. Values written in this pass by a stand-in for the Persian
  editor wait for the editor's re-read, together with the Persian values
  that are longer than their English (rule 9).
- Lines that can only go with a change in what the app does (a button in
  place of a step sentence, one exact count of people) stay until that
  change is built.
