CREATE TABLE sso_codes(
 digest bytea PRIMARY KEY,user_id bigint NOT NULL REFERENCES users(id),
 redirect_uri text NOT NULL,expires timestamptz NOT NULL
);
CREATE TABLE sso_tokens(
 digest bytea PRIMARY KEY,user_id bigint NOT NULL REFERENCES users(id),expires timestamptz NOT NULL
);
