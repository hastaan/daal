#!/usr/bin/env bash
# relay-v1.7.0: the release of finish-plan wave 3. The work is done by
# relay-release.sh, which takes the tag as an argument; this name is kept
# so the runbook and the design note can say "relay-v1.7.0.sh".
#
# What moved since relay-v1.6.0 (specs/relay-v1.7.0.md): the relay's own
# site name in its certificate, certificate renewal, the release stated in
# /identity, address-verb nonces kept across a restart, anytls padding
# drawn again on rotate-tls, ws ALPN http/1.1, quiet logs. sing-box is the
# same bytes as in relay-v1.6.0.
exec "$(dirname "${BASH_SOURCE[0]}")/relay-release.sh" --tag relay-v1.7.0 "$@"
