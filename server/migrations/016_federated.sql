CREATE TABLE federated_flows (
 digest bytea PRIMARY KEY, state text NOT NULL, verifier text NOT NULL,
 local_user_id bigint REFERENCES users(id) ON DELETE CASCADE, session_digest bytea,
 expires timestamptz NOT NULL
);
CREATE INDEX federated_flows_expiry_idx ON federated_flows(expires);

ALTER TABLE sessions ADD COLUMN auth_source text NOT NULL DEFAULT 'local' CHECK(auth_source IN ('local','newapi'));
