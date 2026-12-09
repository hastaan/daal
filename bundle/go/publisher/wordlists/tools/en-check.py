#!/usr/bin/env python3
"""Check the English check-word list (en-2048.txt).

Run:  python3 en-check.py [path-to-list] [--quiet] [--no-dict]

Standard library only. Exit code 0 means no errors (warnings may remain).
Exit code 1 means at least one error. The rules follow RULES.md, which was
written for the Persian list. This script is the English counterpart of
check.py and does not change or replace it.

What the list is for: Daal shows four "check words" for a publisher's key.
Each word is one of 2048, so each word carries 11 bits. Line 1 of the list
is word number 0. Two people compare the four words by eye or on the phone,
so no two words may sound alike, and no word may read as part of the talk.

English spelling does not show how a word is said ("ship" and "sheep" are
two letters apart but one sound apart). So this script checks two ways. By
spelling: letters added, dropped, changed or swapped. By sound: from the
readings at the end of this file, one reading for every list word. The
readings were made by a speech program (espeak-ng, American voice) and then
rewritten in plain letters. No person has said the words aloud. The script
also folds each reading the British way (an "r" that is not followed by a
vowel is not said) and takes the closer of the two results.

Errors (the list must not ship with any):
  E-LINES   not exactly 2048 lines, a blank line, stray spaces, a missing
            final newline, a byte-order mark or Windows line ends
  E-CHAR    a character outside the small letters a to z
  E-LEN     a word shorter than 3 or longer than 7 letters
  E-DUP     the same word twice
  E-ORDER   the list is not in alphabetical order
  E-PIN     the list does not match the hash in en-2048.sha256 (the pin
            file exists only after the freeze)
  E-DICT    a word that /usr/share/dict/american-english or
            /usr/share/dict/british-english does not hold as a plain small
            letter word (so American and British spellers write it the
            same way, and it is not only a name). Also raised when one of
            the two files is missing; --no-dict skips the check and says so
  E-DENY    a word that was struck by hand, with the reason. The struck
            words are in DENY below: instructions and answers, numbers,
            dates, words the app uses, rude, sad, violent or political
            words, names, words that read as Persian, words written two
            ways (a hyphen, two words, two spellings), and so on
  E-VARIANT a word that American and British spellers write differently
  E-TWOWAY  a word that is read two ways with two meanings ("lead"), or
            that American and British speakers say very differently
            ("glacier", "lasso")
  E-AFFIX   two words that differ only by a final s, es, d, ed or ing
  E-SAY     a list word with no reading at the end of this file, or a
            broken reading
  E-SOUND   two words whose readings are one step apart or less. One step
            is one sound changed to a sound that a bad phone line or a
            second-language ear mixes up with it, one changed vowel, or one
            weak sound added or dropped

Warnings (each is listed and counted). A pair that has been judged and
kept is written in en-ear-ok.txt and is then counted apart, so new pairs
stand out:
  W-EDIT    two words one letter apart in spelling (a letter changed,
            added or dropped) whose readings are not one step apart
  W-SWAP    the same letters with two neighbours swapped
  W-STEM    one word is the other plus er, or, ly, y, en, est or ness
  W-SOUND   two readings one and a half steps apart, or two steps apart
            in words of five sounds or more
  W-ONE     two readings of the same length that differ in one sound
            only, and the two sounds are not a mix-up pair (rhymes)
  W-ADD     one reading is the other with one clear sound more inside
  W-PREFIX  one reading is the start of the other and one to three sounds
            follow (a cut-off line turns the long word into the short one)
  W-TAIL    one reading is the end of the other and one to four sounds
            come before it (a clipped start leaves the short word)
  W-JOIN    a word that sounds like two other list words said one after
            the other
  W-NAME    a word that a dictionary also holds with a capital letter, so
            it is also a name. Judged one by one; a kept word is written
            in en-ear-ok.txt on a line of its own
"""

import hashlib
import os
import sys
from collections import defaultdict

EXPECTED_LINES = 2048
MIN_LEN = 3
MAX_LEN = 7
LETTERS = set("abcdefghijklmnopqrstuvwxyz")
DICT_FILES = ("/usr/share/dict/american-english",
              "/usr/share/dict/british-english")


# ---------------------------------------------------------------------------
# Words struck by hand. Each block is one reason. A word may be longer than
# seven letters or missing from the dictionaries; it is here so that nobody
# adds it later. Add a word to the block that fits, never remove one without
# the owner's yes.
# ---------------------------------------------------------------------------

DENY_BLOCKS = [
    ("reads as an instruction or an answer during the check", """
    start stop end begin began finish back correct same differ real true
    false fake trust good bad thanks hello new look yes yeah yep nope okay
    fine sure maybe listen hear heard say said tell told read spell match
    equal agree done ready next again repeat wrong right change error wait
    hold check verify confirm accept reject refuse approve deny allow cancel
    proceed come here there answer ask asked reply respond call called ring
    dial speak spoke talk mean meant safe unsafe secure danger careful
    beware warning warn alert notice problem trouble issue mistake fault
    fail failed failure success pass passed valid invalid legal illegal
    secret hidden hide private public open opened close closed shut lock
    locked unlock block blocked ban banned forbid delete remove erase clear
    reset restart refresh reload retry try tried test tested proof prove
    proved sign signed exact similar certain unknown known nothing never
    always nobody someone anyone anybody none other another either neither
    enough almost perhaps please sorry pardon excuse welcome goodbye bye
    cheers greet hey hurry quick quickly slow slowly faster slower loud
    louder quiet quieter silent silence pause resume skip leave stay run
    ran move moved escape flee exit enter follow watch attend attention
    know knew guess think thought believe doubt remember forget forgot
    explain decide choose chose pick select continue keep kept give gave
    take took taken bring brought send sent get got put use used make made
    let need want wish hope help hint clue reason result report inform
    advise advice order command demand request require urge insist promise
    swear pledge admit argue object question doubt reveal expose detect
    discover find found lose lost search seek hunt chase track trace
    follow warn obey comply permit forbid grant final ending finale
    perfect proper precise better best worse worst easy hard simple
    possible certain obvious normal usual strange odd weird suspect
    identify identity genuine honest truth lie lying liar cheat trick
    betray rumor gossip whisper shout yell scream cry call recall
    speaker listener hearing saying meaning fast pull lookout urgent return
    remind delay locate observe fact plan quit drop add thank actual truly
    barely easily hardly nearly simply fully partly highly widely rarely
    likely kindly ought own mere prior former further overall least extra
    entire various unlike bigger place point sort sound voice speech mind
    caution meet busy cool avoid ignore join ditto hurrah howdy presto onward
    replay already absent bingo yield action alike aloud await softly
    calmly volume hooray
    win
    super
    aim awesome""" ),
    ("a helper word or a filler, heard as part of a sentence", """
    the and but for nor yet not are was were been being have has had does
    did can may might must shall will would could should about after
    against along among around because before during except from into like
    off onto out since through until upon with within without also just
    only very too more most much many few some any all each such than then
    them they their these those thus well still even ever often once twice
    soon rather quite really actually anyway however therefore else
    instead while whether though although unless whose whom your yours
    mine ours his her hers its our you she him myself itself thing things
    stuff something anything everything somewhere anywhere everywhere
    this that what which who when where why how every both able become
    became seem seems happen indeed anyhow somehow whatever whenever
    wherever whoever""" ),
    ("a number word, or a word for counting", """
    zero one two three four five six seven eight nine ten eleven twelve
    dozen twenty thirty forty fifty sixty seventy eighty ninety hundred
    thousand million billion first second third fourth fifth single double
    triple twin twins pair couple half quarter number digit count amount
    total sum plus minus percent several nil null trio duo duet quartet
    decade century odd even multiple score tally
    ratio
    age""" ),
    ("a word for a day, a date or a time of day", """
    today tonight tomorrow yesterday now soon later early late morning
    evening night noon midnight midday dawn dusk sunrise sunset daylight
    twilight day week month year hour minute moment date daily weekly
    monthly yearly annual weekend weekday time oclock deadline schedule
    calendar birthday anytime sundown sunup""" ),
    ("a word about text or spelling", """
    word letter sentence comma space dot period dash capital text line
    page paragraph phrase verb noun vowel syllable alphabet accent hyphen
    colon bracket quote slash symbol character type typed print title
    label caption script font bold italic grammar spelling initial alpha
    beta gamma delta sigma theta omega zeta iota lambda homonym""" ),
    ("a word for where something is", """
    up down under over above below beside between behind beyond middle
    center centre near far left right top bottom front inside outside
    inner outer upper lower north south east west northern southern
    eastern western forward backward toward away side ahead rear central
    aside apart nearby distant remote indoor outdoor upstairs high low
    across opposite upside uphill midway upright upward aloft amid""" ),
    ("a word used to call someone on the phone", """
    mom mum mommy mummy mama dad daddy papa sir madam miss mister lady
    dear darling sweetie buddy pal mate bro sis grandma grandpa granny
    nana baba boss chief guys folks kid kids boy girl man men woman women
    guy baby babe fellow uncle aunt auntie stepmom stepdad""" ),
    ("a word the app itself uses", """
    relay file address key phone name names people network way person
    connect route note notes account company access copy device code
    build family pin list bundle version link update step save screen
    session scan engine setup script traffic export import camera switch
    source share domain web system repair message cloud panel history
    tunnel health bulk release mobile zone value path field bridge 
    region token signal service mesh memory wizard vault theme
    lantern shield host hub client broker banner bucket card log net
    app setting settings subscribe channel free show create backup
    restore paste password pack server mirror button tap click swipe
    menu publish online offline internet website browser download upload
    install data proxy filter standby profile user login logout email
    mail inbox cable router modem wifi laptop tablet
    keyboard monitor printer scanner software program reboot icon cursor
    pixel text chat post forward sender carrier provider operator admin
    report status notice renew expire rebuild recover rescue wipe panic
    protect cover front frame replace upgrade display enable edit home
    work chapter running prompt reopen undo unzip unpack info hotkey
    surname webcast webinar bypass virtual scroll renewal
    old fresh empty carry hand kind small little storage learn friend reserve current class capable outcome auto usable unusual folder archive member remain direct limit recent review attach visible include avatar option
    entry saver active format custom area
    group
    packet feature player""" ),
    ("violent, frightening or sad, or a word for crime, illness or death", """
    bomb kill police arrest spy gun war weapon knife sword blade dagger
    spear arrow bow shield armor armour cannon rifle pistol bullet missile
    rocket drone tank grenade mine trigger shoot shot shooting stab cut
    hit beat punch slap kick strike smash crush choke strangle hang hung
    whip lash torture execute behead army navy soldier troop troops
    militia marine warrior fighter sniper guard guards patrol 
    general major colonel sergeant officer agent cop sheriff detective
    marshal commando prison jail cell cage court judge jury trial
    verdict guilty crime criminal thief theft steal stole rob robber
    burglar bandit pirate gang mafia murder dead death die died dying
    grave tomb coffin funeral corpse ghost skull skeleton blood bleed
    wound hurt pain ache sick ill disease virus cancer fever cough plague
    poison toxic venom drug pill hospital ambulance surgeon surgery
    clinic injury injure broken break crack destroy ruin fire flame blaze
    burn smoke explode blast crash wreck collapse flood storm quake
    hurricane tornado cyclone typhoon tsunami disaster drought famine
    avalanche volcano lava fear afraid scared scary terror horror panic
    risk threat attack fight battle combat enemy rival hate angry anger
    rage fury mad cruel evil devil demon hell monster witch vampire
    zombie curse doom weep tears tear sob sad grief sorrow lonely alone
    poor poverty hungry hunger starve beg beggar homeless orphan widow
    slave victim hostage refugee exile trap trapped missing kidnap
    suffer misery damage harm fail lose loser trash garbage rubbish junk
    waste dirt dirty filth ugly stupid idiot fool dumb crazy insane lazy
    fat riot siege raid ambush invade conquer defeat surrender revenge
    hostile brutal savage wild fierce violent victim abuse assault
    accuse blame shame guilt regret worry anxious nervous upset stress
    tired weak pale lame blind deaf mute cripple limp scar bruise rash
    itch vomit nausea dizzy faint coma numb sore swollen tumor ulcer
    germ infect asthma allergy diabetes stroke fracture bandage crutch
    needle syringe vaccine dose medicine remedy cure heal therapy
    patient hazard deadly fatal lethal mortal morgue cemetery mourn
    bury burial ashes wreath casket hearse tragic tragedy crisis
    emergency alarm siren rescue wreckage debris rubble ruins slaughter
    butcher massacre hunt hunter prey predator claw fang sting bite
    shark vulture hyena jackal scorpion spider snake cobra viper python
    wasp hornet rat rats worm louse lice leech pest vermin cockroach bug
    axe hatchet scythe sickle saw noose whip cage
    shackle handcuff baton club mace dart darts archery fencing boxing
    wrestle wrestling judo karate duel target sniper scope shell
    fuse blast arson nuclear atomic uranium
    radiation chemical explosive dynamite crane noose gallows scaffold nasty painful harmful shock symptom mental
    wicked uneasy unfair unable jealous awful boring bother annoy quarrel
    oppose resist defend retreat submit survive scarce severe confuse
    concern abandon absurd acid addict alien anxiety armed awkward bleak
    burden chronic decline defy denial despair dismiss divorce drastic
    enforce enlist erode erupt exclude fatigue frown gasp glare gloom
    harsh illness impose inflict inject inmate isolate lawsuit neglect
    obscure penalty sadness scare shove slam spike swarm topple unaware
    uncover unhappy unveil useless vague vanish vicious void warfare body
    razor stalk fist smear tanker mortar scalpel urn bail tactic veteran
    victory force charge capture launch medic divert stash locust mildew
    decoy bluff cadet turret embryo naive foray hemlock nitrate spite
    weary wrath grunt rattler triad microbe
    ninja tomcat twinge matador
    chopper throb woozy wrangle ranger
    plea sunburn
    wince prowl spoof
    shingle""" ),
    ("rude or sexual, or a body word that is not for a family call", """
    sex sexy naked nude kiss lover lust breast nipple bosom butt bum
    bottom thigh hip belly navel groin crotch tongue lip lips flesh
    bra panties underwear bikini lingerie condom virgin erotic porn
    damn crap piss poop fart burp belch puke snot spit sweat pee
    toilet urine bowel bladder womb sperm ovary penis vagina anus rectum
    bastard bitch whore slut fanny bloody bugger shag knob cock dick
    prick ass arse hooker stripper mistress affair pregnant diaper
    nappy armpit dandruff pimple wart corpse breed mate mating bust
    chest waist rump loin strip tease flirt seduce horny kinky gay
    queer fag dyke tranny pansy fairy screw lick hoe sod tights darn
    romance desire envy nymph chubby frisky latex
    unisex spunky spurt tart puck manhole shorts
    hump bulge curvy""" ),
    ("alcohol, drugs, smoking, gambling or pork", """
    wine beer vodka whisky whiskey rum gin brandy cocktail liquor drunk
    tavern pub bar brewery winery cider champagne booze alcohol ale
    lager sherry tequila cognac brew brewer barman bartender saloon
    cigar cigarette tobacco pipe opium heroin cocaine weed hash
    cannabis marijuana joint casino bet gamble poker dice lottery
    jackpot roulette wager pork bacon ham pig pigs piglet hog swine
    boar lard hemp malt sedate lithium menthol uncork
    heroine pint
    stout
    eggnog cabaret
    mimosa""" ),
    ("used as an insult for a person", """
    dog dogs donkey mule cow ox bull ape baboon pig
    snake rat worm turkey goose cuckoo dodo sloth
    weasel skunk toad vegetable nut nuts clown
    puppet dummy baby witch hag dwarf midget troll peasant
    servant maid slave
    tubby""" ),
    ("religion", """
    god gods lord allah prophet imam mullah priest monk nun pope bishop
    cardinal saint angel heaven holy sacred pray prayer worship church
    mosque temple shrine chapel cathedral abbey synagogue monastery
    cloister bible koran quran gospel hymn psalm faith sin soul spirit
    halo cross crescent pilgrim sermon ritual altar christmas easter
    carol kosher halal haram hijab veil turban cloak chador rabbi
    minister pastor vicar parish clergy convent mecca mufti fatwa sheikh
    emir sultan caliph harem jihad martyr infidel pagan heathen heretic
    idol icon blessing bless blessed divine miracle paradise eden
    creed sect cult zen karma yoga guru mantra nirvana buddha lama
    fasting sabbath baptism baptize rosary incense 
    pulpit steeple minaret prophet apostle disciple preach
    preacher mission crusade templar zealot devout pious chalice chant
    verse mystic mass belief goddess zodiac relic revival purify
    totem
    omen""" ),
    ("politics, the state, borders, money or the security world", """
    king queen prince princess emperor empire royal crown throne kingdom
    monarch shah regent duke duchess baron count earl knight
    noble lord president senator mayor governor leader ruler regime
    state nation country government congress parliament senate council
    party vote voter election ballot campaign protest rebel revolt
    revolution march rally reform freedom liberty justice rights law
    flag banner slogan anthem citizen civil union federal republic
    democracy tyrant dictator censor censorship border frontier embassy
    consul passport visa customs checkpoint barracks bunker camp base
    fort fortress citadel bastion rampart moat dungeon money cash
    dollar pay paid price cost tax fee fine debt loan
    rent salary wage profit budget purse fortune
    rich wealth wealthy trade stock invest finance economy
    sanction embargo boycott treaty truce peace ally alliance colony
    native tribe tribal race racial ethnic minority gender feminist
    liberal radical activist militant partisan patriot traitor treason
    exile asylum migrant smuggle smuggler bribe corrupt scandal
    propaganda press media news journalist reporter editor headline
    agent agency bureau secret cipher code decode encrypt signal radar
    satellite antenna surveillance tracker bug wiretap informer witness
    suspect evidence document permit license licence warrant summons
    decree mandate ministry minister deputy delegate envoy diplomat
    spokesman chairman committee commission tribunal supreme authority
    official power control command occupy occupation resistance
    opposition movement uprising strike picket boycott petition
    manifesto doctrine ideology regime crackdown curfew martial pentagon uniform salute mole plot forge outpost
    elite nominee rule civic census county govern escort elect appoint
    foreign glory audit asset fiscal credit payment deliver deposit
    receive donate depart arrive arrival neutron nucleus proton atom
    reactor isotope enrich abroad green declare extreme unite virtue
    javelin placard settler purity zealous masonry enact endorse uphold
    female gulf axis critic chamber probe roundup runoff unity worker
    hashtag turnout scout shelter vow
    empower dignity heroism midterm orient gather soapbox moral unify dialect
    toll sector
    realm""" ),
    ("a name of a person, a place, a people or a brand", """
    china turkey guinea chile java japan morocco panama cologne
    cashmere damask jersey oxford bermuda gypsy yankee dutch swede
    brazil roman gothic pacific arctic atlantic olympic martin robin
    jay rose iris grace faith
    hope joy dawn april may june august mark bill jack frank will pat
    sue bob don ray art guy dale glen heath ruby 
    amber jade basil rosemary sage holly 
    heather laurel victor miles earl dean
    mason pierce chase lance drew rich norm chuck hank herb stew phil
    tony bobby jimmy johnny teddy barbie randy 
    buddy destiny charity chastity
    prudence patience constance felicity mercy angel carol holly
    jeep frisbee thermos velcro kleenex xerox jacuzzi hoover biro jello
    popsicle coke teflon lycra google twitter tweet yahoo zoom android
    amazon tesla nike puma mustang jaguar cadillac chevy ford lincoln
    madison jordan georgia virginia carolina dakota montana nevada
    florida india africa asia europe america persia persian arab
    arabic kurd turk afghan indian french german english british
    russian chinese japanese spanish italian greek latin hebrew jew
    jewish muslim christian hindu sunni shia aryan gypsy eskimo
    hamburger frankfurter cheddar swiss danish bologna champagne
    marathon waterloo mecca eden babel bedlam atlas titan mercury
    venus mars jupiter saturn neptune pluto orion apollo cupid
    hercules odyssey trojan spartan lesbian platonic ottoman nestle
    oracle
    musk maxim vogue slinky phoenix bronco wigwam""" ),
    ("used mainly in America or mainly in Britain", """
    faucet sidewalk diaper nappy lorry petrol gasoline flashlight
    sneaker sneakers pants rubber spanner ladybug ladybird crisps
    fries cilantro arugula zucchini eggplant aubergine courgette
    railroad freeway motorway crosswalk overpass flyover restroom
    drugstore cooker 
    chips 
    
    
    postbox postman mailman lineup pram stroller
    crib cot pacifier popsicle lolly jello 
    waistcoat suspenders braces slacks
    nightgown 
    carpark takeout takeaway
    scallion shallot rutabaga swede beetroot beet oatmeal porridge
    molasses treacle granola muesli worktop 
    settee spigot realtor solicitor barrister
    druggist semester freshman sophomore 
    headmaster
    nippy sledge snicker spandex infield tossup bobsled pickaxe hotcake""" ),
    ("reads or sounds like a Persian word, or sounds like a struck word", """
    man bad door sag barf bar band tar sang rang gap mast past dust pool
    sham dam dad did bid tab sad bang tan ran bam sir ash ham jam lab
    nan nun noon par pass rig rod see sea seem seen she soot
    sue tag top toot yak dig deer din dean dud bash bee
    bin boo boom but bud chap char chin far fall feel fill gel
    her hush kin mar moo more nil push rob sell 
    sit tea tee tip tut dim ban bat bay beet bit
    bore born cur dash dish eel ill barge gaze bale dare jade lane kale
    male tale tape tube dune rude sale pare pair pear dane tone
    bare gale sine hale hail toe tow dew due row roe doe dough key
    quay pea pee cue jay kay why owe eye aye ewe yew sunny curd aloe
    hollow halo angle agenda cocoon raccoon tycoon couscous discus
    crocus abacus reed dual duel jewel parse lure even gull
    gill bar are our hour heir air err ore oar awe pause
    berry dye knight write rite wright weight whole hole knot knows
    nose pray prey weak piece plain steal steel meet meat tale
    waist wood would won son ate some none bred
    blew cent scent heel here deer bored coarse course fair
    fare for fore haul him idle lone loan main mane missed 
    pale pail peek pole poll rein reign right role root
    sew sow sight site sole stare stake tied toad
    vain vein vane wade wail ware wear wine whine yoke yolk
    serial sealing kernel links lynx meddle 
    mettle miner minor naval peddle profit plumb seam cede
    slay sleigh tacks tern turn thyme warn worn witch
    lessen patients mourning days daze flee flea flew flu
    grate great groan grown guessed hare hay heard herd
    hire higher knead knew lead led made maid mail morning one
    pact packed rap read ring wring rode rowed suite
    their there threw through thrown throne to too two wait way weigh
    which wore your meat borrow burrow salami solemn alley polo matter
    doctor sheet gas muslin
    dark fan elm cord limo roomy arm foot bus tub dull coffee raw coal gear toy cheese jar hedge sari aria
    seed
    alter
    cheesy
    cymbal symbol
    suit""" ),
    ("hard to say or to spell for someone who learned English later", """
    yacht choir queue quay isle aisle iron cocoa tongue
    bouquet ballet beret chalet depot receipt subtle debt doubt calf
    yolk colonel thistle dough sleigh sword psalm gnome gnat knead
    wrestle debris rhythm rhyme myrrh sixth clothes months squirrel
    rural mirror brewery jewelry jewellery february wednesday
    choir chaos chord chorus scheme chasm chrome ache
    lasagna gnocchi cuisine circuit surgeon dungeon
    luncheon sergeant lieutenant bourgeois chauffeur silhouette
    rendezvous pneumonia asthma isthmus thorough though through tough
    trough bough plough cough hiccup drought draught laughter
    daughter slaughter naughty caught taught brought fought sought
    height freight eighth twelfth length strength breadth width
    worcester leicester thames viscount hors foyer plaid quiche duvet
    toupee dahlia
    cellist sequoia mauve""" ),
    # The blocks below were added by the second reader of the list. Each
    # word was on the first list and was taken off for the reason given.
    ("reads as an instruction or an answer during the check", """
    absence affect compare discuss echo examine recap refrain serious
    succeed suppose view willing attempt cutout sincere replica"""),
    ("a number word, or a word for counting", """
    counter decimal integer octet"""),
    ("a word for a day, a date or a time of day", """
    daytime bedtime teatime sundae"""),
    ("a word the app itself uses", """
    helper helpful rotate random pretend input output sandbox eraser
    opener preset keyhole keynote notepad padlock pinhole stable"""),
    ("violent, frightening or sad, or a word for crime, illness or death", """
    hacksaw kneecap dosage nurse flytrap violet hostel"""),
    ("rude or sexual, or a body word that is not for a family call", """
    cockpit teabag pianist shaft ebony rubdown"""),
    ("alcohol, drugs, smoking, gambling or pork", """
    poppy blunt"""),
    ("religion", """
    satin haven"""),
    ("a name of a person, a place, a people or a brand", """
    trumpet hummus coyote copilot earnest"""),
    ("reads or sounds like a Persian word, or sounds like a struck word", """
    ant cheer endless ensure essay excess hanger haste hem pleased
    realism surreal reel writer newt kelp pointed pointy tricky trickle
    stopper nonstop droplet dewdrop gumdrop oddity earshot ringlet
    takeoff showy reuse"""),
    ("hard to say or to spell for someone who learned English later", """
    coax genre locale memoir moisten skiing skier sorbet theorem whoosh
    facade decor mocha"""),
    ("written two ways (two spellings, a hyphen, or two words)", """
    bandana bluejay grownup kebab kickoff liftoff playoff spinoff makeup
    lovable meow memento pilaf pimento pinkie pompom smoky veranda
    soybean tearoom ukulele"""),
]

# Words that American and British spellers write differently. Both forms
# are here, because one of the two is often in both dictionaries.
VARIANTS = """
color colour favor favour flavor flavour harbor harbour honor honour humor
humour labor labour neighbor neighbour rumor rumour vapor vapour armor
armour odor odour parlor parlour savior saviour tumor tumour valor valour
vigor vigour candor candour clamor clamour fervor fervour glamor glamour
rigor rigour splendor splendour succor succour endeavor endeavour behavior
behaviour center centre meter metre liter litre theater theatre fiber fibre
caliber calibre saber sabre somber sombre specter spectre luster lustre
meager meagre miter mitre ocher ochre goiter goitre gray grey plow plough
mold mould molt moult smolder smoulder jewelry jewellery jeweler jeweller
pajamas pyjamas aluminum aluminium check cheque checker chequer program
programme draft draught curb kerb tire tyre donut doughnut yogurt yoghurt
ax axe cozy cosy mustache moustache skeptic sceptic sulfur sulphur license
licence practice practise defense defence offense offence pretense pretence
catalog catalogue dialog dialogue analog analogue traveler traveller
marvelous marvellous woolen woollen carat karat whiskey whisky chili chilli
tidbit titbit mom mum math maths airplane aeroplane aging ageing artifact
artefact cipher cypher czar tsar disk disc dispatch despatch
enroll enrol fulfill fulfil skillful skilful willful wilful enthrall
enthral distill distil instill instil appall appal fetus foetus gelatin
gelatine glycerin glycerine gram gramme hiccup hiccough inquire enquire
inquiry enquiry jail gaol judgment judgement licorice
liquorice maneuver manoeuvre medieval mediaeval naught nought omelet
omelette raccoon racoon ton tonne vise vice 
whiz whizz anemia anaemia cesium caesium diarrhea diarrhoea esthetic
aesthetic estrogen oestrogen leukemia leukaemia pediatric paediatric
toward towards forward forwards backward backwards afterward afterwards
annex annexe ameba amoeba bylaw byelaw carcass carcase eon aeon fecal
faecal gage gauge hemoglobin haemoglobin homeopath homoeopath karat
mollusk mollusc nite night phony phoney pygmy pigmy scallywag scalawag
sheik sheikh smidgen smidgin snowplow tike tyke yogi curtsy curtsey
filet fillet flier flyer granddad grandad lasagna lasagne matt matte
paralyze paralyse analyze analyse cozy fueled fuelled labeled labelled
leveled levelled modeled modelled quarreled quarrelled signaled
signalled canceled cancelled counselor counsellor jewelry
likable likeable savanna savannah siphon syphon teepee tepee
movable moveable
wooly woolly
""".split()

# Words that are read two ways with two meanings, and words that American
# and British speakers say so differently that one may not know the other
# reading.
TWOWAYS = """
lead tear wind bow row sow live read wound bass dove close minute object
present record desert content refuse produce project permit contract
conduct invalid polish does sewer number use excuse abuse advocate
alternate animate attribute buffet combine compact complex compound
compress conflict console contest converse convert convict decrease
defect delegate deliberate digest discount duplicate elaborate entrance
estimate export extract graduate import impact incense increase insert
insult intimate moderate moped mobile perfect pervert primer progress
protest putting rebel recall refund reject research resume separate
subject suspect upset job august nice reading tangier natal rainier lima
route vase herb leisure lever clerk derby aunt basil buoy niche pecan
caramel garage privacy advert either neither data missile
laboratory address tomato almond 
envelope premier process frequent proceeds
algae cumin geyser glacier cicada lasso idyllic prelude species tactile fragile zenith era
oregano
gala
agile charade valet
glacial viola
""".split()

DENY = {}
for _why, _words in DENY_BLOCKS:
    for _w in _words.split():
        DENY.setdefault(_w, _why)
VARIANT_SET = set(VARIANTS)
TWOWAY_SET = set(TWOWAYS)


def is_variant(word):
    """True when the two countries spell the word differently."""
    if word in VARIANT_SET:
        return True
    # organize and organise, analyze and analyse. Short words that only
    # happen to end this way ("size", "prize", "wise", "rise") are fine.
    if len(word) > 5 and word.endswith(("ize", "ise", "yze", "yse")) \
            and word not in ("promise", "sunrise", "likewise", "surprise",
                             "exercise", "concise", "precise", "premise",
                             "paradise", "treatise", "disguise", "devise",
                             "advise", "revise", "arise", "noise", "poise",
                             "raise", "praise", "bruise", "cruise", "prize",
                             "seize", "maize", "franchise", "expertise",
                             "merchandise", "otherwise", "capsize",
                             "tortoise", "porpoise", "turquoise"):
        return True
    return False


# ---------------------------------------------------------------------------
# Spelling checks
# ---------------------------------------------------------------------------

def edit_one_pairs(words):
    """Pairs of words one letter apart: changed, added or dropped."""
    pairs = set()
    by_hole = defaultdict(list)
    for w in words:
        for i in range(len(w)):
            by_hole[(i, w[:i] + w[i + 1:])].append(w)
    for group in by_hole.values():
        for x in range(len(group)):
            for y in range(x + 1, len(group)):
                a, b = group[x], group[y]
                if a != b:
                    pairs.add((a, b) if a < b else (b, a))
    have = set(words)
    for w in words:
        for i in range(len(w)):
            short = w[:i] + w[i + 1:]
            if short in have and short != w:
                pairs.add((short, w) if short < w else (w, short))
    return pairs


def swap_pairs(words):
    """Pairs with the same letters where two neighbours changed places."""
    have = set(words)
    pairs = set()
    for w in words:
        for i in range(len(w) - 1):
            if w[i] != w[i + 1]:
                other = w[:i] + w[i + 1] + w[i] + w[i + 2:]
                if other in have:
                    pairs.add((w, other) if w < other else (other, w))
    return pairs


def _stems(word, endings):
    """The shorter words that `word` may be built from with one ending."""
    out = set()
    for end in endings:
        if not word.endswith(end) or len(word) - len(end) < 2:
            continue
        stem = word[:-len(end)]
        out.add(stem)
        out.add(stem + "e")                     # bake, baked, baking
        if len(stem) > 2 and stem[-1] == stem[-2]:
            out.add(stem[:-1])                  # run, running
        if stem.endswith("i"):
            out.add(stem[:-1] + "y")            # carry, carried, carries
    return out


AFFIX_ERROR = ("s", "es", "d", "ed", "ing")
AFFIX_WARN = ("er", "or", "ly", "y", "en", "est", "ness", "r")


def affix_pairs(words, endings):
    have = set(words)
    pairs = set()
    for w in words:
        for stem in _stems(w, endings):
            if stem in have and stem != w:
                pairs.add((stem, w))
    return pairs


# ---------------------------------------------------------------------------
# Sound checks. A reading is a row of sounds with spaces between them.
#
#   vowels      ee (sheep)  i (ship)   e (bed)    a (cat)    ah (father, hot)
#               aw (saw)    u (cup)    uu (book)  oo (moon)  er (bird)
#               uh (the weak vowel of "sofa")
#               ay (day)    ai (my)    oy (boy)   ow (cow)   oh (boat)
#   consonants  p b t d k g f v th (thin) dh (this) s z sh zh (measure)
#               ch j h m n ng l r w y
#
# The readings keep every "r" (the American way). The British way drops an
# "r" that no vowel follows; nonrhotic() makes that second reading.
# ---------------------------------------------------------------------------

VOWELS = set("ee i e a ah aw u uu oo er uh ay ai oy ow oh".split())
CONSONANTS = set("p b t d k g f v th dh s z sh zh ch j h m n ng l r w y"
                 .split())

# Consonants that a bad phone line, or an ear that learned English later,
# mixes up. Persian has no "w" and no "th", so w goes to v, and th goes to
# s, t, d, z or f.
_CONFUSABLE = [
    ("p", "b"), ("t", "d"), ("k", "g"), ("f", "v"), ("s", "z"),
    ("sh", "zh"), ("ch", "j"), ("th", "dh"),
    ("th", "s"), ("th", "t"), ("th", "f"), ("dh", "d"), ("dh", "z"),
    ("dh", "v"), ("v", "w"),
    ("m", "n"), ("n", "ng"), ("m", "ng"),
    ("s", "sh"), ("ch", "sh"), ("j", "zh"), ("z", "zh"), ("j", "z"),
    ("f", "s"), ("p", "f"), ("b", "v"), ("b", "m"),
    ("p", "t"), ("p", "k"), ("t", "k"), ("b", "d"), ("b", "g"), ("d", "g"),
    ("l", "r"), ("n", "l"), ("d", "n"),
]
CONFUSABLE = set()
for _a, _b in _CONFUSABLE:
    CONFUSABLE.add((_a, _b))
    CONFUSABLE.add((_b, _a))

# Vowels that sit close together, or that a second-language ear hears as
# one: ship and sheep, pull and pool, cap and cup, cot and caught.
_CLOSE_VOWELS = [
    ("ee", "i"), ("oo", "uu"), ("a", "u"), ("ah", "aw"), ("ah", "u"),
    ("a", "ah"), ("e", "ay"), ("oh", "aw"), ("e", "i"), ("a", "e"),
    ("er", "u"), ("uu", "u"),
]
CLOSE_VOWELS = set()
for _a, _b in _CLOSE_VOWELS:
    CLOSE_VOWELS.add((_a, _b))
    CLOSE_VOWELS.add((_b, _a))
# The weak vowel "uh" stands close to every short vowel: a learner says the
# full vowel that the spelling shows, a native speaker says "uh".
for _v in ("i", "e", "a", "u", "uu", "er", "ah"):
    CLOSE_VOWELS.add(("uh", _v))
    CLOSE_VOWELS.add((_v, "uh"))

STOPS = set("p b t d k g ch j".split())

SOUND_ERROR = 1.0          # this close or closer is an error (E-SOUND)
SOUND_WARNING = 2.0        # two steps: a warning for longer words
SOUND_WARNING_SHORT = 1.5  # the warning limit for short words
LONG_WORD = 5              # a word with this many sounds is "longer"
FAR = 3.0                  # cost of two sounds that are not alike
DROP_STRONG = 2.5          # cost of adding or dropping a clear consonant


def say_tokens(reading):
    """Split a reading into sounds. Raises ValueError on an unknown one."""
    out = []
    for tok in reading.split():
        if tok not in VOWELS and tok not in CONSONANTS:
            raise ValueError("unknown sound %r in %r" % (tok, reading))
        if out and out[-1] == tok and tok in CONSONANTS:
            continue  # a doubled consonant is said once
        out.append(tok)
    if not out:
        raise ValueError("empty reading")
    return tuple(out)


def nonrhotic(toks):
    """The British reading: an "r" that no vowel follows is not said.

    After "i", "e" and "uu" the lost "r" leaves a weak vowel behind
    ("near", "hair", "tour"). After the other vowels it leaves nothing
    ("car", "more", "letter")."""
    out = []
    last = len(toks) - 1
    for i, t in enumerate(toks):
        if t == "r" and i > 0 and toks[i - 1] in VOWELS \
                and (i == last or toks[i + 1] not in VOWELS):
            if toks[i - 1] in ("i", "e", "uu"):
                out.append("uh")
            continue
        out.append(t)
    return tuple(out)


def _sub_cost(x, y):
    if x == y:
        return 0.0
    xv = x in VOWELS
    yv = y in VOWELS
    if xv and yv:
        return 0.5 if (x, y) in CLOSE_VOWELS else 1.0
    if not xv and not yv:
        return 1.0 if (x, y) in CONFUSABLE else FAR
    pair = {x, y}
    if pair in ({"y", "ee"}, {"y", "i"}, {"w", "oo"}, {"w", "uu"},
                {"l", "uh"}, {"r", "uh"}):
        return 1.0
    return FAR


def _drop_costs(toks):
    """Cost of dropping each sound of a word (or adding it to the other)."""
    costs = []
    last = len(toks) - 1
    for i, t in enumerate(toks):
        before = toks[i - 1] if i > 0 else None
        after = toks[i + 1] if i < last else None
        if t in ("h", "y"):
            c = 1.0
        elif t in VOWELS:
            # A weak vowel is lost easily: "uh" anywhere ("sport" and
            # "support"), the last "ee" of "rainy", a short first vowel
            # ("state" and "estate"). A full vowel is not.
            if t == "uh" or (i == last and t in ("ee", "i")) \
                    or (i == 0 and t in ("i", "e")):
                c = 1.0
            else:
                c = 2.0
        elif t in ("n", "m", "ng") and after in STOPS:
            c = 1.0    # "tent" is heard as "tet", "lamp" as "lap"
        elif t in ("t", "d") and i == last and before in CONSONANTS:
            c = 1.0    # "guest" is heard as "guess"
        elif t in ("s", "z") and i == last and i > 1:
            c = 1.0    # the plural: "peas" and "pea"
        elif t == "w" and before in CONSONANTS:
            c = 1.0    # "quit" and "kit", "sweet" and "seat"
        elif t in ("l", "r") and before in CONSONANTS and after in VOWELS:
            c = 1.5    # "bread" and "bed", "glass" and "gas"
        elif t == "l" and before in VOWELS and after in CONSONANTS:
            c = 1.5    # "cold" and "code"
        elif t == "r" and before in VOWELS and (after is None
                                                 or after in CONSONANTS):
            c = 1.0    # "card" and "cod" for a listener who drops the r
        else:
            c = DROP_STRONG
        costs.append(c)
    return costs


def sound_distance(a, b, drop_a=None, drop_b=None):
    """Weighted edit distance between two rows of sounds."""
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


_CONS_BIT = {c: 1 << k for k, c in enumerate(sorted(CONSONANTS))}
_NEAR_MASK = {}
for _c in CONSONANTS:
    _m = _CONS_BIT[_c]
    for _d in CONSONANTS:
        if (_c, _d) in CONFUSABLE:
            _m |= _CONS_BIT[_d]
    _NEAR_MASK[_c] = _m


def _prepare(toks):
    drops = _drop_costs(toks)
    cons = [(t, drops[i]) for i, t in enumerate(toks) if t in CONSONANTS]
    mask = 0
    for t, _ in cons:
        mask |= _CONS_BIT[t]
    nv = sum(1 for t in toks if t in VOWELS)
    return (toks, drops, cons, mask, nv, len(toks))


def _bounded_distance(pa, pb, limit):
    """sound_distance, or None when a cheap bound shows it is over limit."""
    ta, da, ca, ma, va, la = pa
    tb, db, cb, mb, vb, lb = pb
    if abs(la - lb) > 2:
        return None
    if abs(va - vb) + abs((la - va) - (lb - vb)) > limit:
        return None
    # A consonant with no like sound in the other word must be dropped;
    # that alone may already be too far.
    bound = 0.0
    for t, c in ca:
        if not (_NEAR_MASK[t] & mb):
            bound += c
    if bound > limit:
        return None
    bound = 0.0
    for t, c in cb:
        if not (_NEAR_MASK[t] & ma):
            bound += c
    if bound > limit:
        return None
    d = sound_distance(ta, tb, da, db)
    return d if d <= limit else None


def sound_pairs(tokens_of, limit=SOUND_WARNING):
    """All pairs of words whose readings are within `limit`.

    tokens_of: dict word -> row of sounds. Returns dict (w1, w2) -> distance
    with w1 < w2. Both the American and the British reading are compared,
    and the closer result counts.
    """
    items = []
    for w, toks in tokens_of.items():
        brit = nonrhotic(toks)
        items.append((w, _prepare(toks),
                      _prepare(brit) if brit != toks else None))
    out = {}
    n = len(items)
    for x in range(n):
        wa, pa, qa = items[x]
        for y in range(x + 1, n):
            wb, pb, qb = items[y]
            if abs(pa[5] - pb[5]) > 3:
                continue
            best = _bounded_distance(pa, pb, limit)
            if qa is not None or qb is not None:
                d = _bounded_distance(qa or pa, qb or pb, limit)
                if d is not None and (best is None or d < best):
                    best = d
            if best is not None:
                out[(wa, wb) if wa < wb else (wb, wa)] = best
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


def _views(toks):
    brit = nonrhotic(toks)
    return (toks,) if brit == toks else (toks, brit)


def sound_prefix_pairs(tokens_of):
    """Pairs where one reading is the start of the other and one to three
    sounds follow. A cut-off line turns the long word into the short one."""
    by_tokens = defaultdict(set)
    for w, toks in tokens_of.items():
        for v in _views(toks):
            by_tokens[v].add(w)
    pairs = set()
    for w, toks in tokens_of.items():
        for v in _views(toks):
            for cut in range(1, 4):
                if len(v) - cut >= 2:
                    for short in by_tokens.get(v[:-cut], ()):
                        if short != w:
                            pairs.add((short, w))
    return pairs


def sound_tail_pairs(tokens_of):
    """Pairs where one reading is the end of the other and one to four
    sounds come before it. A clipped start leaves the short word."""
    by_tokens = defaultdict(set)
    for w, toks in tokens_of.items():
        for v in _views(toks):
            by_tokens[v].add(w)
    pairs = set()
    for w, toks in tokens_of.items():
        for v in _views(toks):
            for cut in range(1, 5):
                if len(v) - cut >= 2:
                    for short in by_tokens.get(v[cut:], ()):
                        if short != w:
                            pairs.add((short, w))
    return pairs


def one_sound_pairs(tokens_of):
    """Pairs of readings with the same number of sounds where exactly one
    sound differs, whatever the two sounds are."""
    by_hole = defaultdict(set)
    for w, toks in tokens_of.items():
        for v in _views(toks):
            for i in range(len(v)):
                by_hole[(i, v[:i] + v[i + 1:])].add(w)
    pairs = set()
    for group in by_hole.values():
        group = sorted(group)
        for x in range(len(group)):
            for y in range(x + 1, len(group)):
                a, b = group[x], group[y]
                if tokens_of[a] != tokens_of[b]:
                    pairs.add((a, b))
    return pairs


def added_sound_pairs(tokens_of):
    """Pairs where one reading is the other with one sound added inside
    the word. (A sound added at the end is a prefix pair and a sound added
    at the start is a tail pair.)"""
    by_tokens = defaultdict(set)
    for w, toks in tokens_of.items():
        for v in _views(toks):
            by_tokens[v].add(w)
    pairs = set()
    for w, toks in tokens_of.items():
        for v in _views(toks):
            for i in range(1, len(v) - 1):
                for short in by_tokens.get(v[:i] + v[i + 1:], ()):
                    if short != w:
                        pairs.add((short, w))
    return pairs


def join_triples(tokens_of):
    """Words that sound like two other list words said in a row."""
    by_tokens = defaultdict(set)
    for w, toks in tokens_of.items():
        for v in _views(toks):
            by_tokens[v].add(w)
    out = set()
    for w, toks in tokens_of.items():
        for v in _views(toks):
            for i in range(2, len(v) - 1):
                for a in by_tokens.get(v[:i], ()):
                    for b in by_tokens.get(v[i:], ()):
                        if a != w and b != w:
                            out.add((w, a, b))
    return out


# ---------------------------------------------------------------------------
# Files next to the script
# ---------------------------------------------------------------------------

def read_readings(text):
    """Read the readings block. Returns (dict word -> reading, problems)."""
    out = {}
    problems = []
    for n, line in enumerate(text.splitlines(), 1):
        line = line.strip()
        if not line or line.startswith("#"):
            continue
        parts = line.split()
        if len(parts) < 2:
            problems.append("reading %d has no sounds: %r" % (n, line))
            continue
        word = parts[0]
        if word in out:
            problems.append("two readings for %r" % word)
            continue
        out[word] = " ".join(parts[1:])
    return out, problems


def read_ear_ok(path):
    """Read en-ear-ok.txt. Returns (set of kept pairs, set of kept words).

    A line is "word word # why" for a pair, or "word # why" for one word
    (a W-NAME that was judged and kept)."""
    pairs = set()
    singles = set()
    if not os.path.exists(path):
        return pairs, singles
    with open(path, encoding="utf-8") as f:
        for line in f:
            line = line.split("#", 1)[0].split()
            if len(line) == 2:
                a, b = line
                pairs.add((a, b) if a < b else (b, a))
            elif len(line) == 1:
                singles.add(line[0])
    return pairs, singles


def read_dictionary(path):
    """Returns (set of plain small-letter words, set of small-letter forms
    of the words that the file holds with a capital letter)."""
    plain = set()
    names = set()
    with open(path, encoding="utf-8", errors="replace") as f:
        for line in f:
            w = line.strip()
            if not w:
                continue
            if w.islower():
                plain.add(w)
            elif w[0].isupper() and w[1:].islower() and w.isalpha():
                names.add(w.lower())
    return plain, names


# ---------------------------------------------------------------------------
# The check
# ---------------------------------------------------------------------------

def check_text(raw, readings, ear_pairs=frozenset(), ear_words=frozenset(),
               pin=None, dictionaries=None, reading_problems=()):
    """Check the bytes of a list file.

    dictionaries: list of (path, plain set, name set), or None to skip.
    Returns (errors, warnings, kept, notes, words). errors and warnings
    are lists of (code, text). kept counts the warnings that en-ear-ok.txt
    already holds.
    """
    errors = []
    warnings = []
    notes = []
    kept = defaultdict(int)

    def err(code, text):
        errors.append((code, text))

    def warn(code, a, b, text):
        key = (a, b) if a < b else (b, a)
        if key in ear_pairs:
            kept[code] += 1
        else:
            warnings.append((code, text))

    if pin is not None:
        got = hashlib.sha256(raw).hexdigest()
        if got != pin:
            err("E-PIN", "the list is frozen and its hash changed: "
                "expected %s, got %s" % (pin, got))
    if raw.startswith(b"\xef\xbb\xbf"):
        err("E-LINES", "the file starts with a byte-order mark")
        raw = raw[3:]
    if b"\r" in raw:
        err("E-LINES", "the file has Windows line ends")
        raw = raw.replace(b"\r", b"")
    if not raw.endswith(b"\n"):
        err("E-LINES", "the last line has no line end")
    try:
        text = raw.decode("ascii")
    except UnicodeDecodeError:
        err("E-CHAR", "the file has bytes outside plain ASCII")
        text = raw.decode("utf-8", errors="replace")
    lines = text.split("\n")
    if lines and lines[-1] == "":
        lines.pop()
    if len(lines) != EXPECTED_LINES:
        err("E-LINES", "%d lines, expected %d" % (len(lines), EXPECTED_LINES))

    words = []
    seen = {}
    for n, line in enumerate(lines, 1):
        if line == "":
            err("E-LINES", "line %d is blank" % n)
            continue
        if line != line.strip() or " " in line or "\t" in line:
            err("E-LINES", "line %d has stray spaces: %r" % (n, line))
            line = "".join(line.split())
        bad = sorted(set(ch for ch in line if ch not in LETTERS))
        if bad:
            err("E-CHAR", "line %d %r: not a small letter a to z: %s"
                % (n, line, " ".join(repr(c) for c in bad)))
        if not MIN_LEN <= len(line) <= MAX_LEN:
            err("E-LEN", "line %d %r has %d letters" % (n, line, len(line)))
        if line in seen:
            err("E-DUP", "%r is on line %d and line %d" % (line, seen[line], n))
        else:
            seen[line] = n
        words.append(line)
    for i in range(1, len(words)):
        if words[i - 1] > words[i]:
            err("E-ORDER", "line %d %r comes after %r"
                % (i + 1, words[i], words[i - 1]))
    words = list(seen)

    # Meaning and spelling rules that hold for one word at a time.
    for w in words:
        if w in DENY:
            err("E-DENY", "%s: %s" % (w, DENY[w]))
        if is_variant(w):
            err("E-VARIANT", "%s: America and Britain spell it two ways" % w)
        if w in TWOWAY_SET:
            err("E-TWOWAY", "%s: read two ways, or said very differently "
                "in America and Britain" % w)
    if dictionaries is None:
        notes.append("the dictionary check was skipped (--no-dict)")
    else:
        for path, plain, names in dictionaries:
            if plain is None:
                err("E-DICT", "cannot read %s; install it or pass --no-dict"
                    % path)
                continue
            for w in words:
                if w not in plain:
                    err("E-DICT", "%s is not in %s" % (w, path))
        name_hits = set()
        for path, plain, names in dictionaries:
            if names:
                name_hits.update(w for w in words if w in names)
        for w in sorted(name_hits):
            if w in ear_words:
                kept["W-NAME"] += 1
            else:
                warnings.append(("W-NAME", "%s is also in a dictionary "
                                 "with a capital letter" % w))

    # Spelling pairs.
    for a, b in sorted(affix_pairs(words, AFFIX_ERROR)):
        err("E-AFFIX", "%s and %s differ only by an ending" % (a, b))

    # Sound pairs.
    for p in reading_problems:
        err("E-SAY", p)
    tokens_of = {}
    for w in words:
        if w not in readings:
            err("E-SAY", "%s has no reading at the end of en-check.py" % w)
            continue
        try:
            tokens_of[w] = say_tokens(readings[w])
        except ValueError as e:
            err("E-SAY", "%s: %s" % (w, e))

    def show(w):
        return "%s (%s)" % (w, readings.get(w, "?"))

    near = sound_pairs(tokens_of)
    close = set()
    for (a, b), d in sorted(near.items()):
        if d <= SOUND_ERROR:
            close.add((a, b))
            if d == 0:
                err("E-SOUND", "%s and %s sound the same" % (show(a), show(b)))
            else:
                err("E-SOUND", "%s and %s are %.1f steps apart"
                    % (show(a), show(b), d))
        elif is_sound_warning(d, tokens_of[a], tokens_of[b]):
            close.add((a, b))
            warn("W-SOUND", a, b, "%s and %s are %.1f steps apart"
                 % (show(a), show(b), d))

    def fresh(a, b):
        key = (a, b) if a < b else (b, a)
        if key in close:
            return False
        close.add(key)
        return True

    for a, b in sorted(one_sound_pairs(tokens_of)):
        if fresh(a, b):
            warn("W-ONE", a, b, "%s and %s differ in one sound"
                 % (show(a), show(b)))
    for a, b in sorted(added_sound_pairs(tokens_of)):
        if fresh(a, b):
            warn("W-ADD", a, b, "%s is %s with one sound more inside"
                 % (show(b), show(a)))
    for a, b in sorted(sound_prefix_pairs(tokens_of)):
        if fresh(a, b):
            warn("W-PREFIX", a, b, "%s is the start of %s"
                 % (show(a), show(b)))
    for a, b in sorted(sound_tail_pairs(tokens_of)):
        if fresh(a, b):
            warn("W-TAIL", a, b, "%s is the end of %s" % (show(a), show(b)))
    for a, b in sorted(edit_one_pairs(words)):
        if fresh(a, b):
            warn("W-EDIT", a, b, "%s and %s are one letter apart"
                 % (show(a), show(b)))
    for a, b in sorted(swap_pairs(words)):
        if fresh(a, b):
            warn("W-SWAP", a, b, "%s and %s have two letters swapped"
                 % (show(a), show(b)))
    for a, b in sorted(affix_pairs(words, AFFIX_WARN)):
        if fresh(a, b):
            warn("W-STEM", a, b, "%s is %s with an ending" % (b, a))
    have = set(words)
    joined = set()
    for w in words:
        for i in range(MIN_LEN, len(w) - MIN_LEN + 1):
            if w[:i] in have and w[i:] in have:
                joined.add((w, w[:i], w[i:]))
    joined.update(join_triples(tokens_of))
    for w, a, b in sorted(joined):
        if (w, w) in ear_pairs or w in ear_words:
            kept["W-JOIN"] += 1
        else:
            warnings.append(("W-JOIN", "%s sounds like %s and %s said in a "
                             "row" % (w, a, b)))
    return errors, warnings, kept, notes, words


def main(argv):
    here = os.path.dirname(os.path.abspath(__file__))
    args = [a for a in argv[1:] if not a.startswith("--")]
    flags = set(a for a in argv[1:] if a.startswith("--"))
    unknown = flags - {"--quiet", "--no-dict"}
    if unknown or len(args) > 1:
        print(__doc__.split("\n\n")[1])
        return 2
    # The list itself is the kept copy one folder up, the one the app embeds.
    path = args[0] if args else os.path.join(os.path.dirname(here), "en-2048.txt")
    quiet = "--quiet" in flags

    with open(path, "rb") as f:
        raw = f.read()
    pin = None
    pin_path = os.path.splitext(path)[0] + ".sha256"
    if os.path.exists(pin_path):
        with open(pin_path, encoding="ascii") as f:
            pin = f.read().split()[0]
    ear_pairs, ear_words = read_ear_ok(os.path.join(here, "en-ear-ok.txt"))
    readings, problems = read_readings(SAY)
    dictionaries = None
    if "--no-dict" not in flags:
        dictionaries = []
        for p in DICT_FILES:
            if os.path.exists(p):
                plain, names = read_dictionary(p)
                dictionaries.append((p, plain, names))
            else:
                dictionaries.append((p, None, None))

    errors, warnings, kept, notes, words = check_text(
        raw, readings, ear_pairs, ear_words, pin, dictionaries, problems)

    if not quiet:
        for code, text in errors:
            print("%-9s %s" % (code, text))
        for code, text in warnings:
            print("%-9s %s" % (code, text))
    count = defaultdict(int)
    for code, _ in errors + warnings:
        count[code] += 1
    for code in sorted(count):
        print("%-9s %d" % (code, count[code]))
    for code in sorted(kept):
        print("%-9s %d judged and kept (en-ear-ok.txt)" % (code, kept[code]))
    for note in notes:
        print("NOTE      %s" % note)
    spare = sorted(w for w in readings if w not in set(words))
    if spare:
        print("NOTE      %d readings are for words not on the list" % len(spare))
    print("%d words, %d errors, %d warnings not judged yet, %d judged and "
          "kept" % (len(words), len(errors), len(warnings),
                    sum(kept.values())))
    return 1 if errors else 0


# ---------------------------------------------------------------------------
# How each list word is said. One line per word: the word, then its sounds.
# Made by espeak-ng (American voice) and rewritten in the letters explained
# above "Sound checks". Not checked by a human ear. When a word is added to
# the list, add its reading here, in alphabetical order.
# ---------------------------------------------------------------------------

# --- readings: begin ---
SAY = """
ability uh b i l uh t ee
absorb uh b s aw r b
academy uh k a d uh m ee
achieve uh ch ee v
acorn ay k aw r n
acquire uh k w ai uh r
acrobat a k r uh b a t
acrylic uh k r i l i k
acting a k t i ng
actor a k t uh r
actress a k t r uh s
adapted uh d a p t i d
adjust uh j u s t
admire uh d m ai uh r
adopt uh d ah p t
adore uh d aw r
adult uh d u l t
advance uh d v a n s
aerial e r i uh l
aerobic e r oh b i k
aerosol e r uh s ah l
afford uh f aw r d
airline e r l ai n
airport e r p aw r t
airship e r sh i p
airway e r w ay
album a l b uh m
alcove a l k oh v
algebra a l j i b r uh
alloy a l oy
almanac aw l m uh n a k
alpine a l p ai n
amateur a m uh ch uh r
amaze uh m ay z
amuse uh m y oo z
anagram a n uh g r a m
analyst a n uh l i s t
anatomy uh n a t uh m ee
ancient ay n ch uh n t
angler a ng g l uh r
animal a n i m uh l
anime a n i m ay
ankle a ng k uh l
antique a n t ee k
antler a n t l uh r
ants a n t s
anvil a n v uh l
apex ay p e k s
apparel uh p a r uh l
appear uh p i r
applaud uh p l aw d
apple a p uh l
apricot ay p r i k ah t
apron ay p r uh n
aquatic uh k w a t i k
arcade ah r k ay d
arches ah r ch i z
archway ah r ch w ay
arena uh r ee n uh
arise uh r ai z
armful ah r m f uh l
armrest ah r m r e s t
aroma uh r oh m uh
article ah r t i k uh l
artist ah r t i s t
artwork ah r t w er k
aspect a s p e k t
aspen a s p uh n
asphalt a s f aw l t
assist uh s i s t
assume uh s oo m
athlete a th l ee t
atrium ay t r ee uh m
attract uh t r a k t
auction aw k sh uh n
audio aw d i oh
author aw th uh r
autumn aw t uh m
avenue a v uh n oo
average a v r i j
aviary ay v i e r ee
aviator ay v i ay t uh r
avocado a v uh k ah d oh
awake uh w ay k
awards uh w aw r d z
aware uh w e r
azalea a z ay l ee uh
badger b a j uh r
bagel b ay g uh l
baggage b a g i j
bags b a g z
baked b ay k t
bakery b ay k uh r ee
baking b ay k i ng
balance b a l uh n s
balcony b a l k uh n ee
balloon b uh l oo n
bamboo b a m b oo
banana b uh n a n uh
banjo b a n j oh
bank b a ng k
banquet b a ng k w i t
barber b ah r b uh r
bargain b ah r g i n
barrel b a r uh l
basalt b uh s aw l t
basic b ay s i k
basins b ay s uh n z
baskets b a s k i t s
bath b a th
bathmat b a th m a t
bathtub b a th t u b
bazaar b uh z ah r
beacon b ee k uh n
beaming b ee m i ng
beanbag b ee n b a g
beans b ee n z
beard b i r d
beauty b y oo t ee
beaver b ee v uh r
bedroll b e d r oh l
bedroom b e d r oo m
bedside b e d s ai d
beef b ee f
beehive b ee h ai v
beeline b ee l ai n
beeswax b ee s w ah k s
beetle b ee t uh l
begonia b i g oh n ee uh
behaved b i h ay v d
beige b ay zh
bellhop b e l h ah p
belong b i l aw ng
belt b e l t
bench b e n ch
bend b e n d
benefit b e n i f i t
bicep b ai s e p
bicycle b ai s i k uh l
big b i g
bike b ai k
binder b ai n d uh r
biology b ai ah l uh j ee
birch b er ch
birdie b er d ee
biscuit b i s k i t
bison b ai s uh n
black b l a k
blanket b l a ng k i t
blazer b l ay z uh r
bleach b l ee ch
blender b l e n d uh r
blink b l i ng k
bliss b l i s
blossom b l aw s uh m
blouse b l ow z
blower b l oh uh r
blue b l oo
boards b aw r d z
boating b oh t i ng
bobcat b ah b k a t
bobtail b ah b t ay l
boiler b oy l uh r
bolted b oh l t i d
bonded b ah n d i d
bone b oh n
bonfire b ah n f ai uh r
bonnet b ah n i t
bonsai b ah n s ai
bonus b oh n uh s
bookend b uu k e n d
booklet b uu k l i t
booster b oo s t uh r
boots b oo t s
botany b ah t uh n ee
bottles b ah t uh l z
bounce b ow n s
bowling b oh l i ng
boxcar b ah k s k ah r
boxes b ah k s i z
braided b r ay d i d
branch b r a n ch
brave b r ay v
breath b r e th
breeze b r ee z
bridal b r ai d uh l
brides b r ai d z
bright b r ai t
brim b r i m
brisk b r i s k
bristle b r i s uh l
broad b r aw d
broil b r oy l
bronze b r ah n z
brook b r uu k
brother b r u dh uh r
brown b r ow n
brush b r u sh
bubble b u b uh l
buckled b u k uh l d
buffalo b u f uh l oh
builder b i l d uh r
bulb b u l b
bulldog b uu l d ah g
bumpers b u m p uh r z
bumpy b u m p ee
bunches b u n ch i z
burger b er g uh r
burrito b er r ee t oh
burst b er s t
bushy b uu sh ee
butlers b u t l uh r z
butter b u t uh r
buzz b u z
cabbage k a b i j
cabinet k a b i n uh t
cabins k a b i n z
cactus k a k t uh s
cadence k ay d uh n s
cake k ay k
calcium k a l s ee uh m
calico k a l i k oh
camel k a m uh l
cameo k a m i oh
camping k a m p i ng
campus k a m p uh s
canal k uh n a l
canary k uh n e r ee
candle k a n d uh l
candy k a n d ee
canine k ay n ai n
canoe k uh n oo
canopy k a n uh p ee
canteen k a n t ee n
canvas k a n v uh s
canyon k a n y uh n
capsule k a p s y oo l
captain k a p t i n
caravan k a r uh v a n
carbon k ah r b uh n
careers k uh r i r z
cargo k ah r g oh
caribou k a r i b oo
carpet k ah r p i t
carrot k a r uh t
cartoon k ah r t oo n
carve k ah r v
cascade k uh s k ay d
cases k ay s i z
cashew k a sh y oo
cashier k a sh i r
castle k a s uh l
casual k a zh oo uh l
catfish k a t f i sh
catnip k a t n i p
cats k a t s
catwalk k a t w aw k
caves k ay v z
caviar k a v i ah r
cavity k a v i t ee
celery s e l uh r ee
cello ch e l oh
cement s i m e n t
ceramic s i r a m i k
chain ch ay n
chalk ch aw k
chance ch a n s
charger ch ah r j uh r
chariot ch a r ee uh t
charm ch ah r m
charts ch ah r t s
chatty ch a t ee
cheeky ch ee k ee
cheetah ch ee t uh
cherish ch e r i sh
cherry ch e r ee
chess ch e s
chew ch oo
chicken ch i k i n
child ch ai l d
chimney ch i m n ee
chimp ch i m p
chirp ch er p
chisel ch i z uh l
choices ch oy s i z
chuckle ch u k uh l
chunk ch u ng k
chutney ch u t n ee
cinema s i n uh m uh
circle s er k uh l
circus s er k uh s
citrus s i t r uh s
city s i t ee
clapped k l a p t
clarity k l a r i t ee
classic k l a s i k
clay k l ay
clean k l ee n
clever k l e v uh r
cliff k l i f
climate k l ai m uh t
climb k l ai m
clock k l ah k
clogs k l ah g z
closet k l ah z i t
cloth k l aw th
cloudy k l ow d ee
clove k l oh v
clump k l u m p
cluster k l u s t uh r
clutch k l u ch
coaches k oh ch i z
coast k oh s t
coastal k oh s t uh l
coated k oh t i d
cobalt k oh b aw l t
cobbler k ah b l uh r
cobweb k ah b w e b
coconut k oh k uh n u t
coin k oy n
cold k oh l d
collect k uh l e k t
college k ah l i j
column k ah l uh m
comb k oh m
comedy k ah m uh d ee
comet k ah m i t
comfort k u m f uh r t
comfy k u m f ee
commute k uh m y oo t
compete k uh m p ee t
compose k uh m p oh z
compost k ah m p oh s t
concert k ah n s uh r t
cones k oh n z
conifer k ah n i f uh r
consist k uh n s i s t
context k ah n t e k s t
contour k ah n t uu r
cookie k uu k ee
cooking k uu k i ng
copious k oh p ee uh s
copycat k ah p i k a t
coral k aw r uh l
corks k aw r k s
corncob k aw r n k ah b
corner k aw r n uh r
cosmic k ah z m i k
costume k aw s t oo m
cottage k ah t i j
couch k ow ch
cougar k oo g uh r
coupon k oo p ah n
courage k er r i j
courier k er r ee uh r
cousin k u z uh n
cowboy k ow b oy
cowgirl k ow g er l
crab k r a b
cracker k r a k uh r
cradle k r ay d uh l
crafty k r a f t ee
crater k r ay t uh r
crawl k r aw l
crayon k r ay ah n
cream k r ee m
creek k r ee k
crevice k r e v i s
cricket k r i k i t
crimson k r i m s uh n
crispy k r i s p ee
crowbar k r oh b ah r
crowded k r ow d i d
crucial k r oo sh uh l
cruise k r oo z
crumbly k r u m b l ee
crumbs k r u m z
crunchy k r u n ch ee
crust k r u s t
crystal k r i s t uh l
cube k y oo b
cubic k y oo b i k
cuddly k u d l ee
culture k u l ch uh r
cup k u p
curator k y uu r ay t uh r
curious k y uu r ee uh s
curly k er l ee
curtain k er t uh n
curved k er v d
cushion k uu sh uh n
custard k u s t uh r d
cute k y oo t
cutlery k u t l uh r ee
cutlet k u t l i t
cycling s ai k l i ng
cyclist s ai k l i s t
cypress s ai p r uh s
dainty d ay n t ee
daisy d ay z ee
damp d a m p
dancer d a n s uh r
dancing d a n s i ng
dangle d a ng g uh l
daring d e r i ng
darken d ah r k uh n
daybed d ay b e d
dazzle d a z uh l
debate d i b ay t
decaf d ee k a f
deeds d ee d z
deep d ee p
define d i f ai n
defrost d i f r aw s t
degree d i g r ee
delight d i l ai t
deluxe d i l u k s
denim d e n i m
density d e n s i t ee
dentist d e n t i s t
depend d i p e n d
depth d e p th
derive d i r ai v
deserve d i z er v
design d i z ai n
desk d e s k
dessert d i z er t
detail d ee t ay l
detour d ee t uu r
develop d i v e l uh p
devote d i v oh t
diagram d ai uh g r a m
diamond d ai uh m uh n d
diary d ai uh r ee
diet d ai uh t
digital d i j i t uh l
dilemma d i l e m uh
dimple d i m p uh l
dinner d i n uh r
diploma d i p l oh m uh
dipping d i p i ng
disco d i s k oh
ditch d i ch
divers d ai v uh r z
divide d i v ai d
diving d ai v i ng
dodged d ah j d
dogwood d ah g w uu d
doll d ah l
dolphin d ah l f i n
domino d ah m i n oh
doormat d aw r m a t
doorway d aw r w ay
dorms d aw r m z
dorsal d aw r s uh l
dotted d ah t i d
dozing d oh z i ng
dragon d r a g uh n
drain d r ay n
dramas d r ah m uh z
drape d r ay p
drawing d r aw i ng
dreamy d r ee m ee
dress d r e s
dried d r ai d
drift d r i f t
drill d r i l
drink d r i ng k
driver d r ai v uh r
drizzle d r i z uh l
droopy d r oo p ee
drowsy d r ow z ee
drum d r u m
duck d u k
duplex d oo p l e k s
durable d uu r uh b uh l
dustpan d u s t p a n
dusty d u s t ee
duty d oo t ee
dwell d w e l
dynamic d ai n a m i k
eagle ee g uh l
earbud i r b u d
eardrum i r d r u m
earlobe i r l oh b
earmuff i r m u f
earplug i r p l u g
earring i r i ng
earthy er th ee
easel ee z uh l
eatery ee t uh r ee
eclipse i k l i p s
ecology e k ah l uh j ee
edges e j i z
edible e d i b uh l
educate e j oo k ay t
effects i f e k t s
effort e f uh r t
egg e g
elbow e l b oh
elder e l d uh r
element e l i m uh n t
elk e l k
elves e l v z
embark e m b ah r k
ember e m b uh r
emblem e m b l uh m
embody e m b ah d ee
embrace e m b r ay s
emerald e m uh r uh l d
emoji i m oh j ee
emotion i m oh sh uh n
employ e m p l oy
encore ah ng k aw r
energy e n uh r j ee
engage e ng g ay j
engrave e ng g r ay v
enhance e n h a n s
enigma e n i g m uh
enjoy e n j oy
enlarge e n l ah r j
entity e n t i t ee
enzyme e n z ai m
epic e p i k
episode e p i s oh d
equator i k w ay t uh r
equinox e k w i n ah k s
equip i k w i p
erosion i r oh zh uh n
errand e r uh n d
estate i s t ay t
eternal i t er n uh l
ethics e th i k s
event i v e n t
evoke i v oh k
evolved i v ah l v d
exam e g z a m
example e g z a m p uh l
excited e k s ai t i d
exhale e k s h ay l
exhaust e g z aw s t
exhibit e g z i b i t
exotic e g z ah t i k
expand e k s p a n d
expect e k s p e k t
expense e k s p e n s
expert e k s p er t
explore e k s p l aw r
expo e k s p oh
express e k s p r e s
eyeball ai b aw l
eyebrow ai b r ow
eyelash ai l a sh
eyelids ai l i d z
fabric f a b r i k
face f ay s
facial f ay sh uh l
factory f a k t uh r ee
faculty f a k uh l t ee
faded f ay d i d
falcon f a l k uh n
famous f ay m uh s
fancy f a n s ee
fanfare f a n f e r
fantasy f a n t uh s ee
faraway f ah r uh w ay
farming f ah r m i ng
fashion f a sh uh n
father f ah dh uh r
feast f ee s t
fedora f i d aw r uh
feeder f ee d uh r
feeling f ee l i ng
fences f e n s i z
fern f er n
ferret f e r i t
ferry f e r ee
festive f e s t i v
fetched f e ch t
fiction f i k sh uh n
fiddler f i d l uh r
fidget f i j i t
fiesta f ee e s t uh
figure f i g y uh r
film f i l m
finch f i n ch
finger f i ng g uh r
firefly f ai uh r f l ai
fireman f ai uh r m uh n
fishing f i sh i ng
fishnet f i sh n e t
fitness f i t n uh s
fizz f i z
flake f l ay k
flannel f l a n uh l
flap f l a p
flashy f l a sh ee
flask f l a s k
flatbed f l a t b e d
flats f l a t s
flatten f l a t uh n
fleece f l ee s
flicker f l i k uh r
flint f l i n t
flora f l aw r uh
flow f l oh
flower f l ow uh r
fluent f l oo uh n t
fluffy f l u f ee
fluid f l oo i d
flurry f l er r ee
flute f l oo t
flutter f l u t uh r
flying f l ai i ng
focus f oh k uh s
foggy f ah g ee
foghorn f ah g h aw r n
fold f oh l d
foliage f oh l i i j
fondue f ah n d oo
food f oo d
footage f uu t i j
forest f aw r i s t
forever f uh r e v uh r
forgive f uh r g i v
forked f aw r k t
form f aw r m
formula f aw r m y uu l uh
fossil f ah s uh l
fox f ah k s
foxtrot f ah k s t r ah t
fractal f r a k t uh l
freckle f r e k uh l
freebie f r ee b ee
freezer f r ee z uh r
fresco f r e s k oh
freshen f r e sh uh n
fridge f r i j
frilly f r i l ee
fringes f r i n j i z
frog f r ah g
frolic f r ah l i k
frost f r aw s t
froth f r ah th
frozen f r oh z uh n
frugal f r oo g uh l
fruity f r oo t ee
fry f r ai
fudge f u j
fuel f y oo uh l
funky f u ng k ee
funnel f u n uh l
furnace f er n i s
futon f oo t ah n
future f y oo ch uh r
fuzzy f u z ee
gadget g a j i t
galaxy g a l uh k s ee
galleon g a l i uh n
gallery g a l uh r ee
gallop g a l uh p
gamer g ay m uh r
garden g ah r d uh n
garland g ah r l uh n d
garlic g ah r l i k
garment g ah r m uh n t
gate g ay t
gauze g aw z
gazebo g uh z ee b oh
gazelle g uh z e l
gearbox g i r b ah k s
gecko g e k oh
geese g ee s
generic j uh n e r i k
genius j ee n i uh s
genome j ee n oh m
gentle j e n t uh l
geology j i ah l uh j ee
gerbil j er b uh l
gesture j e s ch uh r
giant j ai uh n t
giddy g i d ee
gifts g i f t s
giggle g i g uh l
ginger j i n j uh r
giraffe j i r a f
gizmo g i z m oh
glad g l a d
glance g l a n s
glasses g l a s i z
glaze g l ay z
gleam g l ee m
glider g l ai d uh r
gliding g l ai d i ng
glimpse g l i m p s
glisten g l i s uh n
glitter g l i t uh r
global g l oh b uh l
globe g l oh b
glossy g l aw s ee
gloves g l u v z
glowing g l oh i ng
glucose g l oo k oh s
gluten g l oo t uh n
goal g oh l
goats g oh t s
gobbled g ah b uh l d
goblet g ah b l uh t
goggles g ah g uh l z
golden g oh l d uh n
golf g ah l f
gondola g uh n d oh l uh
goofy g oo f ee
gopher g oh f uh r
gorilla g uh r i l uh
gourd g uu r d
gourmet g uu r m ay
grade g r ay d
grand g r a n d
granite g r a n i t
granule g r a n y oo l
grapes g r ay p s
graph g r a f
graphic g r a f i k
grasp g r a s p
grassy g r a s ee
gravity g r a v i t ee
gravy g r ay v ee
grazing g r ay z i ng
greasy g r ee z ee
grilled g r i l d
grin g r i n
grinder g r ai n d uh r
grocery g r oh s uh r ee
groom g r oo m
grotto g r ah t oh
grounds g r ow n d z
grove g r oh v
growth g r oh th
grumble g r u m b uh l
grumpy g r u m p ee
guava g w ah v uh
guest g e s t
guides g ai d z
guitar g i t ah r
gusto g u s t oh
gutsy g u t s ee
gym j i m
gymnast j i m n a s t
habit h a b i t
habitat h a b i t a t
haiku h ai k oo
haircut h e r k u t
hairnet h e r n e t
hairpin h e r p i n
halibut h a l i b u t
hallway h aw l w ay
hammer h a m uh r
hammock h a m uh k
hamster h a m s t uh r
handbag h a n d b a g
handful h a n d f uh l
handled h a n d uh l d
handout h a n d ow t
handy h a n d ee
happy h a p ee
hardtop h ah r d t ah p
harmony h ah r m uh n ee
harness h ah r n i s
harvest h ah r v i s t
hatch h a ch
hazel h ay z uh l
hazy h ay z ee
header h e d uh r
headset h e d s e t
healthy h e l th ee
hearts h ah r t s
heat h ee t
heavy h e v ee
hectare h e k t e r
hefty h e f t ee
helium h ee l ee uh m
helix h ee l i k s
helmet h e l m i t
hermit h er m i t
hero h i r oh
hexagon h e k s a g uh n
hickory h i k uh r ee
highway h ai w ay
hiking h ai k i ng
hill h i l
hilltop h i l t ah p
hinge h i n j
hippo h i p oh
hive h ai v
holder h oh l d uh r
holiday h ah l i d ay
honey h u n ee
honk h aw ng k
hook h uu k
hopeful h oh p f uh l
horizon h uh r ai z uh n
hormone h aw r m oh n
horn h aw r n
hose h oh z
hostess h oh s t e s
hotel h oh t e l
house h ow s
hover h u v uh r
howls h ow l z
hubcap h u b k a p
huddle h u d uh l
huff h u f
huge h y oo j
hugging h u g i ng
hula h oo l uh
human h y oo m uh n
humble h u m b uh l
humming h u m i ng
husband h u s b uh n d
husky h u s k ee
hybrid h ai b r i d
hydrate h ai d r ay t
hygiene h ai j ee n
iceberg ai s b er g
icicles ai s i k uh l z
icing ai s i ng
idea ai d ee uh
idiom i d i uh m
igloo i g l oo
iguana i g w ah n uh
image i m i j
imagine i m a j i n
imitate i m i t ay t
immense i m e n s
immune i m y oo n
impala i m p ah l uh
implant i m p l a n t
impress i m p r e s
imprint i m p r i n t
improve i m p r oo v
impulse i m p u l s
incline i ng k l ai n
income i ng k u m
index i n d e k s
indigo i n d i g oh
inertia i n er sh uh
infant i n f uh n t
inflate i n f l ay t
ingot i ng g uh t
inhale i n h ay l
inherit i n h e r i t
inland i n l uh n d
inlet i n l i t
insect i n s e k t
insight i n s ai t
insole i n s oh l
inspire i n s p ai uh r
instant i n s t uh n t
intake i n t ay k
intense i n t e n s
intern i n t er n
invite i n v ai t
invoice i n v oy s
involve i n v ah l v
ironing ai uh r n i ng
island ai l uh n d
items ai t uh m z
ivory ai v uh r ee
ivy ai v ee
jacket j a k i t
janitor j a n i t uh r
jasmine j a z m i n
jaunty j aw n t ee
jaw j aw
jazzy j a z ee
jeans j ee n z
jelly j e l ee
jet j e t
jiffy j i f ee
jigsaw j i g s aw
jingles j i ng g uh l z
jockey j ah k ee
jogging j ah g i ng
joker j oh k uh r
jolt j oh l t
journal j er n uh l
journey j er n ee
jovial j oh v i uh l
joyful j oy f uh l
joyous j oy uh s
jubilee j oo b i l ee
jug j u g
juggler j u g l uh r
juice j oo s
jukebox j oo k b ah k s
jumbo j u m b oh
jumper j u m p uh r
jumping j u m p i ng
jungle j u ng g uh l
junior j oo n y uh r
juniper j oo n i p uh r
karaoke k a r i oh k ee
kayak k ai a k
keeper k ee p uh r
ketchup k e ch u p
kettle k e t uh l
kidney k i d n ee
kiln k i l n
kimono k i m oh n oh
kiosk k ee ah s k
kitchen k i ch uh n
kite k ai t
kittens k i t uh n z
kitty k i t ee
kiwi k ee w ee
knitted n i t i d
knocked n ah k t
koala k oh ah l uh
lacy l ay s ee
ladder l a d uh r
ladle l ay d uh l
lagoon l uh g oo n
lakes l ay k s
lamp l a m p
landing l a n d i ng
lands l a n d z
lanyard l a n y ah r d
large l ah r j
lateral l a t uh r uh l
latte l ah t ay
laugh l a f
laundry l aw n d r ee
lavish l a v i sh
lawyer l oy uh r
layers l ay uh r z
layout l ay ow t
leaflet l ee f l i t
leafy l ee f ee
leagues l ee g z
leaping l ee p i ng
leash l ee sh
lecture l e k ch uh r
ledger l e j uh r
legacy l e g uh s ee
legend l e j uh n d
lemon l e m uh n
lengthy l e ng th ee
lens l e n z
lentil l e n t uh l
leopard l e p uh r d
lesson l e s uh n
lettuce l e t i s
level l e v uh l
lexicon l e k s i k uh n
library l ai b r e r ee
lid l i d
lift l i f t
lights l ai t s
lilac l ai l uh k
lily l i l ee
limeade l ai m ay d
limes l ai m z
linen l i n i n
liners l ai n uh r z
lingo l i ng g oh
lining l ai n i ng
lion l ai uh n
lioness l ai uh n e s
liquid l i k w i d
lively l ai v l ee
lizard l i z uh r d
llama l ah m uh
loafer l oh f uh r
loaves l oh v z
lobby l ah b ee
lobster l ah b s t uh r
locals l oh k uh l z
lofty l aw f t ee
logbook l aw g b uu k
logical l ah j i k uh l
logo l oh g oh
loop l oo p
lotions l oh sh uh n z
lotus l oh t uh s
lounge l ow n j
loving l u v i ng
lowland l oh l uh n d
lucid l oo s i d
lucky l u k ee
luggage l u g i j
lullaby l u l uh b ai
lunar l oo n uh r
lunch l u n ch
luxury l u k sh uh r ee
lyric l i r i k
macaw m a k aw
machine m uh sh ee n
maestro m ai s t r oh
magenta m uh j e n t uh
magic m a j i k
magical m a j i k uh l
magma m a g m uh
magnet m a g n i t
magnify m a g n i f ai
magpie m a g p ai
makers m ay k uh r z
mammal m a m uh l
mammoth m a m uh th
manager m a n i j uh r
mango m a ng g oh
manner m a n uh r
mansion m a n sh uh n
mantis m a n t i s
manual m a n y oo uh l
map m a p
maple m ay p uh l
marbles m ah r b uh l z
margins m ah r j i n z
marimba m a r i m b uh
marinas m uh r ee n uh z
mariner m a r i n uh r
market m ah r k i t
marmot m ah r m ah t
maroon m uh r oo n
married m a r ee d
marshes m ah r sh i z
mascara m a s k ah r uh
mascot m a s k ah t
mashed m a sh t
mask m a s k
massive m a s i v
matrix m ay t r i k s
mature m uh ch uu r
maximum m a k s i m uh m
meadow m e d oh
meal m ee l
meander m ee a n d uh r
measure m e zh uh r
medal m e d uh l
medium m ee d ee uh m
melody m e l uh d ee
melting m e l t i ng
memo m e m oh
mentor m e n t aw r
merge m er j
merit m e r i t
mermaid m er m ay d
meteor m ee t i uh r
method m e th uh d
metro m e t r oh
mighty m ai t ee
mild m ai l d
mileage m ai l i j
milk m i l k
mime m ai m
mimic m i m i k
mindful m ai n d f uh l
mineral m i n uh r uh l
mingle m i ng g uh l
mini m i n ee
minibus m i n i b u s
minimum m i n i m uh m
minivan m i n i v a n
mint m i n t
mirage m uh r ah zh
misty m i s t ee
mitten m i t uh n
mix m i k s
mixture m i k s ch uh r
modern m ah d uh r n
modest m ah d i s t
modify m ah d i f ai
modular m ah j oo l uh r
molten m oh l t uh n
monkey m u ng k ee
monsoon m aw n s oo n
montage m aw n t ah zh
moody m oo d ee
moon m oo n
mopping m ah p i ng
mosaic m uh s ay i k
moss m aw s
mother m u dh uh r
motive m oh t i v
motors m oh t uh r z
motto m ah t oh
mound m ow n d
mounted m ow n t i d
mouth m ow th
movers m oo v uh r z
movie m oo v ee
mud m u d
muffin m u f i n
muffler m u f l uh r
mullet m u l i t
mural m y uu r uh l
murmur m er m uh r
muscle m u s uh l
museum m y oo z ee uh m
music m y oo z i k
musical m y oo z i k uh l
mustard m u s t uh r d
mutual m y oo ch oo uh l
mystery m i s t uh r ee
nachos n a ch oh z
nails n ay l z
napkin n a p k i n
narrow n a r oh
natural n a ch uh r uh l
neatly n ee t l ee
nebula n e b y uu l uh
neck n e k
necktie n e k t ai
neon n ee ah n
nephew n e f y oo
nest n e s t
neutral n oo t r uh l
newborn n oo b aw r n
nexus n e k s uh s
nickel n i k uh l
nieces n ee s i z
nifty n i f t ee
nimble n i m b uh l
nodding n ah d i ng
noisy n oy z ee
nomad n oh m a d
noodle n oo d uh l
nostril n ah s t r uh l
notable n oh t uh b uh l
notch n ah ch
nourish n er r i sh
nova n oh v uh
novel n ah v uh l
novelty n ah v uh l t ee
novice n ah v i s
nozzles n ah z uh l z
nugget n u g i t
nursery n er s uh r ee
nurture n er ch uh r
nutmeg n u t m e g
nutty n u t ee
nylon n ai l ah n
oaks oh k s
oasis oh ay s i s
oat oh t
obelisk ah b uh l i s k
oblong ah b l aw ng
oboe ah b oh
obtain uh b t ay n
ocean oh sh uh n
oceanic oh sh i a n i k
octagon ah k t a g uh n
octave ah k t i v
octopus ah k t uh p uh s
office ah f i s
offset aw f s e t
oily oy l ee
olive ah l i v
onion u n y uh n
onset ah n s e t
onyx ah n i k s
opals oh p uh l z
opera ah p uh r uh
operate ah p uh r ay t
opinion uh p i n y uh n
optic ah p t i k
optimal ah p t i m uh l
orange aw r i n j
orbit aw r b i t
orchard aw r ch uh r d
orchid aw r k i d
organ aw r g uh n
organic aw r g a n i k
origami aw r i g ah m ee
origin aw r i j i n
ornate aw r n ay t
ostrich ah s t r i ch
otters ah t uh r z
outfit ow t f i t
outing ow t i ng
outlet ow t l e t
outline ow t l ai n
outlook ow t l uu k
oval oh v uh l
oven u v uh n
overlap oh v uh r l a p
owl ow l
owner oh n uh r
oxide ah k s ai d
oxygen ah k s i j uh n
oyster oy s t uh r
ozone oh z oh n
package p a k i j
padded p a d i d
pageant p a j uh n t
painter p ay n t uh r
palace p a l i s
palms p ah m z
pan p a n
panda p a n d uh
papaya p uh p ai uh
paprika p a p r i k uh
papyrus p uh p ai r uh s
parade p uh r ay d
paradox p a r uh d ah k s
parasol p a r uh s ah l
parcels p ah r s uh l z
parent p e r uh n t
parfait p ah r f ay t
parking p ah r k i ng
parkway p ah r k w ay
parody p a r uh d ee
parsley p ah r s l ee
parsnip p ah r s n i p
partner p ah r t n uh r
passage p a s i j
pasta p ah s t uh
pastel p a s t e l
pastime p a s t ai m
pastry p ay s t r ee
pasture p a s ch uh r
patches p a ch i z
pathway p a th w ay
patio p a t i oh
patron p ay t r uh n
pattern p a t uh r n
paved p ay v d
paving p ay v i ng
peach p ee ch
peacock p ee k ah k
peanut p ee n u t
pearl p er l
peeled p ee l d
pelican p e l i k uh n
pellets p e l i t s
pencil p e n s uh l
pendant p e n d uh n t
penguin p e ng g w i n
pensive p e n s i v
pepper p e p uh r
perform p uh r f aw r m
perfume p er f y oo m
perks p er k s
persona p er s oh n uh
petite p uh t ee t
petunia p uh t oo n ee uh
photo f oh t oh
physics f i z i k s
piano p ee a n oh
pickle p i k uh l
picnic p i k n i k
picture p i k ch uh r
pigeon p i j uh n
pigment p i g m uh n t
pigtail p i g t ay l
pillars p i l uh r z
pillow p i l oh
pilot p ai l uh t
pinball p i n b aw l
pink p i ng k
pioneer p ai uh n i r
piranha p uh r ah n uh
piston p i s t uh n
pivot p i v uh t
pixie p i k s ee
pizza p ee t s uh
planet p l a n i t
planted p l a n t i d
plasma p l a z m uh
plastic p l a s t i k
plate p l ay t
plateau p l a t oh
playful p l ay f uh l
playing p l ay i ng
playpen p l ay p e n
plaza p l ah z uh
plenty p l e n t ee
pliers p l ai uh r z
plug p l u g
plumage p l oo m i j
plumber p l u m uh r
plume p l oo m
plunge p l u n j
plush p l u sh
plywood p l ai w uu d
pocket p ah k i t
podcast p ah d k a s t
podium p oh d ee uh m
poem p oh i m
poise p oy z
polar p oh l uh r
polite p uh l ai t
pollen p ah l uh n
polygon p ah l i g ah n
polymer p ah l i m uh r
poncho p ah n ch oh
ponds p ah n d z
pontoon p aw n t oo n
pony p oh n ee
poodle p oo d uh l
popcorn p ah p k aw r n
popular p ah p y uu l uh r
porous p aw r uh s
porter p aw r t uh r
portion p aw r sh uh n
posh p ah sh
possess p uh z e s
postage p oh s t i j
potato p uh t ay t oh
pothole p ah t h oh l
potluck p ah t l u k
pottery p ah t uh r ee
poultry p oh l t r ee
pouring p aw r i ng
powder p ow d uh r
prairie p r e r ee
praise p r ay z
prank p r a ng k
predict p r i d i k t
prefer p r i f er
preheat p r i h ee t
premise p r e m i s
premium p r ee m ee uh m
prepare p r i p e r
pretty p r i t ee
pretzel p r e t s uh l
prevent p r i v e n t
pricey p r ai s ee
primary p r ai m uh r ee
primate p r ai m ay t
prime p r ai m
prism p r i z uh m
prizes p r ai z i z
product p r ah d u k t
promo p r oh m oh
promote p r uh m oh t
prop p r ah p
propose p r uh p oh z
prosper p r ah s p uh r
protein p r oh t ee n
proud p r ow d
proverb p r ah v er b
provide p r uh v ai d
prune p r oo n
pudding p uu d i ng
puddles p u d uh l z
puffs p u f s
pulley p uu l ee
pulsar p u l s ah r
pump p u m p
pumpkin p u m p k i n
pupil p y oo p uh l
puppy p u p ee
pure p y uu r
purple p er p uh l
purpose p er p uh s
puzzle p u z uh l
pyramid p i r uh m i d
quack k w a k
quality k w aw l i t ee
quantum k w aw n t uh m
quarry k w aw r ee
quartz k w aw r t s
quasar k w ay z ah r
quests k w e s t s
quilt k w i l t
quirky k w er k ee
quiver k w i v uh r
quiz k w i z
quota k w oh t uh
rabbit r a b i t
racing r ay s i ng
radial r ay d i uh l
radiant r ay d ee uh n t
radiate r ay d i ay t
radio r ay d i oh
radish r a d i sh
rafting r a f t i ng
railway r ay l w ay
rainbow r ay n b oh
rainy r ay n ee
raised r ay z d
raisin r ay z uh n
ramble r a m b uh l
rapids r a p i d z
rare r e r
rarity r e r uh t ee
rattle r a t uh l
raven r ay v uh n
ravine r uh v ee n
ravioli r a v i oh l ee
rawhide r aw h ai d
reached r ee ch t
react r i a k t
rebound r i b ow n d
recipe r e s i p ee
recline r i k l ai n
recycle r i s ai k uh l
redhead r e d h e d
reduce r i d oo s
redwood r e d w uu d
reefs r ee f s
referee r e f uh r ee
refill r i f i l
refine r i f ai n
reflect r i f l e k t
regain r i g ay n
regard r i g ah r d
reggae r e g ee
regular r e g y uu l uh r
rejoice r i j oy s
relate r i l ay t
relaxed r i l a k s t
relief r i l ee f
relish r e l i sh
rely r i l ai
remark r i m ah r k
remodel r i m ah d uh l
repaint r i p ay n t
reptile r e p t ai l
resale r ee s ay l
reside r i z ai d
resolve r i z ah l v
resort r i z aw r t
respect r i s p e k t
restful r e s t f uh l
retina r e t i n uh
retire r i t ai uh r
reunion r ee y oo n y uh n
revamp r i v a m p
revive r i v ai v
reward r i w aw r d
rhino r ai n oh
rhubarb r oo b ah r b
rib r i b
ribbon r i b uh n
rice r ai s
riddle r i d uh l
riding r ai d i ng
rigid r i j i d
rinks r i ng k s
rinse r i n s
ripen r ai p uh n
ripples r i p uh l z
river r i v uh r
roads r oh d z
roadway r oh d w ay
roaring r aw r i ng
roasted r oh s t i d
robot r oh b ah t
robotic r oh b ah t i k
robust r oh b u s t
rock r ah k
rodent r oh d uh n t
roller r oh l uh r
roof r oo f
rooftop r oo f t ah p
rooms r oo m z
rooster r oo s t uh r
rope r oh p
rosebud r oh z b u d
rosy r oh z ee
rotary r oh t uh r ee
round r ow n d
routine r oo t ee n
rovers r oh v uh r z
rowing r oh i ng
rugby r u g b ee
rugs r u g z
rumba r u m b uh
rummage r u m i j
runner r u n uh r
runway r u n w ay
rustic r u s t i k
saddle s a d uh l
safari s uh f ah r ee
saffron s a f r uh n
sailing s ay l i ng
salad s a l uh d
salmon s a m uh n
salon s uh l ah n
salsa s a l s uh
salt s aw l t
samba s a m b uh
sample s a m p uh l
sand s a n d
sandals s a n d uh l z
sardine s ah r d ee n
satchel s a ch uh l
satisfy s a t i s f ai
saucer s aw s uh r
saunas s aw n uh z
sausage s aw s i j
savvy s a v ee
sawdust s aw d u s t
sawmill s aw m i l
scale s k ay l
scallop s k a l uh p
scamper s k a m p uh r
scarf s k ah r f
scarlet s k ah r l i t
scenery s ee n uh r ee
scenic s ee n i k
scholar s k ah l uh r
schools s k oo l z
science s ai uh n s
scoop s k oo p
scooter s k oo t uh r
scrape s k r ay p
scrub s k r u b
scuba s k oo b uh
sculpt s k u l p t
scurry s k er r ee
seabird s ee b er d
seafood s ee f oo d
sealant s ee l uh n t
seaport s ee p aw r t
seaside s ee s ai d
season s ee z uh n
seats s ee t s
seaweed s ee w ee d
sedan s i d a n
seesaw s ee s aw
segment s e g m uh n t
selfie s e l f ee
seminar s e m i n ah r
senior s ee n y uh r
sense s e n s
sensory s e n s uh r ee
sequel s ee k w uh l
serene s uh r ee n
serum s e r uh m
sesame s e s uh m ee
settled s e t uh l d
shading sh ay d i ng
shadow sh a d oh
shaggy sh a g ee
shaky sh ay k ee
shampoo sh a m p oo
shaped sh ay p t
sharp sh ah r p
shave sh ay v
shawl sh aw l
shears sh i r z
shed sh e d
sheen sh ee n
shelf sh e l f
sherbet sh er b i t
shifts sh i f t s
shiny sh ai n ee
ships sh i p s
shirt sh er t
shiver sh i v uh r
shoes sh oo z
shovel sh u v uh l
shower sh ow uh r
shrimp sh r i m p
shrubs sh r u b z
shrug sh r u g
shuttle sh u t uh l
shy sh ai
sibling s i b l i ng
sidecar s ai d k ah r
sifting s i f t i ng
silicon s i l i k uh n
silky s i l k ee
silo s ai l oh
silver s i l v uh r
singer s i ng uh r
singing s i ng i ng
sink s i ng k
sip s i p
sister s i s t uh r
sitcom s i t k ah m
sizes s ai z i z
sizzles s i z uh l z
skating s k ay t i ng
sketch s k e ch
skew s k y oo
skilled s k i l d
skin s k i n
sky s k ai
skydive s k ai d ai v
skyline s k ai l ai n
slab s l a b
slang s l a ng
slanted s l a n t i d
slate s l ay t
sleds s l e d z
sleek s l ee k
sleepy s l ee p ee
sleeve s l ee v
slender s l e n d uh r
sliced s l ai s t
slide s l ai d
slim s l i m
slipper s l i p uh r
slope s l oh p
slouch s l ow ch
slumber s l u m b uh r
smart s m ah r t
smile s m ai l
smooth s m oo dh
snacks s n a k s
snail s n ay l
snap s n a p
sneeze s n ee z
sniff s n i f
snippet s n i p i t
snoozes s n oo z i z
snoring s n aw r i ng
snorkel s n aw r k uh l
snout s n ow t
snow s n oh
snowman s n oh m uh n
snug s n u g
soak s oh k
soapy s oh p ee
soccer s ah k uh r
social s oh sh uh l
society s uh s ai uh t ee
soda s oh d uh
sodium s oh d ee uh m
sofas s oh f uh z
soft s aw f t
soil s oy l
solar s oh l uh r
solids s ah l i d z
soloist s oh l oh i s t
solos s oh l oh z
solve s ah l v
solvent s ah l v uh n t
sonata s uh n ah t uh
song s aw ng
sonnets s ah n i t s
soprano s uh p r ah n oh
soups s oo p s
spade s p ay d
spaniel s p a n y uh l
spark s p ah r k
sparkle s p ah r k uh l
sparrow s p a r oh
spatula s p a ch uh l uh
special s p e sh uh l
speedy s p ee d ee
sphere s f i r
spicy s p ai s ee
spill s p i l
spinach s p i n i ch
spindle s p i n d uh l
spines s p ai n z
spinner s p i n uh r
spiral s p ai uh r uh l
splash s p l a sh
split s p l i t
splurge s p l er j
spoiler s p oy l uh r
sponge s p u n j
sponsor s p ah n s uh r
spoon s p oo n
spore s p aw r
sporty s p aw r t ee
spots s p ah t s
spotted s p ah t i d
spouse s p ow s
sprayer s p r ay uh r
spread s p r e d
spring s p r i ng
sprints s p r i n t s
sprout s p r ow t
spruce s p r oo s
spry s p r ai
square s k w e r
squash s k w ah sh
squawk s k w aw k
squeaky s k w ee k ee
squeeze s k w ee z
squid s k w i d
squint s k w i n t
squirm s k w er m
squishy s k w i sh ee
stacked s t a k t
stadium s t ay d ee uh m
stage s t ay j
stairs s t e r z
stamina s t a m i n uh
stance s t a n s
stands s t a n d z
stapler s t ay p l uh r
starch s t ah r ch
stardom s t ah r d uh m
static s t a t i k
station s t ay sh uh n
statue s t a ch oo
steak s t ay k
steamer s t ee m uh r
steep s t ee p
stellar s t e l uh r
stem s t e m
stencil s t e n s uh l
stepson s t e p s u n
stereo s t e r i oh
steward s t oo uh r d
sticky s t i k ee
stilt s t i l t
stir s t er
stirrup s t i r u p
stoic s t oh i k
stomach s t u m uh k
stone s t oh n
stool s t oo l
story s t aw r ee
stove s t oh v
strand s t r a n d
straps s t r a p s
stray s t r ay
stream s t r ee m
street s t r ee t
stretch s t r e ch
strict s t r i k t
strides s t r ai d z
stripe s t r ai p
stroll s t r oh l
strong s t r aw ng
stub s t u b
stucco s t u k oh
student s t oo d uh n t
studio s t oo d i oh
study s t u d ee
stuffy s t u f ee
stumble s t u m b uh l
stump s t u m p
stunts s t u n t s
stylish s t ai l i sh
sublime s u b l ai m
subplot s u b p l ah t
subset s u b s e t
suburb s u b er b
subway s u b w ay
sugar sh uu g uh r
suggest s uh j e s t
summer s u m uh r
summit s u m i t
sumo s oo m oh
sunbeam s u n b ee m
sundial s u n d ai uh l
sunlit s u n l i t
sunroof s u n r oo f
suntan s u n t a n
supply s uh p l ai
surfer s er f uh r
surfing s er f i ng
surpass s uh r p a s
surplus s er p l u s
survey s er v ay
sushi s oo sh ee
sustain s uh s t ay n
swagger s w a g uh r
swallow s w aw l oh
swamp s w ah m p
swan s w ah n
swanky s w a ng k ee
sway s w ay
sweater s w e t uh r
sweeper s w ee p uh r
sweet s w ee t
swerve s w er v
swift s w i f t
swimmer s w i m uh r
swing s w i ng
swirl s w er l
swish s w i sh
swivel s w i v uh l
swoop s w oo p
synergy s i n uh r j ee
syrup s i r uh p
tabby t a b ee
table t ay b uh l
tackle t a k uh l
taco t ah k oh
tactful t a k t f uh l
tadpole t a d p oh l
tailor t ay l uh r
talent t a l uh n t
tamed t ay m d
tandem t a n d uh m
tangent t a n j uh n t
tango t a ng g oh
tapered t ay p uh r d
tapioca t a p i oh k uh
tarmac t ah r m a k
taste t ay s t
tattoo t a t oo
taxi t a k s ee
teacher t ee ch uh r
teacup t ee k u p
team t ee m
teapot t ee p ah t
techno t e k n oh
teenage t ee n ay j
tempo t e m p oh
tempura t e m p uu r uh
tenants t e n uh n t s
tender t e n d uh r
tennis t e n i s
tent t e n t
termite t er m ai t
terrain t uh r ay n
terrier t e r ee uh r
textile t e k s t ai l
texture t e k s ch uh r
theory th ee uh r ee
thermal th er m uh l
thesis th ee s i s
thick th i k
thimble th i m b uh l
thirsty th er s t ee
thorn th aw r n
thread th r e d
thrifty th r i f t ee
thrills th r i l z
thrive th r ai v
throng th r aw ng
throw th r oh
thumb th u m
thunder th u n d uh r
tiara t ee ah r uh
ticket t i k i t
tide t ai d
tiger t ai g uh r
tigress t ai g r e s
tiles t ai l z
tilted t i l t i d
timber t i m b uh r
timer t ai m uh r
timid t i m i d
tinfoil t i n f oy l
tins t i n z
tiny t ai n ee
tiptoe t i p t oh
tissue t i sh oo
toaster t oh s t uh r
toddler t ah d l uh r
toenail t oh n ay l
toffee t ah f ee
tofu t oh f oo
tongs t ah ng z
tonsil t ah n s uh l
toolbox t oo l b ah k s
tooth t oo th
topaz t oh p a z
topic t ah p i k
torch t aw r ch
torso t aw r s oh
tossing t aw s i ng
toucan t oo k uh n
touchy t u ch ee
tour t uu r
tourist t uu r i s t
towel t ow uh l
town t ow n
tractor t r a k t uh r
trail t r ay l
trainer t r ay n uh r
traits t r ay t s
trance t r a n s
transit t r a n s i t
trapeze t r uh p ee z
travel t r a v uh l
tree t r ee
treetop t r ee t ah p
trellis t r e l i s
tremble t r e m b uh l
trendy t r e n d ee
tribute t r i b y oo t
trifle t r ai f uh l
trilogy t r i l uh j ee
trimmer t r i m uh r
trinket t r i ng k i t
trip t r i p
tripod t r ai p ah d
trivia t r i v ee uh
trolley t r ah l ee
trophy t r oh f ee
tropics t r ah p i k s
trout t r ow t
truck t r u k
trundle t r u n d uh l
trunks t r u ng k s
tubular t oo b y uu l uh r
tuft t u f t
tuition t oo i sh uh n
tulip t oo l i p
tumbler t u m b l uh r
tuna t oo n uh
tundra t u n d r uh
tuning t oo n i ng
turbine t er b ai n
turnip t er n i p
turtle t er t uh l
tusk t u s k
tutor t oo t uh r
tuxedo t u k s ee d oh
twang t w a ng
twiddle t w i d uh l
twig t w i g
twine t w ai n
twinkle t w i ng k uh l
twist t w i s t
twitch t w i ch
typical t i p i k uh l
typist t ai p i s t
ultra u l t r uh
umpire u m p ai uh r
unclasp u ng k l a s p
unfold u n f oh l d
unicorn y oo n i k aw r n
unique y oo n ee k
unison y oo n i s uh n
unravel u n r a v uh l
unroll u n r oh l
untie u n t ai
unwind u n w ai n d
unwrap u n r a p
upbeat u p b ee t
upkeep u p k ee p
uplift u p l i f t
usage y oo s i j
useful y oo s f uh l
usher u sh uh r
utensil y oo t e n s uh l
utility y oo t i l i t ee
utmost u t m oh s t
utopia y oo t oh p ee uh
vacancy v ay k uh n s ee
vacuum v a k y oo m
valiant v a l ee uh n t
valley v a l ee
valve v a l v
vanilla v uh n i l uh
vans v a n z
variety v uh r ai uh t ee
varnish v ah r n i sh
vast v a s t
vector v e k t uh r
veggie v e j ee
vehicle v ee uh k uh l
velvet v e l v i t
vendors v e n d uh r z
venture v e n ch uh r
vertex v er t e k s
vessels v e s uh l z
viable v ai uh b uh l
viaduct v ai uh d u k t
vibrant v ai b r uh n t
video v i d i oh
villa v i l uh
village v i l i j
vine v ai n
vinegar v i n i g uh r
vintage v i n t i j
vinyl v ai n uh l
violin v ai uh l i n
vision v i zh uh n
visit v i z i t
visor v ai z uh r
vista v i s t uh
visual v i zh oo uh l
vital v ai t uh l
vitamin v ai t uh m i n
vivid v i v i d
vocal v oh k uh l
voltage v oh l t i j
voucher v ow ch uh r
voyage v oy i j
wafer w ay f uh r
waffle w ah f uh l
wagon w a g uh n
walking w aw k i ng
walkway w aw k w ay
wallaby w aw l uh b ee
wallet w aw l i t
walls w aw l z
walnut w aw l n u t
walrus w aw l r uh s
waltz w aw l t s
wander w aw n d uh r
warble w aw r b uh l
warmth w aw r m th
warp w aw r p
washer w ah sh uh r
washing w ah sh i ng
water w aw t uh r
wavy w ay v ee
wax w a k s
wayside w ay s ai d
weather w e dh uh r
weave w ee v
wedding w e d i ng
wedge w e j
wetland w e t l uh n d
whale w ay l
whisk w i s k
whistle w i s uh l
whiten w ai t uh n
wicker w i k uh r
widened w ai d uh n d
wiggles w i g uh l z
wildcat w ai l d k a t
willow w i l oh
wilted w i l t i d
window w i n d oh
wings w i ng z
wingtip w i ng t i p
winter w i n t uh r
wiper w ai p uh r
wiring w ai uh r i ng
wisdom w i z d uh m
wise w ai z
wispy w i s p ee
wobbly w ah b l ee
wolf w uu l f
wombat w ah m b a t
wonky w aw ng k ee
wooden w uu d uh n
woody w uu d ee
workout w er k ow t
world w er l d
worth w er th
woven w oh v uh n
wrapper r a p uh r
wrench r e n ch
wrinkle r i ng k uh l
wrist r i s t
yard y ah r d
yawning y aw n i ng
yeast y ee s t
yellow y e l oh
yeti y e t ee
yodel y oh d uh l
young y u ng
yucca y u k uh
yummy y u m ee
zebra z ee b r uh
zigzag z i g z a g
zipper z i p uh r
zoo z oo
"""
# --- readings: end ---


if __name__ == "__main__":
    sys.exit(main(sys.argv))
