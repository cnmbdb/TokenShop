UPDATE roles SET permissions=array_append(permissions,'suppliers.review') WHERE id=2 AND builtin;
CREATE TABLE suppliers (
 user_id bigint PRIMARY KEY REFERENCES users(id),
 name text NOT NULL,
 description text NOT NULL,
 status text NOT NULL CHECK(status IN ('pending','approved','rejected','suspended')),
 reason text NOT NULL DEFAULT '',
 revision bigint NOT NULL DEFAULT 1,
 updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE supplier_history (
 user_id bigint NOT NULL REFERENCES suppliers(user_id),
 revision bigint NOT NULL,
 actor bigint NOT NULL REFERENCES users(id),
 snapshot jsonb NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(user_id,revision)
);
