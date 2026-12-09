#!/usr/bin/env python3
"""Check the Persian check-word list (fa-2048.txt).

Run:  python3 check.py [path-to-list] [--quiet]

Standard library only. Exit code 0 means no errors (warnings may remain).
Exit code 1 means at least one error. The rules are explained in RULES.md.

Persian does not write short vowels, so a script cannot hear a word from
its spelling. This script therefore checks two ways. By spelling: after
"folding" (letters with one sound become one letter). By sound: from
say.txt, a file that gives one reading in Latin letters for every word.
The readings were written by a language model, not by a person, and may
hold mistakes, so the two ways back each other up. The script cannot see a second reading, a second
spelling or a second meaning. Those three need a person who reads the
whole list after every rebuild.

Errors (the list must not ship with any):
  E-LINES   not exactly 2048 lines, a blank line, stray spaces, a missing
            final newline, a byte-order mark or Windows line ends
  E-CHAR    a character outside the allowed Persian letters
  E-LEN     a word shorter than 2 or longer than 7 letters
  E-DUP     the same word twice
  E-ORDER   the list is not in Persian alphabet order
  E-PIN     the list does not match the hash in fa-2048.sha256 (the pin
            file exists only after the freeze)
  E-SPELL   a letter pattern that always has a second common spelling
            (a double ye, a double vav)
  E-FOLD    two words that are spelled with the same sounds: equal
            after folding
  E-CLOSE   two words one letter apart, and the two letters are sounds
            that a bad phone line mixes up; or one word is the other with
            a weak "h" or a weak "n" dropped
  E-NEAR    two words one letter apart, and the letter that differs is a
            vowel letter or "h" on both sides (changed, added or dropped)
            (These three spelling findings drop to the warning W-LETTER
            when say.txt shows the two words are said clearly apart.)
  E-SAY     a word with no reading in say.txt, or a broken line there
  E-SOUND   two words whose readings in say.txt are one step apart or
            less. One step is one confusable sound, one changed vowel, or
            one weak sound (a vowel, h, y, an n before a stop, a last t or
            d after a consonant) added or dropped

Warnings (each is listed and counted). A pair that has been judged and
kept is written in ear-ok.txt and is then counted apart, so new
pairs stand out:
  W-SOUND   two readings that are one and a half steps apart, or two steps
            apart in words of five sounds or more
  W-PREFIX  one reading is the start of the other and one to three sounds
            follow (a cut-off line turns the long word into the short one).
            The last sound of the short word is compared loosely: o/u/ow,
            e/i/ey, a/A and s/sh count as the same sound there, because a
            cut-off line blurs exactly that sound
  W-TAIL    one reading is the end of the other and one to four sounds
            come before it (a clipped start leaves the short word)
  W-ONE     two readings of the same length that differ in one sound
            only, and that sound is not a pair a phone line mixes up
            (that would be E-SOUND). Rhymes such as "bil" and "fil"
  W-ADD     one reading is the other with one clear sound more inside
            the word ("anAr" and "anbAr")
  W-SWAP    by eye: the same letters with two of them swapped
  W-LETTER  by spelling the two words clash (they fold to the same
            letters, or are one letter apart by a confusable or vowel
            letter), but their readings in say.txt are clearly apart. A
            reader should check both readings
  W-JOIN    a word that sounds like two other list words said one after
            the other

Not an error and not a warning, only counted: two words one letter apart
in spelling whose sounds are not close (for example a clear "r" against a
clear "k").
"""

import hashlib
import sys
import os
import unicodedata
from collections import defaultdict

EXPECTED_LINES = 2048
MIN_LEN = 2
MAX_LEN = 7

# The only code points a word may contain: the 32 letters of the Persian
# alphabet plus alef with madda. Persian ye is U+06CC and Persian kaf is
# U+06A9. The Arabic ye (U+064A, U+0649) and Arabic kaf (U+0643) are not here.
ALLOWED = {
    0x0622: "alef with madda",
    0x0627: "alef",
    0x0628: "be",
    0x067E: "pe",
    0x062A: "te",
    0x062B: "se (three dots)",
    0x062C: "jim",
    0x0686: "che",
    0x062D: "he (jimi)",
    0x062E: "khe",
    0x062F: "dal",
    0x0630: "zal",
    0x0631: "re",
    0x0632: "ze",
    0x0698: "zhe",
    0x0633: "sin",
    0x0634: "shin",
    0x0635: "sad",
    0x0636: "zad",
    0x0637: "ta",
    0x0638: "za",
    0x0639: "ain",
    0x063A: "ghain",
    0x0641: "fe",
    0x0642: "qaf",
    0x06A9: "kaf (Persian)",
    0x06AF: "gaf",
    0x0644: "lam",
    0x0645: "mim",
    0x0646: "nun",
    0x0648: "vav",
    0x0647: "he (two eyes)",
    0x06CC: "ye (Persian)",
}

# Friendly names for the characters people most often get wrong.
KNOWN_BAD = {
    0x064A: "Arabic ye (use Persian ye U+06CC)",
    0x0649: "alef maksura (use Persian ye U+06CC)",
    0x0643: "Arabic kaf (use Persian kaf U+06A9)",
    0x200C: "zero-width non-joiner",
    0x200D: "zero-width joiner",
    0x0020: "space",
    0x0640: "tatweel (stretch mark)",
    0x0621: "hamza",
    0x0623: "alef with hamza above",
    0x0625: "alef with hamza below",
    0x0624: "vav with hamza",
    0x0626: "ye with hamza",
    0x0629: "te marbuta",
    0x06C0: "he with ye above",
    0x06D5: "ae (not Persian he)",
    0x0653: "combining madda (use U+0622)",
    0xFEFF: "byte-order mark",
}

# Letter patterns that always have a second common spelling.
# A double ye inside a word has an older form with a hamza seat that many
# older people still write. (A double ye at the very start, as in the word
# for summer pasture, has no such form.) A double vav is often written with
# one vav.
def two_spellings(word):
    """Return a reason when the word has a pattern with a second spelling."""
    if "\u06cc\u06cc" in word[1:]:
        return "double ye (older spelling uses a hamza seat)"
    if "\u0648\u0648" in word:
        return "double vav (often written with one vav)"
    return None


# The order of the Persian alphabet, used only to check and show sorting.
ALPHABET = "آابپتثجچحخدذرزژسشصضطظعغفقکگلمنوهی"
ORDER = {ch: i for i, ch in enumerate(ALPHABET)}

# --- Folding: letters that stand for one sound become one letter. ---------
#
# The first group is the minimum the list must respect:
#   the four z letters, the three s letters, the two t letters,
#   the two h letters, ghain and qaf, and the alef forms.
BASE_FOLD = {
    "ذ": "ز", "ض": "ز", "ظ": "ز",
    "ص": "س", "ث": "س",
    "ط": "ت",
    "ح": "ه",
    "غ": "ق",
    "آ": "ا",
}

AIN = "ع"


def fold(word):
    """Return the sound key of a word.

    Beyond BASE_FOLD this also folds two things a listener cannot hear:
      * ain. At the start of a word it sounds like alef. Before an alef and
        anywhere else in the word it is dropped.
      * the silent vav in "khva" and "khvi" (khe-vav-alef reads "kha",
        khe-vav-ye reads "khi").
    These extra folds only make the check stricter.
    """
    s = "".join(BASE_FOLD.get(ch, ch) for ch in word)
    out = []
    for i, ch in enumerate(s):
        if ch == AIN:
            nxt = s[i + 1] if i + 1 < len(s) else ""
            if i == 0 and nxt != "ا":
                out.append("ا")
            continue
        out.append(ch)
    s = "".join(out)
    s = s.replace("خوا", "خا").replace("خوی", "خی")
    return s


# Pairs of sounds that a bad phone line turns into each other.
# Written with folded letters. Two words that differ only by one of these
# swaps are an error.
_CONFUSABLE = [
    ("ب", "پ"), ("ت", "د"), ("ک", "گ"), ("ج", "چ"),      # voiced / unvoiced
    ("س", "ز"), ("ش", "ژ"), ("ف", "و"),
    ("م", "ن"),                                          # the two nasals
    ("س", "ش"), ("ز", "ژ"), ("ج", "ژ"), ("چ", "ش"),      # hissing sounds
    ("ق", "گ"), ("ق", "ک"), ("ق", "خ"), ("خ", "ه"),      # back of the mouth
    ("ل", "ر"), ("ن", "ل"), ("ن", "ر"),                  # the flowing sounds
    ("ج", "ز"),
    ("ف", "س"),                                          # the classic phone mix-up
    ("پ", "ف"),
    ("ب", "م"), ("ب", "و"),                              # lips
    ("پ", "ت"), ("پ", "ک"), ("ت", "ک"),                  # the three hard stops
    ("ب", "د"), ("ب", "گ"), ("د", "گ"),                  # the three soft stops
    # Added after the second native reading. The Persian r between vowels
    # is one quick tap of the tongue and is heard as d or t. In Tehran k
    # and g before e and i are said far forward, near ch and j. n and d
    # are made at the same place.
    ("د", "ر"), ("ت", "ر"), ("ج", "گ"), ("چ", "ک"), ("چ", "ژ"), ("د", "ن"),
]
CONFUSABLE = set()
for _a, _b in _CONFUSABLE:
    CONFUSABLE.add((_a, _b))
    CONFUSABLE.add((_b, _a))

WEAK_H = "ه"  # after folding this is both h letters
# The three letters that write long vowels, plus h. On a bad line these are
# the first sounds to blur or drop.
WEAK = set("اویه")
VOWEL_LETTERS = set("اوی")
# A stop is a sound made by closing the mouth fully. An "n" right before
# one is weak: "sang" (stone) is heard as "sag" (dog).
STOPS = set("بپتدکگقجچ")


def sub_kind(x, y):
    """How two different folded letters relate: 'conf', 'weak' or None."""
    if (x, y) in CONFUSABLE:
        return "conf"
    if x in WEAK and y in WEAK:
        return "weak"
    return None


def one_apart(a, b):
    """Classify two folded words that are one letter apart.

    Returns 'close' (E-CLOSE), 'near' (E-NEAR) or 'far' (spelling only).
    The caller makes sure the words really are one letter apart.
    """
    if len(a) == len(b):
        i = next(k for k in range(len(a)) if a[k] != b[k])
        kind = sub_kind(a[i], b[i])
        if kind == "conf":
            return "close"
        if kind == "weak":
            return "near"
        return "far"
    longer, shorter = (a, b) if len(a) > len(b) else (b, a)
    result = "far"
    for i in range(len(longer)):
        if longer[:i] + longer[i + 1:] != shorter:
            continue
        ch = longer[i]
        last = i == len(longer) - 1
        # A dropped h that is not the last letter: "shahr" against "shar".
        if ch == WEAK_H and not last:
            return "close"
        # A dropped n right before a stop: "sang" against "sag".
        if ch == "ن" and not last and longer[i + 1] in STOPS:
            return "close"
        if ch in WEAK:
            result = "near"
    return result


def is_close(a, b):
    """True when folded words a and b differ by one easily confused sound."""
    return one_apart(a, b) == "close"


def near_pairs(folded_words):
    """Return all pairs of folded words at edit distance 1.

    Input: a list of distinct folded strings. Output: a set of sorted pairs.
    """
    present = set(folded_words)
    pairs = set()
    # One letter changed: both words give the same string when the letter at
    # the same place is taken out.
    by_hole = defaultdict(list)
    for w in folded_words:
        for i in range(len(w)):
            by_hole[(i, w[:i] + w[i + 1:])].append(w)
    for group in by_hole.values():
        if len(group) > 1:
            for x in range(len(group)):
                for y in range(x + 1, len(group)):
                    if group[x] != group[y]:
                        pairs.add(tuple(sorted((group[x], group[y]))))
    # One letter added or dropped.
    for w in folded_words:
        for i in range(len(w)):
            shorter = w[:i] + w[i + 1:]
            if shorter in present and shorter != w:
                pairs.add(tuple(sorted((w, shorter))))
    return pairs


def swapped_pairs(folded_words):
    """Pairs of folded words that are the same letters with two swapped.

    Close by eye. Counted for words of four letters or more, and for
    shorter words when the two letters are neighbours.
    """
    pairs = set()
    by_two = defaultdict(list)
    for w in folded_words:
        n = len(w)
        for i in range(n):
            for j in range(i + 1, n):
                by_two[(i, j, w[:i] + w[i + 1:j] + w[j + 1:])].append(w)
    for (i, j, _), group in by_two.items():
        for x in range(len(group)):
            for y in range(x + 1, len(group)):
                a, b = group[x], group[y]
                if a != b and a[i] == b[j] and a[j] == b[i] and (
                        len(a) >= 4 or j == i + 1):
                    pairs.add(tuple(sorted((a, b))))
    return pairs


# --- Sound: compare how the words are said, not how they are spelled. -----
#
# say.txt gives one reading for each word, in Latin letters:
#   short vowels a e o, long vowels A (as in "bAd", wind) i u,
#   consonants b p t s j ch h kh d z r zh sh gh f k g l m n v y,
#   "ey" and "ow" for the two gliding vowels, and ' for the small stop of
#   ain and hamza (it is not compared; it also keeps s'h apart from sh).
# A doubled consonant is compared as one.
SAY_DIGRAPHS = ("ch", "sh", "zh", "kh", "gh")
SAY_VOWELS = set(["a", "e", "o", "A", "i", "u", "EY", "OW"])
SAY_CONSONANTS = set("b p t s j ch h kh d z r zh sh gh f k g l m n v y"
                     .split())
_SAY_CONFUSABLE = [
    ("b", "p"), ("t", "d"), ("k", "g"), ("j", "ch"),
    ("s", "z"), ("sh", "zh"), ("f", "v"),
    ("m", "n"),
    ("s", "sh"), ("z", "zh"), ("j", "zh"), ("ch", "sh"),
    ("gh", "g"), ("gh", "k"), ("gh", "kh"), ("kh", "h"),
    ("l", "r"), ("n", "l"), ("n", "r"),
    ("j", "z"),
    ("f", "s"), ("p", "f"),
    ("b", "m"), ("b", "v"),
    ("p", "t"), ("p", "k"), ("t", "k"),
    ("b", "d"), ("b", "g"), ("d", "g"),
    ("d", "r"), ("t", "r"), ("j", "g"), ("ch", "k"), ("ch", "zh"), ("d", "n"),
]
SAY_CONFUSABLE = set()
for _a, _b in _SAY_CONFUSABLE:
    SAY_CONFUSABLE.add((_a, _b))
    SAY_CONFUSABLE.add((_b, _a))
# Vowels that sit close to each other in the mouth.
_SAY_CLOSE_VOWELS = [("e", "i"), ("o", "u"), ("a", "A"), ("e", "EY"),
                     ("i", "EY"), ("o", "OW"), ("u", "OW")]
SAY_CLOSE_VOWELS = set()
for _a, _b in _SAY_CLOSE_VOWELS:
    SAY_CLOSE_VOWELS.add((_a, _b))
    SAY_CLOSE_VOWELS.add((_b, _a))
SAY_STOPS = set("b p t d k g gh j ch".split())

# How far apart two readings may be. One "step" is one confusable sound,
# one changed vowel, or one weak sound added or dropped.
SOUND_ERROR = 1.0     # this close or closer is an error (E-SOUND)
SOUND_WARNING = 2.0   # two steps: a warning (W-SOUND) for longer words
SOUND_WARNING_SHORT = 1.5   # the warning limit for short words
LONG_WORD = 5         # a word with this many sounds or more is "longer"
FAR = 3.0             # cost of two sounds that are not alike
DROP_STRONG = 2.5     # cost of adding or dropping a clear consonant


def say_tokens(reading):
    """Split a reading from say.txt into sounds. Returns a tuple.

    Raises ValueError when the reading has a letter outside the scheme.
    """
    out = []
    i = 0
    n = len(reading)
    while i < n:
        two = reading[i:i + 2]
        ch = reading[i]
        if ch == "'":
            i += 1
            continue
        if two in SAY_DIGRAPHS:
            tok = two
            i += 2
        elif two in ("ey", "ow") and (i + 2 >= n or
                                      reading[i + 2] not in "aeoAiu"):
            tok = two.upper()
            i += 2
        else:
            tok = "v" if ch == "w" else ch
            i += 1
        if tok not in SAY_VOWELS and tok not in SAY_CONSONANTS:
            raise ValueError("unknown sound %r in %r" % (tok, reading))
        if out and out[-1] == tok and tok in SAY_CONSONANTS:
            continue  # doubled consonant
        out.append(tok)
    return tuple(out)


def _sub_cost(x, y):
    if x == y:
        return 0.0
    xv = x in SAY_VOWELS
    yv = y in SAY_VOWELS
    if xv and yv:
        return 0.5 if (x, y) in SAY_CLOSE_VOWELS else 1.0
    if not xv and not yv:
        return 1.0 if (x, y) in SAY_CONFUSABLE else FAR
    pair = {x, y}
    if pair in ({"y", "i"}, {"y", "EY"}, {"v", "u"}, {"v", "OW"}):
        return 1.0
    return FAR


def _drop_costs(toks):
    """Cost of dropping each sound of a word (or adding it to the other)."""
    costs = []
    last = len(toks) - 1
    for i, t in enumerate(toks):
        if t in SAY_VOWELS or t in ("h", "y"):
            c = 1.0
        elif t == "n" and i < last and toks[i + 1] in SAY_STOPS:
            c = 1.0   # "sang" is heard as "sag"
        elif t in ("t", "d") and i == last and i > 0 \
                and toks[i - 1] not in SAY_VOWELS:
            c = 1.0   # "dast" is said "das"
        else:
            c = DROP_STRONG
        costs.append(c)
    return costs


def sound_distance(a, b, drop_a=None, drop_b=None):
    """Weighted edit distance between two token tuples."""
    if drop_a is None:
        drop_a = _drop_costs(a)
    if drop_b is None:
        drop_b = _drop_costs(b)
    la, lb = len(a), len(b)
    prev2 = None
    prev = [0.0] * (lb + 1)
    for j in range(lb):
        prev[j + 1] = prev[j] + drop_b[j]
    for i in range(1, la + 1):
        cur = [prev[0] + drop_a[i - 1]] + [0.0] * lb
        ai = a[i - 1]
        for j in range(1, lb + 1):
            bj = b[j - 1]
            best = prev[j - 1] + _sub_cost(ai, bj)
            x = prev[j] + drop_a[i - 1]
            if x < best:
                best = x
            x = cur[j - 1] + drop_b[j - 1]
            if x < best:
                best = x
            if i > 1 and j > 1 and ai == b[j - 2] and a[i - 2] == bj \
                    and ai != bj:
                x = prev2[j - 2] + 1.5   # two neighbours changed places
                if x < best:
                    best = x
            cur[j] = best
        prev2, prev = prev, cur
    return prev[lb]


_CONS_BIT = {c: 1 << k for k, c in enumerate(sorted(SAY_CONSONANTS))}
_NEAR_MASK = {}
for _c in SAY_CONSONANTS:
    _m = _CONS_BIT[_c]
    for _d in SAY_CONSONANTS:
        if (_c, _d) in SAY_CONFUSABLE:
            _m |= _CONS_BIT[_d]
    _NEAR_MASK[_c] = _m


def sound_pairs(tokens_of, limit=SOUND_WARNING):
    """Find all pairs of words whose readings are within `limit`.

    tokens_of: dict word -> token tuple. Returns dict (w1, w2) -> distance
    with w1 < w2. Uses a cheap lower bound first, so it stays fast.
    """
    items = []
    for w, toks in tokens_of.items():
        drops = _drop_costs(toks)
        cons = [(t, drops[i]) for i, t in enumerate(toks)
                if t in SAY_CONSONANTS]
        mask = 0
        for t, _ in cons:
            mask |= _CONS_BIT[t]
        nv = sum(1 for t in toks if t in SAY_VOWELS)
        items.append((w, toks, drops, cons, mask, nv, len(toks)))
    out = {}
    n = len(items)
    for x in range(n):
        wa, ta, da, ca, ma, va, la = items[x]
        for y in range(x + 1, n):
            wb, tb, db, cb, mb, vb, lb = items[y]
            if abs(la - lb) > 2:
                continue
            if abs(va - vb) + abs((la - va) - (lb - vb)) > limit:
                continue
            # A consonant with no like sound in the other word must be
            # dropped; that alone may already be too far.
            bound = 0.0
            for t, c in ca:
                if not (_NEAR_MASK[t] & mb):
                    bound += c
            if bound > limit:
                continue
            bound = 0.0
            for t, c in cb:
                if not (_NEAR_MASK[t] & ma):
                    bound += c
            if bound > limit:
                continue
            d = sound_distance(ta, tb, da, db)
            if d <= limit:
                out[(wa, wb) if wa < wb else (wb, wa)] = d
    return out


def is_sound_warning(distance, tokens_a, tokens_b):
    """True when a pair this far apart is worth a reader's ear.

    Two steps apart is a real risk in long words. In short words two steps
    change most of the word, so only one and a half steps count there.
    """
    if distance <= SOUND_ERROR:
        return False
    if distance <= SOUND_WARNING_SHORT:
        return True
    return (distance <= SOUND_WARNING
            and min(len(tokens_a), len(tokens_b)) >= LONG_WORD)


# The last sound of a cut-off word is the weakest. For the prefix check
# these sounds count as one there: the close vowel pairs, and s against
# sh. So "otu" is seen as the start of "otobus", and "khorus" as the start
# of "khorushAn". A last "ow" also matches "v" ("keshow", "keshvar").
_CUT_FOLD = {"o": "U", "u": "U", "OW": "U", "e": "I", "i": "I", "EY": "I",
             "a": "A", "sh": "s"}


def _cut_key(toks):
    """The key of a reading when its last sound is blurred."""
    return toks[:-1] + (_CUT_FOLD.get(toks[-1], toks[-1]),)


def sound_prefix_pairs(tokens_of):
    """Pairs where one reading is the start of the other and one to three
    sounds follow. A cut-off line turns the long word into the short one.
    The last sound of the short word may differ by a close pair (see
    _CUT_FOLD)."""
    by_key = defaultdict(list)
    for w, toks in tokens_of.items():
        if not toks:
            continue
        by_key[_cut_key(toks)].append(w)
        if toks[-1] == "OW":
            by_key[toks[:-1] + ("v",)].append(w)
    pairs = set()
    for w, toks in tokens_of.items():
        for cut in range(1, 4):
            if len(toks) - cut >= 2:
                for short in by_key.get(_cut_key(toks[:-cut]), ()):
                    if short != w:
                        pairs.add((short, w))
    return pairs


def sound_tail_pairs(tokens_of):
    """Pairs where one reading is the end of the other and one to four
    sounds come before it. A line that clips the start of the long word
    leaves the short one."""
    by_tokens = defaultdict(list)
    for w, toks in tokens_of.items():
        by_tokens[toks].append(w)
    pairs = set()
    for w, toks in tokens_of.items():
        for cut in range(1, 5):
            if len(toks) - cut >= 2:
                for short in by_tokens.get(toks[cut:], ()):
                    if short != w:
                        pairs.add((short, w))
    return pairs


def one_sound_pairs(tokens_of):
    """Pairs of readings with the same number of sounds where exactly one
    sound differs, whatever the two sounds are."""
    by_hole = defaultdict(list)
    for w, toks in tokens_of.items():
        for i in range(len(toks)):
            by_hole[(i, toks[:i] + toks[i + 1:])].append(w)
    pairs = set()
    for group in by_hole.values():
        for x in range(len(group)):
            for y in range(x + 1, len(group)):
                a, b = group[x], group[y]
                if tokens_of[a] != tokens_of[b]:
                    pairs.add((a, b) if a < b else (b, a))
    return pairs


def added_sound_pairs(tokens_of):
    """Pairs where one reading is the other with one sound added inside
    the word. (A sound added at the end is a prefix pair and a sound added
    at the start is a tail pair.)"""
    by_tokens = defaultdict(list)
    for w, toks in tokens_of.items():
        by_tokens[toks].append(w)
    pairs = set()
    for w, toks in tokens_of.items():
        for i in range(1, len(toks) - 1):
            for short in by_tokens.get(toks[:i] + toks[i + 1:], ()):
                if short != w:
                    pairs.add((short, w))
    return pairs


def read_say(path):
    """Read say.txt. Returns (dict word -> reading text, list of problems)."""
    say = {}
    problems = []
    if not os.path.exists(path):
        return say, ["say.txt is missing"]
    with open(path, encoding="utf-8") as fh:
        for n, line in enumerate(fh, 1):
            line = line.split("#", 1)[0].split()
            if not line:
                continue
            if len(line) != 2:
                problems.append("say.txt line %d: want a word and a reading"
                                % n)
                continue
            word, reading = line
            if word in say and say[word] != reading:
                problems.append("say.txt line %d: %s has two readings"
                                % (n, word))
            try:
                say_tokens(reading)
            except ValueError as exc:
                problems.append("say.txt line %d: %s" % (n, exc))
                continue
            say[word] = reading
    return say, problems


def read_ear_ok(path):
    """Read ear-ok.txt: pairs a reader judged by ear and kept.

    Each line is two words and then a short note. Returns a set of
    frozensets of the two spellings.
    """
    pairs = set()
    if not os.path.exists(path):
        return pairs
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.split("#", 1)[0].split()
            if len(line) >= 2:
                pairs.add(frozenset(line[:2]))
    return pairs


def persian_key(word):
    return [ORDER.get(ch, 99) for ch in word]


def describe_char(ch):
    cp = ord(ch)
    name = KNOWN_BAD.get(cp)
    if name is None:
        name = unicodedata.name(ch, "unknown character")
    return "U+%04X %s" % (cp, name)


def check_text(raw, ear_ok=frozenset(), pin=None, say=None):
    """Check the raw bytes of a list file.

    ear_ok: pairs a reader judged by ear and kept (see read_ear_ok).
    pin: the expected SHA-256 of the file as hex text, or None.
    say: dict word -> reading from say.txt, or None to skip sound checks.
    Returns (errors, warnings, info).
    """
    errors = []
    warnings = []
    info = []

    if pin is not None:
        got = hashlib.sha256(raw).hexdigest()
        if got != pin:
            errors.append("E-PIN the list changed after the freeze: "
                          "hash starts %s, the pin starts %s"
                          % (got[:16], pin[:16]))
    if raw.startswith(b"\xef\xbb\xbf"):
        errors.append("E-LINES file starts with a byte-order mark")
    if b"\r" in raw:
        errors.append("E-LINES file has Windows line ends (carriage returns)")
    try:
        text = raw.decode("utf-8")
    except UnicodeDecodeError as exc:
        errors.append("E-CHAR file is not valid UTF-8: %s" % exc)
        return errors, warnings, info
    if not text.endswith("\n"):
        errors.append("E-LINES file does not end with a newline")

    lines = text.split("\n")
    if lines and lines[-1] == "":
        lines.pop()
    if len(lines) != EXPECTED_LINES:
        errors.append("E-LINES expected %d lines, found %d"
                      % (EXPECTED_LINES, len(lines)))

    words = []
    seen = {}
    for n, line in enumerate(lines, 1):
        if line == "":
            errors.append("E-LINES line %d is blank" % n)
            continue
        if line != line.strip():
            errors.append("E-LINES line %d has spaces around the word" % n)
        word = line
        bad = [ch for ch in word if ord(ch) not in ALLOWED]
        if bad:
            errors.append("E-CHAR line %d %s: %s" % (
                n, word, "; ".join(sorted({describe_char(c) for c in bad}))))
        if not (MIN_LEN <= len(word) <= MAX_LEN):
            errors.append("E-LEN line %d %s has %d letters (allowed %d to %d)"
                          % (n, word, len(word), MIN_LEN, MAX_LEN))
        why = two_spellings(word)
        if why:
            errors.append("E-SPELL line %d %s: %s" % (n, word, why))
        if word in seen:
            errors.append("E-DUP line %d %s repeats line %d"
                          % (n, word, seen[word]))
        else:
            seen[word] = n
            words.append(word)

    in_order = all(persian_key(words[i]) <= persian_key(words[i + 1])
                   for i in range(len(words) - 1))
    if not in_order:
        for i in range(len(words) - 1):
            if persian_key(words[i]) > persian_key(words[i + 1]):
                errors.append("E-ORDER %s comes before %s"
                              % (words[i], words[i + 1]))
                break

    # Readings first: the sound checks and the spelling checks both use
    # them.
    tokens_of = {}
    if say is not None:
        for w in words:
            if w not in say:
                errors.append("E-SAY %s has no reading in say.txt" % w)
            else:
                tokens_of[w] = say_tokens(say[w])

    def said_apart(a, b):
        """True when both words have readings and they are not close."""
        if a not in tokens_of or b not in tokens_of:
            return False
        return sound_distance(tokens_of[a], tokens_of[b]) > SOUND_ERROR

    def both(a, b):
        if say is not None and a in say and b in say:
            return "%s (%s) / %s (%s)" % (a, say[a], b, say[b])
        return "%s / %s" % (a, b)

    pair_codes = defaultdict(list)   # frozenset pair -> warning codes
    pair_note = {}

    def warn(code, a, b):
        pair = frozenset((a, b))
        if code not in pair_codes[pair]:
            pair_codes[pair].append(code)
        pair_note.setdefault(pair, both(a, b))

    # --- By spelling. A spelling clash is an error unless the readings
    # show that the two words are said clearly apart. Then it is only a
    # warning (W-LETTER), so that a reader checks the readings.
    by_fold = defaultdict(list)
    for w in words:
        by_fold[fold(w)].append(w)
    spelled = {key: group[0] for key, group in by_fold.items()}
    error_pairs = set()
    for key, group in sorted(by_fold.items()):
        for x in range(len(group)):
            for y in range(x + 1, len(group)):
                if said_apart(group[x], group[y]):
                    warn("W-LETTER", group[x], group[y])
                else:
                    error_pairs.add(frozenset((group[x], group[y])))
                    errors.append("E-FOLD sound the same: %s"
                                  % both(group[x], group[y]))

    # Words one letter apart. Use one spelling per sound key.
    counts = defaultdict(int)
    for a, b in sorted(near_pairs(list(spelled))):
        kind = one_apart(a, b)
        wa, wb = spelled[a], spelled[b]
        if kind == "far":
            counts["far"] += 1
            continue
        if said_apart(wa, wb):
            counts["apart"] += 1
            warn("W-LETTER", wa, wb)
            continue
        counts[kind] += 1
        error_pairs.add(frozenset((wa, wb)))
        if kind == "close":
            errors.append("E-CLOSE differ by one confusable sound: %s"
                          % both(wa, wb))
        else:
            errors.append("E-NEAR differ by one vowel letter or h: %s"
                          % both(wa, wb))

    # --- By sound, from the readings in say.txt. ---
    sound_errors = 0
    if say is not None:
        for (a, b), d in sorted(sound_pairs(tokens_of).items()):
            pair = frozenset((a, b))
            if d <= SOUND_ERROR:
                sound_errors += 1
                if pair not in error_pairs:
                    error_pairs.add(pair)
                    errors.append("E-SOUND said almost the same: %s"
                                  % both(a, b))
            elif is_sound_warning(d, tokens_of[a], tokens_of[b]):
                warn("W-SOUND", a, b)
        for a, b in sorted(sound_prefix_pairs(tokens_of)):
            if frozenset((a, b)) not in error_pairs:
                warn("W-PREFIX", a, b)
        for a, b in sorted(sound_tail_pairs(tokens_of)):
            if frozenset((a, b)) not in error_pairs:
                warn("W-TAIL", a, b)
        for a, b in sorted(one_sound_pairs(tokens_of)):
            if frozenset((a, b)) not in error_pairs:
                warn("W-ONE", a, b)
        for a, b in sorted(added_sound_pairs(tokens_of)):
            if frozenset((a, b)) not in error_pairs:
                warn("W-ADD", a, b)
    for a, b in sorted(swapped_pairs(list(spelled))):
        pair = frozenset((spelled[a], spelled[b]))
        if pair in error_pairs:
            continue
        warn("W-SWAP", spelled[a], spelled[b])

    judged = 0
    open_pairs = 0
    by_code = defaultdict(int)
    for pair in sorted(pair_codes, key=lambda p: pair_note[p]):
        codes = pair_codes[pair]
        kept = pair in ear_ok
        for code in codes:
            by_code[code] += 1
        if kept:
            judged += 1
        else:
            open_pairs += 1
        warnings.append("%s %s%s" % (
            "+".join(codes), pair_note[pair],
            "  (judged by ear, kept)" if kept else ""))

    # A word that is two other list words said one after the other.
    joined = 0
    joined_judged = 0
    if tokens_of:
        key_of = {w: tokens_of[w] for w in tokens_of}
    else:
        key_of = {w: tuple(fold(w)) for w in words}
    word_by_key = {}
    for w, key in key_of.items():
        word_by_key.setdefault(key, w)
    for w in sorted(key_of, key=persian_key):
        key = key_of[w]
        for i in range(2, len(key) - 1):
            first = word_by_key.get(key[:i])
            second = word_by_key.get(key[i:])
            if first and second:
                kept = frozenset((w, first)) in ear_ok
                warnings.append("W-JOIN %s = %s + %s%s" % (
                    w, first, second,
                    "  (judged by ear, kept)" if kept else ""))
                joined += 1
                joined_judged += 1 if kept else 0

    # Facts that are not rules, for the reader.
    if words:
        lengths = defaultdict(int)
        for w in words:
            lengths[len(w)] += 1
        info.append("words: %d" % len(words))
        info.append("letters per word: " + ", ".join(
            "%d letters: %d" % (k, lengths[k]) for k in sorted(lengths)))
        prefixes = defaultdict(int)
        for w in words:
            prefixes[fold(w)[:3]] += 1
        alone = sum(1 for c in prefixes.values() if c == 1)
        info.append("first three letters (after folding): %d different "
                    "starts, %d words have a start no other word has, "
                    "largest group %d"
                    % (len(prefixes), alone, max(prefixes.values())))
        info.append("sorted in Persian alphabet order: %s"
                    % ("yes" if in_order else "no"))
    info.append("one letter apart in spelling and close by sound "
                "(E-CLOSE, E-NEAR): %d" % (counts["close"] + counts["near"]))
    info.append("one letter apart in spelling, not close by sound "
                "(allowed): %d clear consonants, %d said apart (W-LETTER)"
                % (counts["far"], counts["apart"]))
    if say is None:
        info.append("sound checks: skipped (no say.txt)")
    else:
        info.append("said almost the same (one step or less): %d"
                    % sound_errors)
    info.append("sound-alike warnings by kind: " + (", ".join(
        "%s %d" % (c, by_code[c]) for c in sorted(by_code)) or "none"))
    info.append("sound-alike pairs: %d (judged by ear and kept: %d, "
                "not judged yet: %d)" % (judged + open_pairs, judged,
                                         open_pairs))
    info.append("joined words (W-JOIN): %d (judged by ear and kept: %d)"
                % (joined, joined_judged))
    info.append("not checked by this script: second readings, second "
                "spellings, meaning. A person must read the list.")
    return errors, warnings, info

def main(argv):
    quiet = "--quiet" in argv
    args = [a for a in argv[1:] if not a.startswith("--")]
    here = os.path.dirname(os.path.abspath(__file__))
    # The list itself is the kept copy one folder up, the one the app embeds.
    default = os.path.join(os.path.dirname(here), "fa-2048.txt")
    path = args[0] if args else default
    with open(path, "rb") as fh:
        raw = fh.read()
    ear_ok = read_ear_ok(os.path.join(here, "ear-ok.txt"))
    pin = None
    pin_path = os.path.join(here, "fa-2048.sha256")
    if os.path.abspath(path) == default and os.path.exists(pin_path):
        with open(pin_path, encoding="ascii") as fh:
            pin = fh.read().split()[0].lower()
    say, say_problems = read_say(os.path.join(here, "say.txt"))
    errors, warnings, info = check_text(raw, ear_ok, pin, say)
    errors = ["E-SAY " + p for p in say_problems] + errors
    if not quiet:
        for line in warnings:
            print(line)
    for line in errors:
        print(line)
    print("file: %s" % path)
    print("pinned by hash: %s" % ("yes" if pin else "no (not frozen yet)"))
    for line in info:
        print(line)
    print("warnings: %d" % len(warnings))
    print("errors: %d" % len(errors))
    return 1 if errors else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
