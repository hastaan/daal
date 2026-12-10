-- The route store's DDL at 5c1ffdc (core/routestore/schema.go: the
-- schema, then every migration), frozen for the migration tests in
-- core/trust: a store written by that build must open under this one
-- with every id, secret and history column unchanged. Do not edit.
PRAGMA journal_mode=DELETE;
PRAGMA secure_delete=ON;
PRAGMA foreign_keys=ON;

CREATE TABLE IF NOT EXISTS publishers (
    publisher_id            TEXT PRIMARY KEY,
    display_name            TEXT NOT NULL,
    trust_level             TEXT NOT NULL,
    first_seen              TEXT NOT NULL,
    last_seen_bundle        TEXT NOT NULL,
    key_status              TEXT NOT NULL,
    rotation_chain_json     TEXT NOT NULL DEFAULT '[]',
    revocation_sources_json TEXT NOT NULL DEFAULT '[]',
    user_assigned_label     TEXT,
    revocation_url          TEXT NOT NULL DEFAULT '',
    revocation_fp_hex       TEXT NOT NULL DEFAULT '',
    last_revocation_check   TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS routes (
    route_id                TEXT PRIMARY KEY,
    transport_family        TEXT NOT NULL,
    engine                  TEXT NOT NULL,
    source_type             TEXT NOT NULL,
    publisher_id            TEXT NOT NULL REFERENCES publishers(publisher_id),
    publisher_label         TEXT NOT NULL DEFAULT '',
    trust_state             TEXT NOT NULL,
    scarcity_class          TEXT NOT NULL,
    modes_allowed_json      TEXT NOT NULL DEFAULT '[]',
    expires_at              TEXT NOT NULL,
    imported_at             TEXT NOT NULL,
    last_success_bucket     TEXT,
    last_failure_bucket     TEXT,
    last_failure_category   TEXT,
    consecutive_failures    INTEGER NOT NULL DEFAULT 0,
    cooldown_until          TEXT,
    bytes_used_this_hour    INTEGER NOT NULL DEFAULT 0,
    bytes_used_this_session INTEGER NOT NULL DEFAULT 0,
    user_note               TEXT
);

CREATE TABLE IF NOT EXISTS trust_audit (
    ts_bucket    TEXT NOT NULL,
    publisher_id TEXT NOT NULL,
    from_state   TEXT NOT NULL,
    to_state     TEXT NOT NULL,
    reason       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS secrets_kv (
    k TEXT PRIMARY KEY,
    v BLOB NOT NULL
);

-- Phase 1.5A: subscription refresh, audit, and "Why this route?" diagnostics.
-- Subscriptions can reference a publisher that has not been pinned yet
-- (e.g., the user adds a subscription pointing at a known publisher
-- before the first .sbp from that publisher arrives). The FK is therefore
-- soft: we record the publisher_id as a string but do not enforce it at
-- the SQL layer. Application code refuses to refresh a subscription
-- whose publisher row is absent.
CREATE TABLE IF NOT EXISTS subscriptions (
    subscription_id        TEXT PRIMARY KEY,
    publisher_id           TEXT NOT NULL,
    display_name           TEXT NOT NULL,
    url_secret_key         TEXT NOT NULL,
    profile_update_min     INTEGER NOT NULL DEFAULT 1440,
    profile_title          TEXT NOT NULL DEFAULT '',
    support_url            TEXT NOT NULL DEFAULT '',
    last_refresh_bucket    TEXT NOT NULL DEFAULT '',
    last_refresh_outcome   TEXT NOT NULL DEFAULT '',
    last_good_refresh_bkt  TEXT NOT NULL DEFAULT '',
    imported_at            TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS refresh_audit (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    kind        TEXT NOT NULL,
    ref_id      TEXT NOT NULL,
    bucket      TEXT NOT NULL,
    outcome     TEXT NOT NULL,
    bytes_in    INTEGER NOT NULL DEFAULT 0,
    via_tunnel  INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS diagnostics_explain (
    bucket                 TEXT NOT NULL PRIMARY KEY,
    why_chose_route        TEXT NOT NULL DEFAULT '',
    skipped_families_json  TEXT NOT NULL DEFAULT '[]'
);

ALTER TABLE publishers ADD COLUMN revocation_url        TEXT NOT NULL DEFAULT '';
ALTER TABLE publishers ADD COLUMN revocation_fp_hex     TEXT NOT NULL DEFAULT '';
ALTER TABLE publishers ADD COLUMN last_revocation_check TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN family_specific_config_json     TEXT NOT NULL DEFAULT '{}';
ALTER TABLE routes ADD COLUMN caveat_fa_ir                    TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN experimental_min_engine_version TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN rendezvous_priority_json        TEXT NOT NULL DEFAULT '[]';
ALTER TABLE routes ADD COLUMN last_winning_rendezvous_channel TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN masque_endpoint                 TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN psiphon_bundle_blob             BLOB NOT NULL DEFAULT x'';
ALTER TABLE routes ADD COLUMN conjure_phantom_subnets_json    TEXT NOT NULL DEFAULT '[]';
ALTER TABLE routes ADD COLUMN conjure_station_pubkey_hex      TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN conjure_decoy_pool_json         TEXT NOT NULL DEFAULT '[]';
ALTER TABLE routes ADD COLUMN transport_module_slug           TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN redistribution_policy           TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN exposure_mode                  TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN family_class                   TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN probing_risk_class             TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN public_risk_tags_json          TEXT NOT NULL DEFAULT '[]';
ALTER TABLE routes ADD COLUMN origin_risk_tags_json          TEXT NOT NULL DEFAULT '[]';
ALTER TABLE routes ADD COLUMN modifiers_json                 TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN relay_pack_id                  TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN freshness_url                  TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN shared_risk_graph_json         TEXT NOT NULL DEFAULT '[]';
ALTER TABLE routes ADD COLUMN last_degraded_bucket           TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN last_degraded_category         TEXT NOT NULL DEFAULT '';
ALTER TABLE routes ADD COLUMN manual_only                    INTEGER NOT NULL DEFAULT 0;
