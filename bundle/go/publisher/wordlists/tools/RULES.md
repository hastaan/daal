# Persian check words: the rules

## What the list is for

Daal shows four "check words" for a publisher's key. A key is a long number,
too long to read aloud. The app turns it into four words, and two people can
compare those words by eye or on the phone. Each word is one of 2048, so each
word carries 11 bits.

`fa-2048.txt` is the Persian list. Line 1 is word number 0 and line 2048 is
word number 2047. The list is sorted in Persian alphabet order.

**Once the owner approves the list and a family phone has it, the list is
frozen. No word may change, move, or be removed after that.** A changed list
would show different words for the same key.

## Which words may be on the list

1. Common spoken Persian that an older relative knows. Concrete nouns, simple
   adjectives, and everyday verbs in their noun form (the form ending in "-an").
   Round three bent this rule: 118 list words are written Persian, the
   words of newspapers, school and shop signs (اماکن, مقررات, مستقل). An
   older relative reads them at once but does not say them at home. See
   "Round three" for why.
2. One token. No space and no half space (the zero width non-joiner, the
   invisible character that Persian uses inside some compound words).
3. Two to seven letters. The first draft stopped at six. Seven lets in
   everyday long words such as تابستان and هندوانه, which are hard to mishear.
4. Only the 32 Persian letters plus alef with madda (آ). Persian ye (U+06CC)
   and Persian kaf (U+06A9). No Arabic ye, no Arabic kaf, no vowel marks, no
   hamza forms, no te marbuta.
5. One spelling only. A word is out if people also write it another way: with
   a half space, as two words, with a different letter, or with a hamza seat.
   A compound is allowed only when it looks the same with and without the
   half space (the first part ends in a letter that does not join, as in
   جارختی), or when everyone writes it joined (as in روزنامه).
   Four words stay although an older spelling exists: اتاق, پرتقال, چغندر,
   سوغات. The older form has the same sound, and the list uses the school
   spelling.
   A few compounds stay although many people type them with a half space:
   آتشبازی, ساعتساز, کاشیکار, برقکار, صافکار, گوشتکوب, ماهیگیر, رختکن. Older
   readers know the joined form from print. The app shows the words and
   nobody types them, so the joined form only has to be read at once. A
   compound whose joined form looks odd is out (شبنشینی, مینیبوس).
6. One reading only. A word is out if the same letters are read two ways with
   two meanings (گل is "gol" and "gel", so it is out).
7. No two words one step apart by sound. Pairs that are a little further
   apart (a rhyme, a short word inside a long one) are warnings. Each one
   is judged, and the kept ones are listed in `ear-ok.txt`. See "Sound
   rules" below. The list does not claim that no two words sound alike.
8. Not rude, sexual, religious, political or ethnic. No sad words: death,
   illness, war, prison, poverty. No names of leaders or parties. No word
   that is used as an insult.
9. No personal names, brand names or place names. Read "Names" below.
10. Nothing that reads as an instruction or as an answer during the check.
    This rules out words such as start, end, back, correct, same, different,
    real, trusted, good, thanks, hello, new, look.
11. Extra limits we added while writing the list:
    - no number words, and no words for digit, number or counting;
    - no words whose meaning moves with the date (today, tonight, this year);
    - no words the app itself uses (key, version, settings, message, app,
      address, certificate, edit, help, subscription, channel, route, step,
      link, free, show, create);
    - no words about text (word, letter, sentence, full stop, comma, space);
    - no helper verbs and filler words that are heard as part of a sentence;
    - no words for where something is (up, under, beside, middle, near);
    - no words used to call someone on the phone (خانم, مامان, داداش);
    - no word that sounds like one of the words above. اره (a saw) sounds
      like the spoken "yes". آلو (a plum) sounds like the phone greeting.
      قطعه and وصله sound like "the call dropped" and "it is connected".
      سفر sounds close to the word for zero;
    - no new loan words that many older people do not know;
    - no words of books, of an older Iran, of one region or of one trade;
    - no word that sounds the same as two other list words said in a row.
12. Where there was a choice, we kept the more everyday word.

## Names

Many Persian given names are ordinary words: star, tulip, spring, hope. The
rule "no personal names" is read here as "no word that is mainly a name".
111 list words are also used as given names. They are listed in
`also-names.txt` so the owner can strike any of them before the freeze.

## Sound rules

Persian does not write its short vowels. So a script cannot hear a word from
its spelling, and two words that look far apart can sound close. The check
therefore works two ways, and each backs the other up.

### By sound: the readings in say.txt

`say.txt` gives one reading in Latin letters for every candidate word. The
readings were written by a language model, not by a person, and nobody has
checked them by ear. The scheme:

- short vowels `a e o`, long vowels `A i u` (`A` is the vowel of باد);
- consonants `b p t s j ch h kh d z r zh sh gh f k g l m n v y`;
- `ey` and `ow` for the two gliding vowels;
- `'` for the small stop of ain and hamza. It is not compared.

A doubled consonant counts as one. `check.py` measures how far two readings
are apart in "steps". One step is one of these:

- one sound changed to a sound that a bad phone line mixes up with it
  (b/p, t/d, k/g, j/ch, s/z, sh/zh, f/v, m/n, s/sh, z/zh, j/zh, ch/sh, gh/g,
  gh/k, gh/kh, kh/h, l/r, n/l, n/r, j/z, f/s, p/f, b/m, b/v, p/t, p/k, t/k,
  b/d, b/g, d/g; and since round three d/r, t/r, d/n, j/g, ch/k, ch/zh: the
  Persian r is a short tap that a phone line turns into d or t, and Tehran
  speech says k and g before e and i close to ch and j);
- one vowel changed (half a step when the two vowels are close: e/i, o/u,
  a/A, e/ey, i/ey, o/ow, u/ow);
- one weak sound added or dropped: a vowel, h, y, an n before a hard
  consonant, or a last t or d after a consonant.

Two clear, unlike sounds count as three steps. A clear consonant added or
dropped counts as two and a half.

| Finding | Meaning | Kind |
|---|---|---|
| `E-SOUND` | two readings one step apart or less | error |
| `W-SOUND` | one and a half steps apart, or two steps in words of five sounds or more | warning |
| `W-PREFIX` | one reading is the start of the other, and one to three sounds follow. A cut-off line turns the long word into the short one. The last sound of the short word is compared loosely (o/u/ow, e/i/ey, a/A, s/sh), because that is the sound a cut-off line blurs | warning |
| `W-TAIL` | one reading is the end of the other, and one to four sounds come before it. A clipped start leaves the short word | warning |
| `W-ONE` | two readings of the same length differ in one sound only, and the two sounds are not a mix-up pair (بیل and فیل) | warning |
| `W-ADD` | one reading is the other with one clear sound more inside (انار and انبار) | warning |
| `W-JOIN` | a word sounds like two other list words said one after the other | warning |

### By spelling: folding

Persian writes some sounds with more than one letter. `check.py` "folds"
each word: it rewrites it so that letters with the same sound become one
letter.

| Letters | Folded to |
|---|---|
| ذ ض ظ | ز |
| ص ث | س |
| ط | ت |
| ح | ه |
| غ | ق |
| آ | ا |
| ع at the start of a word (not before ا) | ا |
| ع anywhere else | dropped |
| خوا | خا |
| خوی | خی |

| Finding | Meaning | Kind |
|---|---|---|
| `E-FOLD` | two words equal after folding | error |
| `E-CLOSE` | one letter apart by a pair from the mix-up list above, or a weak h or n dropped | error |
| `E-NEAR` | one letter apart, and the letter is a vowel letter or h | error |
| `W-LETTER` | one of the three above, but the readings show the two words are said clearly apart | warning |
| `W-SWAP` | by eye: the same letters with two of them swapped | warning |

### Warnings and the ear

A warning is not a fault. It is a pair that must be judged. A kept pair goes
into `ear-ok.txt`. After that `check.py` counts it apart ("judged by ear,
kept"), so a new pair stands out. The wording "by ear" is older than the
facts: so far every pair was judged by a language model that read the two
readings. No person has said the pairs aloud.

How pairs were judged in round three:

- Struck, one word of the pair: one middle sound apart, one last sound
  apart, one sound added inside, one and a half steps apart, a long word
  that adds a single sound to a short one. The less everyday word went.
- Kept all the same, and marked "For the owner's ear" in `ear-ok.txt`: 90
  such pairs where both words are too everyday to lose (پدر and پسر, باد
  and باغ, بیل and فیل, آهو and کاهو). 51 of them are rhymes: only the first
  sound differs. These are the pairs to say aloud first.
- Kept: two sounds differ (147 pairs). The long word goes on for a whole
  beat after the short one (77 pairs: شب and شبنم). The short word is the
  end of the long one with a whole beat in front (48 pairs: برگ and
  گلبرگ). One letter apart in spelling or the same letters in another
  order, but said clearly apart (71 pairs).
- A verb and its "-e" form are not both kept. A plain plural in "-at" is
  not kept next to its word (تعطیل stays, تعطیلات is out). A broken plural
  may stay next to its word (مدرسه and مدارس), because the two sound far
  apart. Three verbs stay next to their stem: چسبیدن, چرخیدن, رقصیدن.
- No word is kept that sounds like two other list words said one after the
  other (سنگفرش was سنگ and فرش).
- A word with a second way of saying it is out when the second way lands
  one sound from another word (حومه, نوک).

### What the numbers do not mean

"0 errors" means the script found no pair one step apart **by the readings
in say.txt**. It does not mean a native ear has cleared the list. The
readings were written by a language model, not recorded from a speaker. A
wrong reading hides a clash. The script also cannot see a second reading, a
second spelling or a second meaning. A person must read the whole list after
every rebuild.

## Round three

A second native reading said the second draft was not ready. Its main
point: 233 pairs were one sound apart and no reader had ever been shown
them. It also named about 130 words an older relative cannot read at once,
words with two readings or two spellings, verbs next to their stems, and
crowded word families.

What changed:

- `check.py` got three new warnings (`W-TAIL`, `W-ONE`, `W-ADD`), a looser
  `W-PREFIX`, and six more mix-up pairs. Every pair the reader spoke of now
  shows up in the output.
- 405 of the 2048 words went out and 405 came in. 1643 words did not move.
- Of the 405 that came in, 152 are words an earlier round had struck for a
  mild sound pair, 58 waited in the pool, and 195 are new. 118 of the new
  ones are written Persian.

Why written Persian came in. The everyday pool is used up: about 4000
everyday words were tried, and after the strikes only about 1650 were left
that do not clash. Three kinds of word could fill the gap, and we ranked
them by the harm they do:

1. A word a relative cannot read at once (a rare word, a trade word, a new
   loan word). It spoils every honest check it appears in. Worst. None of
   the words the reader struck for this came back.
2. A word of newspapers and school that every reader knows but few say at
   home. It reads fine and sounds a little stiff. This is the fill.
3. An everyday word that brings a mild pair (two sounds apart, or a whole
   beat longer). When the two keys are the same, both phones show the same
   words, so a pair can never cause a wrong "no". A pair only makes a
   forged key a little easier to pass by ear, and a forger needs all four
   words to land on such pairs at once. Mildest. This is why 152 struck
   words came back, each with its pair written in `ear-ok.txt`.

What was not done:

- `E-SOUND` was not loosened. دست is still out, because it is one step from
  دوست. The reader asked for it back; that needs the owner's yes.
- The reader asked for fewer "ta..i." words and fewer "sar-" words. The caps
  for those two families in `build.py` now sit at what the list holds. The
  caps for other families were raised a little to let readable words in,
  and four new caps were added (words ending in "-gah" and "-kar", plurals
  in "-at", and the shape "a..a.").
- The list does not claim that no two words sound alike. It claims 0 pairs
  one step apart by the readings, and 433 judged pairs further apart.

## Spelling rule checked by the script

`E-SPELL` rejects a double ye that is not at the start of a word (the older
spelling uses a hamza seat) and a double vav (often written with one vav).
Other two-spelling words were struck by hand and are in `deny.txt`.

## How to check the list

```
python3 check.py            # checks fa-2048.txt next to the script
python3 check.py --quiet    # prints only the summary lines
```

It needs only Python 3 and takes a few seconds. Exit code 0 means no errors.
The error and warning codes are explained at the top of `check.py`.

Result for the list after round three: 2048 words, 0 errors, 433 warning
pairs, all 433 judged and listed in `ear-ok.txt`, 0 joined words. The
second draft, measured with the checks of round three, had 13 errors and
556 warning pairs.

## How to strike a word before the freeze

1. Add the word and a short reason to `deny.txt`.
2. Run `python3 build.py --keep`. It keeps the rest of the list in place and
   fills the hole with the next candidate that clashes with nothing.
3. Run `python3 check.py`. It must report 0 errors and 2048 words.
4. Read the words that came in (`build.py --keep --diff` prints them).
   `build.py` knows nothing about meaning. If a new word brings a pair that
   is "not judged yet", read the pair aloud. Strike one of the two, or add
   the pair to `ear-ok.txt`.

The candidate pool is used up. `spare.txt` holds 12 words, and each sits in
a word family that is already full. A strike now most likely ends in "NOT ENOUGH WORDS". Then add new
candidates to a file in `themes/` and a reading for each to `say.txt`. A
candidate with no reading is left out. `build.py --keep` fills a hole only
with a word that brings no warning at all, so a word that brings a mild
pair has to be put into `fa-2048.txt` by hand, in its sorted place, and the
pair into `ear-ok.txt`.

`python3 build.py` without `--keep` picks the whole list again from nothing.
Do not use it for a small strike. Many words would move.

## At the freeze

When the owner approves the list, write its hash next to it:

```
sha256sum fa-2048.txt > fa-2048.sha256
```

From then on `check.py` reports `E-PIN` if a single byte of the list
changes. **After the freeze, do not run `build.py`.** It rewrites
`fa-2048.txt`.

## The other files here

- `check.py`: the judge. It changes nothing. Standard library only.
- `build.py`: the helper that picks 2048 words from the candidates. It takes
  everyday words first (a `#tier` line in a theme file sets how everyday the
  words after it are; tier 1 is the most everyday). It also caps word
  families, so that not too many words start or end alike.
- `themes/`: about 4270 candidate words in 30 files, by theme. The last
  file holds the words of round three; its tier 4 block is the written
  Persian.
- `say.txt`: how each candidate word is said, about 3250 readings, all
  written by a language model.
- `deny.txt`: about 1930 struck words, each with its reason.
- `ear-ok.txt`: the 433 warning pairs that were judged and kept, each with
  the kind of pair. 90 are marked for the owner's ear.
- `spare.txt`: candidates that clash with nothing in the list. Most are held
  back only because their word family is full.
- `also-names.txt`: the 111 list words that are also given names.
- `SAMPLE.md`: a short view of the list for the owner.
