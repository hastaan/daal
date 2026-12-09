# Pilot papers

Papers for the family test. All of them are drafts for the owner's first
read (queue step 8 of the finishing plan). Each one lists its open
questions at the top. Lane 6D of the plan revises them after wave 6 and
lists what changed.

## Current

| File | For whom | What |
|---|---|---|
| `recipient-fa.md` | the person inside Iran | The page to read before installing, in Persian |
| `recipient-en.md` | the owner, reviewers | The same page in English, with the table of where each claim was checked |
| `consent-family-test.md` | the person, the publisher | The consent text in Persian and English, and what the publisher undertakes |
| `install-handover.md` | the owner, the lead | How the app reaches the person and how a corrected build follows |
| `publisher.md` | the publisher abroad | One page: getting a person started, what to do on a suspected block, the 180-day rule |
| `family-test-plan.md` | the owner, the lead | The plan of the test, the stop rules and the result sheet |
| `../threat-model/threat-model-v1.md` | the owner | Who can see what, the risk areas, the accepted limits |
| `../family-relay-recipe.md` | the publisher | The order of setting a family relay up |

Read in this order: the threat model, then the Persian page, then the
consent text, then the rest.

## The open questions in one place

Each paper has its own list. These are the ones that block the first
hand-over:

1. Which messenger carries the app, the address and the file.
2. What the build code is.
3. Whether any family file may point at a relay older than relay-v1.7.0,
   given what today's relay logs.
4. Whether the Cloudflare way in is accepted for the family relays.
5. How a yes to the consent text is given.
6. The scope of the test: who, how long, what comes back.

## History

`consent-template.md`, `frp-7-pilot-template.md`,
`frp-9-pilot-template.md` and `v2-pilot-template.md` describe older
pilots. They are kept as a record and are not used.

## Filled papers

Filled result sheets and any record of a person's yes are private. They
are not committed: `.gitignore` keeps `docs/pilot/private/`,
`docs/pilot/signed/` and `docs/pilot/*.filled.md` out of the repository.
