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

The publisher sheets written in wave 1 and its closing rounds (change the
address, "Keep files working", the GitHub row under "More protection", the
rebuild and disguise sheets, the standby code sheet, rotation warnings) are
over these limits. They are cut in a pass of their own; see
`docs/backlog-finish.md`, row CALM-TEXT.
