ALTER TABLE users ADD COLUMN email_verified_at timestamptz;
UPDATE roles SET permissions=array_append(permissions,'mail.manage') WHERE id=2 AND NOT ('mail.manage'=ANY(permissions));
CREATE TABLE mail_settings(
 singleton boolean PRIMARY KEY DEFAULT true CHECK(singleton),
 enabled boolean NOT NULL DEFAULT false,
 require_registration boolean NOT NULL DEFAULT true,
 login_notices boolean NOT NULL DEFAULT false,
 sender_name text NOT NULL DEFAULT 'TokenShop',
 sender_email text NOT NULL DEFAULT '',
 resend_key bytea,
 updated_at timestamptz NOT NULL DEFAULT now()
);
INSERT INTO mail_settings DEFAULT VALUES;
CREATE TABLE mail_challenges(
 email text NOT NULL, purpose text NOT NULL CHECK(purpose IN ('register','reset','verify')),
 user_id bigint, credential_tag bytea, code_mac bytea NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL,
 attempts integer NOT NULL DEFAULT 0, consumed boolean NOT NULL DEFAULT false,
 PRIMARY KEY(email,purpose)
);
CREATE TABLE mail_outbox(
 id text PRIMARY KEY, recipient text NOT NULL, purpose text NOT NULL,
 payload bytea, status text NOT NULL DEFAULT 'queued' CHECK(status IN ('queued','accepted','failed')),
 attempts integer NOT NULL DEFAULT 0, available_at timestamptz NOT NULL DEFAULT now(),
 expires_at timestamptz NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 finished_at timestamptz, provider_id text NOT NULL DEFAULT '', error_code text NOT NULL DEFAULT ''
);
CREATE INDEX mail_pending_idx ON mail_outbox(available_at) WHERE status='queued';
CREATE INDEX mail_created_idx ON mail_outbox(created_at DESC);
