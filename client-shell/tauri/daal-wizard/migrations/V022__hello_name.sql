-- V022: the hello switch of a relay (specs/relay-v1.7.0.md section 5).
--
-- A relay built with a site name (`site_name` in its record) can let the
-- pinned ways (websocket-tls, hysteria2, anytls, tuic) send that name in
-- their hello. 1 = send the site name, 0 = send the address, as every
-- relay did before. The column is the publisher's choice only: a relay
-- whose record has no site name sends the address whatever it says.
--
-- Every existing relay gets 1. That changes nothing for them: none of
-- them has a site name.

ALTER TABLE operators ADD COLUMN hello_name INTEGER NOT NULL DEFAULT 1
  CHECK (hello_name IN (0, 1));
