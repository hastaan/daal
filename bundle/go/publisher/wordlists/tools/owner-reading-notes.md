# Words for the owner to weigh before approving the lists

A reviewer of wave 2 (a language model, not a person) read both whole
lists and found the words below. None of them is changed yet: the owner
decides at queue step 6, before the approved line goes into STATUS. With
the right key both phones show the same words, so none of these causes a
wrong "no" by itself. They make the check awkward, or make a forged key a
little easier to pass by ear, and they stay forever once approved.

To take a word off: Persian, add it to deny.txt with a reason, then
`python3 build.py --keep` and `python3 check.py`; English, add it to the fitting block of
DENY_BLOCKS in en-check.py and run `python3 en-check.py`. Then write the new pins and test
vectors (bundle/go/cmd/bundle-rs-fixtures) and copy the lists to
client-shell/tauri/bundle-rs/wordlists/. spare.txt holds only 12 Persian
spares, so a larger strike needs more spares first.

## Persian (fa-2048.txt)

Against RULES.md:

- Rule 11, words the app itself uses near the words: خانواده (in
  wiz.keys.line, right above the words), استفاده (pub.words.changed.line,
  trust.changed.title), دستگاه, قفل, وقت, روز.
- Rule 11, words used to call someone on the phone: مادر, پدر, برادر,
  خواهر, عمه, دختر, پسر, بچه, استاد, رفیق, دوست.
- Rule 6, two readings: هرم (a pyramid, or a blast of heat).
- Rule 10, words that sound like an answer during the check: هماهنگ, همتا,
  نظیر, مصنوعی, مجازی, خالص, سازگار, احتیاط, امانت, ضمانت, and the verbs of the
  trust screen's own sentences, شناختن and دانستن.
- Rule 8, used as insults: میمون, گوسفند, شغال, گوریل, گراز, بز, مارمولک (also
  the title of a banned film), عمه.
- Rule 11, heard as part of the talk: شنبه, صبح, ظهر, شب, روز, وقت, ساعت,
  ناگهان, مدام.
- Charged in Iran: مدافع, منتقد, ماهواره, مطیع, اطاعت, مجمع, مصلحت, گنبد, نزول.
- Awkward side by side in a family call: لب, آغوش, نوازش, عاشقانه, خوشگل.

Pairs the checks did not see or passed (keep one of each):

- A word and its broken plural: درس/دروس, جزیره/جزایر, مدرسه/مدارس,
  مرکز/مراکز, فصل/فصول, فایده/فواید, منظره/مناظر, عنصر/عناصر, مزرعه/مزارع,
  وسیله/وسایل, هدیه/هدایا, خرج/مخارج. The English list already forbids this.
- Same meaning twice: گذرنامه/پاسپورت, کهن/کهنه, خانواده/خانوار,
  توریست/جهانگرد/گردشگر, اتوبان/بزرگراه, بینی/دماغ, پزشک/طبیب, دنیا/جهان,
  قرمز/سرخ, and six words for a gift: هدیه, کادو, تحفه, پیشکش, ارمغان, سوغات.
- Closest by ear and on paper: جوجه/گوجه/کوچه (کوچه/گوجه is not in
  ear-ok.txt), لب/لپ, مزه/مژه, کالری/گالری, فلفل/فلافل, مدام/مداوم,
  تصور/تصویر, جماعت/جمعیت.
- Only dots apart on paper, never judged: تجاری/نجاری, ستاره/سیاره,
  کباب/کتاب, رنگ/ریگ, کبک/کیک. Keep both and list them in ear-ok.txt, or drop
  one.
- سکنه is a rare written word one dot from سکته (a stroke).

## English (en-2048.txt)

- Reads as "fake" during a check of whether a file is genuine: copycat,
  imitate, mimic.
- On the trust screen itself: choices (the button "Other choices").
- Words used to call someone on the phone: mother, father, brother, sister.
- Close for a second-language ear: walls/waltz (the check scores it 3.5
  and does not warn; it is not in en-ear-ok.txt as a pair), mother/brother,
  actor/actress, kite/kitty, plume/plumber, flora/flower, magic/magical,
  music/musical, radial/radiant/radiate.
- Same stem, not covered by the affix rule: singer/singing, dancer/dancing,
  surfer/surfing, jumper/jumping, glider/gliding, washer/washing.
- The plural forms question in STATUS also covers divers, saunas, marinas,
  butlers, tenants.
