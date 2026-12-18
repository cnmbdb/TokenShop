CREATE TABLE roles (
 id bigserial PRIMARY KEY, name text UNIQUE NOT NULL,
 permissions text[] NOT NULL DEFAULT '{}', builtin boolean NOT NULL DEFAULT false
);
INSERT INTO roles(name, permissions, builtin) VALUES
 ('普通会员','{}',true),
 ('超级管理员','{verify.read,users.read,users.manage,roles.manage,audit.read}',true),
 ('运营专员','{verify.read}',true);
CREATE TABLE users (
 id bigserial PRIMARY KEY, email text UNIQUE NOT NULL, password_hash bytea NOT NULL,
 role_id bigint NOT NULL DEFAULT 1 REFERENCES roles(id), enabled boolean NOT NULL DEFAULT true,
 created_at timestamptz NOT NULL DEFAULT now(), last_login timestamptz
);
CREATE INDEX users_role_idx ON users(role_id);
CREATE TABLE sessions (
 digest bytea PRIMARY KEY, user_id bigint NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 expires timestamptz NOT NULL
);
CREATE INDEX sessions_user_idx ON sessions(user_id);
CREATE INDEX sessions_expiry_idx ON sessions(expires);
CREATE TABLE audit (
 id bigserial PRIMARY KEY, actor bigint NOT NULL REFERENCES users(id),
 action text NOT NULL, detail text NOT NULL, created_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE attempts (subject text PRIMARY KEY, n integer NOT NULL, expires timestamptz NOT NULL);
