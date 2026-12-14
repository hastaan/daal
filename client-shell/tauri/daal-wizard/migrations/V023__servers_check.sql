-- V023: the Servers reminder's daily check (server visibility, §5.6).
--
-- One row. `checked_at` is when the hosting accounts were last read for
-- the reminder ("N servers not on this phone"); the app reads them at
-- most once a day. `summary_json` is what that read found: whether every
-- account was read in full, how many servers are not on this phone,
-- their monthly cost per currency, and a signature of that set of
-- servers. `seen_sig` is the signature of the set the person last saw on
-- the Servers page: the reminder stays hidden until the set changes.
--
-- Nothing secret and nothing a backup carries: it is this phone's own
-- cache, read again whenever it is missing or old.

CREATE TABLE servers_check (
  id INTEGER PRIMARY KEY CHECK (id = 1),
  checked_at INTEGER NOT NULL,
  summary_json TEXT NOT NULL,
  seen_sig TEXT NOT NULL DEFAULT ''
);
