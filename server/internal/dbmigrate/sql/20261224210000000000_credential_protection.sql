-- No key material belongs in SQL. The API locks and migrates existing rows
-- before serving requests, then records authenticated checks in this table.
CREATE TABLE IF NOT EXISTS credential_protection_state (
    purpose text PRIMARY KEY,
    key_check text NOT NULL
);
