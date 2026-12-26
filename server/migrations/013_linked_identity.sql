ALTER TABLE sso_codes ADD COLUMN session_digest bytea;
ALTER TABLE sso_tokens ADD COLUMN session_digest bytea;
CREATE INDEX sso_codes_expiry_idx ON sso_codes(expires);
CREATE INDEX sso_tokens_expiry_idx ON sso_tokens(expires);
CREATE TABLE newapi_links(
 issuer text NOT NULL,
 newapi_id bigint NOT NULL CHECK(newapi_id>0),
 user_id bigint UNIQUE NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 oauth_bound boolean NOT NULL DEFAULT false,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(issuer,newapi_id)
);
CREATE TABLE newapi_directory_sync(
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 last_success timestamptz,
 last_attempt timestamptz,
 last_error text NOT NULL DEFAULT ''
);
INSERT INTO newapi_directory_sync DEFAULT VALUES;
