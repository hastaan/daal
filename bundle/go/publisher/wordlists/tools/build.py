#!/usr/bin/env python3
"""Pick the 2048 check words from the themed candidate files.

Run:  python3 build.py            full pick; writes fa-2048.txt and spare.txt
      python3 build.py --keep     keep the present list where the rules still
                                  allow each word, and fill only the holes
      add --dry to either         prints the numbers, writes nothing

This is a helper for the draft stage. Once the owner has approved the list
and it has shipped, the list is frozen and this script must not be run.
check.py is the judge; this script only helps reach a clean list.

Every candidate has a place in line: first by tier (a "#tier N" line in a
theme file; tier 1 holds the most everyday words), then by file, then by
position in the file. "Earlier" below means earlier in that line.

Two kinds of clash between words (both come from check.py):
  hard   the pair would be an error (E-FOLD, E-CLOSE, E-NEAR, E-SOUND)
  soft   the pair would be a warning (W-SOUND, W-PREFIX, W-TAIL, W-ONE,
         W-ADD, W-SWAP) and no reader has cleared it in ear-ok.txt

How it picks:
  1. Read every word in themes/*.txt (lines starting with # are notes).
  2. Drop words listed in deny.txt (each has a reason there).
  3. Drop words that break a mechanical rule (letters, length, spelling)
     and words that have no reading in say.txt.
  4. Find every clash between two candidates (see above).
  5. Walk the line once. A word is kept when it has no hard clash with a
     kept word and its word family is not full (see CAPS). So of two words
     that clash, the more everyday one stays.
  6. If more than 2048 words are kept, take words out: first those with a
     soft clash, from the least everyday tier up; then from the end of the
     line. Sort the result in Persian alphabet order.
spare.txt gets the words left over that clash with nothing in the list.
Most of them are held back only because their word family is full (CAPS).

With --keep, step 5 starts from the present list instead of from nothing.
A present word stays unless it is now denied, breaks a rule, or has a hard
clash with a present word that is earlier in the line. The holes are filled
with words that have no soft clash first. Use --keep after a small strike,
so the rest of the list does not move.
"""

import glob
import os
import sys
from collections import defaultdict

import check

HERE = os.path.dirname(os.path.abspath(__file__))
TARGET = check.EXPECTED_LINES

# Word families. Many words that start or end alike give a listener less to
# hold on to, so each family has a cap. "start" and "end" look at the folded
# word. Caps apply to words that are added, not to words kept by --keep.
CAPS = [
    ("start", "سر", 29),
    ("start", "نو", 18),
    ("start", "گل", 14),
    ("start", "دل", 11),
    ("start", "هم", 14),
    ("start", "اب", 24),
    ("start", "کار", 14),
    ("start", "دست", 8),
    ("end", "نده", 16),
    ("end", "چه", 14),
    ("end", "گاه", 16),
    ("end", "کار", 16),
]
# No more than this many words may share their first three folded letters.
START3_CAP = 16


def families(key):
    """Return the names of the capped families a folded word belongs to."""
    out = []
    for kind, part, _ in CAPS:
        if kind == "start" and key.startswith(part) and len(key) > len(part):
            out.append((kind, part))
        if kind == "end" and key.endswith(part) and len(key) > len(part):
            out.append((kind, part))
    # Arabic nouns of the shape "ta..i." (tabdil, tahvil, tamrin).
    if len(key) == 5 and key[0] == "ت" and key[3] == "ی":
        out.append(("shape", "tafil"))
    # Arabic nouns of the shape ".a.a.at" (maharat, nezafat).
    if len(key) == 5 and key[2] == "ا" and key[4] == "ت":
        out.append(("shape", "faalat"))
    # Arabic plurals and nouns written "a..a." (amvaj, ashkhas, anbar).
    if len(key) == 5 and key[0] == "ا" and key[3] == "ا":
        out.append(("shape", "afal"))
    # Long plurals in "-at" (sabzijat, tatilat).
    if len(key) >= 6 and key.endswith("ات"):
        out.append(("shape", "plural-at"))
    # Doubled-sound words (zamzame, hamhame, sorsore).
    if len(key) >= 5 and key[0:2] == key[2:4] and key[0] != key[1] \
            and key[0] != "ا":
        out.append(("shape", "doubled"))
    out.append(("start3", key[:3]))
    return out


CAP_OF = {(kind, part): cap for kind, part, cap in CAPS}
# The second reader asked for fewer "ta..i." words and fewer "sar-" words.
# These two caps now sit at what the list holds, so no more come in.
CAP_OF[("shape", "tafil")] = 24
CAP_OF[("shape", "faalat")] = 25
CAP_OF[("shape", "doubled")] = 9
CAP_OF[("shape", "afal")] = 46
CAP_OF[("shape", "plural-at")] = 30


def cap_for(family):
    if family[0] == "start3":
        return START3_CAP
    return CAP_OF[family]


def read_words(path):
    """Yield (tier, word) for every word in a theme file."""
    tier = 1
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            if line.startswith("#tier"):
                tier = int(line.split()[1])
                continue
            line = line.split("#", 1)[0]
            for word in line.split():
                yield tier, word


def read_deny(path):
    deny = {}
    if not os.path.exists(path):
        return deny
    with open(path, encoding="utf-8") as fh:
        for line in fh:
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            word, _, reason = line.partition(" ")
            deny[word] = reason.strip()
    return deny


def load_pool():
    """Return (words in line order, tier of each word, rejected, denied)."""
    deny = read_deny(os.path.join(HERE, "deny.txt"))
    found = []
    seen = set()
    rejected = []
    denied = 0
    paths = sorted(glob.glob(os.path.join(HERE, "themes", "*.txt")))
    for file_index, path in enumerate(paths):
        for position, (tier, w) in enumerate(read_words(path)):
            if w in seen:
                continue
            seen.add(w)
            if w in deny:
                denied += 1
                continue
            bad = [c for c in w if ord(c) not in check.ALLOWED]
            if bad:
                rejected.append((w, "letters: " + ", ".join(
                    check.describe_char(c) for c in bad)))
                continue
            if not (check.MIN_LEN <= len(w) <= check.MAX_LEN):
                rejected.append((w, "length %d" % len(w)))
                continue
            why = check.two_spellings(w)
            if why:
                rejected.append((w, why))
                continue
            found.append(((tier, file_index, position), w))
    found.sort()
    tier_of = {w: place[0] for place, w in found}
    return [w for _, w in found], tier_of, rejected, denied


def find_clashes(words, say, ear_ok):
    """Return (hard, soft): dicts word -> set of words it clashes with."""
    hard = defaultdict(set)
    soft = defaultdict(set)
    tokens_of = {w: check.say_tokens(say[w]) for w in words}

    def clash(table, a, b):
        table[a].add(b)
        table[b].add(a)

    def soft_clash(a, b):
        if frozenset((a, b)) not in ear_ok:
            clash(soft, a, b)

    def by_reading(a, b):
        """A spelling clash is hard unless the readings are clearly apart
        (check.py reports that case as W-LETTER)."""
        d = check.sound_distance(tokens_of[a], tokens_of[b])
        if d > check.SOUND_ERROR:
            soft_clash(a, b)
        else:
            clash(hard, a, b)

    # By spelling.
    by_fold = defaultdict(list)
    for w in words:
        by_fold[check.fold(w)].append(w)
    for group in by_fold.values():
        for x in range(len(group)):
            for y in range(x + 1, len(group)):
                by_reading(group[x], group[y])
    folds = list(by_fold)
    for a, b in check.near_pairs(folds):
        if check.one_apart(a, b) != "far":
            for wa in by_fold[a]:
                for wb in by_fold[b]:
                    by_reading(wa, wb)
    for a, b in check.swapped_pairs(folds):
        for wa in by_fold[a]:
            for wb in by_fold[b]:
                soft_clash(wa, wb)
    # By sound.
    for (wa, wb), d in check.sound_pairs(tokens_of).items():
        if d <= check.SOUND_ERROR:
            clash(hard, wa, wb)
        elif check.is_sound_warning(d, tokens_of[wa], tokens_of[wb]):
            soft_clash(wa, wb)
    for finder in (check.sound_prefix_pairs, check.sound_tail_pairs,
                   check.one_sound_pairs, check.added_sound_pairs):
        for wa, wb in finder(tokens_of):
            soft_clash(wa, wb)
    for w in words:
        soft[w] -= hard[w]
    return hard, soft


def main(argv):
    dry = "--dry" in argv
    keep_mode = "--keep" in argv
    # The kept list one folder up, the one the app embeds. Use --dry to look
    # without writing: the tests pin its SHA-256, and STATUS says when it
    # may no longer change.
    list_path = os.path.join(os.path.dirname(HERE), "fa-2048.txt")
    candidates, tier_of, rejected, denied = load_pool()
    say, say_problems = check.read_say(os.path.join(HERE, "say.txt"))
    for problem in say_problems:
        print("  " + problem)
    unread = [w for w in candidates if w not in say]
    line = [w for w in candidates if w in say]
    rank = {w: i for i, w in enumerate(line)}
    ear_ok = check.read_ear_ok(os.path.join(HERE, "ear-ok.txt"))
    hard, soft = find_clashes(line, say, ear_ok)

    kept = set()
    family_count = defaultdict(int)

    def take(w):
        kept.add(w)
        for fam in families(check.fold(w)):
            family_count[fam] += 1

    old_words = []
    if os.path.exists(list_path):
        with open(list_path, encoding="utf-8") as fh:
            old_words = fh.read().split()
    stayed = 0
    if keep_mode:
        for w in sorted((w for w in set(old_words) if w in rank),
                        key=rank.get):
            if not (hard[w] & kept):
                take(w)
        stayed = len(kept)

    # Step 5: walk the line once.
    capped_out = set()
    for w in line:
        if len(kept) >= TARGET and keep_mode:
            break
        if w in kept or (hard[w] & kept):
            continue
        if keep_mode and (soft[w] & kept):
            continue   # fill holes with clean words first
        if any(family_count[fam] >= cap_for(fam)
               for fam in families(check.fold(w))):
            capped_out.add(w)
            continue
        take(w)
    if keep_mode and len(kept) < TARGET:
        for w in line:
            if len(kept) >= TARGET:
                break
            if w in kept or (hard[w] & kept):
                continue
            if any(family_count[fam] >= cap_for(fam)
                   for fam in families(check.fold(w))):
                capped_out.add(w)
                continue
            take(w)
    walked = len(kept)

    # Step 6: too many words.
    trimmed = []
    while len(kept) > TARGET:
        def cost(w):
            n = len(soft[w] & kept)
            return (1 if n else 0, tier_of[w], n, rank[w])
        worst = max(kept, key=cost)
        kept.discard(worst)
        trimmed.append(worst)

    final = sorted(kept, key=check.persian_key)
    soft_left = sum(len(soft[w] & kept) for w in kept) // 2
    spare = [w for w in line
             if w not in kept and not ((hard[w] | soft[w]) & kept)]

    print("candidates read: %d (denied %d, rejected %d)"
          % (len(candidates), denied, len(rejected)))
    for w, why in rejected:
        print("  rejected %s: %s" % (w, why))
    print("left out for want of a reading in say.txt: %d %s"
          % (len(unread), " ".join(unread[:40])))
    if keep_mode:
        print("kept from the present list: %d of %d"
              % (stayed, len(old_words)))
    tiers = defaultdict(int)
    for w in kept:
        tiers[tier_of[w]] += 1
    print("final words: %d (%s)" % (len(final), ", ".join(
        "tier %d: %d" % (t, tiers[t]) for t in sorted(tiers))))
    print("kept by walking the line: %d, then trimmed: %d"
          % (walked, len(trimmed)))
    print("soft clashes left for a reader to judge by ear: %d" % soft_left)
    print("left out because a word family was full: %d"
          % len(capped_out - kept))
    print("spare words (clash with nothing): %d" % len(spare))
    old_set = set(old_words)
    final_set = set(final)
    came = [w for w in final if w not in old_set]
    went = [w for w in old_words if w not in final_set]
    print("came in: %d, went out: %d" % (len(came), len(went)))
    if "--diff" in argv:
        print("CAME IN: " + " ".join(came))
        print("WENT OUT: " + " ".join(went))
    if len(final) < TARGET:
        print("NOT ENOUGH WORDS: need %d more" % (TARGET - len(final)))
    if dry:
        return 0
    with open(list_path, "w", encoding="utf-8") as fh:
        for w in final:
            fh.write(w + "\n")
    with open(os.path.join(HERE, "spare.txt"), "w", encoding="utf-8") as fh:
        for w in spare:
            fh.write(w + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv))
